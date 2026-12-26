package configcmd

import (
	"cmp"
	"errors"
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
	"private_key":   {"private key", "--auth-private-key-file", ""},
}

// commit saves v and ends the tour, or keeps it open on why it could not.
func (m *wizardModel) commit(v wizardValues) tea.Cmd {
	if m.save != nil {
		err := m.save(v)
		var written savedError
		if errors.As(err, &written) {
			m.after = written.error
		} else if err != nil {
			m.saveErr, m.spare, m.hover = err, false, ""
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
			v := m.values
			v.auth, v.withheld = v.auth.WithoutNewSecrets(), refused.Field
			// Another server is never sent the secret stored for this one.
			if m.seed.existing && m.sameServer() {
				kept := v.auth.KeepingStored(m.seed.auth, refused.Field)
				v.stored = !slices.Equal(kept.ConfiguredSecretFields(), v.auth.ConfiguredSecretFields())
				v.auth = kept
			}
			return m.commit(v)
		}
	}
	return nil
}

func (m *wizardModel) refusalButtons() []widget.Button {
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
	keys := []string{hint("t", "try again"), hint("esc", "back")}
	if _, ok := m.spareable(); ok {
		keys = append([]string{hint("s", "save without")}, keys...)
	}
	return keys
}

// refusalBody says why nothing was saved and what can be done. The flag that
// gives the secret later matters most, so a tight card says less around it.
func (m *wizardModel) refusalBody(cw, rows int) string {
	cw = max(cw, 1)
	text := lipgloss.NewStyle().Foreground(style.Muted).Width(cw)
	head := style.Failure.Render("✗ Not saved")
	refused, ok := m.spareable()
	if !ok {
		// The heading already says that saving is what failed.
		reason := strings.TrimPrefix(style.SanitizeTerminal(m.saveErr.Error()), "save config: ")
		lines := strings.Split(ansi.Wrap(reason, cw, ""), "\n")
		if keep := max(rows-1, 1); len(lines) > keep {
			lines = lines[:keep]
			lines[keep-1] = ansi.Truncate(strings.TrimRight(lines[keep-1], " "), cw-1, "") + "…"
		}
		return head + "\n" + text.Render(strings.Join(lines, "\n"))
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
	give := words.flag + " FILE"
	if words.env != "" {
		give += "\nor " + words.env
	}
	full := head + "\n" + text.Render(why+"\n\nSave all but the secret keeps the rest. Then give the "+
		words.name+" to each command with:\n"+give)
	if lipgloss.Height(full) <= rows {
		return full
	}
	lines := []string{"The keyring did not take it.", "Without it, give commands:", words.flag + " FILE"}
	if words.env != "" {
		lines = append(lines, "or "+words.env)
	}
	return clampRows(text.Render(strings.Join(lines, "\n")), rows)
}
