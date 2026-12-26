package playground

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
)

var editorSizes = [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}}

// numberedModel is n lines, each telling which one it is.
func numberedModel(n int) string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = "type number" + strconv.Itoa(i)
	}
	return strings.Join(lines, "\n")
}

func editorOn(t *testing.T, dsl string, w, h int) Model {
	t.Helper()
	configtest.Isolate(t)
	return sized(t, openEditorOn(t, dsl).(Model), w, h)
}

func normalMode(t *testing.T, m Model) Model {
	t.Helper()
	return feed(t, m, key("esc"))
}

func keysIn(t *testing.T, m Model, s string) Model {
	t.Helper()
	return typeKeys(m, s).(Model)
}

func area(t *testing.T, m Model, id string) hit.Rect {
	t.Helper()
	view := seen(m)
	r, ok := m.sh.Regions().Find(id)
	require.True(t, ok, "no %q\n%s", id, view)
	return r
}

// textAt presses x cells into the text of the n-th row shown; a negative x
// falls in the line numbers.
func textAt(t *testing.T, m Model, x, n int) Model {
	t.Helper()
	r := area(t, m, "scroll:editor")
	gutter := len(strconv.Itoa(m.editor.LineCount())) + 2
	m.guard = hit.Repeat{}
	return pressAt(t, m, r.X+gutter+x, r.Y+n)
}

func cursorAt(m Model) vimedit.Pos { return m.editor.Cursor() }

func TestPressingALetterPutsTheCursorThere(t *testing.T) {
	m := editorOn(t, numberedModel(8), 150, 42)
	for _, size := range editorSizes {
		m = sized(t, m, size[0], size[1])
		m = textAt(t, m, 5, 2)
		assert.Equal(t, vimedit.Pos{Row: 2, Col: 5}, cursorAt(m), "at %v", size)
		m = textAt(t, m, 3, 1)
		assert.Equal(t, vimedit.Pos{Row: 1, Col: 3}, cursorAt(m), "at %v", size)
	}
}

// A press keeps Insert and Normal mode and ends anything else, so that no later
// key finishes what was half typed somewhere it was not meant for.
func TestPressingKeepsInsertAndDropsWhatIsHalfTyped(t *testing.T) {
	for keys, mode := range map[string]vimedit.Mode{
		"": vimedit.Normal, "i": vimedit.Insert, "v": vimedit.Normal,
		"V": vimedit.Normal, ":wq": vimedit.Normal, "3": vimedit.Normal,
	} {
		m := keysIn(t, normalMode(t, editorOn(t, numberedModel(8), 100, 30)), keys)
		m = textAt(t, m, 5, 2)
		assert.Equal(t, mode, m.editor.Mode(), keys)
		assert.Empty(t, m.editor.CommandLine(), keys)
		assert.Empty(t, m.editor.Pending(), keys)
		assert.Equal(t, numberedModel(8), m.editor.Value(), keys)
		assert.Equal(t, vimedit.Pos{Row: 2, Col: 5}, cursorAt(m), keys)
	}
}

func TestPressingDropsAPendingDelete(t *testing.T) {
	m := keysIn(t, normalMode(t, editorOn(t, numberedModel(8), 100, 30)), "d")
	m = textAt(t, m, 5, 2)
	m = keysIn(t, m, "j")
	assert.Equal(t, numberedModel(8), m.editor.Value())
	assert.Equal(t, vimedit.Pos{Row: 3, Col: 5}, cursorAt(m))
}

func TestPressingBesideTheText(t *testing.T) {
	m := normalMode(t, editorOn(t, "model\n  schema 1.1\ntype user", 80, 24))

	m = textAt(t, m, 40, 1)
	assert.Equal(t, vimedit.Pos{Row: 1, Col: 11}, cursorAt(m), "past the end of a line")
	m = textAt(t, m, 2, 9)
	assert.Equal(t, vimedit.Pos{Row: 2, Col: 2}, cursorAt(m), "below the text")
	m = textAt(t, m, -1, 1)
	assert.Equal(t, vimedit.Pos{Row: 1, Col: 0}, cursorAt(m), "in the line numbers")
}

func TestPressingTheLineNumbersOfAScrolledLineGoesToItsStart(t *testing.T) {
	m := normalMode(t, editorOn(t, strings.Repeat("a", 300), 80, 24))
	m = keysIn(t, m, "$")
	m = textAt(t, m, -2, 0)
	assert.Equal(t, vimedit.Pos{}, cursorAt(m))
}

