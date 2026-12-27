package fga

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/style"
)

// RenderDiagram is the diagram with every type expanded.
func (g Graph) RenderDiagram() string {
	return g.RenderDiagramWith(DiagramOptions{Expanded: ExpandAll(g)})
}

func githubModel() *openfga.AuthorizationModel {
	direct := func(types ...string) openfga.RelationMetadata {
		refs := make([]openfga.RelationReference, len(types))
		for i, t := range types {
			refs[i] = openfga.DirectType(t)
		}
		return openfga.RelationMetadata{DirectlyRelatedUserTypes: refs}
	}
	return &openfga.AuthorizationModel{
		SchemaVersion: "1.1",
		TypeDefinitions: []openfga.TypeDefinition{
			{Type: "user"},
			{Type: "organization", Relations: map[string]openfga.Userset{
				"member": openfga.This(),
			}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"member": direct("user"),
			}}},
			{Type: "repo", Relations: map[string]openfga.Userset{
				"owner": openfga.This(),
				"admin": openfga.Union(openfga.This(), openfga.TupleTo("owner", "member")),
			}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"owner": direct("organization"),
				"admin": direct("user"),
			}}},
		},
	}
}

func TestParseModelInterTypeEdges(t *testing.T) {
	g := ParseModel(githubModel())

	want := map[string]bool{
		"organization|direct|user": true, // organization#member: [user]
		"repo|direct|user":         true, // repo#admin: [user]
		"repo|direct|organization": true, // repo#owner: [organization]
		"repo|ttu|organization":    true, // repo#admin: member from owner -> organization
	}
	got := map[string]bool{}
	for _, e := range g.Edges {
		got[e.From+"|"+e.Kind+"|"+e.To] = true
		if e.From == e.To {
			t.Errorf("unexpected self-edge on %q", e.From)
		}
	}
	for k := range want {
		if !got[k] {
			t.Errorf("missing edge %q; got %v", k, got)
		}
	}
}

func TestRenderDiagramShowsTypesAndEdges(t *testing.T) {
	g := ParseModel(githubModel())
	out := ansi.Strip(g.RenderDiagram())

	for _, typ := range []string{"user", "organization", "repo"} {
		if !strings.Contains(out, typ) {
			t.Errorf("diagram missing type %q", typ)
		}
	}
	if !strings.ContainsRune(out, '╭') {
		t.Error("diagram should draw rounded node cards")
	}
	if !strings.ContainsRune(out, '▶') {
		t.Error("diagram should draw directed edges")
	}
}

func TestRenderDiagramEmpty(t *testing.T) {
	g := Graph{}
	if got := g.RenderDiagram(); !strings.Contains(got, "no authorization model") {
		t.Errorf("empty diagram = %q", got)
	}
}

func TestRenderDiagramHeat(t *testing.T) {
	g := ParseModel(weightModel())
	out := ansi.Strip(g.RenderDiagram())

	for _, want := range []string{"cheap", "moderate", "costly", "grows with your data"} {
		if !strings.Contains(out, want) {
			t.Errorf("diagram missing heat legend %q", want)
		}
	}
	if !strings.ContainsRune(out, '∞') {
		t.Error("diagram should show ∞ for recursive relations")
	}
}

// cardAt finds the card called name in out: its name stands on the row under
// its top border, two columns in. It returns the "╭" cell.
func cardAt(t *testing.T, out, name string) (x, y int) {
	t.Helper()
	all := strings.Split(out, "\n")
	for i, l := range all[:len(all)-1] {
		r, next := []rune(l), []rune(all[i+1])
		for x := range r {
			if r[x] == '╭' && x+2 < len(next) && strings.HasPrefix(string(next[x+2:]), strings.TrimSpace(name)+" ") {
				return x, i
			}
		}
	}
	t.Fatalf("card %q not found in:\n%s", name, out)
	return 0, 0
}

// cardLines returns the stripped rows of the card called name, from its top
// border through its bottom one, cropped to the card's own columns so
// neighbouring cards and edges do not leak in. top is the index of the first.
func cardLines(t *testing.T, out, name string) (lines []string, top int) {
	t.Helper()
	x, top := cardAt(t, out, name)
	all := strings.Split(out, "\n")
	end := x + slices.Index([]rune(all[top])[x:], '╮')
	for _, l := range all[top:] {
		r := []rune(l)
		lines = append(lines, string(r[x:min(end+1, len(r))]))
		if r[x] == '╰' {
			break
		}
	}
	return lines, top
}

func TestRenderDiagramWithCompactRowsKeepNames(t *testing.T) {
	g := ParseModel(githubModel())
	out := ansi.Strip(g.RenderDiagramWith(DiagramOptions{}))
	for _, name := range []string{"member", "owner", "admin"} {
		if !strings.Contains(out, name) {
			t.Errorf("compact diagram missing relation %q", name)
		}
	}
	if strings.Contains(out, "←user") || strings.Contains(out, "from owner") {
		t.Errorf("compact diagram must not show resolution detail:\n%s", out)
	}
}

func TestRenderDiagramWithAllExpandedEqualsRenderDiagram(t *testing.T) {
	g := ParseModel(githubModel())
	if a, b := g.RenderDiagram(), g.RenderDiagramWith(DiagramOptions{Expanded: ExpandAll(g)}); a != b {
		t.Errorf("all-expanded render differs from RenderDiagram")
	}
}

