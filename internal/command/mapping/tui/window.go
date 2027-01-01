package tui

import "github.com/sergiught/openfga-cli/internal/ui/picker"

// windowAround returns at most h of lines, keeping line cursor in view, with
// "↑ N more" / "↓ N more" in place of the first or last visible line when
// lines are hidden above or below. h < 3 shows the cursor line alone.
//
// The host pane never scrolls or clips a component, so a component taller than
// its height has to cut itself down, and say what it cut.
func windowAround(lines []string, cursor, h int) string {
	return picker.Around(lines, cursor, h)
}

// moreMark stands for n lines hidden the way arrow points.
func moreMark(arrow string, n int) string { return picker.MoreMark(arrow, n) }

// pickerView is a picker drawn in a window, which the wheel moves.
type pickerView = picker.View
