package playground

// ↵ on a card opens the panel on one of its relations; the arrows and tab walk
// it and esc closes it.

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
	openfga "github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// githubOpen is the playground on the Model section with the github sample.
func githubOpen(t *testing.T, w, h int) Model {
	t.Helper()
	m := playground(t, w, h)
	m = feed(t, m, modelLoadedMsg{modelID: "gh", graph: githubSampleGraph(t)})
	return press(t, m, "3")
}

// assertWalkedInView checks that the card of the open relation and its row are
// on the rows the graph shows.
func assertWalkedInView(t *testing.T, m Model) {
	t.Helper()
	b, ok := m.cardBounds(m.graphSel)
	require.True(t, ok, "no card for %s", m.graphSel)
	i := slices.IndexFunc(m.graph.Facts(m.graphSel), func(f fga.Fact) bool { return f.Name == m.rel.rel })
	require.GreaterOrEqual(t, i, 0)
	top, rows := m.graphVP.YOffset(), m.graphVP.Height()
	row := b.RowY(i)
	assert.True(t, row >= top && row < top+rows, "row %d of %s#%s is outside %d+%d", row, m.graphSel, m.rel.rel, top, rows)
	if b.H <= rows {
		assert.True(t, b.Y >= top && b.Y+b.H <= top+rows, "card %d+%d is cut by %d+%d", b.Y, b.H, top, rows)
	}
}

func TestEnterOpensARelationBesideTheGraph(t *testing.T) {
	m := githubOpen(t, 141, 38)
	require.Equal(t, "repo", m.graphSel)
	wide := m.graphVP.Width()

	m = press(t, m, "enter")
	assert.Contains(t, seen(m), "repo#owner ╱")
	assert.Contains(t, seen(m), "A tuple can give it to")
	assert.Less(t, m.graphVP.Width(), wide)

	m = pressAll(t, m, "down", "down", "down", "down", "down")
	assert.Contains(t, seen(m), "repo#reader ╱")
	m = press(t, m, "down")
	assert.Contains(t, seen(m), "repo#reader ╱")
	m = press(t, m, "up")
	assert.Contains(t, seen(m), "repo#triager ╱")

	m = press(t, m, "esc")
	assert.NotContains(t, seen(m), "repo#triager")
	assert.Equal(t, wide, m.graphVP.Width())
}

func TestTabGoesToTheNextTypeWithRelations(t *testing.T) {
	m := press(t, githubOpen(t, 141, 38), "enter")
	var types []string
	for range 3 {
		m = press(t, m, "tab")
		first := m.graph.Facts(m.graphSel)[0].Name
		assert.Contains(t, seen(m), m.graphSel+"#"+first+" ╱")
		types = append(types, m.graphSel)
	}
	assert.ElementsMatch(t, []string{"organization", "team", "repo"}, types, "user has no relations")
	back := press(t, m, "shift+tab")
	assert.Equal(t, types[1], back.graphSel)
}

func TestATypeWithoutRelationsSaysSo(t *testing.T) {
	m := githubOpen(t, 141, 38)
	for range 4 {
		if m.graphSel == "user" {
			break
		}
		m = press(t, m, "tab")
	}
	require.Equal(t, "user", m.graphSel)
	m = press(t, m, "enter")
	assert.Contains(t, seen(m), "user has no relations.")
	assert.NotContains(t, seen(m), "╱╱╱ ×")
}

