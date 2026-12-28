package playground

import (
	"errors"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// Moving around the question: up to the modes, on from an answer to the first
// field, and back to the answer from its request.

// modeRow is what qbtn holds while the row of modes has the keys.
const modeRow = "do:moderow"

// modeRowKey is a key on the row of modes, and reports whether it was one of
// the row's own. tab, esc and the letters are what they are on a button.
func (m Model) modeRowKey(key string) (tea.Model, tea.Cmd, bool) {
	switch key {
	case "left", "right":
		d := 1
		if key == "left" {
			d = -1
		}
		m.cycleQueryMode(d)
		if !m.showRes { // a tree that waited for check mode takes the keys
			m.qbtn = modeRow
		}
		return m, nil, true
	case "down", "enter":
		cmd := m.enterQueryEdit()
		return m, tea.Batch(cmd, m.qform.FocusIndex(m.firstField())), true
	case "up":
		return m, nil, true
	}
	return m, nil, false
}

// focusAsked puts the caret after the field a next question most often
// changes: the first one, and in list-users the object.
func (m *Model) focusAsked() {
	i := 0
	if queryModes[m.qmode] == "list-users" {
		i = 2
	}
	m.qform.FocusIndex(i)
	m.qform.SetCursor(i, len([]rune(m.qform.Values()[i])))
}

// unjoin drops kept, the user or object that another was typed or pasted
// after. No id holds a ":", so a type and a ":" right after a whole one begin
// the next. Anything else stays as typed: the ":" after "user:superuser" is a
// slip, not a new "user:".
func (m *Model) unjoin(kept string) {
	mode := queryModes[m.qmode]
	i := m.qform.FocusedIndex()
	labels, _ := queryLabels(mode, m.graph)
	if i >= queryFieldCount(mode) || labels[i] != "User" && labels[i] != "Object" {
		return
	}
	vals := m.qform.Values()
	v := vals[i]
	if !strings.Contains(kept, ":") || !strings.HasPrefix(v, kept) || m.qform.Cursor(i) < len([]rune(v)) {
		return
	}
	next := v[len(kept):]
	if !slices.ContainsFunc(m.graph.Types, func(t fga.TypeNode) bool { return strings.HasPrefix(next, t.Name+":") }) {
		return
	}
	vals[i] = next
	m.qform.SetValues(vals)
	m.qform.SetCursor(i, len([]rune(next)))
}

// vAskedObject is vObject for a question. What the server would refuse as no
// object is said here, in the screen's words.
func vAskedObject(example string) func(string) error {
	shape := vObject(example)
	return func(s string) error {
		t := strings.TrimSpace(s)
		if strings.Count(t, ":") > 1 || strings.ContainsFunc(t, unicode.IsSpace) {
			return errors.New(`Object is not type:id. You typed "` + safeText(t) + `".`)
		}
		return shape(s)
	}
}

// queryBack is what going to an answer's request would otherwise forget.
type queryBack struct {
	from section // whose c asked the question
	walk *walkBack
}

// requestShown is whether API Logs shows the request of an answer and esc goes
// back to it. A filter typed since is cleared first.
func (m Model) requestShown() bool {
	return m.section == secAPILogs && m.queryBack != nil && m.apiLogFilter == "" && m.focus == shell.FocusPanel
}

func (m Model) backToAnswer() (tea.Model, tea.Cmd) {
	back := *m.queryBack
	nm, cmd := m.gotoSection(secQuery)
	mm, ok := nm.(Model)
	if !ok {
		return nm, cmd
	}
	mm.checkedFrom, mm.walk = back.from, back.walk
	return mm, cmd
}

// onModeRow marks the mode in use while the row has the keys, in the cells its
// padding had.
func onModeRow(name string) string {
	return style.Badge(icons.ASCII("‹")+name+icons.ASCII("›"), style.Primary)
}
