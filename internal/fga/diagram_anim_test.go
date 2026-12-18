package fga

import (
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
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
	still := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Expanded: ExpandAll(g), Anim: &DiagramAnim{Reveal: 1}}))
	if still != got {
		t.Fatal("a settled animation frame must match the static render: edges are not animated")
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
