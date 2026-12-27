package playground

import (
	"strings"
	"testing"
)

// Another type only moves the mark of the cost view: nothing is laid out again,
// also on a model large enough to be laid out off the loop.
func TestCostViewOfAnotherTypeIsNotLaidOutAgain(t *testing.T) {
	m := loadedModel(t, chainGraph(graphOffLoop+5, "t"))
	m, laid := pressForLayout(t, m, "3")
	m = feed(t, m, laid)
	m.graphSel = m.graph.Types[1].Name
	m, laid = pressForLayout(t, m, "v")
	m = feed(t, m, laid)
	n := m.graphCache.Layouts()

	m, _ = pressForLayout(t, m, "v")
	sel := m.graph.Types[3].Name
	m.graphSel = sel
	m, laid = pressForLayout(t, m, "v")
	if laid != nil {
		t.Fatal("another type asked for a new layout")
	}
	if got := m.graphCache.Layouts(); got != n {
		t.Fatalf("laid out %d times more", got-n)
	}
	if first := m.graphCache.CostFirst().Type; !strings.HasPrefix(first, sel+"#") {
		t.Fatalf("the cost view marks %q, want a relation of %q", first, sel)
	}
}
