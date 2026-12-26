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

	"github.com/sergiught/openfga-cli/internal/configtest"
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
	return ansi.Strip(p.Title + "\n" + p.Head + "\n" + p.Body)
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
					assert.Contains(t, seen(m), "↵ open details")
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
			m = wheelID(t, m, "panel", 150)
			assert.Contains(t, seen(m), "LASTROW")
			assert.Equal(t, sel, m.tuplesList.Model.Index())
			assert.Equal(t, m.sh.PanelMaxScroll(m.sidePanel()), m.panelOff, "the wheel stops at the end")
			m = wheelID(t, m, "panel", -150)
			assert.Zero(t, m.panelOff)

			// So do the keys, once the panel has them.
			if !m.splitNarrow() {
				m = press(t, m, "tab")
				require.True(t, m.panelFocused())
			}
			m = press(t, m, "G")
			assert.Contains(t, seen(m), "LASTROW")
			if !m.splitNarrow() {
				m = press(t, m, "up")
				assert.Equal(t, m.sh.PanelMaxScroll(m.sidePanel())-1, m.panelOff)
				assert.Equal(t, sel, m.tuplesList.Model.Index())
			}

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

				sel := m.tuplesList.Model.Index()
				m = press(t, m, "down")
				assert.Zero(t, m.panelOff, "the panel took a key from under the overlay")
				assert.Equal(t, sel, m.tuplesList.Model.Index(), "the list took a key from under the overlay")
				m = press(t, m, "pgdown")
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

// panelCase is one section with a side panel and where it differs from the
// others.
type panelCase struct {
	name  string
	model func(t *testing.T) Model // in a 150x42 window
	// stays: nothing closes the panel of a wide window.
	stays bool
	// enterWide and enterNarrow: enter closes it, or opens it.
	enterWide, enterNarrow bool
	// noNarrowV: v leaves a narrow window as it is.
	noNarrowV bool
	filter    bool // the list has a "/" filter
}

func panelCases() []panelCase {
	list := func(s section) func(*testing.T) Model {
		return func(t *testing.T) Model { return sized(t, sectionOf(twoRowsEach(t, 150), s), 150, 42) }
	}
	return []panelCase{
		{name: "profiles", model: list(secProfiles), noNarrowV: true, filter: true},
		{name: "stores", model: list(secStores), noNarrowV: true, filter: true},
		{name: "tuples", model: list(secTuples), enterWide: true, enterNarrow: true, filter: true},
		{name: "changes", model: list(secChanges), enterWide: true, enterNarrow: true, filter: true},
		{name: "assertions", model: list(secAssertions), filter: true},
		{name: "tests", model: func(t *testing.T) Model {
			t.Helper()
			configtest.Isolate(t)
			m := newTestModel().(Model)
			wbSeedDocuments(&m)
			m.wb.results = failingTestResults()
			m.wb.treeSel = m.wbNodeForTest("documents/anne-cannot-view")
			m = sized(t, sectionOf(m, secTestResults), 150, 42)
			return press(t, m, "v")
		}, enterWide: true, enterNarrow: true},
		{name: "api logs", model: func(t *testing.T) Model {
			t.Helper()
			m := logsModel(t, 150)
			m.recorder.Add(sampleEntry())
			m.syncAPILog()
			return sized(t, m, 150, 42)
		}, enterWide: true, enterNarrow: true},
		{name: "review", model: func(t *testing.T) Model {
			t.Helper()
			configtest.Isolate(t)
			m := sized(t, optModel(t, referenceDSL(t)).(Model), 150, 42)
			return press(t, m, "o")
		}, stays: true},
	}
}

// scrolledTo is how far down the panel is.
func scrolledTo(m Model) int { return m.panelOff }

// selected names the row the panel is about; API Logs counts its own.
func selected(m Model) string {
	return m.panelItem() + " " + strconv.Itoa(m.apiLogSel)
}