// cellStyle is the escape sequence that styles the cell at (x, y) of out.
func cellStyle(out string, x, y int) string {
	cell := ansi.Cut(strings.Split(out, "\n")[y], x, x+1)
	before, _, _ := strings.Cut(cell, ansi.Strip(cell))
	return before[max(0, strings.LastIndex(before, "\x1b[")):]
}

// fgCode and bgCode are what sets the colour c, without the escape around it.
func fgCode(c color.Color) string {
	return strings.TrimSuffix(strings.TrimPrefix(lipgloss.NewStyle().Foreground(c).Render("x"), "\x1b["), "mx\x1b[m")
}

func bgCode(c color.Color) string {
	return strings.TrimSuffix(strings.TrimPrefix(lipgloss.NewStyle().Background(c).Render("x"), "\x1b["), "mx\x1b[m")
}

func TestSelectedCardBorderUsesAccent(t *testing.T) {
	g := ParseModel(githubModel())
	plain := g.RenderDiagramWith(DiagramOptions{})
	sel := g.RenderDiagramWith(DiagramOptions{Selected: "repo"})
	if plain == sel {
		t.Fatal("selecting repo must change the render")
	}
	if ansi.Strip(plain) != ansi.Strip(sel) {
		t.Fatal("selection must only change colors, not glyphs")
	}
	x, y := cardAt(t, ansi.Strip(sel), "repo")
	accent := fgCode(style.Primary)
	if got := cellStyle(plain, x, y); strings.Contains(got, accent) {
		t.Errorf("the corner of a card that is not selected has the accent colour: %q", got)
	}
	if got := cellStyle(sel, x, y); !strings.Contains(got, accent) {
		t.Errorf("selected corner is not in the accent colour: %q", got)
	}
}

func TestRenderDiagramWithMixedForms(t *testing.T) {
	g := ParseModel(githubModel())
	out := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Expanded: map[string]bool{"repo": true}}))
	if !strings.Contains(out, "from owner") {
		t.Error("expanded repo should show ttu detail")
	}
	card, _ := cardLines(t, out, "organization")
	found := false
	for _, l := range card {
		if strings.Contains(l, "member") {
			found = true
			if strings.Contains(l, "←") {
				t.Errorf("compact organization member row carries detail: %q", l)
			}
		}
	}
	if !found {
		t.Error("organization member row not found")
	}
}

func TestCompactCardAtLeastTitleWide(t *testing.T) {
	g := ParseModel(&openfga.AuthorizationModel{
		SchemaVersion: "1.1",
		TypeDefinitions: []openfga.TypeDefinition{{
			Type:      "a_very_long_type_name",
			Relations: map[string]openfga.Userset{"r": openfga.This()},
			Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"r": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("a_very_long_type_name")}},
			}},
		}},
	})
	card, _ := cardLines(t, ansi.Strip(g.RenderDiagramWith(DiagramOptions{})), "a_very_long_type_name")
	if w := len([]rune(card[0])); w != len("a_very_long_type_name")+cardChrome+len(" 1 ") {
		t.Errorf("card width %d, want %d", w, len("a_very_long_type_name")+cardChrome+len(" 1 "))
	}
}

func TestRenderDiagramWithWrapsTallCards(t *testing.T) {
	g := ParseModel(largeModel(t))
	out := ansi.Strip(g.RenderDiagramWith(DiagramOptions{ViewportHeight: 20}))
	lines := strings.Split(out, "\n")
	if len(lines) > 3+2*margin+2*20+vgap {
		t.Errorf("wrapped canvas too tall: %d lines", len(lines))
	}
	card, _ := cardLines(t, out, "res0 ")
	if len(card) > 20 {
		t.Errorf("wrapped res0 card is %d lines tall, want <= 20", len(card))
	}
	for r := 0; r < 25; r++ {
		if !strings.Contains(out, fmt.Sprintf("rel%d", r)) {
			t.Errorf("missing rel%d", r)
		}
	}
}

// Guards against pathological blowups only; BenchmarkRenderDiagramWithLargeModel
// is where real numbers live.
func TestRenderDiagramWithLargeModelIsFast(t *testing.T) {
	g := ParseModel(largeModel(t))
	start := time.Now()
	g.RenderDiagramWith(DiagramOptions{ViewportHeight: 40})
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("compact render took %v", d)
	}
	start = time.Now()
	g.RenderDiagram()
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("expanded render took %v", d)
	}
}

// Guards the router against search blowups on a model whose stacked cards
// leave edges only narrow detours (it once took 14s per render).
func TestRenderDiagramWithStressModelIsFast(t *testing.T) {
	g := ParseModel(stressModel(t))
	start := time.Now()
	g.RenderDiagramWith(DiagramOptions{ViewportHeight: 40})
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("compact render took %v", d)
	}
}

