package playground

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// The names of a list answer can be walked: down from the form chooses one,
// enter asks the check for it and opens Why, and esc comes back to the list.

// walkBack is the list a check was asked from, for esc to return to.
type walkBack struct {
	mode, pick          int
	vals                []string // what the form held
	showContext         bool
	contextJSON, tuples string
	gen                 int // of the check, so that Why opens for its answer only
}

// listShown is whether the names of a list answer stand under the form.
func (m Model) listShown() bool {
	return m.section == secQuery && !m.showRes && m.answerShown() && !m.result.badge && len(m.result.lines) > 0
}

// walking is whether one of those names is chosen and has the arrows.
func (m Model) walking() bool {
	return m.listShown() && m.focus == shell.FocusPanel && !m.editing && m.qbtn == "" && m.result.pick > 0
}

// onLastField is whether the field being typed in is the form's last one.
func (m Model) onLastField() bool {
	return m.editing && m.qbtn == "" && m.qform.FocusedIndex() == m.lastField()
}

func (m Model) lastField() int {
	n := queryFieldCount(queryModes[m.qmode])
	if m.qShowContext {
		return n + 2
	}
	return n // the context switch
}

// firstDrawn is the first name the last frame had in view.
func (m Model) firstDrawn() (int, bool) {
	first, found := 0, false
	for _, id := range m.sh.Regions().IDs() {
		if s, ok := strings.CutPrefix(id, "do:found:"); ok {
			if i, err := strconv.Atoi(s); err == nil && (!found || i < first) {
				first, found = i, true
			}
		}
	}
	return first, found
}

// choose puts the choice on name i and leaves the form.
func (m Model) choose(i int) Model {
	m.leaveFields()
	m.focus = shell.FocusPanel
	m.result.pick = i + 1
	return m.follow()
}

// follow scrolls the list so that the chosen name is in view.
func (m Model) follow() Model {
	view, ok := m.sh.Regions().Find("scroll:answer")
	if !ok {
		return m // all of it is
	}
	w, _ := m.sh.MainSize()
	rows, _ := nameRows(m.result, w)
	i := m.result.pick - 1
	from, to := -1, 0 // a public name's note can take more than one row
	for j, r := range rows {
		if r.first <= i && i < r.first+r.n {
			if from < 0 {
				from = j
			}
			to = j
		}
	}
	top := min(m.result.top, max(len(rows)-view.H, 0))
	m.result.top = max(min(top, from), to-view.H+1)
	return m
}

// walkKey is a key for the names of a list answer, and reports whether it was.
func (m Model) walkKey(key string) (tea.Model, tea.Cmd, bool) {
	if !m.walking() {
		if key == "down" && m.listShown() && m.focus == shell.FocusPanel && !m.editing && m.qbtn == "" {
			if i, ok := m.firstDrawn(); ok {
				return handled(m.choose(i), nil)
			}
		}
		return m, nil, false
	}
	w, _ := m.sh.MainSize()
	_, cols := nameRows(m.result, w)
	i, n := m.result.pick-1, len(m.result.lines)
	switch key {
	case "left":
		i--
	case "right":
		i++
	case "up":
		if i < cols {
			m.result.pick = 0
			cmd := m.enterQueryEdit()
			return handled(m, tea.Batch(cmd, m.qform.FocusIndex(m.lastField())))
		}
		i -= cols
	case "down":
		// Into a shorter last row too, at its end.
		if i/cols < (n-1)/cols {
			i += cols
		}
	case "home":
		i = 0
	case "end":
		i = n - 1
	case "enter":
		return handled(m.askFound())
	default:
		return m, nil, false
	}
	return handled(m.choose(min(max(i, 0), n-1)), nil)
}

// askFound asks the check for the chosen name, with the other two parts and the
// context of the list it stands in.
func (m Model) askFound() (tea.Model, tea.Cmd) {
	r := m.result
	name := r.lines[r.pick-1]
	var vals [3]string
	switch r.mode {
	case "list-users":
		vals = [3]string{name, r.vals[1], r.vals[2]}
	case "list-objects":
		vals = [3]string{r.vals[0], r.vals[1], name}
	case "list-relations":
		vals = [3]string{r.vals[0], name, r.vals[1]}
	}
	back := &walkBack{
		mode: m.qmode, pick: r.pick, vals: m.qform.Values(),
		showContext: m.qShowContext, contextJSON: m.qCtxJSON, tuples: m.qCtxTuples,
	}
	// A tree still waiting for check mode answers an older question.
	m.modeKept[0].tree, m.modeKept[0].cut = nil, false
	nm, cmd := m.rerunHistory(histEntry{mode: "check", vals: vals, qctx: r.qctx})
	if mm, ok := nm.(Model); ok && mm.queryPendingGen != 0 {
		back.gen = mm.queryPendingGen
		mm.walk = back
		nm = mm
	}
	return nm, cmd
}

// backToList shows the list again as it was left. The answer was kept with its
// mode, so nothing is asked.
func (m Model) backToList() Model {
	back := m.walk
	m.setQueryMode(back.mode)
	m.qShowContext, m.qCtxJSON, m.qCtxTuples = back.showContext, back.contextJSON, back.tuples
	m.rebuildQueryForm()
	m.qform.SetValues(back.vals)
	m.leaveFields()
	m.result.pick = back.pick
	return m
}
