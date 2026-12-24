package tui

import (
	"fmt"
	"slices"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/picker"
)

// windowAround returns at most h of lines, keeping line cursor in view, with
// "↑ N more" / "↓ N more" in place of the first or last visible line when
// lines are hidden above or below. h < 3 shows the cursor line alone.
//
// The host pane never scrolls or clips a component, so a component taller than
// its height has to cut itself down, and say what it cut.
func windowAround(lines []string, cursor, h int) string {
	return windowed(lines, windowRows(len(lines), cursor, h))
}

// windowed draws the rows of a window over lines: a line, or a "more" mark.
func windowed(lines []string, rows []int) string {
	out := make([]string, len(rows))
	for i, at := range rows {
		switch {
		case at >= 0:
			out[i] = lines[at]
		case i == 0:
			out[i] = moreMark("↑", rows[1])
		default:
			out[i] = moreMark("↓", len(lines)-1-rows[i-1])
		}
	}
	return strings.Join(out, "\n")
}

// windowRows is what windowAround shows of n lines: the line on each of its
// rows, -1 for a "more" mark.
func windowRows(n, cursor, h int) []int {
	if n == 0 || h < 1 {
		return nil
	}
	cursor = max(0, min(cursor, n-1))
	switch {
	case n <= h:
		return windowFrom(n, 0, n)
	case h < 3:
		return []int{cursor}
	}
	start := max(0, min(cursor-(h-1)/2, n-h))
	// An indicator takes over the edge line, so the cursor must sit clear of it.
	for range 3 {
		end := start + h
		switch {
		case start > 0 && cursor <= start:
			start = max(0, cursor-1)
		case end < n && cursor >= end-1:
			start = min(n-h, cursor+2-h)
		}
	}
	return windowFrom(n, start, h)
}

// windowFrom is the h rows of n lines that begin at line start.
func windowFrom(n, start, h int) []int {
	rows := make([]int, h)
	for i := range rows {
		rows[i] = start + i
	}
	if start > 0 {
		rows[0] = -1
	}
	if start+h < n {
		rows[h-1] = -1
	}
	return rows
}

func moreMark(arrow string, n int) string {
	return lipgloss.NewStyle().Foreground(style.Faintc).Render(icons.ASCII(fmt.Sprintf("%s %d more", arrow, n)))
}

// pickerView is a picker drawn in a window, which the wheel moves.
type pickerView struct {
	start, last int  // the first line of the window, and the furthest it can be
	cursor      int  // the picker's, at the last draw
	wheeled     bool // the window stays put until the cursor moves
}

// draw shows p within height rows around its cursor.
func (v *pickerView) draw(p *picker.Picker, width, height int) string {
	lines, items := p.Lines(width)
	// A painted title ends each part in a reset, which would end the selected
	// row's bold with it.
	for i, l := range lines {
		if items[i] == p.Cursor() {
			const bold = "\x1b[1m"
			l = strings.ReplaceAll(l, ansi.ResetStyle, ansi.ResetStyle+bold)
			// The last one has nothing left to embolden, and would stay open.
			if j := strings.LastIndex(l, ansi.ResetStyle+bold); j >= 0 {
				l = l[:j] + ansi.ResetStyle + l[j+len(ansi.ResetStyle+bold):]
			}
			lines[i] = l
		}
	}
	at := max(slices.Index(items, p.Cursor()), 0)
	rows := windowRows(len(lines), at, height)
	v.last = max(len(lines)-height, 0)
	switch {
	case v.wheeled && v.cursor == p.Cursor() && height >= 3 && v.last > 0:
		v.start = min(v.start, v.last)
		rows = windowFrom(len(lines), v.start, height)
	case len(rows) > 1:
		v.wheeled, v.start = false, max(rows[1]-1, 0)
	default:
		v.wheeled, v.start = false, 0
	}
	v.cursor = p.Cursor()
	return windowed(lines, rows)
}

func (v *pickerView) wheel(rows int) {
	v.start, v.wheeled = max(min(v.start+rows, v.last), 0), true
}
