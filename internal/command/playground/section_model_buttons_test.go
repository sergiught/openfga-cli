package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
)

// titleTexts are the heading's buttons as they are asked for, in order.
func titleTexts(m Model) []string {
	var out []string
	for _, b := range m.titleButtons() {
		out = append(out, b.Label)
	}
	return out
}

// clickText presses on text wherever it is on screen.
func clickText(t *testing.T, m Model, text string) Model {
	t.Helper()
	x, y := cellOf(t, m, text)
	m.guard = hit.Repeat{}
	return pressAt(t, m, x, y)
}

// headingRow is the screen row the buttons are on.
func headingRow(t *testing.T, m Model, label string) string {
	t.Helper()
	for _, row := range strings.Split(seen(m), "\n") {
		if strings.Contains(row, label) {
			return row
		}
	}
	require.Fail(t, "no "+label, seen(m))
	return ""
}

// Editing is the diagram's one button. The rest is in the status row, to be
// pressed there, or in the palette.
func TestTheDiagramHasItsButtons(t *testing.T) {
	m := openSampleWithDSL(t, "github", 150, 42).(Model)
	assert.Equal(t, []string{"Edit"}, titleTexts(m))
	assert.Contains(t, headingRow(t, m, "Edit"), "Model")
	for _, hint := range []string{"e edit", "m switch model", "o optimize", "v cost view"} {
		assert.Contains(t, statusRow(m), hint)
	}
	for _, name := range []string{"Switch model", "Optimize model", "Benchmark model", "Cost view", "Reload"} {
		_, ok := paletteRow(m, name)
		assert.True(t, ok, "no palette row %q", name)
	}

	m = clickText(t, m, "v cost view")
	require.Equal(t, 1, m.graphView)
	m = clickText(t, m, "v diagram")
	assert.Equal(t, 0, m.graphView)
}

func TestTheNextTypeIsInThePaletteWhileOneIsSelected(t *testing.T) {
	m := openSampleWithDSL(t, "github", 80, 24).(Model)
	require.NotEmpty(t, m.graphSel)
	was := m.graphSel
	row, ok := paletteRow(m, "Select the next type")
	require.True(t, ok)
	nm, _ := row.run(m)
	assert.NotEqual(t, was, nm.(Model).graphSel)
}

func TestScrollingTheDefinitionIsHintedOnlyWhenItScrolls(t *testing.T) {
	m := openWithDefinition(t, "github", 150, 42).(Model)
	hinted := func(m Model) bool { return strings.Contains(strings.Join(m.actionHints(), "|"), "J/K") }
	assert.False(t, hinted(m), "no type is selected")

	long := false
	for _, size := range [][2]int{{150, 42}, {100, 30}, {80, 24}} {
		m = sized(t, m, size[0], size[1])
		for range len(m.graph.Types) {
			m = press(t, m, "tab")
			m.View()
			w, _ := m.sh.MainSize()
			scrolls := m.graphDetailRows > 0 && len(m.graphDetail(w)) > m.graphDetailRows-2
			assert.Equal(t, scrolls, hinted(m), "%s at %v", m.graphSel, size)
			long = long || scrolls
		}
	}
	require.True(t, long, "no sample definition is long enough to scroll")
}

func TestTheEditorHasApplyAndClose(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		m := editorOn(t, numberedModel(8), size[0], size[1])
		m.modelDSL, m.modelIsLatest = m.editor.Value(), true
		assert.Equal(t, []string{"Close"}, titleTexts(m), "nothing to write")
		assert.NotContains(t, seen(m), "ctrl+s apply", "at %v", size)
		assert.NotContains(t, seen(m), "type 1/", "at %v", size)

		m = keysIn(t, m, "x")
		assert.Equal(t, []string{"Apply", "Close"}, titleTexts(m), "at %v", size)
		assert.Contains(t, headingRow(t, m, "Close"), "Apply", "at %v", size)
		assert.NotContains(t, headingRow(t, m, "Close"), "ctrl+s", "a button names no key, at %v", size)
		assert.Contains(t, statusRow(m), "ctrl+s apply", "at %v", size)
	}
}

// halfTyped is what can be left unfinished in the editor: the keys from Normal
// mode that leave it, and the mode they leave.
var halfTyped = map[string]struct {
	keys string
	mode vimedit.Mode
}{
	"operator": {"d", vimedit.Normal},
	"count":    {"3", vimedit.Normal},
	"command":  {":w", vimedit.Command},
	"visual":   {"v", vimedit.Visual},
}

