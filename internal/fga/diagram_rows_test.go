package fga

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/style"
)

func docsGraph(t *testing.T) Graph {
	t.Helper()
	dsl, err := os.ReadFile("testdata/docs_model.fga")
	require.NoError(t, err)
	return parseDSL(t, string(dsl))
}

// cardRows is the text between the borders of typ's card, one string for each
// row under its rule, without the air beside it.
func cardRows(t *testing.T, out, typ string) []string {
	t.Helper()
	card, _ := cardLines(t, out, typ+" ")
	var rows []string
	for _, l := range card[firstRow : len(card)-1] {
		inner := strings.TrimSuffix(strings.TrimPrefix(l, "│"), "│")
		rows = append(rows, strings.TrimSuffix(strings.TrimPrefix(inner, " "), " "))
	}
	return rows
}

// column is the cell of s that mark is in, -1 when it is not there.
func column(s string, mark rune) int { return slices.Index([]rune(s), mark) }

func TestCardRowsSayWhatARelationIs(t *testing.T) {
	out := ansi.Strip(docsGraph(t).RenderDiagramWith(DiagramOptions{Width: 140}))
	rows := cardRows(t, out, "document")
	require.Len(t, rows, 7)

	want := []string{
		`^◦ parent +←    $`, `^◦ approved +←    $`, `^◦ banned +←    $`, `^∞ editor +condition  ←    $`,
		`^∞ viewer +public  except banned  ← = ⇡$`, `^∞ can_share +needs both  ← =  $`, `^∞ can_publish +needs both    =  $`,
	}
	for i, re := range want {
		assert.Regexp(t, regexp.MustCompile(re), rows[i])
	}
	x := column(rows[0], '←')
	for _, row := range rows[:6] {
		assert.Equal(t, x, column(row, '←'), "%q", row)
	}
	for _, row := range rows[4:] {
		assert.Equal(t, x+2, column(row, '='), "%q", row)
	}

	// A card has a column only for the kinds its relations use.
	for _, row := range cardRows(t, out, "group") {
		assert.True(t, strings.HasSuffix(row, "←"), "%q", row)
	}
	assert.Regexp(t, `^◦ parent ↻ +←    $`, cardRows(t, out, "folder")[0])
}

const twoExcepts = `model
  schema 1.1

type user

type document
  relations
    define banned: [user]
    define viewer: [user] but not banned

type report
  relations
    define parent: [document]
    define suspended: [user]
    define can_read_and_log: [user] but not suspended
`

func TestExceptNamesWhatIsTakenAwayOnlyWhereItFits(t *testing.T) {
	g := parseDSL(t, twoExcepts)
	wide := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Width: 140}))
	assert.Contains(t, wide, "except banned")
	assert.Contains(t, wide, "except suspended")

	narrow := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Width: 70}))
	assert.NotContains(t, narrow, "except banned")
	assert.NotContains(t, narrow, "except suspended")
	assert.Equal(t, 2, strings.Count(narrow, "except  ←"), narrow)
}

func TestLongNameIsCutAndTheColumnsStay(t *testing.T) {
	long := strings.Repeat("n", 60)
	g := parseDSL(t, "model\n  schema 1.1\ntype user\ntype doc\n  relations\n"+
		"    define "+long+": [user, user:*]\n    define owner: [user]\n    define both: [user] and owner\n")
	rows := cardRows(t, ansi.Strip(g.RenderDiagramWith(DiagramOptions{Width: 140})), "doc")
	require.Len(t, rows, 3)
	for _, row := range rows {
		assert.Equal(t, len([]rune(rows[0])), len([]rune(row)), "%q", row)
		assert.LessOrEqual(t, len([]rune(row)), cardMaxInner)
	}
	assert.Regexp(t, `n… +public  ←  $`, rows[slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "nnn") })])
}

func TestTallCardHasIconColumnsInEachInnerColumn(t *testing.T) {
	var dsl strings.Builder
	dsl.WriteString("model\n  schema 1.1\ntype user\ntype doc\n  relations\n")
	for i := range 40 {
		fmt.Fprintf(&dsl, "    define rel%02d: [user]\n", i)
	}
	rows := cardRows(t, ansi.Strip(parseDSL(t, dsl.String()).RenderDiagramWith(DiagramOptions{ViewportHeight: 24, Width: 140})), "doc")

	var columns []int
	names := 0
	for _, row := range rows {
		for x, r := range []rune(row) {
			if r == '←' && !slices.Contains(columns, x) {
				columns = append(columns, x)
			}
		}
		assert.Equal(t, strings.Count(row, "rel"), strings.Count(row, "←"), "%q", row)
		assert.Regexp(t, `^(◦ rel\d\d +←(  )?)+ *$`, row)
		names += strings.Count(row, "rel")
	}
	assert.Equal(t, 40, names)
	assert.Len(t, columns, 3)
}

