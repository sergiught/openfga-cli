package fga

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
)

func TestDiagramNilAnimStable(t *testing.T) {
	want, err := os.ReadFile("testdata/diagram_github_stripped.txt")
	if err != nil {
		t.Fatal(err)
	}
	g := ParseModel(githubModel())
	got := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Expanded: ExpandAll(g)}))
	if got != string(want) {
		t.Fatalf("nil-Anim output changed:\n%s\nwant:\n%s", got, want)
	}
	still := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Expanded: ExpandAll(g), Anim: &DiagramAnim{Reveal: 1, Pulses: true, Pulse: 0.4}}))
	// A pulse is a "●" head on an edge cell; every other glyph is untouched.
	gr, sr := []rune(got), []rune(still)
	if len(gr) != len(sr) {
		t.Fatalf("pulses changed the frame size: %d -> %d runes", len(gr), len(sr))
	}
	heads := 0
	for i := range gr {
		if gr[i] != sr[i] {
			if sr[i] != '●' {
				t.Fatalf("pulse changed glyph %q to %q at rune %d; only ● heads may differ", gr[i], sr[i], i)
			}
			heads++
		}
	}
	if heads == 0 {
		t.Fatal("an active pulse must draw at least one ● head")
	}
}

func TestPathsMatchShownEdges(t *testing.T) {
	g := ParseModel(githubModel())
	opts := DiagramOptions{Expanded: ExpandAll(g)}
	r := g.routeDiagram(opts)
	if len(r.paths) == 0 || len(r.paths) > len(r.shown) {
		t.Fatalf("paths = %d, shown = %d", len(r.paths), len(r.shown))
	}
	for i, p := range r.paths {
		last := p[len(p)-1]
		if !isArrowhead(r.edges.at(last[0], last[1])) {
			t.Fatalf("path %d ends on %q, want an arrow", i, r.edges.at(last[0], last[1]))
		}
	}
}

func TestPulseFrameReusesRouting(t *testing.T) {
	g := ParseModel(githubModel())
	var cache DiagramCache
	opts := DiagramOptions{Expanded: ExpandAll(g), Anim: &DiagramAnim{Reveal: 1, Pulses: true, Pulse: 0.1}}
	g.RenderDiagramCached(&cache, opts)
	first := cache.routed
	opts.Anim = &DiagramAnim{Reveal: 1, Pulses: true, Pulse: 0.6}
	g.RenderDiagramCached(&cache, opts)
	if cache.routed != first || first == nil {
		t.Fatal("pulse frame re-routed the diagram")
	}
}

func fanModel(n int) *openfga.AuthorizationModel {
	defs := []openfga.TypeDefinition{{Type: "hub"}}
	for i := 0; i < n; i++ {
		defs = append(defs, openfga.TypeDefinition{
			Type:      fmt.Sprintf("t%03d", i),
			Relations: map[string]openfga.Userset{"r": openfga.This()},
			Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"r": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("hub")}},
			}},
		})
	}
	return &openfga.AuthorizationModel{SchemaVersion: "1.1", TypeDefinitions: defs}
}

func TestPulsesOffAboveEdgeCap(t *testing.T) {
	g := ParseModel(fanModel(maxPulseEdges + 1))
	r := g.routeDiagram(DiagramOptions{Expanded: ExpandAll(g)})
	if len(r.shown) <= maxPulseEdges {
		t.Fatalf("fixture has %d shown edges, want > %d", len(r.shown), maxPulseEdges)
	}
	render := func(p float64) string {
		return g.RenderDiagramWith(DiagramOptions{Expanded: ExpandAll(g), Anim: &DiagramAnim{Reveal: 1, Pulses: true, Pulse: p}})
	}
	if render(0.1) != render(0.6) {
		t.Fatal("pulses drawn above the edge cap")
	}
	small := ParseModel(githubModel())
	sr := func(p float64) string {
		return small.RenderDiagramWith(DiagramOptions{Expanded: ExpandAll(small), Anim: &DiagramAnim{Reveal: 1, Pulses: true, Pulse: p}})
	}
	if sr(0.1) == sr(0.6) {
		t.Skip("pulse colors invisible under this theme")
	}
}

func TestRevealHidesLateCards(t *testing.T) {
	g := ParseModel(githubModel())
	_, bounds := g.RenderDiagramLayout(DiagramOptions{Expanded: ExpandAll(g)})
	out := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Expanded: ExpandAll(g), Anim: &DiagramAnim{
		Reveal: 1,
		CardReveal: func(k int) float64 {
			if k == 0 {
				return 1
			}
			return 0.1
		},
	}}))
	if !strings.Contains(out, bounds[0].Type) {
		t.Fatalf("first card %q missing:\n%s", bounds[0].Type, out)
	}
	if last := bounds[len(bounds)-1].Type; strings.Contains(out, "│ "+last) {
		t.Fatalf("last card %q still drawn:\n%s", last, out)
	}
}
