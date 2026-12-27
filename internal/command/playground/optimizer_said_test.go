package playground

import (
	"strings"
	"testing"
)

// Every key of the optimizer that does nothing says why on the screen: the
// status field alone is never drawn.
func TestOptimizer_SaysOnScreenWhyNothingHappens(t *testing.T) {
	t.Parallel()
	noStore := func(t *testing.T) Model {
		mm := optModel(t, referenceDSL(t)).(Model)
		mm.storeID = ""
		return mm
	}
	broken := func(t *testing.T) Model {
		mm := optModel(t, referenceDSL(t)).(Model)
		mm.modelDSL = "model\n  schema 1.1\n\ntype user\n  relations\n    define\n"
		return mm
	}
	for _, c := range []struct {
		name  string
		model func(t *testing.T) Model
		keys  []string
		want  string
	}{
		{"B with nothing accepted", func(t *testing.T) Model { return review(t, referenceDSL(t)).(Model) }, []string{"B"}, "accept a rewrite first"},
		{"w with nothing accepted", func(t *testing.T) Model { return review(t, referenceDSL(t)).(Model) }, []string{"w"}, "accept a rewrite first"},
		{"B with no rewrites", func(t *testing.T) Model { return review(t, noGraphDSL).(Model) }, []string{"B"}, "no safe rewrites to apply"},
		{"o without a store", noStore, []string{"o"}, "select a store first: 2 opens stores"},
		{"B without a store", noStore, []string{"B"}, "select a store first: 2 opens stores"},
		{"o on a model that does not load", broken, []string{"o"}, "could not optimize: "},
		{"B on a model that does not load", broken, []string{"B"}, "could not benchmark: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			m := c.model(t)
			nm, cmd := m.Update(key(c.keys[0]))
			if len(benchMsgs(cmd)) != 0 {
				t.Fatal("a benchmark started")
			}
			if out := view(nm); !strings.Contains(strings.ToLower(out), c.want) {
				t.Errorf("view does not say %q:\n%s", c.want, out)
			}
		})
	}
	t.Run("y while a model is being written", func(t *testing.T) {
		t.Parallel()
		m, _ := writeDialog(t, referenceDSL(t), true)
		mm := m.(Model)
		mm.modelApplying = true
		nm, _ := mm.Update(key("y"))
		if out := view(nm); !strings.Contains(out, "model is still being applied") {
			t.Errorf("y said nothing:\n%s", out)
		}
	})
}
