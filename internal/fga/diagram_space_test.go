package fga

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/racetest"
)

// Choosing whose lines are drawn moves no card, however the diagram is reached.
func TestFocusingOnATypeKeepsEveryCardInPlace(t *testing.T) {
	racetest.SkipSweep(t)
	graphs := routeGraphs(t)
	graphs["stress"] = ParseModel(stressModel(t))
	for name, g := range graphs {
		for _, opts := range []DiagramOptions{{Width: 60, ViewportHeight: 20}, {Width: 138, ViewportHeight: 34}} {
			t.Run(fmt.Sprintf("%s/%d", name, opts.Width), func(t *testing.T) {
				place := func(dc *DiagramCache) (at []string) {
					for _, b := range dc.routed.boxes {
						at = append(at, fmt.Sprint(b.typ, b.x, b.y))
					}
					return append(at, fmt.Sprint(dc.routed.w, dc.routed.h, dc.Rows()))
				}
				opts.Selected = mostFedType(g)
				cache := &DiagramCache{}
				g.RenderDiagramCached(cache, opts)
				want := place(cache)

				opts.FocusEdges = true
				fresh := &DiagramCache{}
				out, _ := g.RenderDiagramCached(fresh, opts)
				require.Equal(t, want, place(fresh))
				again, _ := g.RenderDiagramCached(cache, opts)
				require.Equal(t, out, again)
				require.Equal(t, want, place(cache))
				require.Equal(t, 1, cache.Layouts(), "the cards were laid out again")
				for _, l := range cache.routed.lines {
					require.NotEmpty(t, l.path, "%s to %s is not drawn", l.from, l.to)
				}
			})
		}
	}
}

// Every type leads into every other, so lines lead into the leftmost card too,
// where there is no room beside it. Past manyLines nothing was moved to make some.
func TestNoLineIsLeftOutOfACrowdedModel(t *testing.T) {
	for _, n := range []int{9, 11, 13} {
		var b strings.Builder
		b.WriteString("model\n  schema 1.1\n")
		for i := range n {
			fmt.Fprintf(&b, "type t%02d\n  relations\n", i)
			for j := range n {
				if i != j {
					fmt.Fprintf(&b, "    define r%02d: [t%02d]\n", j, j)
				}
			}
		}
		g := parseDSL(t, b.String())
		_, lines, _ := routedFor(g, &DiagramCache{}, DiagramOptions{Width: 138, ViewportHeight: 34})
		require.Len(t, lines, n*(n-1))
		for _, l := range lines {
			require.NotEmpty(t, l.path, "%d types: %s to %s is not drawn", n, l.from, l.to)
		}
	}
}

func TestWithoutLoopsLeavesOutWhatLiesBetweenTwoVisits(t *testing.T) {
	cells := func(names string) (out [][2]int) {
		for _, r := range names {
			out = append(out, [2]int{int(r), 0})
		}
		return out
	}
	for path, want := range map[string]string{
		"": "", "abc": "abc", "abcbd": "abd", "abcad": "ad", "abcbdbe": "abe", "abcdbecf": "abecf", "abcdcbe": "abe",
	} {
		require.Equal(t, fmt.Sprint(cells(want)), fmt.Sprint(withoutLoops(cells(path))), path)
	}
}
