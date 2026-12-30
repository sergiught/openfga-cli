package playground

// What the keys of an open relation leave alone.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An arrow with nowhere to go is no new way in: ⌫ still goes back.
func TestStandingStillKeepsTheWayBack(t *testing.T) {
	m := pressAll(t, readerOpen(t, 141, 38), "right", "enter", "left")
	require.Len(t, m.rel.back, 1)
	require.Equal(t, "team#member", relationShown(m), "setup: a card with one relation")
	for _, k := range []string{"down", "up"} {
		m = press(t, m, k)
		assert.Len(t, m.rel.back, 1, k)
	}
	assert.Equal(t, "repo#reader", relationShown(press(t, m, "backspace")))
}

func TestASmallWindowNamesTheWayOutOfThePanel(t *testing.T) {
	m := pressAll(t, readerOpen(t, 80, 24), "right", "enter")
	require.True(t, m.rel.inside)
	assert.Contains(t, statusRow(m), "← back to the card")
}

func TestThePageKeysAllScrollTheOpenRelation(t *testing.T) {
	for _, k := range []string{"pgdown", "f", "space"} {
		m := readerOpen(t, 141, 20)
		graph := m.graphVP.YOffset()
		assert.Contains(t, statusRow(m), "pgup/pgdn scroll")
		m = press(t, m, k)
		assert.Positive(t, m.sidePanel().Scroll, k)
		assert.Equal(t, graph, m.graphVP.YOffset(), k)
	}
}

// In a narrow window the graph is behind the panel, so nothing moves it.
func TestTheGraphBehindAPanelStaysPut(t *testing.T) {
	m := readerOpen(t, 80, 24)
	x, y := m.graphVP.XOffset(), m.graphVP.YOffset()
	for _, k := range []string{"G", "g", "end", "home", "left", "h", "shift+right", "shift+left", "shift+down", "shift+up"} {
		m = press(t, m, k)
		assert.Equal(t, []int{x, y}, []int{m.graphVP.XOffset(), m.graphVP.YOffset()}, k)
	}
}

// A model without the rows the keys were on takes them back to the card.
func TestANewModelWithNothingToChooseLeavesThePanel(t *testing.T) {
	m := press(t, readerOpen(t, 141, 38), "right")
	require.True(t, m.rel.inside)
	g := dslGraph(t, "type user\ntype repo\n  relations\n    define reader: [user]\n")
	m = feed(t, m, modelLoadedMsg{modelID: "n", graph: *g})
	require.Equal(t, "repo#reader", relationShown(m))
	assert.False(t, m.rel.inside)
}

func TestCheckFromTheModelAsksWithoutAnEarlierContext(t *testing.T) {
	m := readerOpen(t, 141, 38)
	m.qShowContext = true
	m.rebuildQueryFormKeeping()
	m = press(t, m, "c")
	assert.False(t, m.qShowContext)
	assert.Equal(t, []string{"", "reader", "repo:"}, m.qform.Values()[:3])
}
