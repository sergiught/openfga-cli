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

func TestDiagramGapShrinksToFit(t *testing.T) {
	g := sampleGraphs(t)["github"]
	at := func(width int) int {
		return g.DiagramWidth(DiagramOptions{Expanded: ExpandAll(g), ViewportHeight: 34, Width: width})
	}
	w10 := at(0)
	if got := at(w10); got != w10 {
		t.Errorf("a diagram that fits must keep its gap: got %d, want %d", got, w10)
	}
	w8 := at(w10 - 1)
	if w8 > w10-1 {
		t.Errorf("got %d, want at most %d", w8, w10-1)
	}
	// github has columns enough that each gap step narrows it by 4 cells.
	w6 := at(1)
	if w6 >= w8 || w10-w8 != w8-w6 {
		t.Errorf("gap steps 10, 8, 6 gave widths %d, %d, %d", w10, w8, w6)
	}
	if got := at(w8 - 1); got != w6 {
		t.Errorf("below the gap-8 width: got %d, want %d", got, w6)
	}
	if got := at(118); got > 118 {
		t.Errorf("github must fit 118 cells, got %d", got)
	}
}

func TestDiagramWidthMatchesRender(t *testing.T) {
	graphs := sampleGraphs(t)
	// A type cycle makes a line detour through the margin column, right of the
	// last card.
	graphs["cycle"] = parseDSL(t, `model
  schema 1.1
type root
  relations
    define r: [a]
type a
  relations
    define r: [b]
type b
  relations
    define r: [a]
`)
	for name, g := range graphs {
		for _, expanded := range []map[string]bool{nil, ExpandAll(g)} {
			for _, width := range []int{0, 60, 118} {
				opts := DiagramOptions{Expanded: expanded, ViewportHeight: 34, Width: width}
				got, drawn := g.DiagramWidth(opts), widestLine(g.RenderDiagramWith(opts))
				if drawn > got || name == "cycle" && drawn != got {
					t.Errorf("%s expanded=%v width=%d: DiagramWidth %d, widest line %d", name, expanded != nil, width, got, drawn)
				}
			}
		}
	}
}

func TestDiagramCacheMissesOnWidth(t *testing.T) {
	g := sampleGraphs(t)["github"]
	opts := DiagramOptions{Expanded: ExpandAll(g), ViewportHeight: 34}
	cache := &DiagramCache{}
	wide, _ := g.RenderDiagramCached(cache, opts)
	opts.Width = g.DiagramWidth(opts) - 1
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