func TestRenderDiagramCachedMatchesUncached(t *testing.T) {
	g := ParseModel(stackedModel(t))
	cache := &DiagramCache{}
	steps := []DiagramOptions{
		{Selected: "document"},
		{Selected: "folder"}, // selection only: served from the cache
		{Selected: "folder", Expanded: map[string]bool{"sheet": true}},
		{Selected: "sheet", Expanded: map[string]bool{"sheet": true}},
		{Selected: "sheet", Expanded: map[string]bool{"sheet": true}, ViewportHeight: 12},
	}
	for i, opts := range steps {
		got, gotBounds := g.RenderDiagramCached(cache, opts)
		want, wantBounds := g.RenderDiagramLayout(opts)
		if got != want {
			t.Errorf("step %d: cached render differs from uncached", i)
		}
		if fmt.Sprint(gotBounds) != fmt.Sprint(wantBounds) {
			t.Errorf("step %d: bounds = %v, want %v", i, gotBounds, wantBounds)
		}
	}

	// A different graph, even one with as many types, must not reuse the
	// layout cached for this one.
	other := ParseModel(stackedModel(t))
	other.Types[0].Name = "account"
	last := steps[len(steps)-1]
	got, _ := other.RenderDiagramCached(cache, last)
	if want, _ := other.RenderDiagramLayout(last); got != want {
		t.Error("cache reused across graphs")
	}
}

func TestFocusEdgesDrawsOnlySelectedCardsEdges(t *testing.T) {
	g := ParseModel(stackedModel(t))
	all, allBounds := g.RenderDiagramLayout(DiagramOptions{Selected: "user"})
	focus, focusBounds := g.RenderDiagramLayout(DiagramOptions{Selected: "user", FocusEdges: true})

	if fmt.Sprint(allBounds) != fmt.Sprint(focusBounds) {
		t.Errorf("focusing moved cards:\n all   %v\n focus %v", allBounds, focusBounds)
	}
	arrows := func(s string) int { return strings.Count(ansi.Strip(s), "▶") }
	want := 0
	for _, e := range g.Edges {
		if e.To == "user" || e.From == "user" {
			want++
		}
	}
	if want == 0 {
		t.Fatal("fixture has no edges touching user")
	}
	if got := arrows(focus); got == 0 || got >= arrows(all) {
		t.Errorf("focused render has %d arrowheads, full render %d; want some, but fewer", got, arrows(all))
	}
	if !strings.Contains(ansi.Strip(focus), "lines of user only") {
		t.Error("header should say only user's lines are drawn")
	}

	// Without a selection there is nothing to focus on: draw everything.
	none, _ := g.RenderDiagramLayout(DiagramOptions{FocusEdges: true})
	if arrows(none) != arrows(all) {
		t.Errorf("FocusEdges with no selection drew %d arrowheads, want all %d", arrows(none), arrows(all))
	}
}

func TestDiagramCacheTracksFocusedSelection(t *testing.T) {
	g := ParseModel(stackedModel(t))
	cache := &DiagramCache{}
	for i, opts := range []DiagramOptions{
		{Selected: "folder", FocusEdges: true},
		{Selected: "sheet", Expanded: map[string]bool{"sheet": true}, ViewportHeight: 12},
		{Selected: "user", FocusEdges: true}, // new focus: must re-route
		{Selected: "user"},                   // focus off: must re-route
		{Selected: "sheet"},                  // selection only: cached
	} {
		got, _ := g.RenderDiagramCached(cache, opts)
		if want, _ := g.RenderDiagramLayout(opts); got != want {
			t.Errorf("step %d: cached render differs from uncached", i)
		}
	}
}

func BenchmarkRenderDiagramWithLargeModel(b *testing.B) {
	g := ParseModel(largeModel(b))
	b.Run("compact", func(b *testing.B) {
		for range b.N {
			g.RenderDiagramWith(DiagramOptions{ViewportHeight: 40})
		}
	})
	b.Run("expanded", func(b *testing.B) {
		for range b.N {
			g.RenderDiagram()
		}
	})
	b.Run("stress", func(b *testing.B) {
		s := ParseModel(stressModel(b))
		for range b.N {
			s.RenderDiagramWith(DiagramOptions{ViewportHeight: 40})
		}
	})
}

// rowOf returns the line index (in the stripped render) of the named relation
// inside the named card.
func rowOf(t *testing.T, out, card, relation string) int {
	t.Helper()
	lines, top := cardLines(t, out, card)
	for i := 1; i < len(lines); i++ {
		if i >= firstRow && strings.Contains(lines[i], relation) && !strings.Contains(lines[i], "╰") {
			return top + i
		}
	}
	t.Fatalf("relation %q not found in card %q", relation, card)
	return -1
}

// cardLeft returns the rune column of the card's left border.
func cardLeft(t *testing.T, out, card string) int {
	t.Helper()
	x, _ := cardAt(t, out, card)
	return x
}

// cardRight returns the rune column of the card's right border.
func cardRight(t *testing.T, out, card string) int {
	t.Helper()
	lines, _ := cardLines(t, out, card)
	return cardLeft(t, out, card) + len([]rune(lines[0])) - 1
}

func runeAt(lines []string, y, x int) rune {
	r := []rune(lines[y])
	if x >= len(r) {
		return 0
	}
	return r[x]
}

func portModel() *openfga.AuthorizationModel {
	return &openfga.AuthorizationModel{
		SchemaVersion: "1.1",
		TypeDefinitions: []openfga.TypeDefinition{
			{Type: "user"},
			{Type: "group", Relations: map[string]openfga.Userset{"member": openfga.This()},
				Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
					"member": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}},
				}}},
			{Type: "doc", Relations: map[string]openfga.Userset{"viewer": openfga.This()},
				Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
					"viewer": {DirectlyRelatedUserTypes: []openfga.RelationReference{
						openfga.DirectType("user"), {Type: "group", Relation: "member"},
					}},
				}}},
		},
	}
}

