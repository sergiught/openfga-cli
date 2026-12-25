package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/style"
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

func TestTheDiagramHasItsButtons(t *testing.T) {
	m := openSampleWithDSL(t, "github", 150, 42).(Model)
	assert.Equal(t, []string{"Edit", "Switch model", "Optimize", "Benchmark", "Diagram", "Cost", "Reload"}, titleTexts(m))
	row := headingRow(t, m, "Switch model")
	for _, text := range []string{"Edit", "Optimize", "Benchmark", "Diagram", "Cost v", "Reload"} {
		assert.Contains(t, row, text)
	}
}

func TestThePairShowsWhichViewIsOnAndSwitches(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		m := openSampleWithDSL(t, "github", size[0], size[1]).(Model)
		view := seen(m)
		if !strings.Contains(view, "Cost v") {
			// Too narrow for the pair: neither half is left on its own.
			assert.NotContains(t, headingRow(t, m, "Edit"), "Diagram", "at %v", size)
			continue
		}
		on := func(m Model, text string) bool {
			return strings.Contains(seen(m), style.IconCaret+" "+text)
		}
		assert.True(t, on(m, "Diagram"), "at %v", size)
		m = clickText(t, m, "Diagram")
		assert.Equal(t, 0, m.graphView, "a press on the one that is on, at %v", size)
		m = clickText(t, m, "Cost v")
		require.Equal(t, 1, m.graphView, "at %v", size)
		assert.True(t, on(m, "Cost"), "at %v", size)
		assert.Contains(t, seen(m), "Diagram v", "at %v", size)
		m = clickText(t, m, "Cost")
		assert.Equal(t, 1, m.graphView, "at %v", size)
		m = clickText(t, m, "Diagram v")
		assert.Equal(t, 0, m.graphView, "at %v", size)
	}
}

func TestTheHalfThatIsOnDoesNotLightUp(t *testing.T) {
	m := openSampleWithDSL(t, "github", 150, 42).(Model)
	hovered := func(text string) bool {
		x, y := cellOf(t, m, text)
		before := m.View().Content
		return feed(t, m, tea.MouseMotionMsg{X: x, Y: y}).View().Content != before
	}
	assert.True(t, hovered("Cost v"))
	assert.False(t, hovered("Diagram"))
}

func TestThePairIsNeverSplit(t *testing.T) {
	m := openSampleWithDSL(t, "github", 150, 42).(Model)
	var widths []int
	for w := 60; w < 90; w += 5 {
		widths = append(widths, w)
	}
	for w := 90; w <= 100; w++ {
		widths = append(widths, w)
	}
	for view := range 2 {
		m.graphView = view
		for _, w := range widths {
			m = sized(t, m, w, 24)
			row := headingRow(t, m, "Edit")
			assert.Equal(t, strings.Contains(row, "Diagram"), strings.Contains(row, "Cost"), "view %d, %d wide: %s", view, w, row)
		}
	}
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
	m := openSampleWithDSL(t, "github", 150, 42).(Model)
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
		assert.Contains(t, headingRow(t, m, "Close"), "Apply ctrl+s", "at %v", size)
		assert.NotContains(t, seen(m), "ctrl+s apply", "the button names the key, at %v", size)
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

func TestPressingApplyDropsWhatIsHalfTyped(t *testing.T) {
	for name, typed := range halfTyped {
		m := editorOn(t, numberedModel(8), 150, 42)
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
		m := editorOn(t, numberedModel(8), size[0], size[1])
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
