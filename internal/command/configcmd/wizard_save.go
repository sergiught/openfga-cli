package configcmd

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// secretWords is how a stored secret is named, and how a command is given one
// that is not stored.
var secretWords = map[string]struct{ name, flag, env string }{
	"token":         {"API token", "--auth-token-file", "OPENFGA_API_TOKEN"},
	"client_secret": {"client secret", "--auth-client-secret-file", "OPENFGA_CLIENT_SECRET"},
	"private_key":   {"private key", "--auth-private-key-file", "OPENFGA_KEY_FILE"},
}

// oldSecretStays is said before and after a save that keeps the old secret.
const oldSecretStays = "Without it, ofga uses the one already in the keyring, where that can be reached."

// commit saves v and ends the tour, or keeps it open on why it could not.
func (m *wizardModel) commit(v wizardValues) tea.Cmd {
	if m.save != nil {
		err := m.save(v)
		var written savedError
		if errors.As(err, &written) {
			m.after = written.error
		} else if err != nil {
			m.saveErr, m.hover = err, ""
			// Without a keyring trying again fails, so enter rests on what works.
			refused, ok := m.spareable()
			m.spare = ok && refused.Unavailable
			return nil
		}
	}
	m.values, m.saveErr, m.done = v, nil, true
	return tea.Quit
}

// spareable is the secret the keyring refused, when the profile can be saved
// without it.
func (m *wizardModel) spareable() (*config.SecretStoreError, bool) {
	var refused *config.SecretStoreError
	// Another profile's secret is not ours to leave out.
	ok := errors.As(m.saveErr, &refused) && refused.Profile == cmp.Or(m.seed.profile, "default")
	return refused, ok
}

// blocked is the secret written in another profile that stops every save here:
// without a keyring ofga can't move it out of the file.
func (m *wizardModel) blocked() (*config.SecretStoreError, bool) {
	var refused *config.SecretStoreError
	_, ours := m.spareable()
	ok := !ours && errors.As(m.saveErr, &refused) && refused.Unavailable
	return refused, ok
}

// withoutSecret is the answers as "Save all but the secret" writes them.
func (m *wizardModel) withoutSecret(field string) wizardValues {
	v := m.values
	v.auth, v.withheld = v.auth.WithoutNewSecrets(), field
	// Another server is never sent the secret stored for this one.
	if m.seed.existing && m.sameServer() {
		kept := v.auth.KeepingStored(m.seed.auth, field)
		v.stored = !slices.Equal(kept.ConfiguredSecretFields(), v.auth.ConfiguredSecretFields())
		v.auth = kept
	}
	return v
}

// afterRefusal takes a key while the save's failure is on screen.
func (m *wizardModel) afterRefusal(key string) tea.Cmd {
	refused, ok := m.spareable()
	switch key {
	case "tab", "shift+tab", "left", "right":
		m.spare = ok && !m.spare
	case "esc":
		m.saveErr = nil
	case "t":
		return m.commit(m.values)
	case "enter":
		if !m.spare {
			return m.commit(m.values)
		}
		return m.afterRefusal("s")
	case "s":
		if ok {
			return m.commit(m.withoutSecret(refused.Field))
		}
	}
	return nil
}

func (m *wizardModel) refusalButtons() []widget.Button {
	if _, stuck := m.blocked(); stuck {
		return []widget.Button{
			{Label: "Back", Key: "esc"}, {Label: "Quit", Key: "ctrl+c"},
			{Label: "Try again", Key: "t", Main: true, Focused: true},
		}
	}
	bs := []widget.Button{
		{Label: "Back", Key: "esc"},
		{Label: "Try again", Key: "t", Main: !m.spare, Focused: !m.spare},
	}
	if _, ok := m.spareable(); ok {
		bs = append(bs, widget.Button{Label: "Save all but the secret", Key: "s", Main: m.spare, Focused: m.spare})
	}
	return bs
}