// The lines run from the users: one leaves the row of the relation whose
// holders are meant and its head is at the row of the relation they are
// assigned to.
func TestLinesRunFromTheAssignedToTheRelation(t *testing.T) {
	g := ParseModel(portModel())
	out := ansi.Strip(g.RenderDiagram())
	lines := strings.Split(out, "\n")
	if u, gr, d := cardLeft(t, out, "user"), cardLeft(t, out, "group"), cardLeft(t, out, "doc"); u >= gr || gr >= d {
		t.Errorf("columns user %d, group %d, doc %d: want the users first and what is given to them last", u, gr, d)
	}
	if r := runeAt(lines, rowOf(t, out, "group", "member"), cardRight(t, out, "group")+1); r != '─' {
		t.Errorf("a line should leave the member row of group, got %q", r)
	}
	if r := runeAt(lines, rowOf(t, out, "doc", "viewer"), cardLeft(t, out, "doc")-1); r != '▶' {
		t.Errorf("a line should end at the viewer row of doc, got %q", r)
	}
}

func TestLeafLinesLeaveTheFirstRow(t *testing.T) {
	g := ParseModel(portModel())
	out := ansi.Strip(g.RenderDiagram())
	lines := strings.Split(out, "\n")
	x := cardRight(t, out, "user") + 1
	ul, top := cardLines(t, out, "user")
	for y := top; y < top+len(ul); y++ {
		want := ' '
		if y == top+firstRow {
			want = '─'
		}
		if r := runeAt(lines, y, x); r != want {
			t.Errorf("right of user's row %d: %q, want %q", y-top, r, want)
		}
	}
}

func ttuModel() *openfga.AuthorizationModel {
	return &openfga.AuthorizationModel{
		SchemaVersion: "1.1",
		TypeDefinitions: []openfga.TypeDefinition{
			{Type: "user"},
			{Type: "folder", Relations: map[string]openfga.Userset{"viewer": openfga.This()},
				Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
					"viewer": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}},
				}}},
			{Type: "doc", Relations: map[string]openfga.Userset{
				"parent": openfga.This(),
				"viewer": openfga.TupleTo("parent", "viewer"),
			}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				"parent": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("folder")}},
			}}},
		},
	}
}

func TestATupleToUsersetIsOneLineIntoItsTupleset(t *testing.T) {
	g := ParseModel(ttuModel())
	colored := g.RenderDiagram()
	plain := ansi.Strip(colored)
	lines := strings.Split(plain, "\n")

	x := cardLeft(t, plain, "doc") - 1
	dl, top := cardLines(t, plain, "doc")
	var heads []int
	for y := top; y < top+len(dl); y++ {
		if runeAt(lines, y, x) == '▶' {
			heads = append(heads, y)
		}
	}
	if len(heads) != 1 || heads[0] != rowOf(t, plain, "doc", "parent") {
		t.Fatalf("want exactly one arrowhead, at the parent row, got %v", heads)
	}

	x = cardRight(t, plain, "folder") + 1
	fl, top := cardLines(t, plain, "folder")
	for y := top; y < top+len(fl); y++ {
		if r := runeAt(lines, y, x); (r == '─') != (y == top+firstRow) {
			t.Errorf("right of folder's row %d: %q; one line leaves the card, from its first row", y-top, r)
		}
	}

	// Every line has the one colour, whatever kind of edge it is.
	for what, x := range map[string]int{"head": cardLeft(t, plain, "doc") - 1, "start": cardRight(t, plain, "folder") + 1} {
		if got := cellStyle(colored, x, heads[0]); !strings.Contains(got, fgCode(edgeColor())) {
			t.Errorf("the %s of the line has the style %q, want the lines' colour", what, got)
		}
	}
}

func TestMissingViaFallsBackToTheFirstRow(t *testing.T) {
	g := Graph{
		Types: []TypeNode{
			{Name: "a", Relations: []Relation{{Name: "x"}}},
			{Name: "b", Relations: []Relation{{Name: "y"}}},
		},
		Edges: []DiagramEdge{{From: "a", To: "b", Kind: "ttu", Via: "nope"}},
	}
	out := ansi.Strip(g.RenderDiagram())
	_, top := cardLines(t, out, "a")
	if r := runeAt(strings.Split(out, "\n"), top+firstRow, cardLeft(t, out, "a")-1); r != '▶' {
		t.Errorf("the line should end at a's first row, got %q", r)
	}
}