func TestTheWheelScrollsTheEditorAndTheCursorFollows(t *testing.T) {
	m := normalMode(t, editorOn(t, numberedModel(200), 150, 42))
	for _, size := range editorSizes {
		m = sized(t, m, size[0], size[1])
		top := m.editorTop
		m = wheelID(t, m, "scroll:editor", 2)
		assert.Equal(t, top+6, m.editorTop, "at %v", size)
		assert.Contains(t, seen(m), "number"+strconv.Itoa(cursorAt(m).Row), "at %v", size)
		assert.GreaterOrEqual(t, cursorAt(m).Row, m.editorTop, "at %v", size)
		m = wheelID(t, m, "scroll:editor", -1)
		assert.Equal(t, top+3, m.editorTop, "at %v", size)
	}
}

func TestTheWheelBesideTheEditorLeavesIt(t *testing.T) {
	m := normalMode(t, editorOn(t, "type\n"+numberedModel(200), 150, 42))
	m = wheelID(t, m, "do:editor-error", 2)
	assert.Zero(t, m.editorTop)
}

// A wheel turn would move where a pending operator or command line acts.
func TestTheWheelWaitsForAHalfTypedCommand(t *testing.T) {
	for _, keys := range []string{"d", "3", ":s/a"} {
		m := keysIn(t, normalMode(t, editorOn(t, numberedModel(200), 100, 30)), keys)
		line, pending := m.editor.CommandLine(), m.editor.Pending()
		m = wheelID(t, m, "scroll:editor", 3)
		assert.Zero(t, m.editorTop, keys)
		assert.Equal(t, vimedit.Pos{}, cursorAt(m), keys)
		assert.Equal(t, line, m.editor.CommandLine(), keys)
		assert.Equal(t, pending, m.editor.Pending(), keys)
	}
}

func TestTheEditorScrollbarIsPressedAndDragged(t *testing.T) {
	m := normalMode(t, editorOn(t, numberedModel(200), 150, 42))
	for _, size := range editorSizes {
		m = sized(t, m, size[0], size[1])
		bar := area(t, m, "scrollbar:editor")
		rows := m.editorViewportRows()
		require.Equal(t, rows, bar.H, "at %v", size)

		m.guard = hit.Repeat{}
		m = feed(t, m, tea.MouseClickMsg{X: bar.X, Y: bar.Y + bar.H - 1, Button: tea.MouseLeft})
		assert.Equal(t, 200-rows, m.editorTop, "pressed at the end, at %v", size)
		assert.Contains(t, seen(m), "number199", "at %v", size)
		m = feed(t, m, tea.MouseMotionMsg{X: bar.X, Y: bar.Y, Button: tea.MouseLeft})
		assert.Zero(t, m.editorTop, "dragged to the start, at %v", size)
		assert.Less(t, cursorAt(m).Row, rows, "at %v", size)
		m = feed(t, m, tea.MouseReleaseMsg{X: bar.X, Y: bar.Y, Button: tea.MouseLeft})
		assert.False(t, m.Dragging())
	}
}

func TestAShortModelHasNoScrollbar(t *testing.T) {
	m := editorOn(t, "model", 80, 24)
	seen(m)
	_, ok := m.sh.Regions().Find("scrollbar:editor")
	assert.False(t, ok)
}

func TestPressingTheErrorGoesToIt(t *testing.T) {
	src := "model\n  schema 1.1\ntype user\n  relations\n    define x [user]\n" + numberedModel(100)
	m := normalMode(t, editorOn(t, src, 150, 42))
	require.NotEmpty(t, m.editorDiags)
	d := m.editorDiags[0]
	m = wheelID(t, m, "scroll:editor", 20)
	for _, size := range editorSizes {
		m = sized(t, m, size[0], size[1])
		m = clickID(t, m, "do:editor-error")
		assert.Equal(t, d.Line, cursorAt(m).Row, "at %v", size)
		assert.LessOrEqual(t, m.editorTop, d.Line, "at %v", size)
		assert.Contains(t, seen(m), "define x", "at %v", size)
	}
}

func TestTheCursorsLineIsRaised(t *testing.T) {
	style.Apply(theme.Default())
	m := normalMode(t, editorOn(t, "model\n  schema 1.1\ntype user", 80, 24))
	m = keysIn(t, m, "j")
	rows := strings.Split(m.editorPane(40, 3), "\n")
	require.Len(t, rows, 3)
	assert.Contains(t, rows[1], "48;2;")
	assert.Equal(t, 40, ansi.StringWidth(rows[1]), "raised to the edge")
	assert.NotContains(t, rows[0], "48;2;")
	assert.NotContains(t, rows[2], "48;2;")
}

