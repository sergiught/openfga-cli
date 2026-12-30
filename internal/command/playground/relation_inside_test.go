package playground

// → steps into the panel, where the rows that lead somewhere are chosen and
// followed; the pointer does the same.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// relationShown is the relation the panel explains.
func relationShown(m Model) string { return m.graphSel + "#" + m.rel.rel }

func TestRightStepsIntoThePanelAndEnterFollows(t *testing.T) {
	m := readerOpen(t, 141, 38)
	assert.Contains(t, statusRow(m), "→ look inside")
	assert.NotContains(t, statusRow(m), "⌫")

	m = press(t, m, "right")
	require.True(t, m.rel.inside)
	assert.Contains(t, statusRow(m), "↑↓ choose")
	assert.Contains(t, statusRow(m), "↵ go there")
	assert.Contains(t, statusRow(m), "← back to the card")
	assert.NotContains(t, statusRow(m), "⌫")

	// The first row leads to team#member, as does the second; the third to triager.
	m = pressAll(t, m, "down", "down", "enter")
	assert.Equal(t, "repo#triager", relationShown(m))
	assert.True(t, m.rel.inside, "the keys stay in the panel")
	assert.Contains(t, seen(m), "repo#triager ╱")
	assert.Contains(t, statusRow(m), "⌫ back")
	assertWalkedInView(t, m)

	m = pressAll(t, m, "enter") // triager's first row
	second := relationShown(m)
	require.NotEqual(t, "repo#triager", second)

	m = press(t, m, "backspace")
	assert.Equal(t, "repo#triager", relationShown(m))
	assert.Equal(t, 0, m.rel.at, "on the row that led away")
	assert.Contains(t, statusRow(m), "⌫ back")

	m = press(t, m, "backspace")
	assert.Equal(t, "repo#reader", relationShown(m))
	assert.Equal(t, 2, m.rel.at, "on the row that led to triager")
	assert.NotContains(t, statusRow(m), "⌫")

	m = press(t, m, "left")
	assert.False(t, m.rel.inside)
	assert.Contains(t, statusRow(m), "↑↓ relation")
	m = press(t, m, "up")
	assert.Equal(t, "repo#triager", relationShown(m), "the arrows walk the card again")

	m = pressAll(t, m, "right", "esc")
	assert.False(t, m.rel.open, "esc closes from inside")
}

func TestBackspaceAlsoGoesBackFromTheCard(t *testing.T) {
	m := pressAll(t, readerOpen(t, 141, 38), "right", "enter", "left")
	require.Equal(t, "team#member", relationShown(m))
	assert.Equal(t, "team", m.graphSel)
	assert.Contains(t, statusRow(m), "⌫ back")
	m = press(t, m, "backspace")
	assert.Equal(t, "repo#reader", relationShown(m))
	assert.False(t, m.rel.inside)
}

func TestTheArrowsStopAtTheEndsOfTheRows(t *testing.T) {
	m := pressAll(t, readerOpen(t, 141, 38), "right", "up")
	assert.Equal(t, 0, m.rel.at)
	for range 30 {
		m = press(t, m, "down")
	}
	assert.Equal(t, len(m.leads())-1, m.rel.at)
}

func TestTheChosenRowIsScrolledIntoView(t *testing.T) {
	m := press(t, readerOpen(t, 141, 18), "right")
	inView := func(m Model) {
		t.Helper()
		p := m.sidePanel()
		_, rows := m.relationPage()
		first := -1
		for i, row := range rows {
			if row.lead == m.rel.at+1 {
				first = i
				break
			}
		}
		require.GreaterOrEqual(t, first, 0)
		assert.True(t, first >= p.Scroll && first < p.Scroll+m.sh.PanelRows(p),
			"row %d of the chosen lead %d is outside %d+%d", first, m.rel.at, p.Scroll, m.sh.PanelRows(p))
		assert.Contains(t, seen(m), strings.TrimSpace(ansi.Strip(rows[first].text)))
	}
	n := len(m.leads())
	for range n {
		inView(m)
		m = press(t, m, "down")
	}
	assert.Positive(t, m.sidePanel().Scroll, "setup: the panel had to scroll")
	for range n {
		m = press(t, m, "up")
		inView(m)
	}
	assert.Zero(t, m.sidePanel().Scroll, "back at the top, the cost shows again")
}