func (m *wizardModel) refusalKeys(hint func(key, label string) string) []string {
	if _, stuck := m.blocked(); stuck {
		return []string{hint("t", "try again"), hint("esc", "back"), hint("ctrl+c", "quit")}
	}
	keys := []string{hint("t", "try again"), hint("esc", "back")}
	if _, ok := m.spareable(); ok {
		all := append([]string{hint("s", "save all but the secret")}, keys...)
		if lipgloss.Width(strings.Join(all, " ")) > m.contentWidth()+2 {
			all[0] = hint("s", "skip secret")
		}
		return all
	}
	return keys
}

// refusalBody says why nothing was saved and what can be done. The flag that
// gives the secret later matters most, so a tight card says less around it.
func (m *wizardModel) refusalBody(cw, rows int) string {
	cw = max(cw, 1)
	text := lipgloss.NewStyle().Foreground(style.Muted).Width(cw)
	head := style.Failure.Render("✗ Not saved")
	if other, stuck := m.blocked(); stuck {
		return head + "\n" + blockedText(other, text, rows-1)
	}
	refused, ok := m.spareable()
	if !ok {
		// The heading already says that saving is what failed.
		reason := strings.TrimPrefix(style.SanitizeTerminal(m.saveErr.Error()), "save config: ")
		lines := strings.Split(ansi.Wrap(reason, cw, ""), "\n")
		keep, after := max(rows-1, 1), ""
		var conflict *config.ConflictError
		if errors.As(m.saveErr, &conflict) {
			after = "\n" + text.Render("Try again saves your answers over it.")
			keep = max(keep-lipgloss.Height(after)+1, 1)
		}
		if len(lines) > keep {
			lines = lines[:keep]
			lines[keep-1] = ansi.Truncate(strings.TrimRight(lines[keep-1], " "), cw-1, "") + "…"
		}
		return head + "\n" + text.Render(strings.Join(lines, "\n")) + after
	}
	words := secretWords[refused.Field]
	why := "The OS keyring did not take the " + words.name + "."
	switch {
	case refused.Unavailable:
		why = "There is no OS keyring here to keep the " + words.name + "."
	case refused.Locked:
		why = "The OS keyring is locked, so it did not take the " + words.name + "."
	}
	// The flag stands on a line of its own, so wrapping never splits it.
	give := words.flag + " FILE\nor " + words.env
	// A secret typed now is dropped for the old one, which has to be known
	// before choosing that.
	kept, short := "", []string{"The keyring did not take it.", "Without it, give commands:"}
	if m.withoutSecret(refused.Field).stored {
		kept = "\n" + oldSecretStays
		short = []string{"The keyring's old one stays in use.", "Or give commands:"}
	}
	full := head + "\n" + text.Render(why+"\n\nSave all but the secret keeps the rest. Then give the "+
		words.name+" to each command with:\n"+give+kept)
	if lipgloss.Height(full) <= rows {
		return full
	}
	lines := append(short, words.flag+" FILE", "or "+words.env)
	return clampRows(text.Render(strings.Join(lines, "\n")), rows)
}

// blockedText says which profile holds the secret, and what to do about it.
func blockedText(e *config.SecretStoreError, text lipgloss.Style, rows int) string {
	profile, name := style.SanitizeTerminal(e.Profile), secretWords[e.Field].name
	full := text.Render(fmt.Sprintf("Profile %q has its %s written in %s, and without an OS keyring "+
		"ofga can't rewrite that file.\n\nTake that line out of the file, then try again. Or run ofga init where there is a keyring.",
		profile, name, style.SanitizeTerminal(e.Path)))
	if lipgloss.Height(full) <= rows {
		return full
	}
	return clampRows(text.Render(fmt.Sprintf("Profile %q has its %s in the config file. "+
		"Take it out and try again, or run where a keyring is.", profile, name)), rows)
}
