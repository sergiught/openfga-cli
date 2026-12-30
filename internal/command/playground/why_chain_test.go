package playground

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/fga"
)

// The tree stops at the outer group; the chain under the answer knows the group
// between it and the user, and may arrive before or after the tree.
func TestWhyTreeTakesTheStepsFromThePathUnderTheAnswer(t *testing.T) {
	chain := accessPath{nodes: []pathNode{
		{ref: "user:anne"},
		{ref: "team:inner", rels: []string{"member"}},
		{ref: "team:outer", rels: []string{"member"}},
		{ref: "document:roadmap", rels: []string{"viewer"}},
	}}
	tree := func(m Model) resolutionMsg {
		root := &fga.ResNode{Name: "document:roadmap#viewer", Users: []string{"team:outer#member"}}
		fga.MarkGranted(root, "user:anne", fga.GrantResolver{CheckDirectLeaves: true, Check: func(_, _, _ string) bool { return true }})
		return resolutionMsg{storeID: m.storeID, modelID: m.modelID, gen: m.resGen, root: root}
	}
	// The one box lists outer and the user; the path adds inner between them.
	rows := func(m Model) int {
		return strings.Count(ansi.Strip(m.resVP.GetContent()), "team:") + strings.Count(ansi.Strip(m.resVP.GetContent()), "user:anne")
	}
	const short, full = 2, 3

	for _, pathFirst := range []bool{true, false} {
		m := whyModel(t)
		m.result.finding = true
		tm, _ := m.Update(key("ctrl+w"))
		tm, _ = tm.Update(key("esc"))
		m = tm.(Model)
		if pathFirst {
			tm, _ = m.Update(answer(m, chain))
			m = tm.(Model)
		}
		tm, _ = m.Update(tree(m))
		m = tm.(Model)
		if !pathFirst {
			if n := rows(m); n != short {
				t.Fatalf("before the path: %d names, want %d", n, short)
			}
			tm, _ = m.Update(answer(m, chain))
			m = tm.(Model)
		}
		if n := rows(m); !m.showRes || n != full {
			t.Errorf("path first %v: shown %v with %d names, want %d", pathFirst, m.showRes, n, full)
		}
	}
}
