package vimedit

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func newAt(t *testing.T, text, keys string) *Editor {
	t.Helper()
	e := New()
	e.SetValue(text)
	feed(&e, keys)
	return &e
}

const tenLines = "l0\nl1\nl2\nl3 long line\nl4\nl5\nl6\nl7\nl8\nl9"

func TestSetCursorClamps(t *testing.T) {
	e := newAt(t, "abc\n\nde", "<esc>")

	e.SetCursor(Pos{0, 99})
	assert.Equal(t, Pos{0, 2}, e.Cursor(), "normal mode stops on the last rune")
	e.SetCursor(Pos{99, 1})
	assert.Equal(t, Pos{2, 1}, e.Cursor())
	e.SetCursor(Pos{-1, -5})
	assert.Equal(t, Pos{0, 0}, e.Cursor())
	e.SetCursor(Pos{1, 3})
	assert.Equal(t, Pos{1, 0}, e.Cursor())
}

func TestSetCursorKeepsInsertMode(t *testing.T) {
	e := newAt(t, "abc\ndef", "X")

	e.SetCursor(Pos{1, 99})
	assert.Equal(t, Insert, e.Mode())
	assert.Equal(t, Pos{1, 3}, e.Cursor(), "insert mode may sit after the last rune")
	feed(e, "Y")
	assert.Equal(t, "Xabc\ndefY", e.Value())

	// As after an arrow key: undo and "." see only what was typed here.
	feed(e, "<esc>u")
	assert.Equal(t, "Xabc\ndef", e.Value())
}

func TestSetCursorSetsTheColumnForVerticalMoves(t *testing.T) {
	e := newAt(t, "abcdef\nabcdef", "<esc>$")

	e.SetCursor(Pos{0, 2})
	feed(e, "j")
	assert.Equal(t, Pos{1, 2}, e.Cursor())
}

func TestSetCursorEndsAPendingCommand(t *testing.T) {
	for _, keys := range []string{"d", "3", "f", "g", "\"", "ci"} {
		e := newAt(t, "one two\nthree", "<esc>"+keys)

		e.SetCursor(Pos{1, 0})
		assert.Empty(t, e.Pending(), keys)
		feed(e, "x")
		assert.Equal(t, "one two\nhree", e.Value(), keys)
	}
}

func TestSetCursorEndsACommandLine(t *testing.T) {
	for _, keys := range []string{":s/a", "/thr", "d/thr"} {
		e := newAt(t, "one two\nthree", "<esc>"+keys)

		e.SetCursor(Pos{1, 0})
		assert.Equal(t, Normal, e.Mode(), keys)
		assert.Empty(t, e.CommandLine(), keys)
		feed(e, "x")
		assert.Equal(t, "one two\nhree", e.Value(), keys)
	}
}

func TestSetCursorEndsASelection(t *testing.T) {
	for _, keys := range []string{"vll", "V"} {
		e := newAt(t, "abcdef\nghi", "<esc>"+keys)

		e.SetCursor(Pos{1, 1})
		assert.Equal(t, Normal, e.Mode(), keys)
		_, ok := e.Selection()
		assert.False(t, ok, keys)
		assert.Equal(t, Pos{1, 1}, e.Cursor(), keys)
		feed(e, ":'<,'>s/./X/<enter>")
		assert.Equal(t, "Xbcdef\nghi", e.Value(), "%s: the marks of the selection stay", keys)
	}
}

func scrolled(t *testing.T, keys string) *Editor {
	t.Helper()
	e := newAt(t, tenLines, keys)
	e.SetViewportHeight(4)
	e.SetTop(0)
	return e
}

func TestScrollMovesTheViewAndKeepsTheCursorInIt(t *testing.T) {
	e := scrolled(t, "<esc>jjl")

	e.Scroll(1)
	assert.Equal(t, 1, e.Top())
	assert.Equal(t, Pos{2, 1}, e.Cursor(), "still in view, so it stays")

	e.Scroll(3)
	assert.Equal(t, 4, e.Top())
	assert.Equal(t, Pos{4, 1}, e.Cursor(), "pushed to the first row in view")

	e.Scroll(-3)
	assert.Equal(t, 1, e.Top())
	assert.Equal(t, Pos{4, 1}, e.Cursor())

	e.Scroll(-1)
	assert.Equal(t, 0, e.Top())
	assert.Equal(t, Pos{3, 1}, e.Cursor(), "pushed to the last row in view")
}

func TestScrollStopsAtBothEnds(t *testing.T) {
	e := scrolled(t, "<esc>")

	e.Scroll(-3)
	assert.Equal(t, 0, e.Top())
	assert.Equal(t, Pos{0, 0}, e.Cursor())
	e.Scroll(100)
	assert.Equal(t, 9, e.Top(), "the last line may reach the first row, no further")
	assert.Equal(t, Pos{9, 0}, e.Cursor())
}

func TestScrollRemembersTheColumn(t *testing.T) {
	e := scrolled(t, "<esc>3Gfg")
	e.SetCursor(Pos{3, 8})

	e.Scroll(4)
	assert.Equal(t, Pos{4, 1}, e.Cursor())
	e.SetTop(4)
	e.Scroll(-4)
	assert.Equal(t, Pos{3, 8}, e.Cursor())
}

func TestScrollKeepsSelectionAndPendingCommand(t *testing.T) {
	e := scrolled(t, "<esc>v")
	e.Scroll(2)
	sel, ok := e.Selection()
	assert.True(t, ok)
	assert.Equal(t, Pos{0, 0}, sel.Start)
	assert.Equal(t, Pos{2, 0}, sel.End)

	e = scrolled(t, "<esc>2d")
	e.Scroll(2)
	assert.Equal(t, "2d", e.Pending())
	feed(e, "d")
	assert.Equal(t, "l0\nl1\nl4\nl5\nl6\nl7\nl8\nl9", e.Value())
}

func TestScrollInInsertMode(t *testing.T) {
	e := scrolled(t, "X<right>")

	e.Scroll(3)
	assert.Equal(t, Insert, e.Mode())
	assert.Equal(t, Pos{3, 2}, e.Cursor())
	feed(e, "Y<esc>u")
	assert.Equal(t, "Xl0\nl1\nl2\nl3 long line\nl4\nl5\nl6\nl7\nl8\nl9", e.Value(), "undo takes back only what was typed after the scroll")
}

func TestColAt(t *testing.T) {
	line := []rune("a\t世界b") // cells: a, tab, 世世, 界界, b
	for cell, want := range []int{0, 1, 2, 2, 3, 3, 4, 5, 5} {
		assert.Equal(t, want, ColAt(line, 0, cell), "cell %d", cell)
	}
	assert.Equal(t, 0, ColAt(line, 0, -3))
	assert.Equal(t, 2, ColAt(line, 2, 1), "scrolled sideways: counted from the first rune drawn")
	assert.Equal(t, 3, ColAt(line, 2, 2))
	assert.Equal(t, 5, ColAt(line, 9, 0))
	assert.Equal(t, 0, ColAt(nil, 0, 4))

	// A mark takes no cell; a hidden or control rune is drawn as a space.
	assert.Equal(t, 2, ColAt([]rune("e\u0301x"), 0, 1))
	assert.Equal(t, 1, ColAt([]rune("a\u200bx"), 0, 1))
	assert.Equal(t, 1, ColAt([]rune("a\x01x"), 0, 1))
}