func TestEverySectionPanel(t *testing.T) {
	for _, c := range panelCases() {
		t.Run(c.name, func(t *testing.T) {
			m := c.model(t)
			require.True(t, m.panelShown())

			// Beside the list.
			seen(m)
			_, closable := m.sh.Regions().Find("do:close-panel")
			assert.Equal(t, !c.stays, closable)
			if !c.stays {
				assert.False(t, clickID(t, m, "do:close-panel").panelShown(), "×")
				// In API Logs "v" is for the bodies; enter does this there.
				if c.name != "api logs" {
					shut := press(t, m, "v")
					assert.False(t, shut.panelShown(), "v")
					assert.True(t, press(t, shut, "v").panelShown(), "v again")
				}
			}
			if c.enterWide {
				assert.False(t, press(t, m, "enter").panelShown(), "enter")
			}

			// Over it.
			m = sized(t, m, 60, 16)
			require.False(t, m.panelShown())
			opened := press(t, m, "tab")
			require.True(t, opened.detailShown(), "tab")
			if c.enterNarrow {
				assert.True(t, press(t, m, "enter").detailShown(), "enter")
			}
			assert.False(t, clickID(t, opened, "do:close-panel").panelShown(), "×")
			assert.False(t, press(t, opened, "esc").panelShown(), "esc")
			if c.name != "api logs" {
				assert.False(t, press(t, opened, "tab").panelShown(), "tab")
			}
			if c.noNarrowV {
				after := press(t, m, "v")
				assert.Equal(t, m.compact, after.compact, "v on the list")
				assert.Equal(t, m.status, after.status)
				assert.False(t, after.panelShown())
				if c.name != "api logs" {
					after = press(t, opened, "v")
					assert.Equal(t, opened.compact, after.compact, "v on the panel")
					assert.True(t, after.detailShown())
				}
			}

			// The panel scrolls and the selection stays.
			m = opened
			sel := selected(m)
			m = wheelID(t, m, "panel", 500)
			assert.Equal(t, sel, selected(m), "wheel")
			if c.name != "api logs" {
				assert.Equal(t, m.sh.PanelMaxScroll(m.sidePanel()), m.panelOff, "the wheel stops at the end")
			}
			end := scrolledTo(m)
			m = wheelID(t, m, "panel", -500)
			assert.Zero(t, scrolledTo(m))
			if end > 0 && c.name != "api logs" {
				m = press(t, m, "pgdown")
				assert.Positive(t, scrolledTo(m), "pgdown")
				assert.Equal(t, end, scrolledTo(press(t, m, "G")), "G")
				assert.Zero(t, scrolledTo(press(t, m, "g")), "g")
				assert.Equal(t, sel, selected(press(t, m, "G")))
			}

			// Up and down step through the list under it.
			if c.name != "tests" {
				down := press(t, m, "down")
				assert.NotEqual(t, sel, selected(down), "down")
				assert.True(t, down.detailShown())
				assert.Zero(t, scrolledTo(down), "another item starts at its top")
				assert.Equal(t, sel, selected(press(t, down, "k")), "k")
			} else {
				up := press(t, m, "up")
				assert.NotEqual(t, sel, selected(up), "up")
				assert.True(t, up.detailShown())
			}
		})
	}
}

// With the keys in the panel, "/" gives them back to the list and filters it:
// nothing typed after it is a command.
func TestSlashFromTheFocusedPanelFilters(t *testing.T) {
	for _, c := range panelCases() {
		if !c.filter {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			m := press(t, c.model(t), "tab")
			require.True(t, m.panelFocused())

			m = press(t, m, "/")
			assert.False(t, m.panelFocused())
			for _, k := range []string{"d", "a", "e", "v", "r", "q"} {
				m = press(t, m, k)
			}
			require.True(t, m.activeList().SettingFilter())
			assert.Equal(t, "daevrq", m.activeList().Model.FilterValue())
			assert.Nil(t, m.confirm)
			assert.Equal(t, formNone, m.formKind)
		})
	}
}

// What the panel does not claim is still the list's: its paging keys.
func TestListPagingFromThePanel(t *testing.T) {
	m := playground(t, 150, 42)
	var tuples []openfga.Tuple
	for i := range 200 {
		tuples = append(tuples, openfga.Tuple{Key: openfga.TupleKey{User: "user:" + strconv.Itoa(i), Relation: "viewer", Object: "document:plan"}})
	}
	m = feed(t, m, tuplesLoadedMsg{tuples: tuples})
	m = clickID(t, m, nav(secTuples))
	for _, size := range [][2]int{{150, 42}, {60, 16}} {
		m = openedPanel(t, sized(t, m, size[0], size[1]))
		if !m.splitNarrow() {
			m = press(t, m, "tab")
		}
		at := m.tuplesList.Model.Index()
		assert.Greater(t, press(t, m, "right").tuplesList.Model.Index(), at, size)
	}
}

// Tests has its own setting, which v over a narrow window's list sets too.
func TestNarrowExplanationStaysWhenTheWindowWidens(t *testing.T) {
	c := panelCases()[5]
	require.Equal(t, "tests", c.name)
	for _, k := range []string{"v", "enter"} {
		m := press(t, c.model(t), "v")
		require.False(t, m.wb.verbose)
		m = press(t, sized(t, m, 80, 24), k)
		require.True(t, m.detailShown(), k)
		assert.True(t, sized(t, m, 150, 42).panelShown(), k)

		m = press(t, m, k)
		assert.False(t, m.detailShown(), k)
		assert.False(t, sized(t, m, 150, 42).panelShown(), k)
	}
}

// The result of a selection benchmark is on screen without a key, though a
// narrow window has no panel beside the list.
func TestNarrowBenchmarkResultIsShown(t *testing.T) {
	old := benchIterations
	benchIterations = 1
	t.Cleanup(func() { benchIterations = old })
	for _, size := range [][2]int{{100, 30}, {80, 24}, {60, 16}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			configtest.Isolate(t)
			var tm tea.Model = sized(t, optModel(t, referenceDSL(t)).(Model), size[0], size[1])
			tm, _ = tm.Update(key("o"))
			tm, _ = tm.Update(key("a"))
			tm, msgs := shiftB(t, tm, true)
			require.Len(t, msgs, 1)
			m := tm.(Model)
			require.NotNil(t, m.opt.selBench)
			assert.Contains(t, seen(m), "Selection benchmark")
		})
	}
}
