package fga

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/style"
)

func parseDSL(t *testing.T, dsl string) Graph {
	t.Helper()
	js, err := transformer.TransformDSLToJSON(dsl)
	if err != nil {
		t.Fatal(err)
	}
	var m openfga.AuthorizationModel
	if err := json.Unmarshal([]byte(js), &m); err != nil {
		t.Fatal(err)
	}
	return ParseModel(&m)
}

// sampleGraphs parses every sample workspace's model, by directory name.
func sampleGraphs(t *testing.T) map[string]Graph {
	t.Helper()
	const dir = "../sandbox/samples"
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	graphs := map[string]Graph{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dsl, err := os.ReadFile(dir + "/" + e.Name() + "/model.fga")
		if err != nil {
			t.Fatal(err)
		}
		graphs[e.Name()] = parseDSL(t, string(dsl))
	}
	if len(graphs) != 7 {
		t.Fatalf("want the seven samples, got %d", len(graphs))
	}
	return graphs
}

// widestLine is the widest drawn line of a render, the legend above it aside.
func widestLine(out string) int {
	_, body, _ := strings.Cut(ansi.Strip(out), "\n\n")
	w := 0
	for _, l := range strings.Split(body, "\n") {
		w = max(w, ansi.StringWidth(l))
	}
	return w
}

// The columns are spread over the width there is: the gap between them follows
// it within its limits, and what is left over goes to both sides alike.
func TestDiagramGapFollowsTheWidth(t *testing.T) {
	g := sampleGraphs(t)["github"]
	// layout is the free columns left of the cards, the gap between them and
	// their right edge.
	gaps := 0
	layout := func(width int, expanded map[string]bool) (left, gap, right int) {
		gaps = 0
		_, cards := g.RenderDiagramLayout(DiagramOptions{Expanded: expanded, ViewportHeight: 34, Width: width})
		left, right = cards[0].X, cards[0].X+cards[0].W
		for _, b := range cards {
			if b.X < right {
				continue
			}
			if gap != 0 && b.X-right != gap {
				t.Fatalf("width %d: gaps of %d and %d columns", width, gap, b.X-right)
			}
			gap, right = b.X-right, b.X+b.W
			gaps++
		}
		return left, gap, right
	}
	for name, expanded := range map[string]map[string]bool{"compact": nil, "expanded": ExpandAll(g)} {
		_, usual, _ := layout(0, expanded)
		if usual != hgap {
			t.Errorf("%s: gap %d where the width is unknown, want %d", name, usual, hgap)
		}
		_, _, least := layout(1, expanded)
		narrowest, widest := maxGap, minGap
		for width := 1; width <= 300; width++ {
			left, gap, right := layout(width, expanded)
			narrowest, widest = min(narrowest, gap), max(widest, gap)
			if width < least+margin {
				want, end := minGap, least
				// A cell less in each gap, where that keeps the drawing in.
				if width < least && width >= least-gaps {
					want, end = tightGap, least-gaps
				}
				if left != margin || gap != want || right != end {
					t.Errorf("%s: width %d: %d left, gap %d, right edge %d; too narrow, want the smallest layout", name, width, left, gap, right)
				}
				continue
			}
			if d := width - right - left; right > width-margin || d < 0 || d > 1 {
				t.Errorf("%s: width %d: %d columns left of the cards, %d right of them", name, width, left, width-right)
			}
		}
		if narrowest != tightGap || widest != maxGap {
			t.Errorf("%s: gaps from %d to %d, want %d to %d", name, narrowest, widest, tightGap, maxGap)
		}
	}
	if got := widestLine(g.RenderDiagramWith(DiagramOptions{Expanded: ExpandAll(g), ViewportHeight: 34, Width: 118})); got > 118 {
		t.Errorf("github must fit 118 cells, got %d", got)
	}
}

