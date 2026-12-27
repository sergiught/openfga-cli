package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
)

// A Model section that opens with the selected card's title inside the
// viewport but its body cut off scrolls the card to the top; a card that fits
// leaves the viewport alone.
func TestModelOpensOnItsSelectedCardWhenCutOff(t *testing.T) {
	open := func(w, h int) *Model {
		m := newTestModel()
		m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m, _ = m.Update(modelLoadedMsg{modelID: "m", graph: largeGraph()})
		m, _ = m.Update(key("3"))
		mm := m.(Model)
		return &mm
	}
	m := open(40, 9)
	b, _ := m.cardBounds(m.graphSel)
	if b.Y == 0 || b.Y+b.H <= m.graphVP.Height() {
		t.Fatalf("setup: card Y=%d H=%d is not cut off in a %d-row viewport", b.Y, b.H, m.graphVP.Height())
	}
	if want := min(b.Y, m.graphMaxOffset()); m.graphVP.YOffset() != want {
		t.Errorf("40x9: YOffset = %d, want %d (card Y=%d)", m.graphVP.YOffset(), want, b.Y)
	}
	for _, sz := range [][2]int{{100, 30}, {80, 24}} {
		if got := open(sz[0], sz[1]).graphVP.YOffset(); got != 0 {
			t.Errorf("%dx%d: a fitting card moved the viewport to %d", sz[0], sz[1], got)
		}
	}
}

// A small model opens with a card selected, and that card's title is in view
// at any size; a graph that fits does not scroll. This uses the github sample,
// whose first rows are blank in a 40-column pane.
func TestSmallModelOpensWithItsSelectedCardInView(t *testing.T) {
	g := githubSampleGraph(t)
	for _, sz := range [][2]int{{40, 10}, {80, 24}, {100, 30}} {
		m := newTestModel()
		m, _ = m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		m, _ = m.Update(modelLoadedMsg{modelID: "m", graph: g})
		m, _ = m.Update(key("3"))
		mm := m.(Model)
		b, ok := mm.cardBounds(mm.graphSel)
		if !ok {
			t.Fatalf("%dx%d: no selected card", sz[0], sz[1])
		}
		top, rows := mm.graphVP.YOffset(), mm.graphVP.Height()
		if b.Y < top || b.Y >= top+rows {
			t.Errorf("%dx%d: title row %d outside the %d rows at %d", sz[0], sz[1], b.Y, rows, top)
		}
		if b.Y+b.H <= rows && top != 0 {
			t.Errorf("%dx%d: a card that fits moved the graph to %d", sz[0], sz[1], top)
		}
	}
}

// The card rise draws cards a few at a time; a model that loads while it runs
// must open where the settled diagram says, and keep that offset through every
// frame until the rise settles.
func TestModelOpenedDuringTheCardRiseKeepsItsOffset(t *testing.T) {
	enableMotion(t)
	for _, c := range []struct {
		name string
		g    fga.Graph
		h    int
	}{{"github (small)", githubSampleGraph(t), 10}, {"large (selected card)", largeGraph(), 11}, {"no relations", fga.Graph{Types: []fga.TypeNode{{Name: "user"}, {Name: "bot"}}}, 10}} {
		m := newTestModel()
		m, _ = m.Update(tea.WindowSizeMsg{Width: 41, Height: c.h})
		var enter, load tea.Cmd
		m, enter = m.Update(key("3"))
		m, load = m.Update(modelLoadedMsg{modelID: "m", graph: c.g})
		cmd := tea.Batch(enter, load)
		want := func(mm Model) int {
			if mm.graphSel == "" {
				return min(firstVisibleRow(mm.graphVP.GetContent(), mm.graphVP.Width()), mm.graphMaxOffset())
			}
			b, _ := mm.cardBounds(mm.graphSel)
			if b.Y+b.H <= mm.graphVP.Height() {
				return 0 // a card in view from the top moves nothing
			}
			return min(b.Y, mm.graphMaxOffset())
		}
		om := m.(Model)
		first := om.graphVP.YOffset()
		t.Logf("%s: opened at %d, %d lines", c.name, first, om.graphVP.TotalLineCount())
		for i := 0; i < 80 && cmd != nil; i++ {
			frames := frameMsgs(cmd)
			if len(frames) == 0 {
				break
			}
			m, cmd = m.Update(frames[0])
			fm := m.(Model)
			if got := fm.graphVP.YOffset(); got != first {
				t.Errorf("%s: frame %d moved the offset from %d to %d", c.name, i, first, got)
			}
			if !fm.graphAnimating() {
				break
			}
		}
		mm := m.(Model)
		if mm.graphAnimating() {
			t.Fatalf("%s: the rise never settled", c.name)
		}
		if got := mm.graphVP.YOffset(); got != want(mm) {
			t.Errorf("%s: settled at %d, want %d", c.name, got, want(mm))
		}
		if strings.TrimSpace(ansi.Strip(mm.graphVP.View())) == "" {
			t.Errorf("%s: nothing of the diagram in view", c.name)
		}
	}
}

// Collapsing or expanding can leave a diagram narrower than the pan: the pan
// is clamped, or cards stay cut off on the left of a diagram that fits.
func TestGraphPanIsClampedAfterExpandAndCollapse(t *testing.T) {
	check := func(t *testing.T, m tea.Model, after string) {
		t.Helper()
		vp := m.(Model).graphVP
		x := vp.XOffset()
		vp.SetXOffset(x)
		if vp.XOffset() != x {
			t.Errorf("after %s the diagram is panned to %d, clamped is %d", after, x, vp.XOffset())
		}
	}
	t.Run("all", func(t *testing.T) {
		m := openSample(t, "github", 68, 24)
		for _, k := range []string{"shift+tab", "E"} {
			m, _ = m.Update(key(k))
		}
		check(t, m, "E")
		m, _ = m.Update(key("E"))
		check(t, m, "E twice")
	})
	t.Run("relation panel", func(t *testing.T) {
		m := openSample(t, "github", 68, 24)
		for range len(m.(Model).graphBounds) {
			m, _ = m.Update(key("tab"))
			for _, k := range []string{"enter", "esc"} {
				for range 20 {
					m, _ = m.Update(key("l"))
				}
				m, _ = m.Update(key(k))
				check(t, m, k+" on "+m.(Model).graphSel)
			}
		}
	})
}

// With no model on screen, or with the diagram covered by another view, there
// is no position in it to report.
func TestModelFooterPositionNeedsTheDiagram(t *testing.T) {
	m := openSample(t, "github", 60, 30).(Model)
	if !strings.Contains(m.positionText(), "scroll") {
		t.Fatalf("setup: %q", m.positionText())
	}
	for _, view := range []optView{optBench, optReview} {
		covered := m
		covered.opt.view = view
		if got := covered.positionText(); got != "" {
			t.Errorf("view %d: %q", view, got)
		}
	}
	m.selectStore(openfga.Store{ID: "other", Name: "other"})
	if got := m.positionText(); got != "" {
		t.Errorf("after a store switch: %q", got)
	}
}
