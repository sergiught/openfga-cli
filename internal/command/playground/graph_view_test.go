package playground

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGraphViewToggle covers the `v` key switching the model pane between the
// node-link diagram and the weighted-graph view (and back). The pane must be
// focused first, like the other graph keys.
func TestGraphViewToggle(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(key("3"))     // model graph section
	m, _ = m.Update(key("enter")) // focus the pane
	m, _ = m.Update(key("esc"))   // and close the relation ↵ opened, whose footer is its own

	diagram := ansi.Strip(m.(Model).viewString())
	if strings.Contains(diagram, "v diagram") {
		t.Fatalf("expected the node-link diagram first, got the cost view:\n%s", diagram)
	}

	// The focused pane offers the toggle (the view you'd switch to).
	if !slices.Contains(m.(Model).statusKeys(), "v cost") {
		t.Errorf("model footer should advertise 'v cost' on the diagram")
	}

	m, _ = m.Update(key("v"))
	weighted := ansi.Strip(m.(Model).viewString())
	if !strings.Contains(weighted, "cost view") {
		t.Fatalf("v did not switch to the cost view:\n%s", weighted)
	}
	if !slices.Contains(m.(Model).statusKeys(), "v diagram") {
		t.Errorf("model footer should advertise 'v diagram' on the weighted graph")
	}

	m, _ = m.Update(key("v"))
	back := ansi.Strip(m.(Model).viewString())
	if strings.Contains(back, "v diagram") {
		t.Fatalf("v did not switch back to the diagram:\n%s", back)
	}
}

func largeGraph() fga.Graph {
	var tds []openfga.TypeDefinition
	tds = append(tds, openfga.TypeDefinition{Type: "user"})
	for i := 0; i < 12; i++ {
		rels := map[string]openfga.Userset{}
		meta := map[string]openfga.RelationMetadata{}
		for _, r := range []string{"a", "b", "c", "d", "e"} {
			rels[r] = openfga.This()
			meta[r] = openfga.RelationMetadata{DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}}
		}
		if i > 0 {
			rels["parent"] = openfga.This()
			meta["parent"] = openfga.RelationMetadata{DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType(fmt.Sprintf("t%d", i-1))}}
		}
		tds = append(tds, openfga.TypeDefinition{Type: fmt.Sprintf("t%d", i), Relations: rels, Metadata: &openfga.Metadata{Relations: meta}})
	}
	return fga.ParseModel(&openfga.AuthorizationModel{ID: "big", SchemaVersion: "1.1", TypeDefinitions: tds})
}

func loadedFocused(g fga.Graph) tea.Model {
	m := newTestModel()
	m, _ = m.Update(modelLoadedMsg{modelID: "m", graph: g})
	m, _ = m.Update(key("3"))
	return m
}

// A small model opens with names only, on the type that builds on others, and
// E shows how its relations resolve.
func TestGraphSmallModelOpensCompact(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(modelLoadedMsg{modelID: "model-1", graph: sampleGraph()})
	mm := m.(Model)
	if len(mm.graphExpanded) != 0 || mm.graphSel != "document" {
		t.Fatalf("expanded=%v sel=%q", mm.graphExpanded, mm.graphSel)
	}
	if strings.Contains(ansi.Strip(mm.graphVP.View()), "=owner") {
		t.Error("a card opened by itself")
	}
	m, _ = m.Update(key("3"))
	m, _ = m.Update(key("E"))
	if !strings.Contains(ansi.Strip(m.(Model).graphVP.View()), "=owner") {
		t.Error("expanded card should show relation detail")
	}
}

func TestGraphLargeModelOpensCompactWithSelection(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(modelLoadedMsg{modelID: "big", graph: largeGraph()})
	mm := m.(Model)
	if len(mm.graphExpanded) != 0 {
		t.Error("large model must open compact")
	}
	if mm.graphSel == "" {
		t.Error("large model must select a card")
	}
}

func TestGraphTabCyclesSelection(t *testing.T) {
	m := loadedFocused(largeGraph())
	start := m.(Model).graphSel
	m, _ = m.Update(key("tab"))
	next := m.(Model).graphSel
	if next == start {
		t.Fatal("tab did not move selection")
	}
	m, _ = m.Update(key("shift+tab"))
	if m.(Model).graphSel != start {
		t.Fatal("shift+tab did not go back")
	}
	for range m.(Model).graphBounds {
		m, _ = m.Update(key("tab"))
	}
	if m.(Model).graphSel != start {
		t.Fatal("tab did not wrap to start")
	}
}

func TestGraphCapitalEExpandsAndCollapsesAll(t *testing.T) {
	m := loadedFocused(largeGraph())
	m, _ = m.Update(key("E"))
	if n := len(m.(Model).graphExpanded); n != len(m.(Model).graph.Types) {
		t.Fatalf("E expanded %d", n)
	}
	m, _ = m.Update(key("E"))
	if len(m.(Model).graphExpanded) != 0 {
		t.Fatal("second E should collapse all")
	}
}

