package playground

import (
	"testing"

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
	// Object, relation, group of direct users, outer, the user: then inner too.
	const short, full = 5, 6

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
			if n := treeBoxes(m); n != short {
				t.Fatalf("before the path: %d boxes, want %d", n, short)
			}
			tm, _ = m.Update(answer(m, chain))
			m = tm.(Model)
		}
		if n := treeBoxes(m); !m.showRes || n != full {
			t.Errorf("path first %v: shown %v with %d boxes, want %d", pathFirst, m.showRes, n, full)
		}
	}
}
