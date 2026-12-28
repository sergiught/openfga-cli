package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/apilog"
)

// shiftWheel turns the wheel with shift held over the region id.
func shiftWheel(t *testing.T, m Model, id string, b tea.MouseButton) Model {
	t.Helper()
	x, y := regionAt(t, m, id)
	return feed(t, m, tea.MouseWheelMsg{X: x, Y: y, Button: b, Mod: tea.ModShift})
}

func TestShiftAndTheWheelPanTheDiagram(t *testing.T) {
	m := loadedFocused(stressGraph(t)).(Model)
	y := m.graphTarget
	m = shiftWheel(t, m, "scroll:graph", tea.MouseWheelDown)
	assert.Equal(t, graphColStep, m.graphVP.XOffset())
	m = shiftWheel(t, m, "scroll:graph", tea.MouseWheelUp)
	assert.Zero(t, m.graphVP.XOffset())
	assert.Equal(t, y, m.graphTarget, "it doesn't scroll down")
}

func TestShiftAndTheWheelPanTheTree(t *testing.T) {
	m := clickID(t, playground(t, 90, 24), nav(secQuery))
	m.showRes = true
	m.View()
	m.resVP.SetContent(strings.Repeat(strings.Repeat("abcdefghij", 30)+"\n", 60))
	m.resVP.SetXOffset(0)
	wheel := func(b tea.MouseButton) {
		got, _ := m.handleWheel(tea.MouseWheelMsg{X: 45, Y: 10, Button: b, Mod: tea.ModShift})
		m = got.(Model)
	}
	wheel(tea.MouseWheelDown)
	assert.Equal(t, graphColStep, m.resVP.XOffset())
	wheel(tea.MouseWheelUp)
	assert.Zero(t, m.resVP.XOffset())
	assert.Zero(t, m.resVP.YOffset())
}

// The text of the editor moves and the cursor stays; the next key brings the
// text back to a cursor out of view.
func TestShiftAndTheWheelPanTheEditor(t *testing.T) {
	m := clickID(t, playground(t, 90, 30), nav(secModel))
	m = press(t, press(t, m, "e"), "i")
	for _, r := range strings.Repeat("abcdefghij", 12) + "KLM" {
		m = press(t, m, string(r))
	}
	m = pressAll(t, m, "esc", "0")
	cur := m.editor.Cursor()
	require.NotContains(t, ansi.Strip(m.View().Content), "KLM")

	for range 40 {
		m = shiftWheel(t, m, "scroll:editor", tea.MouseWheelDown)
	}
	assert.Contains(t, ansi.Strip(m.View().Content), "ijKLM", "it stops at the end of the longest line")
	assert.Equal(t, cur, m.editor.Cursor())

	// A press finds the letter drawn there, and the text stays under it.
	x, y := cellOf(t, m, "KLM")
	pressed := pressAt(t, m, x+1, y)
	assert.Equal(t, 'L', pressed.editor.Line(cur.Row)[pressed.editor.Cursor().Col])
	nx, _ := cellOf(t, pressed, "KLM")
	assert.Equal(t, x, nx)

	back := press(t, m, "l")
	assert.Contains(t, ansi.Strip(back.View().Content), "abcdefghij")
	assert.NotContains(t, ansi.Strip(back.View().Content), "KLM")
	for range 40 {
		m = shiftWheel(t, m, "scroll:editor", tea.MouseWheelUp)
	}
	assert.Contains(t, ansi.Strip(m.View().Content), "abcdefghij")
}

// The selected request's URL moves only as far as its end.
func TestShiftAndTheWheelMoveTheURL(t *testing.T) {
	t.Parallel()
	for url, moves := range map[string]bool{"/stores/1": false, "/" + strings.Repeat("long/", 40) + "END": true} {
		m := playground(t, 90, 30)
		m.recorder = apilog.NewRecorder(apiLogHistory)
		m.recorder.Add(apilog.Entry{Method: "GET", Status: 200, StatusText: "200 OK", URL: "https://api.example.com" + url})
		m = clickID(t, m, nav(secAPILogs))
		for range 60 {
			m = shiftWheel(t, m, "list:apilog", tea.MouseWheelDown)
		}
		assert.Equal(t, moves, m.apiLogHScroll > 0, url)
		if moves {
			assert.Contains(t, ansi.Strip(m.View().Content), "long/long/END")
		}
		for range 60 {
			m = shiftWheel(t, m, "list:apilog", tea.MouseWheelUp)
		}
		assert.Zero(t, m.apiLogHScroll, url)
	}
}

func TestShiftAndTheWheelDoNothingWhereNothingIsHidden(t *testing.T) {
	m := clickID(t, playground(t, 150, 42), nav(secTuples))
	before := m.View().Content
	m = shiftWheel(t, m, "list:tuples", tea.MouseWheelDown)
	assert.Equal(t, before, m.View().Content)
}
