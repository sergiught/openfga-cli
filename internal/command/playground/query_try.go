package playground

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// tryHint is the footer's word for how the offered questions are reached.
const tryHint = "↓ questions"

// tryQuestions are up to three questions about loaded tuples, offered while
// Tuple Queries has nothing else to show: no answer, no recent question and
// nothing typed.
func (m Model) tryQuestions() []histEntry {
	mode := queryModes[m.qmode]
	if m.storeID == "" || m.knownNoModel() || m.hasResult || m.queryPendingGen != 0 || len(m.history) > 0 {
		return nil
	}
	// Context fields count too: what is typed there would not go with them.
	// The toggle that shows them follows the mode's own fields.
	for i, v := range m.qform.Values() {
		if i != queryFieldCount(mode) && strings.TrimSpace(v) != "" {
			return nil
		}
	}
	var out []histEntry
	for _, t := range m.tuples {
		k := t.Key
		// A userset, "every user of a type" or a conditional tuple makes a
		// question that needs explaining.
		if strings.ContainsAny(k.User, "#*") || k.Condition != nil {
			continue
		}
		userType, _, _ := strings.Cut(k.User, ":")
		objectType, _, _ := strings.Cut(k.Object, ":")
		if !m.modelHas(userType, objectType, k.Relation, mode) {
			continue
		}
		h := histEntry{mode: mode, vals: [3]string{k.User, k.Relation, k.Object}}
		switch mode {
		case "list-objects":
			h.vals[2] = objectType
		case "list-users":
			h.vals[0] = userType
		case "list-relations":
			h.vals = [3]string{k.User, k.Object}
		}
		if slices.ContainsFunc(out, func(o histEntry) bool { return o.vals == h.vals }) {
			continue
		}
		if out = append(out, h); len(out) == 3 {
			break
		}
	}
	return out
}

// modelHas is whether the open model can still be asked about a tuple's parts:
// a question it can only refuse is not worth offering.
func (m Model) modelHas(userType, objectType, relation, mode string) bool {
	if len(m.graph.Types) == 0 { // no model loaded to check against
		return true
	}
	if !slices.ContainsFunc(m.graph.Types, func(t fga.TypeNode) bool { return t.Name == userType }) {
		return false
	}
	rels, err := m.graph.RelationsForObject(objectType + ":")
	// list-relations asks about all of the object's relations.
	return err == nil && (mode == "list-relations" || slices.Contains(rels, relation))
}

// tryRows draws the offered questions where the recent ones will stand.
func (m Model) tryRows(w, rows int) []string {
	qs := m.tryQuestions()
	if len(qs) == 0 || rows < 2 {
		return nil
	}
	m.answers.tries = true
	out := []string{style.SubLabel("Try", w, style.Faintc)}
	for i, h := range qs[:min(len(qs), rows-1)] {
		mark := " "
		if i+1 == m.tryAt {
			mark = icons.ASCII("›")
		}
		line := padRight(ansi.Truncate(" "+mark+" "+histRow(h), w, "…"), w)
		if i+1 == m.tryAt {
			line = style.TintRows(line, w, style.BgPanel)
		}
		out = append(out, hit.Mark("do:try:"+itoa(i), line))
	}
	return out
}

// askTry asks offered question n.
func (m Model) askTry(n int) (tea.Model, tea.Cmd) {
	qs := m.tryQuestions()
	if n < 0 || n >= len(qs) {
		return m, nil
	}
	m.tryAt = 0
	return m.rerunHistory(qs[n])
}

// tryKey moves through the offered questions and asks the picked one. While
// typing, down from the last field goes into them and up from the first comes
// back.
func (m Model) tryKey(key string) (tea.Model, tea.Cmd, bool) {
	// Only what the last frame had room for can be picked.
	n := 0
	for n < len(m.tryQuestions()) {
		if _, ok := m.sh.Regions().Find("do:try:" + itoa(n)); !ok {
			break
		}
		n++
	}
	at := min(m.tryAt, n)
	switch {
	case n == 0:
		return m, nil, false
	case at > 0 && key == "enter":
		nm, cmd := m.askTry(at - 1)
		return nm, cmd, true
	case key == "down" && (at > 0 || !m.editing || m.qform.FocusedIndex() == len(m.qform.Values())-1):
		m.tryAt = min(at+1, n)
	case key == "up" && at > 0:
		m.tryAt = at - 1
	default:
		return m, nil, false
	}
	return m, nil, true
}
