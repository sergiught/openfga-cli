package playground

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// keyValueCard renders aligned key/value lines using style.Key/style.Value,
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
				lines = append(lines, style.Key.Render(key)+pad+"  "+style.Value.Render(v))
				continue
			}
			lines = append(lines, indent+style.Value.Render(v))
		}
	}
	return strings.Join(lines, "\n")
}

// kvCard is keyValueCard sized to the detail card beside the current list: the
// main width less the list pane and its gap.
func (m Model) kvCard(pairs [][2]string) string {
	return keyValueCard(pairs, m.kvWidth())
}

// kvWidth is the width kvCard lays out in.
func (m Model) kvWidth() int {
	w, _ := m.contentSize()
	if narrowPane(w) {
		return w // the detail has the whole pane
	}
	return w - m.listWidth(w) - detailGutter
}

// wrapTuplePartsAt lays out "user relation object" so a value too wide for w
// breaks between the three parts, never inside one.
func wrapTuplePartsAt(w int, parts ...string) string {
	var lines []string
	cur := ""
	for _, p := range parts {
		switch {
		case cur == "":
			cur = p
		case lipgloss.Width(cur)+1+lipgloss.Width(p) <= w:
			cur += " " + p
		default:
			lines = append(lines, cur)
			cur = p
		}
	}
	return strings.Join(append(lines, cur), "\n")
}

// profilePreview renders the selected profile's title and details for the
// profiles master-detail split, or ("", "") when nothing is selected. Store and
// model are tagged auto (they are managed for you); the token is masked.
func (m Model) profilePreview() (string, string) {
	it, ok := m.profilesList.Selected()
	if !ok {
		return "", ""
	}
	// The ephemeral (seeded) profile isn't in cli.Config; render it from the
	// Model's seeded-connection fields instead.
	if it.ID == m.ephemeralProfile {
		title := sparkBadge() + " " + safeText(m.ephemeralProfile)
		if it.ID == m.profile {
			title += "  · active"
		}
		rows := [][2]string{
			{"API URL", m.ephemeralEndpoint},
			{"Store", autoField(m.ephemeralStoreID)},
			{"Model", autoField(m.ephemeralModelID)},
			{"Auth", "ephemeral — seeded test server (not persisted)"},
		}
		return title, m.kvCard(rows)
	}
	p, ok := m.cli.Config.Get(it.ID)
	if !ok {
		return "", ""
	}
	title := safeText(it.ID)
	if it.ID == m.profile {
		title += "  · active"
	}
	rows := [][2]string{
		{"API URL", p.APIURL},
		{"Store", autoField(p.StoreID)},
		{"Model", autoField(p.ModelID)},
	}
	rows = append(rows, authPreviewRows(p.ResolvedAuth())...)
	return title, m.kvCard(rows)
}

// authPreviewRows renders a profile's auth for the master-detail preview, with
// secrets masked.
func authPreviewRows(a config.Auth) [][2]string {
	method := a.Method
	if method == "" {
		method = config.AuthNone
	}
	rows := [][2]string{{"Auth", method}}
	switch a.Method {
	case config.AuthAPIToken:
		rows = append(rows, [2]string{"Token", maskToken(a.Token)})
	case config.AuthClientCredentials:
		rows = append(rows,
			[2]string{"Client ID", orDash(a.ClientID)},
			[2]string{"Secret", maskToken(a.ClientSecret)},
			[2]string{"Token URL", orDash(a.TokenURL)},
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

// autoField renders an auto-managed profile value (store/model id): the value
// tagged "auto", or a dash when unset.
func autoField(s string) string {
	if s == "" {
		return "— (auto)"
	}
	return s + " (auto)"
}

// maskToken renders a secret as a fixed dot mask (never a plaintext fragment,
// matching the CLI's mask policy), or a dash when unset.
func maskToken(tok string) string {
	if tok == "" {
		return "—"
	}
	return "••••••••"
}

// storePreview renders the selected store's title and details for the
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
	return title, m.kvCard([][2]string{
		{"Name", s.Name},
		{"ID", s.ID},
		{"Created", localStamp(s.CreatedAt)},
	})
}

// tuplePreview renders the selected tuple's title and details for the
// tuples master-detail split, or ("", "") when nothing is selected.
func (m Model) tuplePreview() (string, string) {
	it, ok := m.tuplesList.Selected()
	if !ok || it.Index < 0 || it.Index >= len(m.tuples) {
		return "", ""
	}
	t := m.tuples[it.Index]
	rows := [][2]string{
		{"User", t.Key.User},
		{"Relation", t.Key.Relation},
		{"Object", t.Key.Object},
		{"Tuple", t.Key.User + " " + t.Key.Relation + " " + t.Key.Object},
	}
	return "Tuple", m.kvCard(append(rows, fga.ConditionRows(t.Key.Condition)...))
}

// changePreview renders the selected change's title and details for the
// changes master-detail split, or ("", "") when nothing is selected.
func (m Model) changePreview() (string, string) {
	it, ok := m.changesList.Selected()
	if !ok || it.Index < 0 || it.Index >= len(m.changes) {
		return "", ""
	}
	c := m.changes[it.Index]
	op := "write"
	if c.Operation == "TUPLE_OPERATION_DELETE" {
		op = "delete"
	}
	tuple := wrapTuplePartsAt(m.kvWidth()-lipgloss.Width("Timestamp")-2, c.TupleKey.User, c.TupleKey.Relation, c.TupleKey.Object)
	rows := [][2]string{
		{"Operation", op},
		{"Timestamp", localStamp(c.Timestamp)},
		{"Tuple", tuple},
	}
	return "Change", m.kvCard(append(rows, fga.ConditionRows(c.TupleKey.Condition)...))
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
	rows := [][2]string{
		{"Tuple", a.TupleKey.User + " " + a.TupleKey.Relation + " " + a.TupleKey.Object},
		{"Expect", exp},
	}
	if it.Index < len(m.assertResults) && m.assertResults[it.Index].ran {
		r := m.assertResults[it.Index]
		if r.pass {
			rows = append(rows, [2]string{"Result", style.Success.Render(icons.I().Check + " PASS")})
		} else {
			rows = append(rows, [2]string{"Result", style.Failure.Render(icons.I().Cross+" FAIL") + style.Faint.Render(": expected "+boolDenyAllow(r.expected)+", got "+boolDenyAllow(r.got))})
		}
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
	return "Assertion", m.kvCard(rows)
}