func TestGraphStateResetsOnReloadAndWeightedToggle(t *testing.T) {
	m := loadedFocused(largeGraph())
	m, _ = m.Update(key("E"))
	m, _ = m.Update(modelLoadedMsg{modelID: "again", graph: largeGraph()})
	if len(m.(Model).graphExpanded) != 0 {
		t.Fatal("reload should reset expansion")
	}
	m, _ = m.Update(key("v"))
	if mm := m.(Model); mm.graphSel != "" || len(mm.graphBounds) != 0 {
		t.Fatal("weighted view should clear selection")
	}
	m, _ = m.Update(key("v"))
	if m.(Model).graphSel == "" {
		t.Fatal("selection should be restored")
	}
}

func TestGraphTabNoopWithoutTypesOrInWeighted(t *testing.T) {
	m := loadedFocused(fga.Graph{})
	m, _ = m.Update(key("tab"))
	if m.(Model).graphSel != "" {
		t.Fatal("sel changed on empty graph")
	}
	m = loadedFocused(largeGraph())
	m, _ = m.Update(key("v"))
	before := m.(Model)
	y := before.graphVP.YOffset()
	m, _ = m.Update(key("tab"))
	after := m.(Model)
	if after.graphSel != "" || after.graphBounds != nil || after.graphVP.YOffset() != y {
		t.Fatal("tab changed state in weighted view")
	}
}

func TestGraphTabFromNoSelectionPicksFirstThenLast(t *testing.T) {
	m := loadedFocused(sampleGraph())
	mm := m.(Model)
	mm.graphSel = ""
	m, _ = mm.Update(key("tab"))
	mm = m.(Model)
	if mm.graphSel != mm.graphBounds[0].Type {
		t.Fatalf("tab picked %q, want first", mm.graphSel)
	}
	mm.graphSel = ""
	m, _ = mm.Update(key("shift+tab"))
	mm = m.(Model)
	if mm.graphSel != mm.graphBounds[len(mm.graphBounds)-1].Type {
		t.Fatalf("shift+tab picked %q, want last", mm.graphSel)
	}
}

func TestGraphResizeKeepsSelectionAndExpansion(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(modelLoadedMsg{modelID: "big", graph: largeGraph()})
	m, _ = m.Update(key("3"))
	m, _ = m.Update(key("E"))
	m, _ = m.Update(key("tab"))
	before := m.(Model)
	sel := before.graphSel
	if sel == "" || !before.graphExpanded[sel] {
		t.Fatalf("setup: sel=%q expanded=%v", sel, before.graphExpanded)
	}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	after := m.(Model)
	if after.graphSel != sel || !after.graphExpanded[sel] || len(after.graphExpanded) != len(before.graphExpanded) {
		t.Errorf("state lost: sel=%q expanded=%v", after.graphSel, after.graphExpanded)
	}
	if len(after.graphBounds) == 0 {
		t.Error("bounds empty after resize")
	}
	if after.graphVP.Height() == before.graphVP.Height() {
		t.Fatal("viewport height did not change; test is vacuous")
	}
	if !strings.Contains(ansi.Strip(after.graphVP.GetContent()), "←user") {
		t.Error("expanded card detail missing after resize")
	}
	wantBounds := fmt.Sprint(after.graphBounds)
	fresh := after
	fresh.renderGraph()
	if fmt.Sprint(fresh.graphBounds) != wantBounds {
		t.Error("bounds are stale relative to the resized viewport")
	}
}

func TestGraphFooterAndHelpAdvertiseExpand(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(modelLoadedMsg{modelID: "big", graph: largeGraph()})
	m, _ = m.Update(key("3"))
	out := ansi.Strip(m.(Model).viewString())
	// The pinned legend names the diagram's marks only; the bindings live in
	// the help overlay.
	if strings.Contains(out, "tab/enter expand") {
		t.Errorf("legend still carries a key hint:\n%s", out)
	}
	m, _ = m.Update(key("?"))
	if h := ansi.Strip(view(m)); !strings.Contains(h, "expand/collapse all") || !strings.Contains(h, "select type") {
		t.Errorf("help lacks the expand/select bindings:\n%s", h)
	}
}

// An empty model has no cards, so the footer must not offer the keys that act
// on a selected one.
func TestGraphFooterNoCardKeysOnEmptyModel(t *testing.T) {
	m := loadedFocused(fga.Graph{})
	out := ansi.Strip(m.(Model).viewString()) + footerKeys(m.(Model))
	for _, hint := range []string{"tab select", "↵ expand", "↵ collapse", "a edges"} {
		if strings.Contains(out, hint) {
			t.Errorf("empty model offers %q:\n%s", hint, out)
		}
	}
}

func TestGraphClickSelectsThenExpands(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(modelLoadedMsg{modelID: "big", graph: largeGraph()})
	m, _ = m.Update(key("3"))
	mm := m.(Model)
	bx, by := mm.sh.MainBodyOrigin()
	target := mm.graphBounds[2]
	if target.Type == mm.graphSel || !mm.hasRelations(target.Type) {
		t.Fatalf("setup: %s should have relations and not start selected", target.Type)
	}
	// The bottom border row: a hit-test that ignored the pinned legend's height
	// would land below the card.
	x, y := bx+target.X+1, by+mm.graphHeaderHeight()+target.Y+target.H-1
	mm = clickAt(mm, x, y)
	if mm.graphSel != target.Type || mm.focus != shell.FocusPanel {
		t.Fatalf("click should select %s and focus panel", target.Type)
	}
	if !clickAt(mm, x, y).graphExpanded[target.Type] {
		t.Error("second click should expand")
	}
}

