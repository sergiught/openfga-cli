package fga

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/racetest"
	"github.com/sergiught/openfga-cli/internal/style"
)

func routeGraphs(t *testing.T) map[string]Graph {
	t.Helper()
	graphs := maps.Clone(sampleGraphs(t))
	graphs["docs"] = docsGraph(t)
	// So dense that it gets to the last pass, where lines may share cells.
	graphs["dense"] = ParseModel(fixtureModel(t, "dense_model.fga"))
	graphs["large"] = ParseModel(largeModel(t))
	graphs["stacked"] = ParseModel(stackedModel(t))
	return graphs
}

// routedFor renders g and returns its cards and lines as the render left them.
func routedFor(g Graph, cache *DiagramCache, opts DiagramOptions) (map[string]*nodeBox, []routedLine, string) {
	out, _ := g.RenderDiagramCached(cache, opts)
	lines := cache.routed.lines
	if opts.Walked != "" {
		lines = cache.routed.walkedLines(opts.Selected, opts.Walked)
	}
	return indexBoxes(cache.routed.boxes), lines, out
}

// wrongLines lists what is wrong with the way of any line.
func wrongLines(t *testing.T, g Graph, cache *DiagramCache, opts DiagramOptions) []string {
	t.Helper()
	boxes, lines, out := routedFor(g, cache, opts)
	rows := strings.Split(ansi.Strip(out), "\n")[strings.Count(cache.routed.header, "\n")+2:]

	var wrong []string
	bad := func(format string, args ...any) { wrong = append(wrong, fmt.Sprintf(format, args...)) }
	row := func(b *nodeBox, relation string) int {
		if relation == "" {
			return b.y + 1
		}
		return b.rowY[relation]
	}
	type piece struct {
		tail, head [2]int
		arms       uint8
	}
	cells := map[[2]int][]piece{}
	for _, l := range lines {
		name := l.from + "#" + l.fromRel + " to " + l.to
		src, dst := boxes[l.from], boxes[l.to]
		open := ""
		if l.to == opts.Selected {
			open = opts.Walked
		}
		from := [2]int{src.x + src.w, row(src, l.fromRel)}
		to := [2]int{dst.x - 1, row(dst, l.head(open))}
		if len(l.path) == 0 {
			bad("%s: no way", name)
			continue
		}
		if l.path[0] != from || l.path[len(l.path)-1] != to {
			bad("%s: runs %v to %v, want %v to %v", name, l.path[0], l.path[len(l.path)-1], from, to)
		}
		if to[1] >= len(rows) || runeAt(rows, to[1], to[0]) != '▶' {
			bad("%s: no arrow at %v", name, to)
		}
		seen := map[[2]int]bool{}
		for i, p := range l.path {
			if i > 0 && abs(p[0]-l.path[i-1][0])+abs(p[1]-l.path[i-1][1]) != 1 {
				bad("%s: jumps from %v to %v", name, l.path[i-1], p)
			}
			if seen[p] {
				bad("%s: passes %v twice", name, p)
			}
			seen[p] = true
			for _, b := range boxes {
				if p[1] >= b.y && p[1] < b.y+b.h && p[0] >= b.x-1 && p[0] <= b.x+b.w && p != from && p != to {
					bad("%s: %v is on or beside %s", name, p, b.typ)
				}
			}
			cells[p] = append(cells[p], piece{from, to, armsAt(l.path, i)})
		}
	}
	// Lines share a cell when they all start at one place or all end at one, or
	// else they cross there.
	together := func(ps []piece) bool {
		tail, head := true, true
		for _, p := range ps {
			tail = tail && p.tail == ps[0].tail
			head = head && p.head == ps[0].head
		}
		return tail || head
	}
	for at, ps := range cells {
		if together(ps) {
			continue
		}
		var across, down []piece
		for _, p := range ps {
			switch p.arms {
			case armE | armW:
				across = append(across, p)
			case armN | armS:
				down = append(down, p)
			}
		}
		if len(across)+len(down) != len(ps) || len(across) == 0 || len(down) == 0 || !together(across) || !together(down) {
			bad("%v: lines run into each other: %v", at, ps)
		}
	}
	return wrong
}

// mostFedType is the type most lines lead into.
func mostFedType(g Graph) string {
	into := map[string]int{}
	best := ""
	for _, l := range g.lines() {
		into[l.to]++
		if into[l.to] > into[best] {
			best = l.to
		}
	}
	return best
}

