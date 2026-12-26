package vimedit

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
)

// SetCursor puts the cursor on p, clamped to the text. It drops a half-typed
// command and ends a Visual selection; Insert mode stays.
func (e *Editor) SetCursor(p Pos) {
	switch {
	case e.inVisual():
		e.exitVisual()
	case e.mode == Command:
		e.mode = Normal
	case e.mode == Insert:
		e.moveInInsert()
	}
	e.cancel()
	e.status = ""
	e.row, e.col = p.Row, p.Col
	e.clamp()
	e.want = e.col
}

// Scroll moves the view by rows and, as vim's ctrl+e and ctrl+y do, takes the
// cursor along only as far as it takes to keep it in view. A selection or a
// half-typed command stays. It starts from the row given to SetTop; read the
// new one with Top.
func (e *Editor) Scroll(rows int) {
	e.top = max(0, min(e.top+rows, e.lastRow()))
	row := max(e.top, min(e.row, e.top+e.vpHeight-1, e.lastRow()))
	if row == e.row {
		return
	}
	if e.mode == Insert {
		e.moveInInsert()
	}
	e.row, e.col = row, e.colFor(row)
	if e.mode == Insert {
		// Insert mode may sit after the last rune.
		e.col = len(e.lines[row])
		if e.want >= 0 {
			e.col = min(e.want, e.col)
		}
	}
}

// Top is the first visible row, as set by SetTop or moved by Scroll.
func (e *Editor) Top() int { return e.top }

// ColAt is the column of the rune drawn cell cells to the right of the start of
// a line shown from column from, and len(line) past its end. A wide rune takes
// two cells and a combining mark none; a tab, a control rune or a hidden one is
// drawn as a space.
func ColAt(line []rune, from, cell int) int {
	col, x := max(0, min(from, len(line))), 0
	for ; col < len(line); col++ {
		if x += CellWidth(line[col]); x > max(cell, 0) {
			break
		}
	}
	return col
}

// CellWidth is the number of cells r is drawn in, as ColAt counts them.
func CellWidth(r rune) int {
	switch {
	case r >= 0x20 && r < 0x7f:
		return 1
	case r < 0x20, r >= 0x7f && r <= 0x9f,
		r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200b, r == 0xfeff:
		return 1
	case style.Invisible(r):
		// Drawn as a dot, in as many cells as it takes, one at the least.
		return max(1, ansi.StringWidth(string(r)))
	}
	return ansi.StringWidth(string(r))
}