func TestGraphClickOnEmptyCanvasKeepsSelection(t *testing.T) {
	g := largeGraph()
	g.Types = g.Types[:2] // narrow canvas, far smaller than the pane
	m := loadedFocused(g)
	m, _ = m.Update(key("tab"))
	m, _ = m.Update(key("E"))
	mm := m.(Model)
	sel := mm.graphSel
	bx, by := mm.sh.MainBodyOrigin()
	right := 0
	for _, b := range mm.graphBounds {
		right = max(right, b.X+b.W)
	}
	w, _ := mm.contentSize()
	if bx+right+1 >= bx+w {
		t.Skip("canvas not narrower than the pane")
	}
	m, _ = m.Update(tea.MouseClickMsg{X: bx + right + 1, Y: by + mm.graphHeaderHeight() + mm.graphBounds[0].Y + 1, Button: tea.MouseLeft})
	mm = m.(Model)
	if mm.graphSel != sel || len(mm.graphExpanded) != 2 {
		t.Fatalf("empty-canvas click changed state: sel=%q expanded=%v", mm.graphSel, mm.graphExpanded)
	}
}

func TestGraphClickBelowCardIsIgnored(t *testing.T) {
	m := loadedFocused(largeGraph())
	mm := m.(Model)
	sel := mm.graphSel
	// The row just below a card belongs to no card bound.
	b0 := mm.graphBounds[0]
	mm.View()
	r, _ := mm.sh.Regions().Find("scroll:graph")
	mm = pressAt(t, mm, r.X+b0.X+1, r.Y+b0.Y+b0.H)
	if mm.graphSel != sel || len(mm.graphExpanded) != 0 {
		t.Fatalf("click past card changed state: sel=%q expanded=%v", mm.graphSel, mm.graphExpanded)
	}
}

func TestGraphClickOutsidePaneIgnored(t *testing.T) {
	m := loadedFocused(largeGraph())
	mm := m.(Model)
	mm.graphVP.SetXOffset(180)
	sel := mm.graphSel
	// Screen (5, 10) is in the sidebar; with the pan it maps into a card.
	if got := pressAt(t, mm, 5, 10).graphSel; got != sel {
		t.Fatalf("sidebar click changed selection %q -> %q", sel, got)
	}
}

func TestGraphKeysIgnoredInOptimizerView(t *testing.T) {
	m := loadedFocused(largeGraph())
	mm := m.(Model)
	mm.opt.view = optBench
	sel, nexp := mm.graphSel, len(mm.graphExpanded)
	var cur tea.Model = mm
	for _, k := range []string{"tab", "shift+tab", "enter", "E"} {
		cur, _ = cur.Update(key(k))
		got := cur.(Model)
		if got.graphSel != sel || len(got.graphExpanded) != nexp {
			t.Fatalf("%s changed graph state in bench view: sel=%q expanded=%d", k, got.graphSel, len(got.graphExpanded))
		}
	}
}

func TestGraphCardClickIgnoredWhileEditorOpen(t *testing.T) {
	m := loadedFocused(largeGraph())
	m, _ = m.Update(key("e"))
	mm := m.(Model)
	if !mm.editorOpen {
		t.Fatal("editor did not open")
	}
	sel := mm.graphSel
	bx, by := mm.sh.MainBodyOrigin()
	b := mm.graphBounds[0]
	click := tea.MouseClickMsg{X: bx + b.X + 1, Y: by + b.Y + 1, Button: tea.MouseLeft}
	m, _ = m.Update(click)
	m, _ = m.Update(click)
	got := m.(Model)
	if got.graphSel != sel || len(got.graphExpanded) != 0 {
		t.Fatalf("editor-open click changed graph: sel=%q expanded=%v", got.graphSel, got.graphExpanded)
	}
}

func TestGraphTabKeepsTitleVisibleOnWideCard(t *testing.T) {
	g := largeGraph()
	wide := strings.Repeat("w", 70)
	g.Types[3].Relations[0].Name = wide
	m := loadedFocused(g)
	m, _ = m.Update(key("E"))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 70, Height: 30})
	for i := 0; i < 14; i++ {
		m, _ = m.Update(key("tab"))
		mm := m.(Model)
		b, ok := mm.cardBounds(mm.graphSel)
		if !ok {
			t.Fatal("selected card has no bounds")
		}
		// The title's left edge, plus the two cells of port glyphs before it
		// (clamped at the canvas edge: the margin is one cell wide).
		if max(b.X-2, 0) < mm.graphVP.XOffset() {
			t.Fatalf("title of %s hidden: card X=%d xoffset=%d", b.Type, b.X, mm.graphVP.XOffset())
		}
	}
}

