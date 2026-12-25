package playground

import (
	"fmt"
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// panelText is what the section's side panel holds, without colour, whether or
// not the window has it on screen.
func panelText(m Model) string {
	w, h := m.panelSize()
	p := m.ui().panel(m, w, h)
	if p == nil {
		return ""
	}
	return ansi.Strip(p.Title + "\n" + p.Body)
}

var panelSizes = [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}}

// longPanel is Tuples in a w by h window, its first tuple's detail longer than
// the panel.
func longPanel(t *testing.T, w, h int) Model {
	t.Helper()
	ctx := map[string]any{}
	for i := range 300 {
		ctx[fmt.Sprintf("key%03d", i)] = i
	}
	ctx["zzz"] = "LASTROW"
	m := playground(t, 150, 42)
	m = feed(t, m, tuplesLoadedMsg{tuples: []openfga.Tuple{
		{Key: openfga.TupleKey{
			User: "user:anne", Relation: "owner", Object: "document:roadmap",
			Condition: &openfga.RelationshipCondition{Name: "c", Context: ctx},
		}},
		{Key: openfga.TupleKey{User: "user:bob", Relation: "viewer", Object: "document:plan"}},
	}})
	m = clickID(t, m, nav(secTuples))
	return sized(t, m, w, h)
}

// openedPanel has the panel on screen: a narrow window starts with the list.
func openedPanel(t *testing.T, m Model) Model {
	t.Helper()
	if !m.panelShown() {
		m = press(t, m, "tab")
	}
	require.True(t, m.panelShown())
	return m
}

func TestPanelOpensAndCloses(t *testing.T) {
	for _, size := range panelSizes {
		wide := size[0] >= 120
		ways := map[string]func(Model) Model{
			"×": func(m Model) Model { return clickID(t, m, "do:close-panel") },
		}
		if wide {
			ways["v"] = func(m Model) Model { return press(t, m, "v") }
			ways["enter"] = func(m Model) Model { return press(t, m, "enter") }
		} else {
			ways["tab"] = func(m Model) Model { return press(t, m, "tab") }
			ways["esc"] = func(m Model) Model { return press(t, m, "esc") }
		}
		for name, shut := range ways {
			t.Run(fmt.Sprint(size, name), func(t *testing.T) {
				m := openedPanel(t, longPanel(t, size[0], size[1]))
				require.Contains(t, seen(m), "Selected tuple")

				m = shut(m)
				assert.False(t, m.panelShown())
				assert.Equal(t, secTuples, m.section)
				assert.NotContains(t, seen(m), "Selected tuple")
				assert.Equal(t, wide, m.compact, "only a wide window keeps the panel closed")
				// Something on screen says how to open it again.
				if !wide {
					assert.Contains(t, seen(m), "tab detail")
				}

				m = press(t, m, map[bool]string{true: "enter", false: "tab"}[wide])
				assert.True(t, m.panelShown())
				assert.Contains(t, seen(m), "Selected tuple")
			})
		}
	}
}

func TestPanelScrollsToItsLastRow(t *testing.T) {
	for _, size := range panelSizes {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := openedPanel(t, longPanel(t, size[0], size[1]))
			require.NotContains(t, seen(m), "LASTROW")
			sel := m.tuplesList.Model.Index()

			// The wheel over the panel never moves the list.
			m = wheelID(t, m, "panel", 500)
			assert.Contains(t, seen(m), "LASTROW")
			assert.Equal(t, sel, m.tuplesList.Model.Index())
			assert.Equal(t, m.sh.PanelMaxScroll(m.sidePanel()), m.panelOff, "the wheel stops at the end")
			m = wheelID(t, m, "panel", -500)
			assert.Zero(t, m.panelOff)

			// So do the keys, once the panel has them.
			if !m.splitNarrow() {
				m = press(t, m, "tab")
				require.True(t, m.panelFocused())
			}
			m = press(t, m, "G")
			assert.Contains(t, seen(m), "LASTROW")
			m = press(t, m, "up")
			assert.Equal(t, m.sh.PanelMaxScroll(m.sidePanel())-1, m.panelOff)
			assert.Equal(t, sel, m.tuplesList.Model.Index())

			// And the scrollbar.
			m = press(t, m, "g")
			seen(m)
			bar, ok := m.sh.Regions().Find("scrollbar:panel")
			require.True(t, ok)
			_, rows := m.sh.PanelSize()
			m.guard = hit.Repeat{}
			m = pressAt(t, m, bar.X, bar.Y+rows-1)
			assert.Positive(t, m.panelOff)
		})
	}
}

func TestPanelStartsAtTheTopForAnotherItem(t *testing.T) {
	m := openedPanel(t, longPanel(t, 150, 42))
	m = wheelID(t, m, "panel", 3)
	at := m.panelOff
	require.Positive(t, at)

	m = feed(t, m, tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen, tuples: m.tuples})
	assert.Equal(t, at, m.panelOff, "a refresh keeps its place")

	m = press(t, m, "down")
	assert.Zero(t, m.panelOff)
}

func TestPanelTakesAndGivesBackTheKeys(t *testing.T) {
	m := longPanel(t, 150, 42)
	m = press(t, m, "tab")
	require.True(t, m.panelFocused())
	m = press(t, m, "down")
	assert.Equal(t, 1, m.panelOff)
	assert.Zero(t, m.tuplesList.Model.Index())

	m = press(t, m, "tab")
	assert.False(t, m.panelFocused())
	assert.True(t, m.panelShown())

	m = press(t, press(t, m, "tab"), "esc")
	assert.False(t, m.panelFocused(), "esc gives the keys back first")
	assert.Equal(t, shell.FocusPanel, m.focus)
}

// A closed panel stays closed when a wide window is resized, and an open one
// that covered the list stands beside it again.
func TestPanelAcrossTheSplitWidth(t *testing.T) {
	m := openedPanel(t, longPanel(t, 60, 16))
	m = sized(t, m, 150, 42)
	assert.True(t, m.panelShown())
	assert.Contains(t, seen(m), "user:bob")
	assert.Contains(t, seen(m), "Selected tuple")

	m = sized(t, m, 80, 24)
	assert.True(t, m.detailShown(), "the opened panel covers the list again")
	assert.NotContains(t, seen(m), "user:bob")

	m = sized(t, m, 150, 42)
	m = press(t, m, "v")
	for i, size := range panelSizes {
		m = sized(t, m, size[0], size[1])
		m = sized(t, m, 150, 42)
		assert.False(t, m.panelShown(), strconv.Itoa(i))
	}
}

// What is opened over a panel that covers the list has the keys and the presses.
func TestDialogsComeBeforeACoveringPanel(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {60, 16}} {
		for _, k := range []string{"?", "ctrl+k"} {
			t.Run(fmt.Sprint(size, k), func(t *testing.T) {
				m := openedPanel(t, longPanel(t, size[0], size[1]))
				before := seen(m)
				x, y := regionAt(t, m, "do:close-panel")
				m = press(t, m, k)
				require.NotEqual(t, before, seen(m))

				m = press(t, m, "down")
				assert.Zero(t, m.panelOff, "the panel took a key from under the overlay")
				m = feed(t, m, tea.MouseWheelMsg{X: x, Y: y + 4, Button: tea.MouseWheelDown})
				assert.Zero(t, m.panelOff, "the wheel reached the panel under the overlay")

				m = press(t, m, "esc")
				assert.True(t, m.detailShown(), "esc closed the panel, not the overlay")
				assert.Equal(t, before, seen(m))
			})
		}
	}
}