func TestLinesKeepToTheRules(t *testing.T) {
	racetest.SkipSweep(t)
	for name, g := range routeGraphs(t) {
		selected := mostFedType(g)
		for _, width := range []int{60, 100, 138, 180} {
			for _, height := range []int{20, 34} {
				t.Run(fmt.Sprintf("%s %dx%d", name, width, height), func(t *testing.T) {
					t.Parallel()
					base := DiagramOptions{Width: width, ViewportHeight: height, Selected: selected}
					all := []DiagramOptions{base}
					open := base
					open.Expanded = ExpandAll(g)
					all = append(all, open)
					for _, f := range g.Facts(selected) {
						walked := base
						walked.Plain, walked.Walked = true, f.Name
						all = append(all, walked)
					}
					// Walking from one relation to the next keeps the layout.
					cache := &DiagramCache{}
					for _, opts := range all {
						if wrong := wrongLines(t, g, cache, opts); len(wrong) > 0 {
							t.Errorf("%dx%d walked %q open %v: %d wrong, first %v", width, height, opts.Walked, opts.Expanded != nil, len(wrong), wrong[:min(4, len(wrong))])
						}
					}
				})
			}
		}
	}
}

func TestNoLineIsLeftOut(t *testing.T) {
	racetest.SkipSweep(t)
	graphs := routeGraphs(t)
	graphs["stress"] = ParseModel(stressModel(t))
	for name, g := range graphs {
		for _, opts := range []DiagramOptions{{}, {Width: 60, ViewportHeight: 20}, {Width: 138, ViewportHeight: 34, Expanded: ExpandAll(g)}} {
			t.Run(fmt.Sprintf("%s %d", name, opts.Width), func(t *testing.T) {
				t.Parallel()
				_, lines, _ := routedFor(g, &DiagramCache{}, opts)
				found := 0
				for _, l := range lines {
					if len(l.path) > 0 {
						found++
					}
				}
				if want := len(g.lines()); found != want {
					t.Errorf("%d lines drawn, want %d", found, want)
				}
			})
		}
	}
}

// arrowAt reports whether an arrow is just left of the card, on the row of the
// relation, or of the card's name for "".
func arrowAt(t *testing.T, out, card, relation string) bool {
	t.Helper()
	plain := ansi.Strip(out)
	x := cardLeft(t, plain, card+" ") - 1
	_, y := cardLines(t, plain, card+" ")
	y++
	if relation != "" {
		y = rowOf(t, plain, card+" ", " "+relation+" ")
	}
	return runeAt(strings.Split(plain, "\n"), y, x) == '▶'
}

func TestAPictureOfGithub(t *testing.T) {
	out, _ := sampleGraphs(t)["github"].RenderDiagramLayout(DiagramOptions{Width: 138, ViewportHeight: 34, Selected: "user"})
	require.True(t, arrowAt(t, out, "team", "member"), "user to team ends at member")
	require.False(t, arrowAt(t, out, "team", ""), "not at team's name")
	require.True(t, arrowAt(t, out, "organization", ""), "user to organization ends at the name")
	require.True(t, arrowAt(t, out, "repo", ""), "user to repo ends at the name")
}

func TestLinesEndAtTheWalkedRelation(t *testing.T) {
	g := sampleGraphs(t)["github"]
	cache := &DiagramCache{}
	opts := DiagramOptions{Width: 138, ViewportHeight: 34, Selected: "repo", Plain: true, Walked: "writer"}
	writer, writerBounds := g.RenderDiagramCached(cache, opts)
	routed := cache.routed
	opts.Walked = "reader"
	reader, readerBounds := g.RenderDiagramCached(cache, opts)

	require.Same(t, routed, cache.routed, "walking to another relation laid out again")
	require.Equal(t, writerBounds, readerBounds, "walking moved a card")
	require.NotEqual(t, writer, reader)
	require.True(t, arrowAt(t, reader, "repo", "reader"))
	require.False(t, arrowAt(t, writer, "repo", "reader"))
	require.True(t, arrowAt(t, writer, "repo", "writer"))
	for _, l := range cache.routed.walkedLines("repo", "reader") {
		if l.to == "repo" && slices.Contains(l.rels, "reader") {
			require.Equal(t, indexBoxes(cache.routed.boxes)["repo"].rowY["reader"], l.path[len(l.path)-1][1], "%s#%s", l.from, l.fromRel)
		}
	}
}

// styleOf is the style in force at the first cell of the text on a card's row.
func styleOf(t *testing.T, out, card, text string) string {
	t.Helper()
	plain := ansi.Strip(out)
	lines, top := cardLines(t, plain, card+" ")
	for i, l := range lines {
		if at := strings.Index(l, text); at >= 0 {
			return cellStyle(out, cardLeft(t, plain, card+" ")+len([]rune(l[:at])), top+i)
		}
	}
	t.Fatalf("%q not on %s", text, card)
	return ""
}

