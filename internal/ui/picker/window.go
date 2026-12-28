package picker

import (
	"fmt"
	"slices"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// Around returns at most h of lines, keeping line cursor in view, with
// "↑ N more" / "↓ N more" in place of the first or last visible line when
// lines are hidden above or below. h < 3 shows the cursor line alone.
func Around(lines []string, cursor, h int) string {
	return windowed(lines, windowRows(len(lines), cursor, h), "")
}

// windowed draws the rows of a window over lines: a line, or a "more" mark after
// pad.
func windowed(lines []string, rows []int, pad string) string {
	out := make([]string, len(rows))
	for i, at := range rows {
		switch {
		case at >= 0:
			out[i] = lines[at]
		case i == 0:
			out[i] = pad + MoreMark("↑", rows[1])
		default:
			out[i] = pad + MoreMark("↓", len(lines)-1-rows[i-1])
		}
	}
	return strings.Join(out, "\n")
}

// windowRows is what Around shows of n lines: the line on each of its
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

// MoreMark is the line that stands for n lines hidden the way arrow points.
func MoreMark(arrow string, n int) string {
	return lipgloss.NewStyle().Foreground(style.Faintc).Render(icons.ASCII(fmt.Sprintf("%s %d more", arrow, n)))
}

// View is a picker drawn in a window, which the wheel moves.
type View struct {
	start, last int  // the first line of the window, and the furthest it can be
	cursor      int  // the picker's, at the last draw
	wheeled     bool // the window stays put until the cursor moves
}

// Draw shows p within height rows around its cursor.
func (v *View) Draw(p *Picker, width, height int) string {
	lines, items := p.lines(width, []int{})
	at := max(slices.Index(items, p.Cursor()), 0)
	rows := windowRows(len(lines), at, height)
	v.last = max(len(lines)-height, 0)
	v.wheeled = v.wheeled && v.cursor == p.Cursor()
	var kept []int // the window as it was, where it may stay
	if height >= 3 && v.last > 0 {
		kept = windowFrom(len(lines), min(v.start, v.last), height)
	}
	switch {
	case v.wheeled && kept != nil,
		p.held && slices.ContainsFunc(kept, func(i int) bool { return i >= 0 && items[i] == p.Cursor() }):
		v.start = min(v.start, v.last)
		rows = kept
	case len(rows) > 1:
		v.wheeled, v.start = false, max(rows[1]-1, 0)
	default:
		v.wheeled, v.start = false, 0
	}
	v.cursor = p.Cursor()
	pad := ""
	if p.menu {
		pad = "  "
		lines, _ = p.lines(width, rows)
	}
	p.mark(width, lines, items)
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
	return windowed(lines, rows, pad)
}

// Wheel moves the window by rows, leaving the selection.
func (v *View) Wheel(rows int) {
	v.start, v.wheeled = max(min(v.start+rows, v.last), 0), true
}
