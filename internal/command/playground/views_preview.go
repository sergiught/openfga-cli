package playground

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// keyValueCard renders aligned key/value lines using style.Subtitle/style.Value,
// mirroring output.KeyValues's alignment but returning a string for use as a
// masterDetail preview body instead of writing to an io.Writer. When width is
// positive, a value too long for the room beside its label wraps onto the
// following lines, indented to the value column, never back under the label.
func keyValueCard(pairs [][2]string, width int) string {
	keyW := 0
	for _, p := range pairs {
		if w := lipgloss.Width(p[0]); w > keyW {
			keyW = w
		}
	}
	valueCol := keyW + 2
	var lines []string
	for _, p := range pairs {
		key, value := safeText(p[0]), safeMultiline(p[1])
		if vw := width - valueCol; width > 0 && vw >= 8 {
			value = style.WrapID(value, vw)
		}
		pad := strings.Repeat(" ", keyW-lipgloss.Width(key))
		indent := strings.Repeat(" ", valueCol)
		for i, v := range strings.Split(value, "\n") {
			if i == 0 {
				lines = append(lines, style.Subtitle.Render(key)+pad+"  "+style.Value.Render(v))
				continue
			}
			lines = append(lines, indent+style.Value.Render(v))
		}
	}
	return strings.Join(lines, "\n")
}

// kvCard is keyValueCard sized to the side panel.
func (m Model) kvCard(pairs [][2]string) string {
	return keyValueCard(pairs, m.kvWidth())
}

// kvWidth is the width kvCard lays out in.
func (m Model) kvWidth() int {
	w, _ := m.panelSize()
	return w
}

// profilePreview renders the selected profile's title and details for the
// profiles master-detail split, or ("", "") when nothing is selected. Store and
// model are chosen for you when unset; the token is masked.
func (m Model) profilePreview() (string, string) {
	it, ok := m.profilesList.Selected()
	if !ok {
		return "", ""
	}
	// The ephemeral (seeded) profile isn't in cli.Config; render it from the
	// Model's seeded-connection fields instead.
	if it.ID == m.ephemeralProfile {
		title := sparkBadge() + " " + safeText(m.ephemeralProfile)
		rows := [][2]string{
			{"API URL", safeURL(m.ephemeralEndpoint)},
			{"Store", autoField(m.ephemeralStoreID)},
			{"Model", autoField(m.ephemeralModelID)},
			{"Sign-in", "none; this server ends when you quit"},
		}
		return title, m.profileCard(it.ID, rows)
	}
	p, ok := m.cli.Config.Get(it.ID)
	if !ok {
		return "", ""
	}
	title := safeText(it.ID)
	rows := [][2]string{{"API URL", safeURL(p.APIURL)}}
	if u := m.addressInUse(it.ID); u != "" {
		rows = [][2]string{{"API URL", safeURL(u)}, {"In profile", safeURL(p.APIURL)}}
	}
	rows = append(rows, [][2]string{
		{"Store", autoField(p.StoreID)},
		{"Model", autoField(p.ModelID)},
	}...)
	rows = append(rows, authPreviewRows(p.ResolvedAuth())...)
	return title, m.profileCard(it.ID, rows)
}

// profileCard is a profile's details, headed by the mark when it is in use and
// by what the built-in one's sign stands for.
func (m Model) profileCard(name string, rows [][2]string) string {
	head := ""
	if name == m.ephemeralProfile {
		head = style.Faint.Render("Built-in sandbox") + "\n"
	}
	if name != m.profile {
		return head + m.kvCard(rows)
	}
	head = inUseLine() + "\n" + head
	if m.connLost {
		head += m.noAnswer() + "\n\n"
	}
	return head + m.kvCard(rows)
}

// inUseLine heads the panel of the profile or store in use: the lists' mark and
// the same two words.
func inUseLine() string {
	return style.Success.Render(activeMark(true)) + " " + style.Faint.Render("in use")
}