func TestTheWalkedRelationIsMarkedAndTheRestDimmed(t *testing.T) {
	require.True(t, style.SetTheme("aurora"))
	g := sampleGraphs(t)["github"]
	opts := DiagramOptions{Width: 138, ViewportHeight: 34, Selected: "repo", Plain: true}
	rest, _ := g.RenderDiagramLayout(opts)
	opts.Walked = "admin"
	out, _ := g.RenderDiagramLayout(opts)
	plain := ansi.Strip(out)

	row, _, _ := strings.Cut(strings.Join(strings.Split(plain, "\n")[rowOf(t, plain, "repo ", " admin"):], "\n"), "\n")
	left, right := cardLeft(t, plain, "repo "), cardRight(t, plain, "repo ")
	require.Equal(t, '▎', []rune(row)[left+1])
	y := rowOf(t, plain, "repo ", " admin")
	background := func(out string, x int) string {
		s := cellStyle(out, x, y)
		return s[strings.Index(s, "48;2;"):]
	}
	for _, x := range []int{left + 1, left + 5, right - 1} {
		require.NotEqual(t, background(rest, x), background(out, x), "column %d is not tinted", x-left)
	}

	// admin needs owner and repo_admin of organization, not repo_writer.
	require.False(t, g.Path("repo", "admin")["organization#repo_writer"])
	require.Equal(t, styleOf(t, rest, "organization", "repo_admin"), styleOf(t, out, "organization", "repo_admin"))
	require.NotEqual(t, styleOf(t, rest, "organization", "repo_writer"), styleOf(t, out, "organization", "repo_writer"))
}

func TestACardOffThePathHasItsNameDimmed(t *testing.T) {
	require.True(t, style.SetTheme("aurora"))
	g := sampleGraphs(t)["github"]
	// team's maintainer is nothing but a tuple of users: no organization.
	opts := DiagramOptions{Width: 138, ViewportHeight: 34, Selected: "team", Plain: true}
	rest, _ := g.RenderDiagramLayout(opts)
	opts.Walked = "member"
	out, _ := g.RenderDiagramLayout(opts)
	require.NotEqual(t, styleOf(t, rest, "organization", "organization"), styleOf(t, out, "organization", "organization"))
	require.Equal(t, styleOf(t, rest, "user", "user"), styleOf(t, out, "user", "user"))
}

// lineStyle is the style of the first cell of the line that leaves the card at
// a row of it.
func lineStyle(out string, cards []CardBounds, card string, row int) string {
	b := cards[slices.IndexFunc(cards, func(b CardBounds) bool { return b.Type == card })]
	return cellStyle(out, b.X+b.W, b.Y+row)
}

func TestTheSelectedCardsLinesAreBright(t *testing.T) {
	require.True(t, style.SetTheme("aurora"))
	t.Cleanup(func() { style.SetTheme("aurora") })
	g := sampleGraphs(t)["github"]
	opts := DiagramOptions{Width: 138, ViewportHeight: 34, Selected: "team"}
	// team#member leaves team at its first relation, organization at its name.
	out, cards := g.RenderDiagramLayout(opts)
	require.Contains(t, lineStyle(out, cards, "team", firstRow), fgCode(lineColor(style.Green)))
	require.Contains(t, lineStyle(out, cards, "organization", 1), fgCode(edgeColor()), "organization's line does not touch team")

	require.True(t, style.SetTheme("mono"))
	mono, cards := g.RenderDiagramLayout(opts)
	require.Contains(t, lineStyle(mono, cards, "team", firstRow), "\x1b[1m")
	require.NotContains(t, lineStyle(mono, cards, "organization", 1), "\x1b[1m")
}

func TestDrawingTwiceGivesTheSameBytes(t *testing.T) {
	racetest.SkipSweep(t)
	for name, g := range routeGraphs(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			selected := mostFedType(g)
			cache := &DiagramCache{}
			for _, f := range g.Facts(selected) {
				opts := DiagramOptions{Width: 138, ViewportHeight: 34, Selected: selected, Plain: true, Walked: f.Name}
				cached, _ := g.RenderDiagramCached(cache, opts)
				fresh, _ := g.RenderDiagramLayout(opts)
				require.Equal(t, fresh, cached, "walked %s", f.Name)
			}
		})
	}
}

// A line that bends round one nobody sees looks like a mistake.
func TestAFocusedViewRoutesOnlyItsOwnLines(t *testing.T) {
	g := ParseModel(largeModel(t))
	_, lines, _ := routedFor(g, &DiagramCache{}, DiagramOptions{Width: 138, ViewportHeight: 34, Selected: "group", FocusEdges: true})
	require.NotEmpty(t, lines)
	for _, l := range lines {
		require.True(t, l.touches("group"), "%s to %s is routed and not shown", l.from, l.to)
	}
}