func TestGraphTabDoesNotScrollWhenCardVisible(t *testing.T) {
	m := loadedFocused(largeGraph())
	m, _ = m.Update(key("tab"))
	mm := m.(Model)
	if mm.graphVP.YOffset() != 0 || mm.graphTarget != 0 {
		t.Fatalf("tab to a visible card scrolled: y=%d target=%v", mm.graphVP.YOffset(), mm.graphTarget)
	}
	if !strings.Contains(ansi.Strip(mm.viewString()), "lines of "+mm.graphSel+" only") {
		t.Error("header hint scrolled out of view")
	}
}

func TestGraphLeafTypesAreNotExpandable(t *testing.T) {
	m := loadedFocused(largeGraph())
	mm := m.(Model)
	for _, b := range mm.graphBounds {
		if b.Type == "user" {
			mm.graphSel = "user"
		}
	}
	if mm.graphSel != "user" {
		t.Fatal("user card not found")
	}
	var cur tea.Model = mm
	cur, _ = cur.Update(key("enter"))
	if n := len(cur.(Model).graphExpanded); n != 0 {
		t.Fatalf("enter on leaf expanded %d types", n)
	}
	// Expand every non-leaf type one by one.
	for _, td := range mm.graph.Types {
		if len(td.Relations) == 0 {
			continue
		}
		g := cur.(Model)
		g.graphSel = td.Name
		cur = g
		cur, _ = cur.Update(key("enter"))
	}
	g := cur.(Model)
	if strings.Contains(ansi.Strip(g.graphVP.View()), "tab/enter") {
		t.Error("header still advertises expand with only leaf types collapsed")
	}
	cur, _ = cur.Update(key("E"))
	if n := len(cur.(Model).graphExpanded); n != 0 {
		t.Fatalf("E should collapse all, %d still expanded", n)
	}
}

// stressGraph parses the fga package's stress fixture: 22 types whose first
// card sits well below the top of the canvas.
func stressGraph(t *testing.T) fga.Graph {
	t.Helper()
	dsl, err := os.ReadFile("../../fga/testdata/stress_model.fga")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := transformer.TransformDSLToJSON(string(dsl))
	if err != nil {
		t.Fatal(err)
	}
	var model openfga.AuthorizationModel
	if err := json.Unmarshal([]byte(raw), &model); err != nil {
		t.Fatal(err)
	}
	return fga.ParseModel(&model)
}

// TestGraphLoadRevealsSelectedCard: a large model opens with its first card
// selected, so the viewport must start where that card is, not on the empty
// canvas above it.
func TestGraphLoadRevealsSelectedCard(t *testing.T) {
	t.Parallel()
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 10})
	m, _ = m.Update(modelLoadedMsg{modelID: "stress", graph: stressGraph(t)})
	m, _ = m.Update(key("3"))
	mm := m.(Model)
	b, ok := mm.cardBounds(mm.graphSel)
	if !ok {
		t.Fatal("no selected card")
	}
	if b.Y < mm.graphVP.Height() {
		t.Fatalf("fixture no longer puts the first card (%s, y=%d) below the fold", b.Type, b.Y)
	}
	if title := b.Y; title < mm.graphVP.YOffset() || title >= mm.graphVP.YOffset()+mm.graphVP.Height() {
		t.Fatalf("title row %d of %s outside viewport [%d,%d)", title, b.Type, mm.graphVP.YOffset(), mm.graphVP.YOffset()+mm.graphVP.Height())
	}
	if b.X < mm.graphVP.XOffset() || b.X >= mm.graphVP.XOffset()+mm.graphVP.Width() {
		t.Fatalf("card %s at x=%d outside viewport columns from %d", b.Type, b.X, mm.graphVP.XOffset())
	}
}

// TestGraphLargeModelFocusesSelectedCardsLines: a large model opens drawing
// only the selected card's lines; `a` brings every line back and again.
func TestGraphLargeModelFocusesSelectedCardsLines(t *testing.T) {
	m := loadedFocused(largeGraph())
	arrows := func(m tea.Model) int {
		mm := m.(Model)
		out, _ := mm.graph.RenderDiagramLayout(mm.graphOpts())
		return strings.Count(ansi.Strip(out), "▶")
	}
	if !m.(Model).graphFocusEdges {
		t.Fatal("large model should open showing only the selected card's lines")
	}
	focused := arrows(m)

	m, _ = m.Update(key("a"))
	if m.(Model).graphFocusEdges {
		t.Fatal("a should show every line")
	}
	if all := arrows(m); all <= focused {
		t.Fatalf("all-lines render has %d arrowheads, focused %d", all, focused)
	}
	m, _ = m.Update(key("?"))
	if h := ansi.Strip(view(m)); !strings.Contains(h, "selected/all lines") {
		t.Errorf("help should advertise the a key:\n%s", h)
	}
	m, _ = m.Update(key("esc"))

	m, _ = m.Update(key("a"))
	if !m.(Model).graphFocusEdges {
		t.Fatal("a again should go back to the selected card's lines")
	}
}

func TestGraphSmallModelDrawsAllLines(t *testing.T) {
	m := loadedFocused(sampleGraph())
	if m.(Model).graphFocusEdges {
		t.Fatal("small models should draw every line")
	}
	mm := m.(Model)
	mm.graphSel = ""
	m, _ = mm.Update(key("a")) // nothing selected: no-op
	if m.(Model).graphFocusEdges {
		t.Fatal("a with no selection should do nothing")
	}
}