// authPreviewRows renders a profile's auth for the master-detail preview, with
// secrets masked.
func authPreviewRows(a config.Auth) [][2]string {
	method := a.Method
	if method == "" {
		method = config.AuthNone
	}
	rows := [][2]string{{"Sign-in", method}}
	switch a.Method {
	case config.AuthAPIToken:
		rows = append(rows, [2]string{"Token", maskToken(a.Token)})
	case config.AuthClientCredentials:
		rows = append(rows,
			[2]string{"Client ID", orDash(a.ClientID)},
			[2]string{"Secret", maskToken(a.ClientSecret)},
			[2]string{"Token URL", orDash(safeURL(a.TokenURL))},
		)
	case config.AuthPrivateKeyJWT:
		rows = append(rows,
			[2]string{"Client ID", orDash(a.ClientID)},
			[2]string{"Key file", orDash(a.KeyFile)},
			[2]string{"Signing", orDash(a.SigningMethod)},
		)
	}
	return rows
}

// orDash renders a value or an em dash when empty.
func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// autoField renders a profile value the program manages (store or model id), or
// says that it will be chosen.
func autoField(s string) string {
	if s == "" {
		return "not set, chosen for you"
	}
	return s
}

// maskToken renders a secret as a fixed dot mask (never a plaintext fragment,
// matching the CLI's mask policy), or a dash when unset.
func maskToken(tok string) string {
	if tok == "" {
		return "—"
	}
	return "••••••••"
}

// storePreview renders the selected store's title and overview for the
// stores master-detail split, or ("", "") when nothing is selected.
func (m Model) storePreview() (string, string) {
	it, ok := m.storesList.Selected()
	if !ok || it.Index < 0 || it.Index >= len(m.stores) {
		return "", ""
	}
	s := m.stores[it.Index]
	title := safeText(s.Name)
	if title == "" {
		title = "Store"
	}
	return title, m.storeOverviewBody(s)
}

// changePreview renders the selected change's title and details for the
// changes master-detail split, or ("", "") when nothing is selected.
func (m Model) changePreview() (string, string) {
	it, ok := m.changesList.Selected()
	if !ok || it.Index < 0 || it.Index >= len(m.changes) {
		return "", ""
	}
	return "Selected change", m.changeBody(m.changes[it.Index])
}

// assertionPreview renders the selected assertion's title and detail card for
// the assertions master-detail split, or ("", "") when nothing is selected. The
// contextual tuples and context are surfaced here — they appear nowhere else.
func (m Model) assertionPreview() (string, string) {
	it, ok := m.assertionsList.Selected()
	if !ok || it.Index < 0 || it.Index >= len(m.assertions) {
		return "", ""
	}
	a := m.assertions[it.Index]
	exp := "denied"
	if a.Expectation {
		exp = "allowed"
	}
	rows := [][2]string{{"Expect", exp}}
	v := m.verdict(it.Index)
	sign, word, tint := v.look()
	result := viz.Fg(tint, sign+" "+word)
	if v == verdictFailed {
		r := m.assertResults[it.Index]
		result += style.Faint.Render(": expected " + boolWord(r.expected) + ", got " + boolWord(r.got))
	}
	rows = append(rows, [2]string{"Result", result})
	if why := m.whyNotRun(it.Index); why != "" {
		rows = append(rows, [2]string{"Reason", why})
	}
	// Each contextual tuple on its own line; only the first carries the label so
	// the rest align beneath it.
	for i, ct := range a.ContextualTuples {
		label := ""
		if i == 0 {
			label = "Contextual Tuples"
		}
		rows = append(rows, [2]string{label, fga.FormatTuple(ct)})
	}
	if ctx := fga.FormatContextJSON(a.Context); ctx != "" {
		rows = append(rows, [2]string{"Context", ctx})
	}
	// The tuple is drawn as Tuples draws it.
	drawing := viz.Tuple(viz.TupleRef{User: a.TupleKey.User, Relation: a.TupleKey.Relation, Object: a.TupleKey.Object}, m.kvWidth())
	return "Selected assertion", drawing + "\n\n" + m.kvCard(rows)
}
