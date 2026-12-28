// Package styletest checks what a full-screen frame looks like cell by cell.
package styletest

import (
	"testing"

	"charm.land/lipgloss/v2"
)

// Painted fails t when a cell of a width×height frame would show the terminal's
// own background, or text in the terminal's own colour.
func Painted(t *testing.T, name, frame string, width, height int) {
	t.Helper()
	c := lipgloss.NewCanvas(width, height)
	c.Compose(lipgloss.NewLayer(frame))
	for y := range height {
		for x := range width {
			cell := c.CellAt(x, y)
			if cell != nil && cell.Width == 0 {
				continue // the second half of a wide character
			}
			what := ""
			switch {
			case cell == nil || cell.Style.Bg == nil:
				what = "background"
			case cell.Style.Fg == nil:
				what = "text colour"
			default:
				continue
			}
			t.Errorf("%s: column %d of row %d has the terminal's own %s", name, x, y, what)
			return
		}
	}
}
