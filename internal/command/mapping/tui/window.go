package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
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
	rows := windowRows(len(lines), cursor, h)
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
	start := 0
	switch {
	case n <= h:
		h = n
	case h < 3:
		return []int{cursor}
	default:
		start = max(0, min(cursor-(h-1)/2, n-h))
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
	}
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

// pickerView is a picker drawn in a window, and what a click on it lands on.
type pickerView struct {
	rows []int // the item on each line of the last draw, -1 for none
}

// draw shows p within height rows around its cursor.
func (v *pickerView) draw(p *picker.Picker, width, height int) string {
	lines, items := p.Lines(width)
	// A painted title ends each part in a reset, which would end the selected
	// row's bold with it.
	for i, l := range lines {
		if items[i] == p.Cursor() {
			const bold = "\x1b[1m"
			lines[i] = strings.TrimSuffix(strings.ReplaceAll(l, ansi.ResetStyle, ansi.ResetStyle+bold), bold)
		}
	}
	at := max(slices.Index(items, p.Cursor()), 0)
	v.rows = v.rows[:0]
	for _, line := range windowRows(len(lines), at, height) {
		item := -1
		if line >= 0 {
			item = items[line]
		}
		v.rows = append(v.rows, item)
	}
	return windowAround(lines, at, height)
}

// click moves p's cursor to the item drawn at row y.
func (v *pickerView) click(p *picker.Picker, y int) ClickResult {
	if y < 0 || y >= len(v.rows) || v.rows[y] < 0 {
		return ClickNothing
	}
	if v.rows[y] == p.Cursor() {
		return ClickAgain
	}
	p.SetCursor(v.rows[y])
	return ClickMoved
}

// clickForm moves the keyboard to the field f drew at row y, and no more: the
// host never sends a form enter, which would submit it.
func clickForm(f *field.Form, y int) (ClickResult, tea.Cmd) {
	switch i := f.FieldAt(y); i {
	case -1:
		return ClickNothing, nil
	case f.FocusedIndex():
		return ClickMoved, nil // focusing it again would wipe its error
	default:
		return ClickMoved, f.FocusIndex(i)
	}
}
