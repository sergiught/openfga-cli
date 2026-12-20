package playground

import (
	"testing"

	tea "charm.land/bubbletea/v2"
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
	m := open(40, 11)
	b, _ := m.cardBounds(m.graphSel)
	if b.Y == 0 || b.Y+b.H <= m.graphVP.Height() {
		t.Fatalf("setup: card Y=%d H=%d is not cut off in a %d-row viewport", b.Y, b.H, m.graphVP.Height())
	}
	if want := min(b.Y, m.graphMaxOffset()); m.graphVP.YOffset() != want {
		t.Errorf("40x11: YOffset = %d, want %d (card Y=%d)", m.graphVP.YOffset(), want, b.Y)
	}
	for _, sz := range [][2]int{{100, 30}, {80, 24}} {
		if got := open(sz[0], sz[1]).graphVP.YOffset(); got != 0 {
			t.Errorf("%dx%d: a fitting card moved the viewport to %d", sz[0], sz[1], got)
		}
	}
}
