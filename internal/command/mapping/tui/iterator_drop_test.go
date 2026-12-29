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

// An As changed in the same form stays, whichever field was edited first and
// whatever the answer is.
func TestAskingAboutAnIteratorKeepsTheNewAs(t *testing.T) {
	for name, keys := range map[string][]string{
		"as first":     {"tab", "end", "2", "shift+tab", "ctrl+u", "esc"},
		"source first": {"ctrl+u", "tab", "end", "2", "esc"},
	} {
		t.Run(name, func(t *testing.T) {
			h := loadedWs(t, iteratorRule)
			openPart(h, 3)
			h.press(append([]string{"enter"}, keys...)...)
			h.run()
			require.Contains(t, h.view(), "Delete this iterator?")
			h.press("n")
			h.run()
			it := h.w.doc.Rules[0].Iterator
			assert.Equal(t, "item2", it.As)
			assert.Equal(t, "input.data.items", it.Source)

			h = loadedWs(t, iteratorRule)
			openPart(h, 3)
			h.press(append([]string{"enter"}, keys...)...)
			h.press("y")
			h.run()
			require.Nil(t, h.w.doc.Rules[0].Iterator)
			h.undo()
			require.NotNil(t, h.w.doc.Rules[0].Iterator)
			assert.Equal(t, "item2", h.w.doc.Rules[0].Iterator.As)
			assert.Equal(t, "input.data.items", h.w.doc.Rules[0].Iterator.Source)
		})
	}
}

// A press on Rules applies the form it leaves; the question that raises stays up.
func TestAPressOnRulesKeepsTheQuestionAboutTheIterator(t *testing.T) {
	h := loadedWs(t, iteratorRule)
	h.resize(140, 40)
	before := docText(t, &h.w.doc)
	openPart(h, 3)
	h.press("enter", "ctrl+u")
	h.clickID("nav:0")
	h.run()
	assert.Contains(t, h.view(), "Delete this iterator?")
	assert.Equal(t, before, docText(t, &h.w.doc), "nothing goes before the answer")

	h.press("esc")
	h.run()
	assert.Equal(t, before, docText(t, &h.w.doc))
	assert.NotContains(t, h.view(), "Delete this iterator?")
}
