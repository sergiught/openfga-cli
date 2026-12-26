package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Every way out of a review with accepted rewrites asks first; no keeps them,
// yes does what was asked.
func TestOptimizer_LeavingAcceptedRewritesAsks(t *testing.T) {
	t.Parallel()
	accepted := func(t *testing.T) Model {
		m := review(t, referenceDSL(t))
		m, _ = m.Update(key("a"))
		return m.(Model)
	}
	press := func(k string) func(Model) (tea.Model, tea.Cmd) {
		return func(m Model) (tea.Model, tea.Cmd) { return m.Update(key(k)) }
	}
	palette := func(title string) func(Model) (tea.Model, tea.Cmd) {
		return func(m Model) (tea.Model, tea.Cmd) {
			for _, c := range m.paletteCommands() {
				if strings.HasPrefix(c.title, title) {
					return c.run(m)
				}
			}
			t.Fatalf("no palette row %q", title)
			return nil, nil
		}
	}
	left := func(m Model) bool { return m.opt.view != optReview }
	quits := func(cmd tea.Cmd) bool {
		if cmd == nil {
			return false
		}
		_, ok := cmd().(tea.QuitMsg)
		return ok
	}
	for _, c := range []struct {
		name string
		act  func(Model) (tea.Model, tea.Cmd)
		quit bool
	}{
		{"esc", press("esc"), false},
		{"q", press("q"), false},
		{"another section by key", press("4"), false},
		{"another section by click", func(m Model) (tea.Model, tea.Cmd) { return m.pressSection(secStores) }, false},
		{"the cost view", press("v"), false},
		{"a store from the palette", palette("Store: other"), false},
		{"a section from the palette", palette("Tuples"), false},
		{"ctrl+c", press("ctrl+c"), true},
		{"quit from the palette", palette("Quit"), true},
		{"quit by click", func(m Model) (tea.Model, tea.Cmd) { return m.pressAction("q") }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			m := accepted(t)
			if c.name == "quit by click" {
				m.focus = 0 // the sidebar, where q quits
			}
			store := m.storeID
			nm, cmd := c.act(m)
			mm := nm.(Model)
			if left(mm) || mm.storeID != store || len(mm.opt.accepted) != 4 || quits(cmd) {
				t.Fatalf("left without asking: view=%v store=%s accepted=%d", mm.opt.view, mm.storeID, len(mm.opt.accepted))
			}
			out := view(mm)
			for _, want := range []string{"the accepted rewrites?", "4 accepted rewrites were not written"} {
				if !strings.Contains(out, want) {
					t.Fatalf("no question %q:\n%s", want, out)
				}
			}
			if !c.quit {
				no, _ := mm.Update(key("n"))
				if n := no.(Model); n.confirm != nil || left(n) || len(n.opt.accepted) != 4 {
					t.Errorf("no did not keep the rewrites: %v %d", n.opt.view, len(n.opt.accepted))
				}
			}
			yes, cmd := mm.Update(key("y"))
			y := yes.(Model)
			switch {
			case c.quit:
				if !quits(cmd) {
					t.Error("yes did not quit")
				}
			case c.name == "a store from the palette":
				if y.storeID != "store-2" {
					t.Errorf("yes left store %s", y.storeID)
				}
			case !left(y):
				t.Error("yes did not leave the review")
			}
		})
	}
	t.Run("nothing accepted leaves at once", func(t *testing.T) {
		t.Parallel()
		m, _ := review(t, referenceDSL(t)).Update(key("esc"))
		if mm := m.(Model); mm.confirm != nil || !left(mm) {
			t.Error("asked about nothing")
		}
	})
	t.Run("a model that changed under the review is said", func(t *testing.T) {
		t.Parallel()
		m := accepted(t)
		nm, _ := m.Update(modelLoadedMsg{storeID: "store-1", modelID: "model-2", graph: sampleGraph(), dsl: noGraphDSL, latest: true, gen: m.modelGen})
		if out := view(nm); !strings.Contains(out, "The model changed, so the accepted") || !strings.Contains(out, "rewrites were dropped.") {
			t.Errorf("dropped without a word:\n%s", out)
		}
	})
}
