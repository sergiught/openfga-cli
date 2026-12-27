package fga

import (
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/style"
)

// wgModel is the model-visualizer default model: nested (recursive) groups, a
// folder with two terminal types, and a document whose viewer unions a direct
// grouping with a tuple-to-userset.
func wgModel() *openfga.AuthorizationModel {
	ref := func(labels ...string) openfga.RelationMetadata {
		refs := make([]openfga.RelationReference, len(labels))
		for i, l := range labels {
			if typ, rel, ok := strings.Cut(l, "#"); ok {
				refs[i] = openfga.RelationReference{Type: typ, Relation: rel}
			} else {
				refs[i] = openfga.DirectType(l)
			}
		}
		return openfga.RelationMetadata{DirectlyRelatedUserTypes: refs}
	}
	return &openfga.AuthorizationModel{
		SchemaVersion: "1.1",
		TypeDefinitions: []openfga.TypeDefinition{
			{Type: "user"},
			{Type: "employee"},
			{Type: "group", Relations: map[string]openfga.Userset{
				"member": openfga.Union(openfga.This(), openfga.TupleTo("parent", "member")),
				"parent": openfga.This(),
			}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"member": ref("user"), "parent": ref("group"),
			}}},
			{Type: "folder", Relations: map[string]openfga.Userset{
				"viewer": openfga.This(),
				"owner":  openfga.This(),
			}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"viewer": ref("user"), "owner": ref("employee"),
			}}},
			{Type: "document", Relations: map[string]openfga.Userset{
				"viewer": openfga.Union(openfga.This(), openfga.TupleTo("parent", "viewer")),
				"parent": openfga.This(),
			}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"viewer": ref("user", "group#member"), "parent": ref("folder"),
			}}},
		},
	}
}

func wgNodeByID(t *testing.T, g weightedGraph, id string) *wgNode {
	t.Helper()
	if n, ok := g.index[id]; ok {
		return n
	}
	t.Fatalf("weighted graph missing node %q", id)
	return nil
}

func TestWeightedGraphWeights(t *testing.T) {
	g := buildWeightedGraph(wgModel())
	cases := []struct {
		id, typ string
		weight  int
	}{
		{"group#parent", "group", 1},                 // direct → group object
		{"folder#viewer", "user", 1},                 // direct → user
		{"folder#owner", "employee", 1},              // direct → employee
		{"document#parent", "folder", 1},             // direct → folder
		{"group#member", "user", weightRecursive},    // member → member via parent (cycle)
		{"document#viewer", "user", weightRecursive}, // reaches the recursive group#member
	}
	for _, c := range cases {
		n := wgNodeByID(t, g, c.id)
		got, ok := n.weights[c.typ]
		if !ok {
			t.Errorf("%s: no weight for terminal type %q (weights=%v)", c.id, c.typ, n.weights)
			continue
		}
		if got != c.weight {
			t.Errorf("%s weight[%s] = %d, want %d", c.id, c.typ, got, c.weight)
		}
	}
}

func TestWeightedGraphNodeKinds(t *testing.T) {
	g := buildWeightedGraph(wgModel())
	want := map[wgKind]bool{}
	for _, n := range g.nodes {
		want[n.kind] = true
	}
	for _, k := range []wgKind{wgRelation, wgType, wgOperator, wgGrouping} {
		if !want[k] {
			t.Errorf("weighted graph produced no %v node", k)
		}
	}
	// The operator node for a union shows the operator name, not an id.
	if op, ok := g.index["op:1:group#member"]; !ok {
		t.Error("missing operator node for group#member's union")
	} else if op.display != "union" {
		t.Errorf("operator display = %q, want %q", op.display, "union")
	}
	// A terminal type node has no weights.
	if u := wgNodeByID(t, g, "user"); len(u.weights) != 0 {
		t.Errorf("terminal type user should have no weights, got %v", u.weights)
	}
}

