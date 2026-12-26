package tui

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const iteratorRule = `version: "1"
rules:
  - name: alpha
    when: input.type == "a"
    iterator:
      source: input.data.items
      as: item
      tuples:
        - {user: "user:{{ item }}", relation: viewer, object: "doc:1"}
        - {user: "user:{{ item }}", relation: editor, object: "doc:1"}
`

// Clearing the source takes the iterator's tuples with it, so it asks first,
// and undo brings them back.
func TestClearingAnIteratorSourceAsksAndCanBeUndone(t *testing.T) {
	h := loadedWs(t, iteratorRule)
	before := docText(t, &h.w.doc)
	openPart(h, 3)
	require.IsType(t, &iterHub{}, h.topOf(h.w.active))
	h.press("enter", "ctrl+u", "esc")
	h.run()
	view := h.view()
	assert.Contains(t, view, "Delete this iterator?")
	assert.Contains(t, view, "input.data.items and its 2 tuples")
	assert.Equal(t, before, docText(t, &h.w.doc), "nothing goes before the answer")

	h.press("esc")
	h.run()
	require.IsType(t, &iterHub{}, h.topOf(h.w.active))
	assert.Equal(t, before, docText(t, &h.w.doc))

	h.press("enter", "ctrl+u", "esc", "y")
	h.run()
	require.Nil(t, h.w.doc.Rules[0].Iterator)
	view = h.view()
	assert.Contains(t, view, "Deleted iterator")
	assert.Contains(t, view, "u undo")
	assert.Contains(t, view, "not set")

	h.undo()
	assert.Equal(t, before, docText(t, &h.w.doc))
	assert.Contains(t, h.view(), "2 tuples")
}