func TestUsersetAndTypeLinesLeaveSeparately(t *testing.T) {
	m := portModel()
	m.TypeDefinitions[1].Relations["admin"] = openfga.This()
	m.TypeDefinitions[1].Metadata.Relations["admin"] = m.TypeDefinitions[1].Metadata.Relations["member"]
	m.TypeDefinitions[2].Metadata.Relations["viewer"] = openfga.RelationMetadata{
		DirectlyRelatedUserTypes: []openfga.RelationReference{
			openfga.DirectType("group"), {Type: "group", Relation: "member"},
		},
	}
	out := ansi.Strip(ParseModel(m).RenderDiagram())
	lines := strings.Split(out, "\n")
	x := cardRight(t, out, "group") + 1
	_, top := cardLines(t, out, "group")
	if r := runeAt(lines, top+firstRow, x); r != '─' {
		t.Errorf("the type's own line should leave the first row, got %q", r)
	}
	member := rowOf(t, out, "group", "member")
	if member == top+firstRow {
		t.Fatal("member must not be the first row")
	}
	if r := runeAt(lines, member, x); r != '─' {
		t.Errorf("the userset's line should leave the member row, got %q", r)
	}
}

func TestRenderDiagramLayoutBoundsEncloseTitles(t *testing.T) {
	g := ParseModel(githubModel())
	out, bounds := g.RenderDiagramLayout(DiagramOptions{})
	lines := strings.Split(ansi.Strip(out), "\n")
	if len(bounds) != len(g.Types) {
		t.Fatalf("want %d bounds, got %d", len(g.Types), len(bounds))
	}
	for _, b := range bounds {
		title := string([]rune(lines[b.Y+1])[b.X : b.X+b.W])
		if !strings.Contains(title, b.Type) {
			t.Errorf("bounds for %s do not enclose its title: %q", b.Type, title)
		}
		if r := []rune(lines[b.Y])[b.X]; r != '╭' {
			t.Errorf("%s top-left is %q", b.Type, r)
		}
		if r := []rune(lines[b.Y+b.H-1])[b.X+b.W-1]; r != '╯' {
			t.Errorf("%s bottom-right is %q", b.Type, r)
		}
	}
}

func TestRenderDiagramLayoutOrder(t *testing.T) {
	g := ParseModel(githubModel())
	_, bounds := g.RenderDiagramLayout(DiagramOptions{})
	for i := 1; i < len(bounds); i++ {
		p, c := bounds[i-1], bounds[i]
		if p.X > c.X || (p.X == c.X && p.Y > c.Y) {
			t.Errorf("bounds out of order: %+v before %+v", p, c)
		}
	}
}

// The compact cards carry no marks, so there is nothing to explain; one
// expanded card with relations is enough for the legend.
func TestLegendOnlyWhereThereAreMarks(t *testing.T) {
	g := ParseModel(githubModel())
	for name, tc := range map[string]struct {
		opts DiagramOptions
		want bool
	}{
		"compact":           {DiagramOptions{Selected: "repo"}, false},
		"expanded":          {DiagramOptions{Expanded: map[string]bool{"repo": true}}, true},
		"no relations":      {DiagramOptions{Expanded: map[string]bool{"user": true}}, false},
		"folded":            {DiagramOptions{Expanded: map[string]bool{"repo": false}}, false},
		"all cards at once": {DiagramOptions{Expanded: ExpandAll(g)}, true},
	} {
		if got := strings.Contains(ansi.Strip(g.DiagramHeader(tc.opts)), "cheap"); got != tc.want {
			t.Errorf("%s: legend %v, want %v", name, got, tc.want)
		}
	}
}

func TestBothTupleRelationsGetALine(t *testing.T) {
	plain := ansi.Strip(ParseModel(twoTupleModel()).RenderDiagram())
	lines := strings.Split(plain, "\n")
	x := cardLeft(t, plain, "doc") - 1
	for _, rel := range []string{"parent", "owner_folder"} {
		if r := runeAt(lines, rowOf(t, plain, "doc", string(bucketGlyph(bucketCheap))+" "+rel), x); r != '▶' {
			t.Errorf("a line should end at the %s row, got %q", rel, r)
		}
	}
}

// lineArms returns the connection arms of a canvas glyph, treating arrowheads
// as a line continuing in their direction.
func lineArms(r rune) (int, bool) {
	switch r {
	case '▶', '◀':
		return armE | armW, true
	}
	return armsOf(r)
}

// brokenJoins lists every line glyph whose arm points at a neighbouring line
// glyph that has no matching arm: a trunk cut by a crossing, a corner painted
// over a junction, a line that stops short. It also lists every arrowhead that
// is not at a card. The cards themselves do not count: a line starts beside
// one and ends beside another.
func brokenJoins(plain string, cards []CardBounds) []string {
	var grid [][]rune
	for l := range strings.SplitSeq(plain, "\n") {
		grid = append(grid, []rune(l))
	}
	at := func(x, y int) rune {
		if y < 0 || y >= len(grid) || x < 0 || x >= len(grid[y]) {
			return ' '
		}
		return grid[y][x]
	}
	const card = '#'
	for _, b := range cards {
		for y := b.Y; y < b.Y+b.H; y++ {
			for x := b.X; x < min(b.X+b.W, len(grid[y])); x++ {
				grid[y][x] = card
			}
		}
	}
	var out []string
	for y := range grid {
		for x, r := range grid[y] {
			a, ok := lineArms(r)
			if !ok {
				continue
			}
			if r == '▶' && at(x+1, y) != card {
				out = append(out, fmt.Sprintf("(%d,%d) %q at no card", x, y, r))
			}
			check := func(arm, dx, dy, need int) {
				if a&arm == 0 {
					return
				}
				n := at(x+dx, y+dy)
				if na, ok := lineArms(n); n == card && dy == 0 || ok && na&need != 0 {
					return
				}
				out = append(out, fmt.Sprintf("(%d,%d) %q arm->%q", x, y, r, n))
			}
			check(armE, 1, 0, armW)
			check(armW, -1, 0, armE)
			check(armS, 0, 1, armN)
			check(armN, 0, -1, armS)
		}
	}
	return out
}

