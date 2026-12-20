package playground

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/language/pkg/go/transformer"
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

// A small model opens expanded with no selected card; when the canvas is
// blank at the top-left it opens on the first row that draws something. This
// uses the github sample, whose first rows are blank in a 40-column pane.
func TestSmallModelOpensOnItsFirstDrawnRow(t *testing.T) {
	dsl, err := os.ReadFile("../../sandbox/samples/github/model.fga")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := transformer.TransformDSLToJSON(string(dsl))
	if err != nil {
		t.Fatal(err)
	}
	var mod openfga.AuthorizationModel
	if err := json.Unmarshal([]byte(raw), &mod); err != nil {
		t.Fatal(err)
	}
	g := fga.ParseModel(&mod)
	open := func(w, h int) *Model {
		m := newTestModel()
		m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m, _ = m.Update(modelLoadedMsg{modelID: "m", graph: g})
		m, _ = m.Update(key("3"))
		mm := m.(Model)
		return &mm
	}
	m := open(40, 10)
	if m.graphSel != "" {
		t.Fatalf("setup: the sample opens with %q selected, want none", m.graphSel)
	}
	want := min(firstVisibleRow(m.graphVP.GetContent(), m.graphVP.Width()), m.graphMaxOffset())
	if want == 0 {
		t.Fatal("setup: the first rows are not blank at 40x10")
	}
	if got := m.graphVP.YOffset(); got != want {
		t.Errorf("40x10: YOffset = %d, want %d", got, want)
	}
	if first := strings.Split(ansi.Strip(m.graphVP.View()), "\n")[0]; strings.TrimSpace(first) == "" {
		t.Errorf("40x10: the first viewport row is blank")
	}
	for _, sz := range [][2]int{{100, 30}, {80, 24}} {
		if got := open(sz[0], sz[1]).graphVP.YOffset(); got != 0 {
			t.Errorf("%dx%d: a graph that fits moved to %d", sz[0], sz[1], got)
		}
	}
}