func TestALongWideLineKeepsOneRowPerLine(t *testing.T) {
	src := "zz " + strings.Repeat("漢字", 16) + "\nmodel\ntype user"
	m := normalMode(t, editorOn(t, src, 60, 16))
	m = textAt(t, m, 2, 1)
	m = keysIn(t, m, "rQ")
	assert.Equal(t, "moQel", string(m.editor.Line(1)))
}

// Lines of runes that are drawn as one glyph, wider or narrower than the runes
// counted one by one.
var (
	heart  = strings.Repeat("# \u2764\ufe0f ab", 40)
	family = strings.Repeat("# \U0001F468\u200d\U0001F469\u200d\U0001F467 ab", 40)
	flag   = strings.Repeat("# \U0001F1F7\U0001F1F4 ab", 40)
)

func joined(line string) bool { return line == heart || line == family || line == flag }

func TestJoinedRunesLeaveTheScrollbarInItsColumn(t *testing.T) {
	m := normalMode(t, editorOn(t, "# \u2764\ufe0f\n"+heart+"\n"+family+"\n"+flag+"\n"+numberedModel(200), 150, 42))
	for _, size := range [][2]int{{150, 42}, {60, 16}} {
		m = sized(t, m, size[0], size[1])
		bar := area(t, m, "scrollbar:editor")
		require.Equal(t, m.editorViewportRows(), bar.H, "at %v", size)
		width := m.editorPaneWidth(bar.H)
		for i, row := range strings.Split(m.editorPane(width, bar.H), "\n") {
			assert.Equal(t, width, ansi.StringWidth(row), "row %d at %v", i, size)
		}
		for _, row := range strings.Split(seen(m), "\n")[bar.Y : bar.Y+bar.H] {
			assert.Contains(t, []string{"┃", "│"}, ansi.Cut(row, bar.X, bar.X+1), "at %v: %q", size, row)
		}
	}
}

// Whatever the letters take and however far the pane is scrolled, its rows are
// as wide as the pane and a press on a drawn letter lands on that letter.
func TestTheEditorIsDrawnByCells(t *testing.T) {
	t.Parallel()
	for name, line := range map[string]string{
		"ascii": "abcdefghijklmnopqrstuvwxyz",
		"wide":  "漢字仮名交文章中国語日本一二三四五六",
		"marks": "ab\u0301cd\u0302efghij\u0303klmnopq\u0304rstuvw",
		"mixed": "a漢b字\tc\u200bd仮e\u0301f名gh交ij文kl章",
		"ideo":  "# 東京\u3000駅 end of the line",
		"blank": "ab\u2060cd\u00adef\u2028gh\u3164ij klmnop",
		"comb":  "a\u0301\u3000b\u0302\u2060c end of it",
		"heart": heart,
		"zwj":   family,
		"flag":  flag,
	} {
		for _, width := range []int{12, 13} {
			m := newPaneModel(line+"\n"+line, 80)
			normal := vimedit.Key{Name: "esc"}
			m.editor.HandleKey(normal)
			for col := range len([]rune(line)) {
				m.editor.SetCursor(vimedit.Pos{Col: col})
				for row, drawn := range strings.Split(m.editorPane(width, 2), "\n") {
					at := []any{"%s, %d wide, cursor %d, row %d: %q", name, width, col, row, ansi.Strip(drawn)}
					require.Equal(t, width, ansi.StringWidth(drawn), at...)
					// Beside runes that join, a press may be a cell off.
					if joined(line) {
						continue
					}
					x := 0
					for _, r := range ansi.Strip(drawn) {
						// The gutter is three cells: marker, number and space.
						if x >= 3 && r != ' ' && ansi.StringWidth(string(r)) > 0 {
							for cell := range ansi.StringWidth(string(r)) {
								got := m.editorColAt(row, x+cell, width)
								under := string(m.editor.Line(row)[got])
								if style.Invisible([]rune(under)[0]) {
									under = "·" // drawn as a dot, one cell like any letter
								}
								require.Equal(t, string(r), under, at...)
							}
						}
						x += ansi.StringWidth(string(r))
					}
				}
				if joined(line) {
					continue
				}
				require.Contains(t, m.editorPane(width, 1), "\x1b[7", "%s: cursor %d is off screen", name, col)
			}
		}
	}
}