func TestDiagramLinesAreContinuous(t *testing.T) {
	// The line that closes the cycle runs against the others and goes around the
	// cards.
	cycle := parseDSL(t, `model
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
	for name, g := range map[string]Graph{"large": ParseModel(largeModel(t)), "stacked": ParseModel(stackedModel(t)), "cycle": cycle} {
		for _, opts := range []DiagramOptions{
			{ViewportHeight: 47},
			{ViewportHeight: 47, Expanded: ExpandAll(g)},
			{ViewportHeight: 47, Width: 60},
			{ViewportHeight: 47, Width: 180},
		} {
			out, cards := g.RenderDiagramLayout(opts)
			plain := ansi.Strip(out)
			if opts.Expanded != nil {
				legend, body, _ := strings.Cut(plain, "\n")
				plain = strings.Repeat(" ", len(legend)) + "\n" + body
			}
			if bad := brokenJoins(plain, cards); len(bad) > 0 {
				t.Errorf("%s %+v: %d cut lines, first %v", name, opts, len(bad), bad[:min(5, len(bad))])
			}
		}
	}
}

// Every line out of a card rides one trunk, in the lane right of it: the
// columns between the two hold only the lines' first steps, each fed into the
// lane, and no second trunk one cell further out takes one over (a ┤ there is
// a parallel trunk; a ┼ is just through traffic crossing a line). The column
// left of a card holds only arrowheads.
func TestLinesOutOfACardShareOneTrunk(t *testing.T) {
	const lane = hgap / 2
	large, stacked := ParseModel(largeModel(t)), ParseModel(stackedModel(t))
	for name, tc := range map[string]struct {
		g   Graph
		opt DiagramOptions
	}{
		"large/compact":    {large, DiagramOptions{ViewportHeight: 47}},
		"large/expanded":   {large, DiagramOptions{Expanded: ExpandAll(large), ViewportHeight: 47}},
		"stacked/compact":  {stacked, DiagramOptions{ViewportHeight: 47}},
		"stacked/expanded": {stacked, DiagramOptions{Expanded: ExpandAll(stacked), ViewportHeight: 47}},
	} {
		out, cards := tc.g.RenderDiagramLayout(tc.opt)
		lines := strings.Split(ansi.Strip(out), "\n")
		heads, starts := 0, 0
		for _, b := range cards {
			right := b.X + b.W - 1
			for y := b.Y; y < b.Y+b.H; y++ {
				switch r := runeAt(lines, y, b.X-1); r {
				case ' ', 0:
				case '▶':
					heads++
				default:
					t.Errorf("%s: %s row %d: %q in the arrowheads' column", name, b.Type, y, r)
				}
				first := runeAt(lines, y, right+1)
				for x := right + 1; x < right+lane; x++ {
					if r := runeAt(lines, y, x); r != first || r != ' ' && r != 0 && r != '─' {
						t.Errorf("%s: %s row %d: %q between the card and its trunk", name, b.Type, y, r)
					}
				}
				if first != '─' {
					continue
				}
				starts++
				if arms, _ := armsOf(runeAt(lines, y, right+lane)); arms&armW == 0 {
					t.Errorf("%s: %s row %d: its line does not reach the trunk", name, b.Type, y)
				}
				if arms, _ := armsOf(runeAt(lines, y, right+lane+1)); arms == armN|armS|armW {
					t.Errorf("%s: %s row %d: a second trunk outside the lane", name, b.Type, y)
				}
			}
		}
		if heads == 0 || starts == 0 {
			t.Fatalf("%s: %d arrowheads, %d lines out of a card", name, heads, starts)
		}
	}
}

// TestDiagramKeepsDirectEdgeOfNonTuplesetRelation: ParseModel folds direct
// edges to one type into one, and the diagram drops a direct edge over a
// tupleset; reader's own [folder] assignment must survive both.
func TestDiagramKeepsDirectEdgeOfNonTuplesetRelation(t *testing.T) {
	g := ParseModel(dslModel(t, `model
  schema 1.1
type user
type folder
  relations
    define viewer: [user]
type doc
  relations
    define can_view: viewer from parent
    define parent: [folder]
    define reader: [folder]
`))
	want := DiagramEdge{From: "doc", To: "folder", Kind: "direct", Via: "reader"}
	if !slices.Contains(g.diagramEdges(), want) {
		t.Fatalf("diagram edges %v lack %v", g.diagramEdges(), want)
	}
	// The CLI's JSON edges keep their one-per-target aggregation.
	if cli := (DiagramEdge{From: "doc", To: "folder", Kind: "direct", Via: "parent"}); !slices.Contains(g.Edges, cli) {
		t.Fatalf("graph edges %v changed, want %v", g.Edges, cli)
	}
}

func longRowModel() *openfga.AuthorizationModel {
	long := strings.Repeat("a_very_long_relation_name_", 4)
	return &openfga.AuthorizationModel{
		SchemaVersion: "1.1",
		TypeDefinitions: []openfga.TypeDefinition{
			{Type: "user"},
			{Type: "doc", Relations: map[string]openfga.Userset{
				long:     openfga.This(),
				"viewer": openfga.This(),
			}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
				long:     {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}},
				"viewer": {DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}},
			}}},
		},
	}
}

func TestCardRowsAreCappedWithAnEllipsis(t *testing.T) {
	g := ParseModel(longRowModel())
	out := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Expanded: map[string]bool{"doc": true}}))
	lines, _ := cardLines(t, out, "doc")
	var capped bool
	for _, ln := range lines {
		if strings.Contains(ln, "…") {
			capped = true
		}
	}
	if !capped {
		t.Fatalf("an over-long relation row must end in an ellipsis:\n%s", strings.Join(lines, "\n"))
	}
	// borders (2) + one space of padding each side (2) + 40 inner columns
	if w := len([]rune(lines[0])); w > cardMaxInner+4 {
		t.Errorf("card is %d columns wide, want at most %d", w, cardMaxInner+4)
	}
}

func TestACardIsItsNameARuleAndItsRelations(t *testing.T) {
	g := ParseModel(githubModel())
	out := ansi.Strip(g.RenderDiagramWith(DiagramOptions{}))
	for name, want := range map[string][]string{
		"repo": {
			"╭─────────╮",
			"│ repo    │",
			"│ ─────── │",
			"│ admin   │",
			"│ owner   │",
			"╰─────────╯",
		},
		"user": {
			"╭──────────────╮",
			"│ user         │",
			"│ ──────────── │",
			"│ no relations │",
			"╰──────────────╯",
		},
	} {
		if got, _ := cardLines(t, out, name); !slices.Equal(got, want) {
			t.Errorf("card %s:\n%s\nwant:\n%s", name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// A card stands on a surface of its own, border and all, and the selected one
// on a tinted one; the page around them keeps its background.
func TestACardHasASurfaceOfItsOwn(t *testing.T) {
	g := ParseModel(githubModel())
	out := g.RenderDiagramWith(DiagramOptions{Selected: "repo"})
	plain := ansi.Strip(out)
	fills := map[string]string{}
	for _, name := range []string{"organization", "repo"} {
		x, y := cardAt(t, plain, name)
		lines, _ := cardLines(t, plain, name)
		border := cellStyle(out, x, y+firstRow)
		_, fill, ok := strings.Cut(border, "48;2;")
		if !ok {
			t.Fatalf("card %s has no surface: %q", name, border)
		}
		fills[name] = strings.TrimSuffix(fill, "m")
		for _, at := range [][2]int{{x, y}, {x + 1, y + firstRow}, {x + 3, y + firstRow}, {x + 2, y + len(lines) - 1}} {
			if got := cellStyle(out, at[0], at[1]); !strings.Contains(got, "48;2;"+fills[name]) {
				t.Errorf("card %s: cell %v is off its surface: %q", name, at, got)
			}
		}
		if got := cellStyle(out, x-1, y); strings.Contains(got, "48;2;") {
			t.Errorf("the page beside card %s is painted: %q", name, got)
		}
	}
	if want := strings.TrimPrefix(bgCode(style.BgPanel), "48;2;"); fills["organization"] != want {
		t.Errorf("surface %s, want the panel colour %s", fills["organization"], want)
	}
	if fills["repo"] == fills["organization"] {
		t.Error("the selected card must stand on another surface")
	}
}

func TestDiagramHeaderLegendIsOneLine(t *testing.T) {
	g := ParseModel(githubModel())
	h := ansi.Strip(g.DiagramHeader(DiagramOptions{Expanded: ExpandAll(g)}))
	if strings.Contains(h, "\n") {
		t.Errorf("legend must be one line: %q", h)
	}
	for _, want := range []string{"schema", "assigned", "inherited"} {
		if !strings.Contains(h, want) {
			t.Errorf("legend missing %q: %q", want, h)
		}
	}
}

// Every marker the expanded relation rows use is named on the legend line.
func TestModelLegendExplainsNotation(t *testing.T) {
	g := ParseModel(githubModel())
	h := ansi.Strip(g.DiagramHeader(DiagramOptions{Expanded: ExpandAll(g)}))
	if strings.Contains(h, "\n") {
		t.Errorf("legend must be one line: %q", h)
	}
	for _, want := range []string{"← assigned", "= implied", "⇡ inherited"} {
		if !strings.Contains(h, want) {
			t.Errorf("legend missing %q: %q", want, h)
		}
	}
	if n := strings.Count(h, "inherited"); n != 1 {
		t.Errorf("one legend entry says what ⇡ is, got %d in %q", n, h)
	}
	// The pane is about 108 columns inside a 150-column terminal with the sidebar;
	// the legend must not wrap there.
	if w := ansi.StringWidth(ansi.Strip(g.DiagramHeader(DiagramOptions{Expanded: ExpandAll(g)}))); w > 108 {
		t.Errorf("legend is %d columns, want at most 108", w)
	}
}

// A wrapped legend breaks between items, never between a glyph and its label.
func TestLegendWrapsByItem(t *testing.T) {
	g := ParseModel(githubModel())
	header := g.DiagramHeader(DiagramOptions{Expanded: ExpandAll(g)})
	glyphs := map[string]bool{"◦": true, "◉": true, "●": true, "∞": true, "←": true, "=": true, "─": true, "─⇡": true}
	labels := map[string]bool{"cheap": true, "moderate": true, "costly": true, "recursive": true,
		"assigned": true, "implied": true, "direct": true, "inherited": true}
	for w := 40; w <= 100; w++ {
		out := WrapLegend(header, w)
		if strings.ContainsRune(out, '\u00a0') {
			t.Fatalf("w=%d: a non-breaking space leaked", w)
		}
		for _, l := range strings.Split(ansi.Strip(out), "\n") {
			f := strings.Fields(l)
			if len(f) == 0 {
				continue
			}
			if glyphs[f[len(f)-1]] {
				t.Fatalf("w=%d: line ends with a glyph, label on the next: %q", w, l)
			}
			if labels[f[0]] {
				t.Fatalf("w=%d: line starts with a label, glyph on the previous: %q", w, l)
			}
		}
	}
}

// Rows is how far down the settled diagram draws, so a caller need not render
// it again to lay out what goes under it.
func TestDiagramCacheRows(t *testing.T) {
	g := ParseModel(stackedModel(t))
	for _, opts := range []DiagramOptions{
		{},
		{Expanded: ExpandAll(g), Selected: "document"},
		{Selected: "folder", FocusEdges: true},
		{Selected: "sheet", Expanded: map[string]bool{"sheet": true}, ViewportHeight: 12},
	} {
		cache := &DiagramCache{}
		out, _ := g.RenderDiagramCached(cache, opts)
		_, body, _ := strings.Cut(out, "\n\n")
		lines := strings.Split(ansi.Strip(body), "\n")
		for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
			lines = lines[:len(lines)-1]
		}
		if got := cache.Rows(); got != len(lines) || got == 0 {
			t.Errorf("Rows() = %d, the diagram draws %d", got, len(lines))
		}
	}
}

func TestRenderWeightedCachedLaysOutOnce(t *testing.T) {
	g := ParseModel(githubModel())
	cache := &DiagramCache{}
	want := g.RenderWeightedDiagram()
	if got := g.RenderWeightedCached(cache, ""); got != want {
		t.Error("cached drawing differs")
	}
	cache.weighted.out = "kept"
	g.RenderDiagramCached(cache, DiagramOptions{})
	if got := g.RenderWeightedCached(cache, ""); got != "kept" {
		t.Error("laid out again")
	}
	if got := ParseModel(githubModel()).RenderWeightedCached(cache, ""); got != want {
		t.Error("another model got the old drawing")
	}
	if got := g.RenderWeightedCached(nil, ""); got != want {
		t.Error("nil cache")
	}
}

func TestDiagramMarkKeepsTheDrawing(t *testing.T) {
	g := ParseModel(githubModel())
	opts := DiagramOptions{Expanded: ExpandAll(g)}
	plain, bounds := g.RenderDiagramLayout(opts)
	rows := map[int]int{}
	opts.Mark = func(k int, line string) string {
		rows[k]++
		if got := ansi.StringWidth(line); got != bounds[k].W {
			t.Errorf("card %d: marked %d cells, card %d", k, got, bounds[k].W)
		}
		return line
	}
	marked, _ := g.RenderDiagramLayout(opts)
	if ansi.Strip(marked) != ansi.Strip(plain) {
		t.Error("marking changed the drawing")
	}
	for k, b := range bounds {
		if rows[k] != b.H {
			t.Errorf("%s: %d rows marked, %d drawn", b.Type, rows[k], b.H)
		}
	}
}

func TestRenderWeightedCachedFollowsTheLook(t *testing.T) {
	g := ParseModel(githubModel())
	cache := &DiagramCache{}
	was, light := style.Active, style.IsLight()
	t.Cleanup(func() {
		style.SetLight(light)
		style.Apply(was)
	})
	g.RenderWeightedCached(cache, "")
	for _, look := range []struct {
		theme string
		light bool
	}{{"mono", false}, {was.Name, false}, {was.Name, true}} {
		style.SetLight(look.light)
		if !style.SetTheme(look.theme) {
			t.Fatalf("no theme %q", look.theme)
		}
		if got := g.RenderWeightedCached(cache, ""); got != g.RenderWeightedDiagram() {
			t.Errorf("%+v: the old colours stayed", look)
		}
	}
}

// A layout begun under one theme is all of that theme, whatever the program
// shows while the rest of it runs.
func TestAPreparedLayoutKeepsItsColours(t *testing.T) {
	theme := style.Active.Name
	t.Cleanup(func() { style.SetTheme(theme) })
	g := ParseModel(githubModel())
	opts := DiagramOptions{Width: 120, ViewportHeight: 40}

	want, _ := g.RenderDiagramLayout(opts)
	wantCost := g.RenderWeightedDiagram()
	lay, cost := g.PrepareDiagram(opts), g.PrepareWeighted("")
	style.SetTheme("dracula")
	made, madeCost := lay(), cost()
	style.SetTheme(theme)

	if got, _ := g.RenderDiagramCached(made, opts); got != want {
		t.Error("the diagram mixes the colours of two themes")
	}
	if got := g.RenderWeightedCached(madeCost, ""); got != wantCost {
		t.Error("the cost view mixes the colours of two themes")
	}
}
