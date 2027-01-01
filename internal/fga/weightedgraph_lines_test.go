package fga

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

// costEdges names every line of the cost view by the cards it joins, an
// operator by its relation, as "document#viewer exclusion but not banned -> …".
func costEdges(g weightedGraph) []string {
	name := func(id string) string {
		if rest, ok := strings.CutPrefix(id, "op:"); ok {
			_, of, _ := strings.Cut(rest, ":")
			// An operator inside another one belongs to that one's relation.
			for strings.HasPrefix(of, "op:") {
				_, of, _ = strings.Cut(of[3:], ":")
			}
			return of + " " + g.index[id].display
		}
		return id
	}
	var out []string
	for _, e := range g.edges {
		from := name(e.from)
		if e.taken != "" {
			from += " " + e.taken
		}
		out = append(out, from+" -> "+name(e.to)+" "+e.kind.routeKind())
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func lineList(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		out = append(out, strings.TrimSpace(l))
	}
	slices.Sort(out)
	return out
}

func costSample(t *testing.T, name string) weightedGraph {
	t.Helper()
	path := "../sandbox/samples/" + name + "/model.fga"
	if name == "docs" {
		path = "testdata/docs_model.fga"
	}
	dsl, err := os.ReadFile(path)
	require.NoError(t, err)
	return buildWeightedGraph(dslModel(t, string(dsl)))
}

// Each line goes from a relation to what a check reads for it.
func TestCostLinesFollowTheModel(t *testing.T) {
	for name, want := range map[string]string{"github": githubCostLines, "docs": docsCostLines} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, lineList(want), costEdges(costSample(t, name)))
		})
	}
}

// Every line has its own way from its card to an arrow at the card it names:
// two share a cell only when they start or end at one place, or cross there.
func TestCostLinesAreDrawnTheRightWay(t *testing.T) {
	graphs := costGraphs(t)
	graphs["docs"] = costSample(t, "docs")
	for name, g := range graphs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			boxes, _, edges := g.toBoxes()
			lines, _, _ := routeCost(boxes, edges)
			require.Len(t, lines, len(edges))
			_, body, _ := strings.Cut(ansi.Strip(g.render()), "\n\n")
			require.Empty(t, wrongCostWays(boxes, edges, lines, strings.Split(body, "\n")))
		})
	}
}

func wrongCostWays(boxes []*nodeBox, edges []DiagramEdge, lines []routedLine, rows []string) []string {
	at := indexBoxes(boxes)
	var wrong []string
	bad := func(format string, args ...any) { wrong = append(wrong, fmt.Sprintf(format, args...)) }
	type piece struct {
		tail, head [2]int
		arms       uint8
	}
	cells := map[[2]int][]piece{}
	left := slices.Clone(edges)
	for _, l := range lines {
		name := l.from + " to " + l.to
		i := slices.IndexFunc(left, func(e DiagramEdge) bool { return e.From == l.from && e.To == l.to })
		if i < 0 {
			bad("%s: no such line in the model", name)
			continue
		}
		left = slices.Delete(left, i, i+1)
		src, dst := at[l.from], at[l.to]
		from, to := l.path[0], l.path[len(l.path)-1]
		if from[0] != src.x+src.w || from[1] <= src.y || from[1] >= src.y+src.h-1 {
			bad("%s: starts at %v, not beside its card", name, from)
		} else if runeAt(rows, from[1], src.x+src.w-1) != '├' {
			bad("%s: does not leave its card at %v", name, from)
		}
		if to != [2]int{dst.x - 1, dst.y + 1} || runeAt(rows, to[1], to[0]) != '▶' {
			bad("%s: no arrow at its card, ends at %v", name, to)
		}
		for j, p := range l.path {
			for _, b := range boxes {
				if p[1] >= b.y && p[1] < b.y+b.h && p[0] >= b.x-1 && p[0] <= b.x+b.w && p != from && p != to {
					bad("%s: %v is on or beside %s", name, p, b.typ)
				}
			}
			cells[p] = append(cells[p], piece{from, to, armsAt(l.path, j)})
		}
	}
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
			bad("%v: lines run into each other", at)
		}
	}
	slices.Sort(wrong)
	return wrong
}

const githubCostLines = `
	organization#member -> organization#member union rewrite
	organization#member union -> organization#direct:member logical
	organization#direct:member -> user direct
	organization#member union -> organization#owner rewrite
	organization#owner -> user direct
	organization#repo_admin -> user direct
	organization#repo_admin -> organization#member direct
	organization#repo_reader -> user direct
	organization#repo_reader -> organization#member direct
	organization#repo_writer -> user direct
	organization#repo_writer -> organization#member direct
	team#member -> user direct
	team#member -> team#member direct
	repo#owner -> organization direct
	repo#admin -> repo#admin union rewrite
	repo#admin union -> repo#direct:admin logical
	repo#direct:admin -> user direct
	repo#direct:admin -> team#member direct
	repo#admin union -> organization#repo_admin ttu
	repo#maintainer -> repo#maintainer union rewrite
	repo#maintainer union -> repo#direct:maintainer logical
	repo#direct:maintainer -> user direct
	repo#direct:maintainer -> team#member direct
	repo#maintainer union -> repo#admin rewrite
	repo#writer -> repo#writer union rewrite
	repo#writer union -> repo#direct:writer logical
	repo#direct:writer -> user direct
	repo#direct:writer -> team#member direct
	repo#writer union -> repo#maintainer rewrite
	repo#writer union -> organization#repo_writer ttu
	repo#triager -> repo#triager union rewrite
	repo#triager union -> repo#direct:triager logical
	repo#direct:triager -> user direct
	repo#direct:triager -> team#member direct
	repo#triager union -> repo#writer rewrite
	repo#reader -> repo#reader union rewrite
	repo#reader union -> repo#direct:reader logical
	repo#direct:reader -> user direct
	repo#direct:reader -> team#member direct
	repo#reader union -> repo#triager rewrite
	repo#reader union -> organization#repo_reader ttu
`