func TestWeightedGraphEdgeKinds(t *testing.T) {
	g := buildWeightedGraph(wgModel())
	seen := map[wgEdgeKind]bool{}
	for _, e := range g.edges {
		seen[e.kind] = true
	}
	for _, k := range []wgEdgeKind{wgDirect, wgRewrite, wgTTU, wgLogical} {
		if !seen[k] {
			t.Errorf("weighted graph produced no edge of kind %v", k)
		}
	}
}

func TestWeightedGraphRender(t *testing.T) {
	out := ansi.Strip(buildWeightedGraph(wgModel()).render())
	for _, want := range []string{
		"cost view  ● relation",       // legend
		"document#viewer",             // relation node
		"union",                       // operator node
		"document#direct:viewer",      // grouping node
		string(weightIcon) + " user:", // weight row with icon
		"∞",                           // recursive weight
	} {
		if !strings.Contains(out, want) {
			t.Errorf("weighted-graph render missing %q", want)
		}
	}
}

func TestWeightedGraphRenderEmpty(t *testing.T) {
	out := buildWeightedGraph(&openfga.AuthorizationModel{SchemaVersion: "1.1"}).render()
	if strings.TrimSpace(ansi.Strip(out)) == "" {
		t.Error("empty model should render a placeholder, got blank")
	}
}

// TestWeightedGraphNoBoxCollision guards the routing invariant: no edge is ever
// painted inside a box interior. This is what keeps the boxes readable, so a
// regression in the layered router (e.g. a mishandled back-edge) must fail here.
func TestWeightedGraphNoBoxCollision(t *testing.T) {
	g := buildWeightedGraph(wgModel())
	boxes, _, edges := g.toBoxes()
	l := newLayered(boxes, edges)
	l.order()
	w, h := l.position()
	c := newCanvas(w, h)
	l.route(c, wgEdgeColor)
	for _, n := range l.real {
		for y := n.y + 1; y <= n.y+n.h-2; y++ {
			for x := n.x + 1; x <= n.x+n.w-2; x++ {
				if r := c.at(x, y); r != ' ' && r != 0 {
					t.Fatalf("edge glyph %q painted inside box %s at (%d,%d)", string(r), n.id, x, y)
				}
			}
		}
	}
}

// costGraphs is wgModel plus every sample model, weighted.
func costGraphs(t *testing.T) map[string]weightedGraph {
	t.Helper()
	files, err := filepath.Glob("../sandbox/samples/*/model.fga")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sample models: %v", err)
	}
	out := map[string]weightedGraph{"wg": buildWeightedGraph(wgModel())}
	for _, f := range files {
		dsl, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(filepath.Dir(f))] = buildWeightedGraph(dslModel(t, string(dsl)))
	}
	return out
}

// costLayout places g's cards as render does, up to the routing.
func costLayout(g weightedGraph) (*layered, *canvas) {
	boxes, _, edges := g.toBoxes()
	l := newLayered(boxes, edges)
	l.order()
	w, h := l.position()
	return l, newCanvas(w, h)
}

