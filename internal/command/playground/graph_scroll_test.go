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

// The card rise draws cards a few at a time; a model that loads while it runs
// must open where the settled diagram says, and keep that offset through every
// frame until the rise settles.
func TestModelOpenedDuringTheCardRiseKeepsItsOffset(t *testing.T) {
	enableMotion(t)
	for _, c := range []struct {
		name string
		g    fga.Graph
		h    int
	}{{"github (no selection)", githubSampleGraph(t), 10}, {"large (selected card)", largeGraph(), 11}} {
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
		if c.g.Types != nil && mm.graphSel == "" {
			if row := strings.Split(ansi.Strip(mm.graphVP.View()), "\n")[0]; strings.TrimSpace(row) == "" {
				t.Errorf("%s: first viewport row is blank", c.name)
			}
		}
	}
}
