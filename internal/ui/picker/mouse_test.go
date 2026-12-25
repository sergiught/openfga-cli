package picker

import (
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// draw returns the plain lines of the view and its regions.
func draw(t *testing.T, p *Picker, width, rows int) ([]string, hit.Map) {
	t.Helper()
	out, m := hit.Scan(p.ViewRows(width, rows), "", nil)
	return strings.Split(ansi.Strip(out), "\n"), m
}

// pressAt presses the cell and returns the value then highlighted.
func pressAt(t *testing.T, p *Picker, m hit.Map, x, y int) string {
	t.Helper()
	h, ok := m.Press(x, y)
	require.True(t, ok, "nothing at %d,%d", x, y)
	require.True(t, p.Press(h))
	return p.Selected().Value
}

func letters(n int) *Picker {
	var items []Item
	for i := range n {
		s := string(rune('a' + i))
		items = append(items, Item{Title: s, Value: s})
	}
	p := New(items)
	p.SetName("m")
	return p
}

func TestUnnamedPickerHasNoRegions(t *testing.T) {
	p := testPicker()
	view := p.View(30)
	assert.Equal(t, view, hit.Strip(view))
	assert.False(t, p.Press(hit.Hit{ID: "row::1"}))
}

func TestRowsArePressedOverTheirFullWidth(t *testing.T) {
	p := testPicker()
	p.SetName("m")
	lines, m := draw(t, p, 30, 0)
	require.Len(t, lines, 5)
	for y, l := range lines {
		assert.Equal(t, 30, lipgloss.Width(l), "line %d", y)
	}
	// alpha and its description, then beta and its own, then gamma.
	for y, want := range []string{"a", "a", "b", "b", "c"} {
		assert.Equal(t, want, pressAt(t, p, m, 29, y), "line %d", y)
	}
}

func TestPressIgnoresOtherRegions(t *testing.T) {
	p := letters(3)
	draw(t, p, 10, 0)
	for _, id := range []string{"row:other:1", "row:m:9", "row:m:-1", "row:m:x", "key:q"} {
		assert.False(t, p.Press(hit.Hit{ID: id}), id)
	}
	assert.Equal(t, 0, p.Cursor())
}

func TestPressInAWindowChoosesTheRowDrawn(t *testing.T) {
	p := letters(10)
	p.SetCursor(7)
	lines, m := draw(t, p, 10, 3)
	assert.Contains(t, lines[0], "g")
	assert.Equal(t, "g", pressAt(t, p, m, 0, 0))
	again, _ := draw(t, p, 10, 3)
	assert.Contains(t, again[0], "g", "the view stays under the pointer")
}

func TestWheelMovesTheViewNotTheSelection(t *testing.T) {
	p := letters(10)
	draw(t, p, 10, 4)

	p.Wheel(3)
	lines, m := draw(t, p, 10, 4)
	assert.Contains(t, lines[0], "d")
	assert.Equal(t, 0, p.Cursor())
	assert.Equal(t, "e", pressAt(t, p, m, 0, 1))

	p.Wheel(100)
	lines, _ = draw(t, p, 10, 4)
	assert.Contains(t, lines[3], "j")
	p.Wheel(-1)
	lines, _ = draw(t, p, 10, 4)
	assert.Contains(t, lines[3], "i", "no notch is lost past the end")

	p.Wheel(-100)
	lines, _ = draw(t, p, 10, 4)
	assert.Contains(t, lines[0], "a")

	p.Move(1)
	lines, _ = draw(t, p, 10, 4)
	assert.Contains(t, strings.Join(lines, "\n"), "▎ f", "a key brings the selection back")
}

func TestGroupHeadingsAreNoRegion(t *testing.T) {
	p := New([]Item{
		{Title: "one", Value: "1", Group: "Go to"},
		{Title: "two", Value: "2", Group: "Go to"},
		{Title: "three", Value: "3", Group: "Do"},
	})
	p.SetName("m")
	lines, m := draw(t, p, 20, 0)
	require.Len(t, lines, 5)
	assert.Equal(t, "Go to", strings.TrimSpace(lines[0]))
	assert.Equal(t, "Do", strings.TrimSpace(lines[3]))
	for _, y := range []int{0, 3} {
		_, ok := m.Press(1, y)
		assert.False(t, ok, "heading on line %d", y)
	}
	assert.Equal(t, "3", pressAt(t, p, m, 1, 4))
	p.Move(1)
	assert.Equal(t, "1", p.Selected().Value, "keys step over headings")
}

func TestLinesAreRegionsForAHostThatWindows(t *testing.T) {
	p := letters(5)
	lines, _ := p.Lines(10)
	_, m := hit.Scan(strings.Join(lines[2:], "\n"), "", nil)
	assert.Equal(t, "d", pressAt(t, p, m, 0, 1))
}

// A press holds a View's window as the wheel does, so the row stays under the
// pointer until a key moves the cursor.
func TestAPressHoldsTheView(t *testing.T) {
	p := letters(30)
	p.SetCursor(15)
	var win View
	draw := func() ([]string, hit.Map) {
		out, m := hit.Scan(win.Draw(p, 10, 8), "", nil)
		return strings.Split(ansi.Strip(out), "\n"), m
	}
	_, m := draw()
	on := pressAt(t, p, m, 0, 6)
	for range 3 {
		_, m = draw()
		require.Equal(t, on, pressAt(t, p, m, 0, 6))
	}
	p.Move(8)
	lines, _ := draw()
	assert.Contains(t, strings.Join(lines, "\n"), "▎ "+p.Selected().Value, "a key brings the cursor into view")
}

// A window that shrinks after a press still shows the row that was pressed: the
// keys act on it. One the wheel moved keeps its place.
func TestAPressedRowStaysInAWindowThatShrinks(t *testing.T) {
	var win View
	for name, draw := range map[string]func(p *Picker, rows int) string{
		"View":     func(p *Picker, rows int) string { return win.Draw(p, 10, rows) },
		"ViewRows": func(p *Picker, rows int) string { return p.ViewRows(10, rows) },
	} {
		wheel := func(p *Picker, rows int) { win.Wheel(rows); p.Wheel(rows) }
		for _, wheeled := range []bool{false, true} {
			win = View{}
			p := letters(30)
			_, m := hit.Scan(draw(p, 20), "", nil)
			if wheeled {
				wheel(p, 3)
				_, m = hit.Scan(draw(p, 20), "", nil)
			}
			on := pressAt(t, p, m, 0, 18)
			require.Contains(t, ansi.Strip(draw(p, 20)), "▎ "+on, name)
			for _, rows := range []int{8, 5, 20} {
				assert.Contains(t, ansi.Strip(draw(p, rows)), "▎ "+on, "%s at %d rows, wheeled before: %v", name, rows, wheeled)
			}
			wheel(p, -100)
			assert.NotContains(t, ansi.Strip(draw(p, 8)), "▎", "%s: the wheel leaves the row behind", name)
			assert.NotContains(t, ansi.Strip(draw(p, 7)), "▎", "%s: and keeps its place", name)
		}
	}
}
