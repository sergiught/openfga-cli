package playground

import (
	"regexp"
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

// At the smallest size the model graph keeps rows and the footer never shows a
// half-cut count.
func TestModelSectionKeepsGraphRowsAtSmallestSize(t *testing.T) {
	m := modelAt(t, 40, 10)
	view := stripANSIView(m.viewString())
	if !strings.Contains(view, "document") {
		t.Fatalf("no graph box row at 40x10:\n%s", view)
	}
	if rows := strings.Count(m.graphHeader, "\n") + 1; m.graphHeader != "" && rows > 1 {
		t.Errorf("legend takes %d rows at 40x10, want at most 1:\n%s", rows, view)
	}
	rows := strings.Split(view, "\n")
	last := strings.TrimRight(rows[len(rows)-1], " ")
	if regexp.MustCompile(`\d+ (t|ty|typ|type|r|re|rel)\s*$`).MatchString(last) {
		t.Errorf("the footer count is cut mid-word: %q", last)
	}
	if wide := stripANSIView(modelAt(t, 60, 12).viewString()); !strings.Contains(wide, "2 types · 2 relations") {
		t.Errorf("the whole count should show when it fits:\n%s", wide)
	}
}

// The legend shrinks to one row ending in "…" before it takes the graph's rows,
// and is unchanged where the graph keeps three rows or more.
func TestModelLegendCutsBeforeTakingGraphRows(t *testing.T) {
	oneRow := false
	for h := 10; h <= 18; h++ {
		m := modelAt(t, 40, h)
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

	m := modelAt(t, 100, 30)
	w, _ := m.contentSize()
	out, _ := m.graph.RenderDiagramCached(m.graphCache, m.graphOpts())
	header, _, _ := strings.Cut(out, "\n\n")
	if want := fga.WrapLegend(header, w); m.graphHeader != want {
		t.Errorf("100x30 legend changed:\n got %q\nwant %q", m.graphHeader, want)
	}
}
