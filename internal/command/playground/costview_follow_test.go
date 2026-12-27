package playground

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// v keeps to the type selected on the diagram: the cost view opens on its first
// relation, in sight, and v again comes back to the same type.
func TestCostViewFollowsTheSelectedType(t *testing.T) {
	m := openSample(t, "github", 141, 38).(Model)
	m = press(t, m, "enter")
	m = press(t, m, "tab")
	m = press(t, m, "tab")
	sel := m.graphSel
	if sel == "" {
		t.Fatal("tab selected no type")
	}

	m = press(t, m, "v")
	first := m.graphCache.CostFirst().Type
	if !strings.HasPrefix(first, sel+"#") {
		t.Fatalf("the cost view marks %q, want the first relation of %q", first, sel)
	}
	if view := ansi.Strip(m.viewString()); !strings.Contains(view, first) {
		t.Fatalf("%q is not in sight:\n%s", first, view)
	}

	m = press(t, m, "v")
	if m.graphSel != sel {
		t.Fatalf("back on the diagram %q is selected, want %q", m.graphSel, sel)
	}
}

// A short pane gives the legend and its note one line between them.
func TestCostLegendIsShortInAShortPane(t *testing.T) {
	m := openSample(t, "github", 60, 16).(Model)
	m = press(t, m, "v")
	view := ansi.Strip(m.viewString())
	if !strings.Contains(view, "cost view · lookups deep") || strings.Contains(view, "assigned") {
		t.Fatalf("want the one short line, got:\n%s", view)
	}
}