func TestARowThatLeadsSomewhereAnswersTheMouse(t *testing.T) {
	m := readerOpen(t, 141, 38)
	m = clickID(t, m, "do:lead:2")
	assert.Equal(t, "repo#triager", relationShown(m))
	assert.False(t, m.rel.inside, "the pointer leaves the keys on the card")
	assert.Contains(t, statusRow(m), "⌫ back")

	m = clickID(t, m, "key:backspace")
	assert.Equal(t, "repo#reader", relationShown(m))

	m = clickID(t, m, "key:right")
	require.True(t, m.rel.inside)
	m = clickID(t, m, "key:left")
	assert.False(t, m.rel.inside)

	x, y := regionAt(t, m, "do:lead:0")
	assert.Equal(t, []int{y}, changedLines(t, m, x, y))
	r, ok := m.sh.Regions().Find("do:lead:0")
	require.True(t, ok)
	w, _ := m.panelSize()
	assert.Equal(t, w, r.W, "the whole row lights")
}

// cardRow is the screen cell of rel's name on typ's card.
func cardRow(t *testing.T, m Model, typ, rel string) (int, int) {
	t.Helper()
	m.View() // the cards are placed when first drawn
	b, ok := m.cardBounds(typ)
	require.True(t, ok)
	area, ok := m.sh.Regions().Find("scroll:graph")
	require.True(t, ok)
	i := factAt(m.graph.Facts(typ), rel)
	y := area.Y + b.RowY(i) - m.graphVP.YOffset()
	line := strings.Split(seen(m), "\n")[y]
	left := area.X + b.X - m.graphVP.XOffset()
	at := strings.Index(ansi.Cut(line, left, left+b.W), " "+rel+" ")
	require.GreaterOrEqual(t, at, 0, "no %s on row %d:\n%s", rel, y, seen(m))
	return left + ansi.StringWidth(ansi.Cut(line, left, left+b.W)[:at]) + 1, y
}

func TestAClickOnARelationRowOpensIt(t *testing.T) {
	m := githubOpen(t, 141, 38)
	x, y := cardRow(t, m, "repo", "writer")
	m = pressAt(t, m, x, y)
	assert.True(t, m.relationOpen(), "with the panel closed")
	assert.Equal(t, "repo#writer", relationShown(m))

	x, y = cardRow(t, m, "team", "member")
	m.guard = hit.Repeat{}
	m = pressAt(t, m, x, y)
	assert.Equal(t, "team#member", relationShown(m), "with the panel open")
}

func TestAClickInATallCardsSecondColumnOpensThatRelation(t *testing.T) {
	m := githubOpen(t, 141, 16)
	m.View()
	b, ok := m.cardBounds("repo")
	require.True(t, ok)
	facts := m.graph.Facts("repo")
	require.Less(t, b.H-4, len(facts), "setup: the card has columns")
	last := facts[len(facts)-1].Name
	x, y := cardRow(t, m, "repo", last)
	m = pressAt(t, m, x, y)
	assert.Equal(t, "repo#"+last, relationShown(m))
}

// cardName is the screen cell of typ's name on its card, which opens no
// relation's row.
func cardName(t *testing.T, m Model, typ string) (int, int) {
	t.Helper()
	m.View()
	b, ok := m.cardBounds(typ)
	require.True(t, ok)
	area, ok := m.sh.Regions().Find("scroll:graph")
	require.True(t, ok)
	return area.X + b.X + 2 - m.graphVP.XOffset(), area.Y + b.Y + 1 - m.graphVP.YOffset()
}

func TestAClickElsewhereOnACardSelectsItAndThenOpensItsFirst(t *testing.T) {
	m := githubOpen(t, 141, 38)
	x, y := cardName(t, m, "team")
	m = pressAt(t, m, x, y)
	assert.Equal(t, "team", m.graphSel)
	assert.False(t, m.relationOpen())

	m = readerOpen(t, 141, 38)
	x, y = cardName(t, m, "team")
	m.guard = hit.Repeat{}
	m = pressAt(t, m, x, y)
	assert.Equal(t, "team#"+m.graph.Facts("team")[0].Name, relationShown(m))
}