// With room to spare the cards are roomier than their text, and the stacked
// ones stand further apart, up to a limit.
func TestCardsAreRoomierWhereThereIsRoom(t *testing.T) {
	g := ParseModel(githubModel())
	_, tight := g.RenderDiagramLayout(DiagramOptions{ViewportHeight: 40, Width: 60})
	_, roomy := g.RenderDiagramLayout(DiagramOptions{ViewportHeight: 40, Width: 140})
	for i, b := range roomy {
		want := roomyCard
		if b.Type == "user" {
			want = roomyLeaf
		}
		if b.W != want || tight[i].W >= b.W {
			t.Errorf("%s is %d wide with room and %d without, want %d and less", b.Type, b.W, tight[i].W, want)
		}
	}
	stacked := ParseModel(stackedModel(t))
	gapAt := func(height int) int {
		_, cards := stacked.RenderDiagramLayout(DiagramOptions{ViewportHeight: height, Width: 140})
		least := height
		for i, b := range cards[1:] {
			if b.X == cards[i].X {
				least = min(least, b.Y-cards[i].Y-cards[i].H)
			}
		}
		return least
	}
	if low, high := gapAt(12), gapAt(200); low != vgap || high != maxVgap {
		t.Errorf("rows between stacked cards: %d in a low pane, %d in a high one; want %d and %d", low, high, vgap, maxVgap)
	}
}

func TestDiagramCacheMissesOnWidth(t *testing.T) {
	g := sampleGraphs(t)["github"]
	opts := DiagramOptions{Expanded: ExpandAll(g), ViewportHeight: 34}
	cache := &DiagramCache{}
	wide, _ := g.RenderDiagramCached(cache, opts)
	opts.Width = widestLine(g.RenderDiagramWith(opts)) - 1
	got, _ := g.RenderDiagramCached(cache, opts)
	want, _ := g.RenderDiagramLayout(opts)
	if got == wide || got != want {
		t.Error("cache served a layout made for another width")
	}
}

func TestRenderDiagramUnchangedWithoutWidth(t *testing.T) {
	for name, g := range sampleGraphs(t) {
		out, bounds := g.RenderDiagramLayout(DiagramOptions{Expanded: ExpandAll(g)})
		if g.RenderDiagram() != out {
			t.Errorf("%s: RenderDiagram differs from the unlimited render", name)
		}
		// Bounds are sorted by X, so each new X opens the next column.
		right, x := 0, bounds[0].X
		for _, b := range bounds {
			if b.X != x {
				if b.X-right != 10 {
					t.Errorf("%s: column gap %d, want 10", name, b.X-right)
				}
				x = b.X
			}
			right = max(right, b.X+b.W)
		}
	}
}

func TestSelectedCardHasNoGutterBar(t *testing.T) {
	for _, theme := range []string{style.Active.Name, "mono"} {
		t.Run(theme, func(t *testing.T) {
			prev := style.Active.Name
			t.Cleanup(func() { style.SetTheme(prev) })
			if !style.SetTheme(theme) {
				t.Fatalf("no theme %q", theme)
			}
			g := ParseModel(githubModel())
			plain := ansi.Strip(g.RenderDiagramWith(DiagramOptions{}))
			selected, bounds := g.RenderDiagramLayout(DiagramOptions{Selected: "repo"})
			sel := ansi.Strip(selected)
			if theme != "mono" {
				if strings.Contains(sel, "┃") {
					t.Errorf("selected card still has a bar:\n%s", sel)
				}
				return
			}
			// Without colour the frame itself must say which card is selected.
			for _, r := range []string{"┏", "┓", "┗", "┛", "━", "┃"} {
				if !strings.Contains(sel, r) || strings.Contains(plain, r) {
					t.Errorf("heavy frame glyph %s must mark the selected card only:\n%s", r, sel)
				}
			}
			for _, bd := range bounds {
				corner := ansi.Cut(strings.Split(sel, "\n")[bd.Y], bd.X, bd.X+1)
				if want := map[bool]string{true: "┏", false: "╭"}[bd.Type == "repo"]; corner != want {
					t.Errorf("%s corner = %q, want %q", bd.Type, corner, want)
				}
			}
		})
	}
}
