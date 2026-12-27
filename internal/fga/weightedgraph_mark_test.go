package fga

import (
	"testing"

	"github.com/sergiught/openfga-cli/internal/style"
)

// A drawing kept for one type is marked for another without a new layout, and
// reads as one laid out for that type.
func TestCostMarkMovesWithoutALayout(t *testing.T) {
	theme := style.Active.Name
	t.Cleanup(func() { style.SetTheme(theme) })
	g := ParseModel(dslModel(t, costModel+`type folder
  relations
    define owner: [user]
`))
	for _, name := range []string{"github", "mono"} {
		style.SetTheme(name)
		cache := &DiagramCache{}
		for _, from := range []string{"document", "folder", "user", "document"} {
			fresh := g.PrepareWeighted(from)()
			if got := g.RenderWeightedCached(cache, from); got != fresh.HeldWeighted() {
				t.Errorf("%s, from %s: not the drawing made for it:\n%s", name, from, got)
			}
			if got, want := cache.CostFirst(), fresh.CostFirst(); got != want {
				t.Errorf("%s, from %s: marks %+v, want %+v", name, from, got, want)
			}
		}
		if n := cache.Layouts(); n != 1 {
			t.Errorf("%s: laid out %d times, want once", name, n)
		}
	}
}