func TestTheCrossClosesAndTheWheelScrollsWhatIsUnderIt(t *testing.T) {
	m := readerOpen(t, 141, 18)
	graph := m.graphVP.YOffset()
	m = wheelID(t, m, "panel", 1)
	assert.Positive(t, m.sidePanel().Scroll)
	assert.Equal(t, graph, m.graphVP.YOffset(), "the graph stays")

	off := m.sidePanel().Scroll
	m = wheelID(t, m, "scroll:graph", -1)
	assert.Equal(t, off, m.sidePanel().Scroll, "the panel stays")

	m = clickID(t, m, "do:close-panel")
	assert.False(t, m.rel.open)
}

func TestThePanelsKeysAreSpelledOutWithoutGlyphs(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeAuto) })
	// Not readerOpen, which looks for the glyphs.
	m := pressAll(t, githubOpen(t, 141, 38), "enter", "down", "down", "down", "down", "down", "right", "enter")
	assert.Contains(t, statusRow(m), "backspace back")
	assert.Contains(t, statusRow(m), "left back to the card")
}

// How many of "Used by" are listed depends on the height, so the chosen row can
// go with the rows a shorter window has no room for.
func TestAShorterWindowKeepsTheKeysOnARowOfThePanel(t *testing.T) {
	dsl := "type user\ntype doc\n  relations\n    define base: [user]\n"
	for i := range 40 {
		dsl += fmt.Sprintf("    define use%02d: base\n", i)
	}
	low := playground(t, 141, 38)
	low = feed(t, low, modelLoadedMsg{modelID: "m", graph: *dslGraph(t, dsl)})
	low.graphSel = "doc"
	low = pressAll(t, low, "3", "enter")
	require.Equal(t, "doc#base", relationShown(low))
	low = press(t, low, "right")
	for range 12 {
		low = press(t, low, "down")
	}
	require.Equal(t, 12, low.rel.at)

	// The window may get shorter while another section is on screen.
	away := press(t, resizedTo(press(t, low, "4"), 141, 20), "3")
	assert.Equal(t, len(away.leads())-1, away.rel.at)

	m := resizedTo(low, 141, 20)
	require.True(t, m.rel.inside)
	assert.Equal(t, len(m.leads())-1, m.rel.at, "the last row there is")
	m = press(t, m, "enter")
	assert.NotEqual(t, "doc#base", relationShown(m), "↵ goes there")

	// The least there is: one row and how many more there are.
	m = resizedTo(press(t, m, "backspace"), 141, 10)
	require.Equal(t, []string{"doc#use00"}, m.leads())
	assert.Equal(t, 0, m.rel.at)
	assert.Contains(t, seen(press(t, m, "end")), "39 more")
}

func TestTheKeysReachWhatUsesARelationInASmallWindow(t *testing.T) {
	m := press(t, githubOpen(t, 80, 24), "enter")
	m.graphSel, m.rel.rel = "repo", "triager"
	m = press(t, m, "right")
	for range m.leads() {
		m = press(t, m, "down")
	}
	assert.Contains(t, seen(m), "Used by")
	assert.Equal(t, "repo#reader", relationShown(press(t, m, "enter")))
}

func TestTheHelpSaysWhatTheArrowsDoInsideThePanel(t *testing.T) {
	m := press(t, githubOpen(t, 141, 38), "enter")
	help := func() string { return ansi.Strip(m.helpBody()) }
	const walk, choose = "walk the card's relations", "choose a row of the panel"
	assert.Contains(t, help(), walk)
	assert.NotContains(t, help(), choose)
	m = press(t, m, "right")
	require.True(t, m.rel.inside)
	assert.NotContains(t, help(), walk)
	assert.Contains(t, help(), choose)
}

// Another program can turn the Definition tab on: a save here reads its value.
func TestADefinitionTabFromAnotherProgramHasNoRowsToChoose(t *testing.T) {
	m := githubOpen(t, 141, 38)
	configtest.Isolate(t)
	cfg, err := config.Load()
	require.NoError(t, err)
	m.cli.Config = cfg
	m = pressAll(t, m, "enter", "right")
	require.True(t, m.rel.inside)

	other, err := config.Load()
	require.NoError(t, err)
	other.Definition = "open"
	require.NoError(t, other.Save())
	m = press(t, m, "ctrl+b")
	require.True(t, m.cli.Config.DefinitionShown())
	assert.NotContains(t, seen(m), "↑↓ choose")
	was := m.rel.rel
	m = press(t, m, "down")
	assert.NotEqual(t, was, m.rel.rel, "down does not walk the card")
}
