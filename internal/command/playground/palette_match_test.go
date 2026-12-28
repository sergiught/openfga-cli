package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPaletteFindsLettersInOrder(t *testing.T) {
	first := func(query string) string {
		m := searching(t, newTestModel().(Model), query)
		rows := m.paletteRows()
		require.NotEmpty(t, rows, query)
		return rows[0].title
	}
	assert.Equal(t, "Tuple Queries", first("tq"), "letters in order")
	assert.Equal(t, "Run a check", first("rck"), "letters in order")
	// "Run a check" holds the word too, further in.
	assert.Equal(t, "Changes", first("cha"), "a prefix wins")
	assert.Equal(t, "Tuples", first("tup"), "a prefix wins over a later word")

	m := searching(t, newTestModel().(Model), "tq")
	assert.Contains(t, stripANSIView(m.viewString()), "Tuple Queries")
	// Loaded tuples are data: only a piece of one finds it.
	for _, c := range searching(t, newTestModel().(Model), "uad").paletteRows() {
		assert.NotEqual(t, tupleGroup, c.group, c.title)
	}
	// A letter inside a word does not start a match.
	assert.Empty(t, searching(t, newTestModel().(Model), "uzq").paletteRows())
}