// TestGraphHorizontalWheelPans: a touchpad's sideways swipe arrives as wheel
// left/right and pans the diagram instead of scrolling it down.
func TestGraphHorizontalWheelPans(t *testing.T) {
	m := loadedFocused(stressGraph(t)).(Model)
	m.graphVP.SetXOffset(graphColStep)
	y := m.graphTarget

	m.View()
	r, _ := m.sh.Regions().Find("scroll:graph")
	got, _ := m.handleWheel(tea.MouseWheelMsg{X: r.X, Y: r.Y, Button: tea.MouseWheelRight})
	mm := got.(Model)
	if mm.graphVP.XOffset() != 2*graphColStep {
		t.Fatalf("wheel right: x offset %d, want %d", mm.graphVP.XOffset(), 2*graphColStep)
	}
	mm.View()
	got, _ = mm.handleWheel(tea.MouseWheelMsg{X: r.X, Y: r.Y, Button: tea.MouseWheelLeft})
	mm = got.(Model)
	if mm.graphVP.XOffset() != graphColStep {
		t.Fatalf("wheel left: x offset %d, want %d", mm.graphVP.XOffset(), graphColStep)
	}
	if mm.graphTarget != y {
		t.Fatalf("horizontal wheel scrolled vertically: target %v, want %v", mm.graphTarget, y)
	}
}

// TestGraphLegendStaysOnScreen: the colour legend is pinned above the
// diagram, so it is still there after scrolling all the way down.
func TestGraphLegendStaysOnScreen(t *testing.T) {
	// The legend explains an open card's marks, so open them all.
	cur, _ := loadedFocused(stressGraph(t)).Update(key("E"))
	m := cur.(Model)
	m.graphVP.SetYOffset(m.graphMaxOffset())
	if m.graphVP.YOffset() == 0 {
		t.Fatal("fixture should be taller than the viewport")
	}
	view := ansi.Strip(m.viewString())
	for _, want := range []string{"inherited", "moderate"} {
		if !strings.Contains(view, want) {
			t.Errorf("legend %q scrolled out of view", want)
		}
	}
}

// TestGraphExpandAllKeepsSelectedCardInColumns: E widens the columns left of
// the selected card, so it must pan to keep that card on screen.
func TestGraphExpandAllKeepsSelectedCardInColumns(t *testing.T) {
	m := loadedFocused(largeGraph())
	m, _ = m.Update(key("shift+tab")) // last card, rightmost column
	m, _ = m.Update(key("E"))
	mm := m.(Model)
	b, ok := mm.cardBounds(mm.graphSel)
	if !ok {
		t.Fatal("selected card has no bounds")
	}
	if x := mm.graphVP.XOffset(); b.X < x || b.X >= x+mm.graphVP.Width() {
		t.Fatalf("card %s at x=%d outside viewport columns [%d,%d)", b.Type, b.X, x, x+mm.graphVP.Width())
	}
}

// TestGraphTabBackToVisibleCardCancelsScroll: tab to an offscreen card starts
// a scroll; shift+tab back to the still-visible card must not keep scrolling
// toward the card it left.
func TestGraphTabBackToVisibleCardCancelsScroll(t *testing.T) {
	m := loadedFocused(stressGraph(t))
	// Wide enough that a card to the right of the one a tab lands on is on screen.
	m, _ = m.Update(tea.WindowSizeMsg{Width: 300, Height: 32})
	enableMotion(t)
	for i := 0; i < 40 && !m.(Model).clock.Animating(); i++ {
		m, _ = m.Update(key("tab"))
	}
	if !m.(Model).clock.Animating() {
		t.Skip("no tab scrolled the viewport")
	}
	m, _ = m.Update(key("shift+tab"))
	mm := m.(Model)
	if mm.clock.Animating() || mm.graphTarget != float64(mm.graphVP.YOffset()) {
		t.Fatalf("still scrolling: animating=%v target=%v offset=%d", mm.clock.Animating(), mm.graphTarget, mm.graphVP.YOffset())
	}
}

// TestGraphLayoutUsesPinnedLegendHeight: when the legend wraps onto more
// lines, the layout must use the height left below it, so no wrapped card is
// taller than that.
func TestGraphLayoutUsesPinnedLegendHeight(t *testing.T) {
	t.Parallel()
	m := loadedFocused(stressGraph(t))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 240, Height: 30})
	m, _ = m.Update(key("E"))
	mm := m.(Model)
	wide := mm.graphHeaderHeight()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	mm = m.(Model)
	if mm.graphHeaderHeight() <= wide {
		t.Fatalf("legend should wrap onto more lines: %d at 240 cols, %d at 60", wide, mm.graphHeaderHeight())
	}
	for _, b := range mm.graphBounds {
		if b.H > mm.graphBodyHeight() {
			t.Fatalf("card %s is %d lines, body %d", b.Type, b.H, mm.graphBodyHeight())
		}
	}
}

