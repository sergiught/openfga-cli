package playground

import (
	"encoding/json"
	"os"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
)

// onModel is the Model section showing g in a w by h window.
func onModel(t *testing.T, g fga.Graph, w, h int) Model {
	t.Helper()
	configtest.Isolate(t)
	m := feed(t, newTestModel().(Model), tea.WindowSizeMsg{Width: w, Height: h})
	m = feed(t, m, modelLoadedMsg{modelID: "m", graph: g})
	return feed(t, m, key("3"))
}

// assertCardWhole checks that all of the selected card's columns are on show.
func assertCardWhole(t *testing.T, m Model) {
	t.Helper()
	b, ok := m.cardBounds(m.graphSel)
	require.True(t, ok)
	x, w := m.graphVP.XOffset(), m.graphVP.Width()
	assert.True(t, b.X >= x && b.X+b.W <= x+w, "%s spans columns %d-%d, on show %d-%d", b.Type, b.X, b.X+b.W, x, x+w)
}

func customRolesGraph(t *testing.T) fga.Graph {
	t.Helper()
	dsl, err := os.ReadFile("../../sandbox/samples/custom-roles/model.fga")
	require.NoError(t, err)
	raw, err := transformer.TransformDSLToJSON(string(dsl))
	require.NoError(t, err)
	var model openfga.AuthorizationModel
	require.NoError(t, json.Unmarshal([]byte(raw), &model))
	return fga.ParseModel(&model)
}

// A card opened at the right edge grows past it, and the view follows.
func TestAnOpenedCardAtTheRightEdgeIsShownWhole(t *testing.T) {
	for _, size := range [][2]int{{141, 38}, {137, 38}, {80, 24}} {
		m := onModel(t, customRolesGraph(t), size[0], size[1])
		require.Equal(t, "asset", m.graphSel) // the rightmost card
		m = feed(t, m, key("enter"))
		assertCardWhole(t, m)
	}
}

// A large model lays the opened card out off the loop: the view follows when
// that lands, unless the person has moved on.
func TestTheSelectedCardOfALargeModelIsShownWholeAfterE(t *testing.T) {
	// A chain of cards far wider than the pane, the selected one at its right edge.
	atEdge := func(t *testing.T) (Model, tea.Msg) {
		t.Helper()
		configtest.Isolate(t)
		m := feed(t, newTestModel().(Model), tea.WindowSizeMsg{Width: 100, Height: 30})
		m = feed(t, m, modelLoadedMsg{modelID: "m", graph: chainGraph(41, "team")})
		m, laid := pressForLayout(t, m, "3")
		m = feed(t, m, laid)
		for range 8 {
			m, laid = pressForLayout(t, m, "tab")
			if laid != nil {
				m = feed(t, m, laid)
			}
		}
		b, ok := m.cardBounds(m.graphSel)
		require.True(t, ok)
		require.Greater(t, b.X+b.W, m.graphVP.Width(), "setup: the card is not panned to the edge")
		m, laid = pressForLayout(t, m, "E")
		require.NotNil(t, laid)
		return m, laid
	}

	m, laid := atEdge(t)
	m = feed(t, m, laid)
	assertCardWhole(t, m)

	m, laid = atEdge(t)
	m = feed(t, m, key("left"))
	old, _ := m.cardBounds(m.graphSel)
	at := old.X - m.graphVP.XOffset()
	m = feed(t, m, laid)
	b, _ := m.cardBounds(m.graphSel)
	assert.Equal(t, at, b.X-m.graphVP.XOffset(), "a pan of the person's own stays")
}

// The type the diagram opens on is whole from the start.
func TestTheSelectedCardIsWholeAtTheStart(t *testing.T) {
	for _, size := range [][2]int{{141, 38}, {137, 38}, {80, 24}} {
		assertCardWhole(t, onModel(t, customRolesGraph(t), size[0], size[1]))
	}
}

// Enter on a type with nothing to open says why nothing happens.
func TestEnterOnATypeWithoutRelationsSaysSo(t *testing.T) {
	m := onModel(t, sampleGraph(), 141, 38)
	for range 2 {
		if m.graphSel == "user" {
			break
		}
		m = feed(t, m, key("tab"))
	}
	require.Equal(t, "user", m.graphSel)
	m = feed(t, m, key("enter"))
	assert.Equal(t, "user has no relations.", m.status)
	assert.Contains(t, seen(m), "user has no relations.")

	// With every card opened there is still nothing of user's to close.
	m = feed(t, m, key("E"))
	require.Equal(t, "user", m.graphSel)
	assert.NotContains(t, seen(m), "↵ collapse")
}

// A large model lays the opened card out off the loop: the view follows when
// that lands, unless the person has moved on.
func TestAnOpenedCardOfALargeModelIsShownWholeOnceLaidOut(t *testing.T) {
	// A chain of cards far wider than the pane, the selected one at its right edge.
	atEdge := func(t *testing.T) (Model, tea.Msg) {
		t.Helper()
		configtest.Isolate(t)
		m := feed(t, newTestModel().(Model), tea.WindowSizeMsg{Width: 100, Height: 30})
		m = feed(t, m, modelLoadedMsg{modelID: "m", graph: chainGraph(41, "team")})
		m, laid := pressForLayout(t, m, "3")
		m = feed(t, m, laid)
		for range 8 {
			m, laid = pressForLayout(t, m, "tab")
			if laid != nil {
				m = feed(t, m, laid)
			}
		}
		b, ok := m.cardBounds(m.graphSel)
		require.True(t, ok)
		require.Greater(t, b.X+b.W, m.graphVP.Width(), "setup: the card is not panned to the edge")
		m, laid = pressForLayout(t, m, "enter")
		require.NotNil(t, laid)
		return m, laid
	}

	m, laid := atEdge(t)
	m = feed(t, m, laid)
	assertCardWhole(t, m)

	m, laid = atEdge(t)
	m = feed(t, m, key("left"))
	old, _ := m.cardBounds(m.graphSel)
	at := old.X - m.graphVP.XOffset()
	m = feed(t, m, laid)
	b, _ := m.cardBounds(m.graphSel)
	assert.Equal(t, at, b.X-m.graphVP.XOffset(), "a pan of the person's own stays")
}
