package playground

// The one relation row under the pointer lights, and ⌫ returns to the row that
// was followed.

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// changedLines is the screen rows drawn differently with the pointer on x, y.
func changedLines(t *testing.T, m Model, x, y int) []int {
	t.Helper()
	plain := strings.Split(m.View().Content, "\n")
	m = feed(t, m, tea.MouseMotionMsg{X: x, Y: y})
	lit := strings.Split(m.View().Content, "\n")
	require.Len(t, lit, len(plain))
	var out []int
	for i := range lit {
		if lit[i] != plain[i] {
			out = append(out, i)
		}
	}
	return out
}

func TestOnlyTheRelationRowUnderThePointerLights(t *testing.T) {
	m := githubOpen(t, 141, 38)
	x, y := cardRow(t, m, "repo", "writer")
	assert.Equal(t, []int{y}, changedLines(t, m, x, y))

	// The name still lights the whole card.
	x, y = cardName(t, m, "repo")
	assert.Greater(t, len(changedLines(t, m, x, y)), 3)
}

func TestInATallCardTheLitRowIsOneColumnWide(t *testing.T) {
	m := githubOpen(t, 141, 16)
	m.View()
	b, ok := m.cardBounds("repo")
	require.True(t, ok)
	facts := m.graph.Facts("repo")
	require.Less(t, b.H-4, len(facts), "setup: the card has columns")
	x, y := cardRow(t, m, "repo", facts[len(facts)-1].Name)
	id := m.HoverAt(x, y)
	r, ok := m.sh.Regions().Find(id)
	require.True(t, ok)
	assert.Equal(t, 1, r.H)
	assert.Less(t, r.W, b.W-2)
	// Every cell that lights opens that relation, and no other.
	for at := r.X; at < r.X+r.W; at++ {
		assert.Equal(t, id, m.HoverAt(at, y))
		assert.Equal(t, facts[len(facts)-1].Name, m.relationAt(b, &dragState{x: at, y: y, panX: m.graphVP.XOffset(), panY: m.graphVP.YOffset()}))
	}
}

func TestBackspaceReturnsToTheRowFollowedAmongTwoAlike(t *testing.T) {
	// repo#reader's cost row and "← team#member" both lead to team#member.
	m := readerOpen(t, 141, 18)
	leads := m.leads()
	require.Equal(t, []string{"team#member", "team#member"}, leads[:2], "setup")

	followed := pressAll(t, m, "right", "down", "enter")
	require.Equal(t, "team#member", relationShown(followed))
	followed = press(t, followed, "backspace")
	assert.Equal(t, "repo#reader", relationShown(followed))
	assert.Equal(t, 1, followed.rel.at)

	// A click remembers its row too.
	far := slices.Index(leads, "repo#triager")
	require.Positive(t, far)
	m = press(t, m, "right")
	m = clickID(t, m, "do:lead:1")
	m = press(t, m, "backspace")
	assert.Equal(t, 1, m.rel.at)
}