// TestGraphToggleCardKeepsTitleRow: with a legend wrapped onto several lines
// above the graph, expanding or collapsing a card must leave the legend's
// height alone and the selected title on its screen row.
func TestGraphToggleCardKeepsTitleRow(t *testing.T) {
	t.Parallel()
	screenRow := func(mm Model) int {
		b, _ := mm.cardBounds(mm.graphSel)
		return mm.graphHeaderHeight() + b.Y - mm.graphVP.YOffset()
	}
	m := loadedFocused(stressGraph(t))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 14})
	m, _ = m.Update(key("E"))
	for range 22 {
		m, _ = m.Update(key("tab"))
		mm := m.(Model)
		// Keep the card away from the scroll limits so its row can be kept.
		b, _ := mm.cardBounds(mm.graphSel)
		if b.Y < 2 || mm.graphMaxOffset()-b.Y < 2 || !mm.hasRelations(mm.graphSel) {
			continue
		}
		mm.snapGraphTo(b.Y - 1)
		before, legend := screenRow(mm), mm.graphHeaderHeight()
		got, _ := mm.Update(key("enter"))
		mm = got.(Model)
		if h := mm.graphHeaderHeight(); h != legend {
			t.Fatalf("legend height changed from %d to %d", legend, h)
		}
		if after := screenRow(mm); after != before {
			t.Fatalf("title moved from screen row %d to %d", before, after)
		}
		return
	}
	t.Fatal("no card away from the scroll limits")
}

// TestGraphClickVisibleCardCancelsScroll: clicking a card on screen while a
// tab scroll is still running must stop the scroll toward the card left.
func TestGraphClickVisibleCardCancelsScroll(t *testing.T) {
	m := loadedFocused(stressGraph(t))
	// Wide enough that a card to the right of the one a tab lands on is on screen.
	m, _ = m.Update(tea.WindowSizeMsg{Width: 300, Height: 32})
	enableMotion(t)
	for i := 0; i < 40 && !m.(Model).clock.Animating(); i++ {
		m, _ = m.Update(key("tab"))
	}
	mm := m.(Model)
	if !mm.clock.Animating() {
		t.Skip("no tab scrolled the viewport")
	}
	bx, by := mm.sh.MainBodyOrigin()
	top := mm.graphVP.YOffset()
	for _, b := range mm.graphBounds {
		title := b.Y + 1
		if b.Type == mm.graphSel || !mm.hasRelations(b.Type) || title < top || title >= top+mm.graphVP.Height() || b.X < mm.graphVP.XOffset() || b.X+1 >= mm.graphVP.XOffset()+mm.graphVP.Width() {
			continue
		}
		mm = clickAt(mm, bx+b.X+1-mm.graphVP.XOffset(), by+mm.graphHeaderHeight()+title-top)
		if mm.graphSel != b.Type {
			t.Fatalf("click should select %s, selected %s", b.Type, mm.graphSel)
		}
		if mm.clock.Animating() || mm.graphTarget != float64(mm.graphVP.YOffset()) {
			t.Fatalf("still scrolling: animating=%v target=%v offset=%d", mm.clock.Animating(), mm.graphTarget, mm.graphVP.YOffset())
		}
		return
	}
	t.Fatal("no other card visible")
}

// TestGraphWeightedRoundTripRevealsSelectedCard: back from the weighted view,
// the diagram must open on its selected card, as it does on load.
func TestGraphWeightedRoundTripRevealsSelectedCard(t *testing.T) {
	t.Parallel()
	m := loadedFocused(stressGraph(t))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 10})
	m, _ = m.Update(key("v"))
	m, _ = m.Update(key("v"))
	mm := m.(Model)
	b, ok := mm.cardBounds(mm.graphSel)
	if !ok {
		t.Fatal("selected card has no bounds")
	}
	if b.Y < mm.graphVP.Height() {
		t.Fatalf("fixture no longer puts the first card (%s, y=%d) below the fold", b.Type, b.Y)
	}
	if title := b.Y; title < mm.graphVP.YOffset() || title >= mm.graphVP.YOffset()+mm.graphVP.Height() {
		t.Fatalf("title row %d of %s outside viewport [%d,%d)", title, b.Type, mm.graphVP.YOffset(), mm.graphVP.YOffset()+mm.graphVP.Height())
	}
}

// The notebook layout moved the main pane's origin (divider column, heading
// row). Clicks must land through the whole model at that origin: a list row in
// the Tests tree and a card in the graph, each at the cell the frame draws.
func TestNotebookOriginClicksReachListRowAndGraphCard(t *testing.T) {
	configtest.Isolate(t)

	// List row: the click selects the row the frame draws under it.
	mod := newTestModel().(Model)
	wbSeedDocuments(&mod)
	mod.wb.results = failingTestResults()
	mod.section = secTestResults
	mod.focus = shell.FocusPanel
	mod.wb.treeSel = 0
	var tm tea.Model = mod
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	lm := tm.(Model)
	bx, by := lm.sh.MainBodyOrigin()
	frame := strings.Split(ansi.Strip(lm.viewString()), "\n")
	if row := frame[by+5]; !strings.Contains(row, "bob") {
		t.Fatalf("frame row %d under MainBodyOrigin should draw bob's test row; got %q", by+5, row)
	}
	next, _ := tm.Update(tea.MouseClickMsg{X: bx + 2, Y: by + 5, Button: tea.MouseLeft})
	if got := next.(Model).wb.treeSel; got != 2 {
		t.Errorf("click on the drawn bob row selected node %d, want 2", got)
	}

	// Graph card: the click selects the card drawn at that cell.
	gm := loadedFocused(largeGraph()).(Model)
	gx, gy := gm.sh.MainBodyOrigin()
	b := gm.graphBounds[1]
	cardRow := strings.Split(ansi.Strip(gm.viewString()), "\n")[gy+gm.graphHeaderHeight()+b.Y]
	if !strings.ContainsRune(cardRow, '╭') {
		t.Fatalf("frame row for card %q should draw its top border; got %q", b.Type, cardRow)
	}
	if got := clickAt(gm, gx+b.X+1, gy+gm.graphHeaderHeight()+b.Y+1).graphSel; got != b.Type {
		t.Errorf("click on the drawn card selected %q, want %q", got, b.Type)
	}
}

