package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/fga"
)

func modelAt(t *testing.T, w, h int) Model {
	t.Helper()
	var tm tea.Model = sizedModel(t, w, h)
	tm, _ = tm.Update(modelLoadedMsg{modelID: "m", graph: sampleGraph()})
	tm, _ = tm.Update(key("3"))
	return tm.(Model)
}

// At the smallest size the model graph keeps rows and the heading never shows a
// half-cut count.
func TestModelSectionKeepsGraphRowsAtSmallestSize(t *testing.T) {
	m := modelAt(t, 40, 10)
	view := stripANSIView(m.viewString())
	if !strings.Contains(view, "document") {
		t.Fatalf("no graph box row at 40x10:\n%s", view)
	}
	// An open card and focused lines give the longest legend there is.
	open := press(t, press(t, m, "enter"), "a")
	if rows := strings.Count(open.graphHeader, "\n") + 1; open.graphHeader != "" && rows > 1 {
		t.Errorf("legend takes %d rows at 40x10, want at most 1:\n%s", rows, open.viewString())
	}
	for _, row := range strings.Split(view, "\n") {
		if strings.Contains(row, "Model") && strings.ContainsAny(row, "0123456789") &&
			!strings.Contains(row, "2 types · 2 relations") {
			t.Errorf("the heading count is cut: %q", row)
		}
	}
	if wide := stripANSIView(modelAt(t, 80, 12).viewString()); !strings.Contains(wide, "Model  2 types · 2 relations") {
		t.Errorf("the whole count should show when it fits:\n%s", wide)
	}
}

// The legend shrinks to one row ending in "…" before it takes the graph's rows,
// and is unchanged where the graph keeps three rows or more.
func TestModelLegendCutsBeforeTakingGraphRows(t *testing.T) {
	oneRow := false
	for h := 10; h <= 18; h++ {
		m := press(t, press(t, modelAt(t, 40, h), "enter"), "a")
		if m.graphHeader != "" && strings.Count(m.graphHeader, "\n") == 0 && strings.HasSuffix(ansi.Strip(m.graphHeader), "…") {
			oneRow = true
		}
		if got := m.graphBodyHeight(); got < graphMinRows {
			t.Errorf("40x%d: the graph is left %d rows", h, got)
		}
	}
	if !oneRow {
		t.Error("no height in 10..18 showed the one-row legend")
	}

	m := press(t, modelAt(t, 100, 30), "enter")
	w, _ := m.contentSize()
	out, _ := m.graph.RenderDiagramCached(m.graphCache, m.graphOpts())
	header, _, _ := strings.Cut(out, "\n\n")
	if want := fga.WrapLegend(header, w); m.graphHeader != want {
		t.Errorf("100x30 legend changed:\n got %q\nwant %q", m.graphHeader, want)
	}
}

// The cost view's legend wraps between items like the diagram's: no line ends
// on a glyph, none starts on a bare label, and no item is cut with an ellipsis.
func TestCostLegendWrapsByItem(t *testing.T) {
	glyphs := map[string]bool{"●": true, "▢": true, "─": true}
	labels := map[string]bool{"relation": true, "group": true, "type": true, "operator": true,
		"direct": true, "rewrite": true, "ttu": true, "logical": true}
	for _, w := range []int{50, 60, 80} {
		m := modelAt(t, w, 30)
		m.graphView = 1
		m.renderGraph()
		if m.graphHeader == "" {
			t.Fatalf("w=%d: no legend", w)
		}
		for _, l := range strings.Split(ansi.Strip(m.graphHeader), "\n") {
			if strings.Contains(l, "…") {
				t.Fatalf("w=%d: legend cut with an ellipsis: %q", w, l)
			}
			f := strings.Fields(l)
			if len(f) == 0 {
				continue
			}
			if glyphs[f[len(f)-1]] || labels[f[0]] && f[0] != "direct" || f[0] == "group" {
				t.Fatalf("w=%d: item split across lines: %q", w, l)
			}
		}
	}
}
