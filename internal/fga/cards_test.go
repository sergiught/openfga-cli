package fga

import (
	"image/color"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
)

// nestedModel has a relation that takes its own type and one that does not.
func nestedModel() *openfga.AuthorizationModel {
	return &openfga.AuthorizationModel{SchemaVersion: "1.1", TypeDefinitions: []openfga.TypeDefinition{
		{Type: "user"},
		{Type: "group", Relations: map[string]openfga.Userset{"member": openfga.This(), "owner": openfga.This()},
			Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"member": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user"), {Type: "group", Relation: "member"}}},
				"owner":  {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}},
			}}},
	}}
}

func TestCardsShowNoRelationCount(t *testing.T) {
	g := ParseModel(nestedModel())
	for _, expanded := range []map[string]bool{nil, ExpandAll(g)} {
		out := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Expanded: expanded}))
		for line := range strings.SplitSeq(out, "\n") {
			if strings.Contains(line, "│ group ") && strings.Contains(line, "2") {
				t.Errorf("the card's name row still counts its relations: %q", line)
			}
		}
	}
}

func TestSelfReferenceHasAMark(t *testing.T) {
	g := ParseModel(nestedModel())
	for _, expanded := range []map[string]bool{nil, ExpandAll(g)} {
		out := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Expanded: expanded}))
		if !strings.Contains(out, "member ↻") || strings.Contains(out, "owner ↻") {
			t.Errorf("expanded=%v: only member takes its own type:\n%s", expanded != nil, out)
		}
		if !strings.Contains(out, "↻ takes its own type") {
			t.Errorf("expanded=%v: the mark has no legend:\n%s", expanded != nil, out)
		}
	}
}

// The card's mark comes from the very numbers the cost view shows.
func TestCardCostIsTheCostViewsNumber(t *testing.T) {
	for _, m := range []*openfga.AuthorizationModel{weightModel(), nestedModel(), chainModel()} {
		g := ParseModel(m)
		for _, n := range buildWeightedGraph(m).nodes {
			if n.kind != wgRelation {
				continue
			}
			want := 1
			shown := formatWeights(n.weights)
			for part := range strings.SplitSeq(shown, ", ") {
				_, v, _ := strings.Cut(part, ": ")
				if v == "∞" {
					want = weightRecursive
					break
				}
				if i, err := strconv.Atoi(v); err == nil {
					want = max(want, i)
				}
			}
			typ, rel, _ := strings.Cut(n.id, "#")
			if got := findRel(t, g, typ, rel).Weight; got != want {
				t.Errorf("%s: card weighs %d, cost view shows %q", n.id, got, shown)
			}
		}
	}
}

// chainModel nests usersets four lookups deep.
func chainModel() *openfga.AuthorizationModel {
	m := &openfga.AuthorizationModel{SchemaVersion: "1.1", TypeDefinitions: []openfga.TypeDefinition{{Type: "user"}}}
	prev := openfga.DirectType("user")
	for _, name := range []string{"a", "b", "c", "d"} {
		m.TypeDefinitions = append(m.TypeDefinitions, openfga.TypeDefinition{Type: name,
			Relations: map[string]openfga.Userset{"member": openfga.This()},
			Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"member": {DirectlyRelatedUserTypes: []openfga.RelationReference{prev}},
			}}})
		prev = openfga.RelationReference{Type: name, Relation: "member"}
	}
	return m
}

func TestCostLegendSaysWhatTheNumberCounts(t *testing.T) {
	g := ParseModel(nestedModel())
	out := ansi.Strip(g.RenderWeightedDiagram())
	const note = "The number is how many lookups deep a check goes. ∞ grows with your data; normal for nested groups."
	if !strings.Contains(out, note) {
		t.Errorf("no note in the cost view:\n%s", out)
	}
	cards := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Expanded: ExpandAll(g)}))
	if !strings.Contains(cards, "∞ grows with your data") {
		t.Errorf("the cards name ∞ otherwise:\n%s", cards)
	}
	for _, s := range []string{out, cards, ansi.Strip(g.Render())} {
		if strings.Contains(s, "unbounded") || strings.Contains(s, "recursive") {
			t.Errorf("a second name for ∞:\n%s", s)
		}
	}
}

func TestCostLinesDifferWithoutColour(t *testing.T) {
	m := &openfga.AuthorizationModel{SchemaVersion: "1.1", TypeDefinitions: []openfga.TypeDefinition{
		{Type: "user"},
		{Type: "folder", Relations: map[string]openfga.Userset{"viewer": openfga.This()},
			Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"viewer": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}},
			}}},
		{Type: "doc", Relations: map[string]openfga.Userset{
			"parent": openfga.This(), "owner": openfga.This(),
			"viewer": openfga.Union(openfga.This(), openfga.ComputedUserset("owner"), openfga.TupleTo("parent", "viewer")),
		}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
			"parent": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("folder")}},
			"owner":  {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}},
			"viewer": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}},
		}}},
	}}
	out := ansi.Strip(ParseModel(m).RenderWeightedDiagram())
	header, body, _ := strings.Cut(out, "\n\n")
	for _, c := range []struct{ name, glyph, upright string }{{"assigned", "─", "│"}, {"implied", "┄", "┆"}, {"inherited", "━", "┃"}, {"part of a rule", "═", "║"}} {
		if !strings.Contains(header, c.glyph+" "+c.name) {
			t.Errorf("legend lacks %s %s: %q", c.glyph, c.name, header)
		}
		if !strings.ContainsAny(body, c.glyph+c.upright) {
			t.Errorf("no %s line (%s) drawn:\n%s", c.name, c.glyph, body)
		}
	}
}

// Under mono the three node entries are one dot each and tell nothing apart.
func TestCostLegendDropsNodeDotsUnderMono(t *testing.T) {
	withTheme(t, "mono", false)
	out := ansi.Strip(ParseModel(nestedModel()).RenderWeightedDiagram())
	if strings.Contains(out, "● ") {
		t.Errorf("dots that only colour tells apart:\n%s", out)
	}
}

func withTheme(t *testing.T, name string, light bool) {
	t.Helper()
	was, wasLight := style.Active.Name, style.IsLight()
	style.SetLight(light)
	style.SetTheme(name)
	t.Cleanup(func() { style.SetLight(wasLight); style.SetTheme(was) })
}

func ratio(a, b color.Color) float64 {
	lum := func(c color.Color) float64 {
		r, g, bl, _ := c.RGBA()
		lin := func(v uint32) float64 {
			s := float64(v) / 65535
			if s <= 0.03928 {
				return s / 12.92
			}
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(bl)
	}
	la, lb := lum(a), lum(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

func TestEdgesShowInEveryLightTheme(t *testing.T) {
	for _, name := range theme.Names() {
		if name == "mono" {
			continue
		}
		withTheme(t, name, true)
		lines := map[string]color.Color{"diagram": edgeColor()}
		for _, k := range []string{"direct", "rewrite", "ttu", "logical"} {
			lines[k] = wgEdgeColor(k)
		}
		for k, c := range lines {
			if got := ratio(c, style.BgBase); got < 3 {
				t.Errorf("%s: the %s line is %.2f:1", name, k, got)
			}
		}
	}
}