// githubSampleGraph parses the sandbox github sample, whose weighted graph has
// a tall middle column that leaves the first screenful of the canvas empty.
func githubSampleGraph(t *testing.T) fga.Graph {
	t.Helper()
	dsl, err := os.ReadFile("../../sandbox/samples/github/model.fga")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := transformer.TransformDSLToJSON(string(dsl))
	if err != nil {
		t.Fatal(err)
	}
	var model openfga.AuthorizationModel
	if err := json.Unmarshal([]byte(raw), &model); err != nil {
		t.Fatal(err)
	}
	return fga.ParseModel(&model)
}

// TestWeightedGraphStartsOnItsFirstBoxes: the weighted layout centres short
// columns vertically, so the toggle must open on the first boxes rather than on
// the empty canvas above them.
func TestWeightedGraphStartsOnItsFirstBoxes(t *testing.T) {
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 24})
	m, _ = m.Update(modelLoadedMsg{modelID: "gh", graph: githubSampleGraph(t)})
	m, _ = m.Update(key("3"))
	m, _ = m.Update(key("enter"))
	m, _ = m.Update(key("v"))
	vp := ansi.Strip(m.(Model).graphVP.View())
	if !strings.Contains(vp, "╭") {
		t.Fatalf("the weighted graph opens on an empty screen:\n%s", vp)
	}
}

// The weighted legend is two lines; on a narrow pane each wraps by item (never
// cut with an ellipsis), and the graph keeps its minimum rows.
func TestWeightedLegendWrapsByItemWhenNarrow(t *testing.T) {
	t.Parallel()
	m := loadedFocused(stressGraph(t))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 70, Height: 30})
	m, _ = m.Update(key("v"))
	mm := m.(Model)
	_ = mm.viewString()
	if mm.graphView != 1 {
		t.Fatal("v should switch to the weighted graph")
	}
	if strings.Contains(mm.graphHeader, "…") {
		t.Errorf("weighted legend cut with an ellipsis:\n%s", ansi.Strip(mm.graphHeader))
	}
	if got := mm.graphBodyHeight(); got < graphMinRows {
		t.Errorf("the graph is left %d rows", got)
	}
}

// cardOf is the region of the card naming typ.
func cardOf(t *testing.T, m Model, typ string) string {
	t.Helper()
	for i, b := range m.graphBounds {
		if b.Type == typ {
			return cardID + strconv.Itoa(i)
		}
	}
	t.Fatalf("no card for %q", typ)
	return ""
}