const docsCostLines = `
	group#member -> user direct
	group#member -> group#member direct
	folder#parent -> folder direct
	folder#owner -> user direct
	folder#viewer -> folder#viewer union rewrite
	folder#viewer union -> folder#direct:viewer logical
	folder#direct:viewer -> user direct
	folder#direct:viewer -> group#member direct
	folder#viewer union -> folder#owner rewrite
	folder#viewer union -> folder#viewer ttu
	document#parent -> folder direct
	document#approved -> user direct
	document#banned -> user direct
	document#editor -> user direct
	document#editor -> group#member direct
	document#viewer -> document#viewer exclusion rewrite
	document#viewer exclusion -> document#viewer union rewrite
	document#viewer exclusion but not banned -> document#banned rewrite
	document#viewer union -> document#direct:viewer logical
	document#direct:viewer -> user direct
	document#viewer union -> document#editor rewrite
	document#viewer union -> folder#viewer ttu
	document#can_share -> document#can_share intersection rewrite
	document#can_share intersection -> document#direct:can_share logical
	document#direct:can_share -> user direct
	document#can_share intersection -> document#editor rewrite
	document#can_publish -> document#can_publish intersection rewrite
	document#can_publish intersection -> document#editor rewrite
	document#can_publish intersection -> document#approved rewrite
`

// Lines of different kinds can run together for a stretch. Each still shows its
// own kind somewhere on its way, or it would read as the other one.
func TestCostLinesShowTheirKind(t *testing.T) {
	graphs := costGraphs(t)
	graphs["docs"] = costSample(t, "docs")
	for name, g := range graphs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			boxes, _, edges := g.toBoxes()
			lines, _, _ := routeCost(boxes, edges)
			_, body, _ := strings.Cut(ansi.Strip(g.render()), "\n\n")
			rows := strings.Split(body, "\n")
			for _, l := range lines {
				flat, upright := '─', '│'
				if own, ok := wgLine[l.kind]; ok {
					flat, upright = own[0], own[1]
				}
				straight, shown := false, false
				for i, p := range l.path[:len(l.path)-1] {
					switch r := runeAt(rows, p[1], p[0]); armsAt(l.path, i) {
					case armE | armW:
						straight, shown = true, shown || r == flat
					case armN | armS:
						straight, shown = true, shown || r == upright
					}
				}
				if straight && !shown {
					t.Errorf("%s to %s: no stretch of it is drawn as %s", l.from, l.to, l.kind)
				}
			}
		})
	}
}

// A union that reaches one relation in two ways, as "viewer or viewer from
// parent" does, draws both lines.
const twoWaysModel = `model
  schema 1.1
type user
type folder
  relations
    define parent: [folder]
    define owner: [user]
    define viewer: owner or owner from parent`

func TestCostTwoKindsBetweenTwoCardsBothShow(t *testing.T) {
	g := buildWeightedGraph(dslModel(t, twoWaysModel))
	boxes, _, edges := g.toBoxes()
	lines, _, _ := routeCost(boxes, edges)
	_, body, _ := strings.Cut(ansi.Strip(g.render()), "\n\n")
	rows := strings.Split(body, "\n")
	require.Empty(t, wrongCostWays(boxes, edges, lines, rows))
	for _, kind := range []string{"rewrite", "ttu"} {
		i := slices.IndexFunc(lines, func(l routedLine) bool { return l.kind == kind && l.to == "folder#owner" })
		require.GreaterOrEqual(t, i, 0, kind)
		shown := slices.ContainsFunc(lines[i].path, func(p [2]int) bool { return runeAt(rows, p[1], p[0]) == wgLine[kind][0] })
		require.True(t, shown, "no stretch is drawn as %s:\n%s", kind, strings.Join(rows, "\n"))
	}
}

// A line that steps a row aside and straight back reads as a knot. Lines of one
// trunk go on along it where another line crosses it.
func TestCostLinesDoNotHopAside(t *testing.T) {
	g := costSample(t, "docs")
	boxes, _, edges := g.toBoxes()
	lines, _, _ := routeCost(boxes, edges)
	const near = 6 // columns
	for _, l := range lines {
		// Where the line changes rows: the column, and the rows before and after.
		var steps [][3]int
		for i := 1; i < len(l.path); i++ {
			a, b := l.path[i-1], l.path[i]
			if a[0] != b[0] {
				continue
			}
			if n := len(steps); n > 0 && steps[n-1][0] == a[0] {
				steps[n-1][2] = b[1]
				continue
			}
			steps = append(steps, [3]int{a[0], a[1], b[1]})
		}
		for i := 1; i < len(steps); i++ {
			out, in := steps[i-1], steps[i]
			if in[2] == out[1] && abs(out[2]-out[1]) == 1 && in[0]-out[0] <= near {
				t.Errorf("%s to %s: leaves row %d at column %d and is back at %d", l.from, l.to, out[1], out[0], in[0])
			}
		}
	}
}