func assertNothingHalfTyped(t *testing.T, m Model, msg string) {
	t.Helper()
	assert.Empty(t, m.editor.Pending(), msg)
	assert.Empty(t, m.editor.CommandLine(), msg)
	assert.Equal(t, vimedit.Normal, m.editor.Mode(), msg)
}

func TestPressingCloseAsksAndDropsWhatIsHalfTyped(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		for name, typed := range halfTyped {
			m := editorOn(t, numberedModel(8), size[0], size[1])
			m = normalMode(t, keysIn(t, m, "x"))
			m = keysIn(t, m, typed.keys)
			require.Equal(t, typed.mode, m.editor.Mode(), "%s at %v", name, size)
			want := m.editor.Value()

			m = clickText(t, m, "Close")
			require.NotNil(t, m.confirm, "%s at %v", name, size)
			assertNothingHalfTyped(t, m, name)
			m = feed(t, m, key("n"))
			assert.True(t, m.editorOpen, "%s at %v", name, size)
			assert.Equal(t, want, m.editor.Value(), "%s at %v", name, size)
		}
	}
}

func TestPressingCloseInInsertModeKeepsTheText(t *testing.T) {
	m := editorOn(t, numberedModel(8), 80, 24)
	m = keysIn(t, m, "x")
	require.Equal(t, vimedit.Insert, m.editor.Mode())
	want := m.editor.Value()
	m = clickText(t, m, "Close")
	require.NotNil(t, m.confirm)
	m = feed(t, m, key("n"))
	assert.Equal(t, want, m.editor.Value())
}

// editorAtTheEnd is the editor on a model that stays good as letters are added
// to its end, so that Apply has something it can write.
func editorAtTheEnd(t *testing.T, w, h int) Model {
	t.Helper()
	m := editorOn(t, "model\n  schema 1.1\ntype user", w, h)
	m.editor.SetCursor(vimedit.Pos{Row: 2, Col: len("type user")})
	// No open version to compare with, so that renaming the type asks nothing.
	m.modelDSL = ""
	return m
}

func TestPressingApplyDropsWhatIsHalfTyped(t *testing.T) {
	for name, typed := range halfTyped {
		m := editorAtTheEnd(t, 150, 42)
		m = normalMode(t, keysIn(t, m, "x"))
		m = keysIn(t, m, typed.keys)
		require.Equal(t, typed.mode, m.editor.Mode(), name)

		m = clickText(t, m, "Apply")
		assert.True(t, m.modelApplying, name)
		assertNothingHalfTyped(t, m, name)
	}
}

func TestPressingApplyWritesWhileTextIsTyped(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		m := editorAtTheEnd(t, size[0], size[1])
		m = keysIn(t, m, "ix")
		m = clickText(t, m, "Apply")
		assert.True(t, m.modelApplying, "at %v", size)
		assert.Equal(t, []string{"Close"}, titleTexts(m), "a write is on its way, at %v", size)
	}
}

func TestADragThatPicksNoCardSelectsNothing(t *testing.T) {
	m := openSampleWithDSL(t, "github", 150, 42).(Model)
	require.NotEqual(t, "organization", m.graphSel)
	x, y := regionAt(t, m, cardOf(t, m, "organization"))
	for name, to := range map[string][2]int{"same card": {x + 2, y}, "off the diagram": {1, y}} {
		n := feed(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		n = feed(t, n, tea.MouseMotionMsg{X: to[0], Y: to[1], Button: tea.MouseLeft})
		n = feed(t, n, tea.MouseReleaseMsg{X: to[0], Y: to[1], Button: tea.MouseLeft})
		assert.Equal(t, m.graphSel, n.graphSel, name)
	}
}

func TestTheDefinitionIsDrawnAgainAfterAThemeChange(t *testing.T) {
	m := press(t, openSampleWithDSL(t, "github", 150, 42).(Model), "tab")
	w, _ := m.sh.MainSize()
	before := strings.Join(m.graphDetail(w), "\n")
	require.NotEmpty(t, before)
	useTheme(t, "dracula")
	m.redraw()
	assert.NotEqual(t, before, strings.Join(m.graphDetail(w), "\n"))
}