func TestCardsAreSelectedHoveredAndExpandedByPointer(t *testing.T) {
	m := openSampleWithDSL(t, "github", 150, 42).(Model)
	org := cardOf(t, m, "organization")
	require.Contains(t, regionIDs(m), org)

	// Hover tints the card and changes nothing else.
	plain := m.View().Content
	x, y := regionAt(t, m, org)
	hovered := feed(t, m, tea.MouseMotionMsg{X: x, Y: y})
	assert.Equal(t, org, hovered.hover)
	assert.NotEqual(t, plain, hovered.View().Content)
	assert.Equal(t, ansi.Strip(plain), seen(hovered))
	assert.Equal(t, m.graphSel, hovered.graphSel)

	compact := m.graphExpanded["organization"]
	m = clickID(t, m, org)
	assert.Equal(t, "organization", m.graphSel)
	assert.Equal(t, compact, m.graphExpanded["organization"])

	// A drag from the selected card pans and leaves it as it is.
	m = feed(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	x, y = regionAt(t, m, cardOf(t, m, "organization"))
	was := m.graphExpanded["organization"]
	at, off := m.graphVP.XOffset(), m.graphVP.YOffset()
	m.guard = hit.Repeat{}
	m = feed(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	require.NotNil(t, m.drag)
	m = feed(t, m, tea.MouseMotionMsg{X: x - 4, Y: y - 2, Button: tea.MouseLeft})
	m = feed(t, m, tea.MouseReleaseMsg{X: x - 4, Y: y - 2, Button: tea.MouseLeft})
	assert.True(t, m.graphVP.XOffset() != at || m.graphVP.YOffset() != off, "did not pan")
	assert.Equal(t, was, m.graphExpanded["organization"], "a drag expanded the card")

	// Panned, the cards are still where they are drawn.
	m = clickID(t, m, cardOf(t, m, "organization"))
	assert.NotEqual(t, was, m.graphExpanded["organization"], "a second press expands")
}

func TestOnlyTheSelectedCardIsTinted(t *testing.T) {
	m := openSampleWithDSL(t, "github", 150, 42).(Model)
	seq, _, _ := strings.Cut(lipgloss.NewStyle().Background(style.Blend(style.BgBase, style.Primary, 0.1)).Render("x"), "x")
	raised := strings.Trim(seq, "\x1b[m")
	require.NotEmpty(t, raised)
	tint := func() (rows int) {
		for _, l := range strings.Split(m.graphVP.View(), "\n") {
			if strings.Contains(l, raised) {
				rows++
			}
		}
		return rows
	}
	// Another card beside it shares rows, so count the cells too: each run of
	// text follows the sequence that styles it.
	cells := func() (n int) {
		for _, run := range strings.Split(hit.Strip(m.graphVP.View()), "\x1b[") {
			if params, text, ok := strings.Cut(run, "m"); ok && strings.Contains(params, raised) {
				text, _, _ = strings.Cut(text, "\n")
				n += ansi.StringWidth(text)
			}
		}
		return n
	}
	b, _ := m.cardBounds(m.graphSel)
	assert.Equal(t, b.H, tint())
	assert.Equal(t, b.W*b.H, cells())
	was := style.Active
	t.Cleanup(func() { style.Apply(was) })
	require.True(t, style.SetTheme("mono"))
	m.graphVP.SetContent(m.renderGraph())
	assert.Zero(t, tint())
	assert.Contains(t, ansi.Strip(m.graphVP.View()), "┏", "mono marks it by weight")
}

// Lines run left to right: the leftmost card is a type others point from, and
// every arrowhead points right, into a card.
func TestGraphLinesRunLeftToRight(t *testing.T) {
	m := openSampleWithDSL(t, "github", 160, 45).(Model)
	require.NotEmpty(t, m.graphBounds)
	first := m.graphBounds[0]
	for _, b := range m.graphBounds {
		if b.X < first.X {
			first = b
		}
	}
	assert.Regexp(t, `\[(.*, )?`+first.Type+`\b`, sampleDSL(t, "github"), "%s is pointed from", first.Type)

	body := ansi.Strip(hit.Strip(m.sectionBody()))
	assert.Positive(t, strings.Count(body, "▶"))
	assert.Equal(t, strings.Count(body, "▶"), strings.Count(body, "▶│"), "an arrowhead stops short of its card")
	assert.NotContains(t, body, "◀")
}

// A model opens on a card that has something to show, however many it has.
func TestAModelOpensOnTheFirstTypeWithRelations(t *testing.T) {
	for name, g := range map[string]fga.Graph{"small": sampleGraph(), "large": largeGraph()} {
		m := loadedFocused(g).(Model)
		want := ""
		for _, b := range m.graphBounds {
			if m.hasRelations(b.Type) {
				want = b.Type
				break
			}
		}
		if want == "" {
			t.Fatalf("%s: setup: no type has relations", name)
		}
		if name == "large" && m.graphSel != want || !m.hasRelations(m.graphSel) {
			t.Errorf("%s: opens on %q, want one with relations (the first is %q)", name, m.graphSel, want)
		}
	}
}

func sampleDSL(t *testing.T, name string) string {
	t.Helper()
	dsl, err := os.ReadFile("../../sandbox/samples/" + name + "/model.fga")
	if err != nil {
		t.Fatal(err)
	}
	return string(dsl)
}

// openSampleWithDSL is openSample with the model's text, which the
// Definition tab is read from.
func openSampleWithDSL(t *testing.T, name string, w, h int) tea.Model {
	t.Helper()
	m := openSample(t, name, w, h)
	m, _ = m.Update(modelLoadedMsg{modelID: "m", graph: sampleModelGraph(t, name), dsl: sampleDSL(t, name)})
	return m
}

// words drops the line breaks and indents wrapping adds.
func words(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), " ") }

func TestGraphEnterTogglesExpansion(t *testing.T) {
	m := loadedFocused(largeGraph())
	// The opening card may be a type without relations.
	for range m.(Model).graphBounds {
		if mm := m.(Model); mm.hasRelations(mm.graphSel) {
			break
		}
		m, _ = m.Update(key("tab"))
	}
	sel := m.(Model).graphSel
	m, _ = m.Update(key("enter"))
	mm := m.(Model)
	if !strings.Contains(ansi.Strip(mm.graphVP.View()), "←user") {
		t.Error("expanded card should show relation detail")
	}
	if !mm.graphExpanded[sel] {
		t.Fatalf("expand failed: %v", mm.graphExpanded)
	}
	m, _ = m.Update(key("enter"))
	mm = m.(Model)
	if strings.Contains(ansi.Strip(mm.graphVP.View()), "←user") {
		t.Error("collapsed card should hide relation detail")
	}
	if mm.graphExpanded[sel] {
		t.Fatalf("collapse failed: %v", mm.graphExpanded)
	}
}