func TestPlainRowsShowTheNameAndTheCostWhereItFits(t *testing.T) {
	g := docsGraph(t)
	wide := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Plain: true, Width: 140}))
	assert.Equal(t, "∞ viewer", strings.TrimRight(cardRows(t, wide, "document")[4], " "))
	assert.Equal(t, "◦ parent", strings.TrimRight(cardRows(t, wide, "folder")[0], " "))

	narrow := ansi.Strip(g.RenderDiagramWith(DiagramOptions{Plain: true, Width: 72}))
	assert.Equal(t, "viewer", strings.TrimRight(cardRows(t, narrow, "document")[4], " "))
	for _, out := range []string{wide, narrow} {
		_, cards, _ := strings.Cut(out, "\n\n")
		for _, mark := range []string{"public", "condition", "except", "needs", "←", "=", "⇡", "↻"} {
			assert.NotContains(t, cards, mark)
		}
	}
	_, cards, _ := strings.Cut(narrow, "\n\n")
	assert.NotContains(t, cards, "◦")
	assert.NotContains(t, cards, "∞")
}

// Nothing is drawn in the free column at the right, so it takes no icon away.
func TestPlainCardsThatFillTheWidthKeepTheirCostIcons(t *testing.T) {
	out := ansi.Strip(sampleGraphs(t)["github"].RenderDiagramWith(DiagramOptions{Plain: true, Width: 62}))
	for _, line := range strings.Split(out, "\n") {
		require.LessOrEqual(t, ansi.StringWidth(strings.TrimRight(line, " ")), 62)
	}
	assert.Contains(t, cardRows(t, out, "repo")[0], "◦")
}

// A graph that scrolls either way loses its icons for nothing.
func TestPlainCardsKeepTheirCostIconsWhereDroppingThemDoesNotHelp(t *testing.T) {
	out := ansi.Strip(docsGraph(t).RenderDiagramWith(DiagramOptions{Plain: true, Width: 50}))
	assert.Equal(t, "∞ viewer", strings.TrimRight(cardRows(t, out, "document")[4], " "))
}

func TestPlainIsAnotherLayout(t *testing.T) {
	g := docsGraph(t)
	cache := &DiagramCache{}
	g.RenderDiagramCached(cache, DiagramOptions{Width: 140})
	got, _ := g.RenderDiagramCached(cache, DiagramOptions{Width: 140, Plain: true})
	want, _ := g.RenderDiagramLayout(DiagramOptions{Width: 140, Plain: true})
	assert.Equal(t, want, got)
}

func TestNamesNoTupleCanNameAreSecondaryText(t *testing.T) {
	g := docsGraph(t)
	out := g.RenderDiagramWith(DiagramOptions{Width: 140})
	for name, fg := range map[string]string{"can_share": fgCode(style.Fg), "can_publish": fgCode(style.Muted)} {
		lines := strings.Split(ansi.Strip(out), "\n")
		y := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, name) })
		before, _, _ := strings.Cut(lines[y], name)
		assert.Contains(t, cellStyle(out, ansi.StringWidth(before), y), fg, name)
	}
}

func TestExpandedCardsKeepTheirRowsInTheCardsOrder(t *testing.T) {
	g := docsGraph(t)
	rows := cardRows(t, ansi.Strip(g.RenderDiagramWith(DiagramOptions{Expanded: ExpandAll(g)})), "document")
	var names []string
	for _, row := range rows {
		names = append(names, strings.Fields(row)[1])
	}
	assert.Equal(t, []string{"parent", "approved", "banned", "editor", "viewer", "can_share", "can_publish"}, names)
	assert.Contains(t, rows[4], "←user")
}

func TestLegendNamesOnlyTheMarksOfTheModel(t *testing.T) {
	const flat = "model\n  schema 1.1\ntype user\ntype doc\n  relations\n    define owner: [user]\n    define viewer: owner\n"
	got := ansi.Strip(parseDSL(t, flat).DiagramHeader(DiagramOptions{Width: 140}))
	assert.Equal(t, "cost  ◦ cheap   ← assigned  = implied", got)

	g := docsGraph(t)
	const cost, marks = "cost  ◦ cheap  ∞ grows with your data", "← assigned  = implied  ⇡ inherited  ↻ takes its own type"
	assert.Equal(t, cost+"   "+marks, ansi.Strip(g.DiagramHeader(DiagramOptions{Width: 140})))
	assert.Equal(t, cost+"\n"+marks, ansi.Strip(g.DiagramHeader(DiagramOptions{Width: 76})))
	assert.Equal(t, cost+"\n"+marks+"  lines of document only · a all",
		ansi.Strip(g.DiagramHeader(DiagramOptions{Width: 100, Selected: "document", FocusEdges: true})))

	assert.Empty(t, parseDSL(t, "model\n  schema 1.1\ntype user\n").DiagramHeader(DiagramOptions{Width: 140}))
}
