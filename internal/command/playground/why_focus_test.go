package playground

import (
	"regexp"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
)

// A tree wider than its pane opens with the branch that decided in view, beside
// the root: the blocker of a denied check, the granting path of an allowed one.
func TestAWideTreeOpensOnTheBranchThatDecided(t *testing.T) {
	configtest.Isolate(t)
	const object = "document:roadmap"
	part := func(rel, to string, users ...string) *fga.ResNode {
		return &fga.ResNode{Name: object + "#" + rel, Computed: object + "#" + to, Children: []*fga.ResNode{
			{Name: object + "#" + to, Users: users},
		}}
	}
	viewers := func(names ...string) *fga.ResNode {
		u := &fga.ResNode{Name: object + "#can_read", Op: fga.ResUnion}
		for i, n := range names {
			u.Children = append(u.Children, part("can_read", []string{"owner", "editor", "triager"}[i], n))
		}
		return u
	}
	denied := &fga.ResNode{Name: object + "#can_read", Op: fga.ResExclusion, Children: []*fga.ResNode{
		viewers("user:anne", "user:bob", "user:carl"), part("can_read", "banned", "user:anne"),
	}}
	allowed := &fga.ResNode{Name: object + "#can_read", Op: fga.ResUnion, Children: []*fga.ResNode{
		part("can_read", "owner", "user:bob"), part("can_read", "editor", "user:carl"),
		part("can_read", "triager", "user:dan"), part("can_read", "auditor", "user:anne"),
	}}
	for name, c := range map[string]struct {
		root *fga.ResNode
		box  string // the relation whose box, whole, shows why
	}{"denied": {denied, "banned"}, "allowed": {allowed, "auditor"}} {
		fga.MarkGranted(c.root, "user:anne", fga.GrantResolver{})
		m := resolutionAt(t, 100, c.root, false)
		m.storeID = "s"
		next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
		m = next.(Model)
		body := ansi.Strip(m.resVP.GetContent())
		if lipgloss.Width(body) <= m.resVP.Width() {
			t.Fatalf("%s: setup: the tree fits the pane", name)
		}
		view := ansi.Strip(m.View().Content)
		for _, rel := range []string{"can_read", c.box} {
			if !regexp.MustCompile(`│ +` + rel + " of " + object + ` +│`).MatchString(view) {
				t.Errorf("%s: the %s box is not whole in the opening view:\n%s", name, rel, view)
			}
		}
	}
}