// A click on a card selects it, and on the selected one opens it, as ↵ does.
func TestAClickOnACardOpensOrSaysWhyNot(t *testing.T) {
	m := githubOpen(t, 141, 38)
	click := func(m Model, typ string) Model {
		m.View()
		i := slices.IndexFunc(m.graphBounds, func(b fga.CardBounds) bool { return b.Type == typ })
		require.GreaterOrEqual(t, i, 0)
		// On the card's name: a relation's row would open that relation.
		x, y := cardName(t, m, m.graphBounds[i].Type)
		m = pressAt(t, m, x, y)
		return feed(t, m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	}
	m = click(m, "user")
	assert.Contains(t, seen(m), "user has no relations.")

	m = click(m, "team")
	assert.NotContains(t, seen(m), "╱╱╱ ×")
	m = click(m, "team")
	assert.Contains(t, seen(m), "team#member ╱")

	m = click(m, "user")
	assert.Contains(t, seen(m), "team#member ╱", "the panel stays")
	m = click(m, "repo")
	assert.Contains(t, seen(m), "repo#owner ╱")
}

func TestTheOpenPanelDrawsEveryCardPlain(t *testing.T) {
	m := press(t, githubOpen(t, 200, 49), "E")
	expanded := m.graphVP.View()
	m = press(t, m, "enter")
	assert.NotEqual(t, expanded, m.graphVP.View())
	assert.NotContains(t, m.graphVP.View(), "from owner")
	m = press(t, m, "esc")
	assert.Equal(t, expanded, m.graphVP.View())
}

func TestTheWalkedRowStaysInView(t *testing.T) {
	for _, size := range [][2]int{{141, 38}, {200, 49}, {141, 20}} {
		m := press(t, githubOpen(t, size[0], size[1]), "enter")
		for range 6 {
			assertWalkedInView(t, m)
			m = press(t, m, "down")
		}
		for range 3 {
			m = press(t, m, "tab")
			assertWalkedInView(t, m)
		}
	}
}

func TestANarrowWindowGivesThePanelTheSection(t *testing.T) {
	m := githubOpen(t, 80, 24)
	m = press(t, m, "enter")
	assert.Contains(t, seen(m), "repo#owner ╱")
	assert.Contains(t, seen(m), "4 types")
	assert.NotContains(t, seen(m), "╭", "the graph shows beside the panel")
	assert.NotContains(t, seen(m), icons.ArrowLeft()+" scroll", "it speaks of the graph behind the panel")
	m = pressAll(t, m, "down", "down")
	assert.Contains(t, seen(m), "repo#maintainer ╱")
	m = press(t, m, "tab")
	assert.NotEqual(t, "repo", m.graphSel)
	m = press(t, m, "esc")
	assert.Contains(t, seen(m), "╭")
	b, ok := m.cardBounds(m.graphSel)
	require.True(t, ok)
	assert.True(t, b.Y >= m.graphVP.YOffset() && b.Y < m.graphVP.YOffset()+m.graphVP.Height())
}

func TestTheOtherKeysStillWorkOnceItIsClosed(t *testing.T) {
	m := pressAll(t, githubOpen(t, 141, 38), "enter", "esc")
	assert.NotEqual(t, m.graphVP.View(), press(t, m, "E").graphVP.View())
	assert.NotEqual(t, m.graphFocusEdges, press(t, m, "a").graphFocusEdges)
	assert.Contains(t, seen(press(t, m, "d")), "▾ hide")
	assert.Equal(t, 1, press(t, m, "v").graphView)
	assert.True(t, press(t, m, "m").modelPicking)
	mm := m
	mm.storeID, mm.modelDSL = "s", "model\n  schema 1.1\ntype user\n"
	assert.NotEqual(t, seen(m), seen(press(t, mm, "o")))
}

func TestTheDefinitionTakesThePanelsPlace(t *testing.T) {
	m := pressAll(t, githubOpen(t, 141, 38), "enter", "down", "d")
	assert.Contains(t, seen(m), "▾ hide")
	assert.NotContains(t, seen(m), "╱╱╱ ×")
	m = press(t, m, "enter")
	assert.Contains(t, seen(m), "repo#admin ╱")
	assert.NotContains(t, seen(m), "▾ hide")
}

func TestTheCostViewClosesThePanel(t *testing.T) {
	m := pressAll(t, githubOpen(t, 141, 38), "enter", "v")
	assert.Equal(t, 1, m.graphView)
	assert.NotContains(t, seen(m), "╱╱╱ ×")
	m = press(t, m, "v")
	assert.NotContains(t, seen(m), "╱╱╱ ×")
}

// The optimizer covers the graph, and v there goes to the cost view.
func TestTheCostViewFromTheOptimizerClosesThePanelToo(t *testing.T) {
	m := press(t, githubOpen(t, 141, 38), "enter")
	m.storeID, m.modelDSL = "s", "model\n  schema 1.1\ntype user\n"
	m = pressAll(t, m, "o", "v")
	require.Equal(t, 1, m.graphView)
	assert.NotContains(t, seen(press(t, m, "v")), "╱╱╱ ×")
}

func TestTheCloseMarkClosesThePanel(t *testing.T) {
	for _, width := range []int{141, 80} {
		m := press(t, githubOpen(t, width, 38), "enter")
		x, y := regionAt(t, m, "do:close-panel")
		m = pressAt(t, m, x, y)
		assert.NotContains(t, seen(m), "╱╱╱ ×")
	}
}

func TestAClickInThePanelLeavesEscClosingIt(t *testing.T) {
	m := press(t, githubOpen(t, 141, 38), "enter")
	x, y := regionAt(t, m, "panel")
	m = press(t, pressAt(t, m, x, y), "esc")
	assert.NotContains(t, seen(m), "╱╱╱ ×")
}

// The relation stays open over a reload, another version and another store when
// the model that lands has it.
func TestTheOpenRelationOutlivesANewModel(t *testing.T) {
	open := pressAll(t, githubOpen(t, 141, 38), "enter", "down")
	without := fga.Graph{Types: []fga.TypeNode{{Name: "user"}}}

	m := feed(t, press(t, open, "r"), modelLoadedMsg{modelID: "gh2", graph: githubSampleGraph(t), gen: open.modelGen + 1})
	assert.Contains(t, seen(m), "repo#admin ╱")

	switched := open
	switched.selectStore(openfga.Store{ID: "other", Name: "other"})
	m = feed(t, switched, modelLoadedMsg{storeID: "other", modelID: "o", graph: githubSampleGraph(t), gen: switched.modelGen})
	assert.Contains(t, seen(m), "repo#admin ╱")

	m = feed(t, open, modelLoadedMsg{modelID: "gh3", graph: without, gen: open.modelGen})
	assert.NotContains(t, seen(m), "╱╱╱ ×")
	assert.Equal(t, githubOpen(t, 141, 38).graphVP.Width(), m.graphVP.Width())
}

// A large model is laid out off the loop: the walked row is in view once the
// plain cards land.
func TestALargeModelShowsTheWalkedCardWhenItsLayoutLands(t *testing.T) {
	m := loadedModel(t, chainGraph(100, "t"))
	m, shown := pressForLayout(t, sized(t, m, 141, 38), "3")
	require.NotNil(t, shown)
	m = feed(t, m, shown)
	m, laid := pressForLayout(t, m, "enter")
	require.NotNil(t, laid, "no layout was asked for")
	m = feed(t, m, laid)
	assert.Contains(t, seen(m), m.graphSel+"#")
	assertWalkedInView(t, m)
}