func TestCostCardsMatchTheModelCards(t *testing.T) {
	names := map[wgKind]color.Color{wgRelation: style.Primary, wgGrouping: style.Violet, wgType: style.Green, wgOperator: style.Muted}
	for model, g := range costGraphs(t) {
		t.Run(model, func(t *testing.T) {
			out := g.render()
			_, body, _ := strings.Cut(ansi.Strip(out), "\n\n")
			var rows [][]rune
			for _, line := range strings.Split(body, "\n") {
				rows = append(rows, []rune(line))
			}
			l, c := costLayout(g)
			_, styles, _ := g.toBoxes()
			for id, n := range l.real {
				node := g.index[id]
				top := string(rows[n.y][n.x : n.x+n.w])
				if want := "╭─ " + node.display + " ─"; !strings.HasPrefix(top, want) || !strings.HasSuffix(top, "╮") {
					t.Errorf("%s: top border %q, want the name inset", id, top)
				}
				weights := formatWeights(node.weights)
				if weights != "" {
					weights = string(weightIcon) + " " + weights
				}
				// The inside is cleared, whatever line runs behind the card.
				for y := n.y + 1; y < n.y+n.h-1; y++ {
					want := ""
					if y == n.y+1 {
						want = weights
					}
					got := strings.TrimSpace(string(rows[y][n.x+1 : n.x+n.w-1]))
					// The exclusion names the row its second line leaves from.
					if strings.HasPrefix(got, "but not") && node.display == "exclusion" {
						continue
					}
					if got != want {
						t.Errorf("%s: row %d = %q, want %q", id, y-n.y, got, want)
					}
				}
				drawWeightedBox(c, n.box, styles[id], style.Subtle, false)
				name := c.cells[n.y][n.x+3]
				if name.fg != names[node.kind] || name.bold != (node.kind != wgOperator) {
					t.Errorf("%s: name fg=%v bold=%v", id, name.fg, name.bold)
				}
				if corner := c.cells[n.y][n.x]; corner.fg != style.Subtle {
					t.Errorf("%s: border fg=%v, want subtle", id, corner.fg)
				}
				// Filled like a card of the model; the view's first is tinted.
				fill := []string{bgCode(style.BgPanel), bgCode(style.Blend(style.BgBase, style.Primary, 0.1))}
				_, coloured, _ := strings.Cut(out, "\n\n")
				for _, x := range []int{n.x, n.x + n.w - 1} {
					if got := cellStyle(coloured, x, n.y); !strings.Contains(got, fill[0]) && !strings.Contains(got, fill[1]) {
						t.Errorf("%s: corner at column %d is not filled: %q", id, x, got)
					}
				}
			}
		})
	}
}

// The legend is one line, with the note on the numbers as the second.
func TestCostLegendIsOneLine(t *testing.T) {
	for model, g := range costGraphs(t) {
		legend, note, _ := strings.Cut(g.header(), "\n")
		if strings.Contains(WrapLegend(legend, 100), "\n") {
			t.Errorf("%s: legend wraps at 100 columns: %q", model, ansi.Strip(legend))
		}
		// Narrower, it takes more rows and keeps every word.
		for _, width := range []int{98, 60, 36} {
			got := strings.Fields(ansi.Strip(WrapLegend(legend, width)))
			if !slices.Equal(got, strings.Fields(ansi.Strip(legend))) {
				t.Errorf("%s: legend at %d columns lost a word: %q", model, width, got)
			}
		}
		want := "cost view  ● relation  ● direct group  ● type  ─ assigned  ┄ implied  ━ inherited  ═ part of a rule"
		if plain := ansi.Strip(legend); plain != want {
			t.Errorf("%s: legend = %q, want %q", model, plain, want)
		}
		if ansi.Strip(note) != costNote {
			t.Errorf("%s: note = %q", model, ansi.Strip(note))
		}
	}
}

func TestCostPortsKeepOffTheName(t *testing.T) {
	for model, g := range costGraphs(t) {
		l, c := costLayout(g)
		for _, mk := range l.route(c, wgEdgeColor) {
			for id, n := range l.real {
				if mk.x >= n.x && mk.x < n.x+n.w && (mk.y == n.y || mk.y == n.y+n.h-1) {
					t.Errorf("%s: mark %q on the border of %s at row %d", model, mk.r, id, mk.y-n.y)
				}
			}
		}
	}
}

func TestCostLinesInAndOutNeverShareARow(t *testing.T) {
	for model, g := range costGraphs(t) {
		l, c := costLayout(g)
		// An exit is one port mark on a card's side; an entry is a port mark
		// plus an arrowhead beside it. More ports than arrowheads on a row with
		// an arrowhead means a line leaves where another arrives.
		marks := map[[2]int]int{}
		arrows := map[[2]int]int{}
		for _, mk := range l.route(c, wgEdgeColor) {
			switch mk.r {
			case '▸':
				arrows[[2]int{mk.x + 1, mk.y}]++
			case '◂':
				arrows[[2]int{mk.x - 1, mk.y}]++
			default:
				marks[[2]int{mk.x, mk.y}]++
			}
		}
		for at, in := range arrows {
			if marks[at] > in {
				t.Errorf("%s: a line leaves and another enters at %v", model, at)
			}
		}
	}
}
