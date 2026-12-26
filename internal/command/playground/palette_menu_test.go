package playground

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var paletteSizes = [][2]int{{150, 42}, {80, 24}, {60, 16}}

// searching opens the palette and types words into it.
func searching(t *testing.T, m Model, words string) Model {
	t.Helper()
	// A theme preview turns the animations on for the whole process.
	moving := motion.Enabled()
	t.Cleanup(func() { motion.Enable(moving) })
	m = press(t, m, "ctrl+k")
	require.NotNil(t, m.pal)
	for _, r := range words {
		m = press(t, m, string(r))
	}
	return m
}

func titles(rows []paletteCmd, group string) []string {
	var out []string
	for _, c := range rows {
		if group == "" || c.group == group {
			out = append(out, c.title)
		}
	}
	return out
}

func TestPaletteRowsAreWhatAppliesNowAndTheRest(t *testing.T) {
	for i := range sectionNames {
		sec := section(i)
		m := playground(t, 150, 42)
		m = clickID(t, m, nav(sec))
		m = press(t, m, "ctrl+k")
		require.NotNil(t, m.pal, sectionNames[sec])
		rows := m.paletteRows()
		listed := map[string]bool{}
		for _, c := range rows {
			assert.False(t, listed[c.rowID()], "%s: %q twice", sectionNames[sec], c.title)
			listed[c.rowID()] = true
		}
		for _, a := range actionsOf(sec) {
			// The keys that only say what typing does are not rows.
			if a.on == onTyping || a.name == "" {
				continue
			}
			here := slices.ContainsFunc(rows, func(c paletteCmd) bool {
				return c.title == a.name && c.keyHint != sectionNames[sec] && c.group != "Go to"
			})
			if m.applies(a) {
				assert.True(t, here, "%s: %q applies and is not listed", sectionNames[sec], a.name)
			} else if !slices.ContainsFunc(actionsOf(sec), func(b action) bool { return b.name == a.name && m.applies(b) }) {
				assert.False(t, slices.ContainsFunc(rows, func(c paletteCmd) bool {
					return c.title == a.name && strings.HasPrefix(c.group, "This ")
				}), "%s: %q cannot run and is listed", sectionNames[sec], a.name)
			}
		}
		assertGroupOrder(t, rows, sectionNames[sec])
		assert.Equal(t, sectionNames, titles(rows, "Go to"), sectionNames[sec])
		assert.Contains(t, titles(rows, "Do"), "Help", sectionNames[sec])
		assert.Contains(t, titles(rows, "Switch to"), "Store: "+m.stores[0].Name+currentMark(), sectionNames[sec])
		assert.Empty(t, titles(rows, tupleGroup), "tuples wait for a word")
	}
}

// assertGroupOrder checks the groups come in their order, each in one piece.
func assertGroupOrder(t *testing.T, rows []paletteCmd, where string) {
	t.Helper()
	rank := map[string]int{"Go to": 1, "Do": 2, "Switch to": 3, tupleGroup: 4}
	for _, name := range selectedNames {
		if name != tupleGroup {
			rank[name] = 0
		}
	}
	last := 0
	for _, c := range rows {
		at, ok := rank[c.group]
		require.True(t, ok, "%s: group %q", where, c.group)
		assert.GreaterOrEqual(t, at, last, "%s: %q is out of order", where, c.title)
		last = at
	}
}

func TestPaletteListsTheSelectionsActionsAsThePanelDoes(t *testing.T) {
	for _, c := range panelCases() {
		m := c.model(t)
		m = press(t, m, "ctrl+k")
		require.NotNil(t, m.pal, c.name)
		var want []string
		for _, a := range m.actionsAt(inPanel) {
			if a.name != "" {
				want = append(want, a.name)
			}
		}
		got := titles(m.paletteRows(), selectedNames[m.section])
		var shown []string
		for _, title := range got {
			if slices.Contains(want, title) {
				shown = append(shown, title)
			}
		}
		assert.Equal(t, want, shown, c.name)
	}
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secTuples))
	got := titles(press(t, m, "ctrl+k").paletteRows(), "This tuple")
	require.NotEmpty(t, got)
	assert.Equal(t, "Check this tuple", got[0])
	assert.Equal(t, "Delete the tuple", got[len(got)-1])
}

func TestPaletteFindsAnActionByItsOtherWords(t *testing.T) {
	cases := map[string]panelCase{}
	for _, c := range panelCases() {
		cases[c.name] = c
	}
	for _, c := range []struct{ state, words, want string }{
		{"assertions", "why", "Why: show the assertion's resolution"},
		{"tests", "coverage", "Show coverage"},
		{"tuples", "copy", "Copy the tuple"},
		{"tuples", "compact", "Hide the side panel"},
		{"profiles", "remove", "Remove the profile"},
		{"stores", "delete", "Delete the store"},
		{"tuples", "remove", "Delete the tuple"},
	} {
		m := cases[c.state].model(t)
		if c.state == "profiles" {
			m = press(t, m, "down") // the profile in use cannot be removed
		}
		m = searching(t, m, c.words)
		assert.Contains(t, titles(m.paletteRows(), ""), c.want, "%s: %q", c.state, c.words)
	}

	m := cases["tuples"].model(t)
	m.deletedTuple = &m.tuples[0].Key
	assert.Contains(t, titles(searching(t, m, "undo").paletteRows(), ""), "Undo the last tuple delete")
}

func TestPaletteLeavesOutRunsWithNothingToRun(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secStores))
	m.assertions, m.assertionsLoaded = nil, true
	m.wb.files = nil
	got := titles(press(t, m, "ctrl+k").paletteRows(), "Do")
	assert.NotContains(t, got, "Run all assertions")
	assert.NotContains(t, got, "Run tests")
}

func TestOpenOrCloseTheSidebarClosesOneLyingOverTheSection(t *testing.T) {
	for _, how := range []string{"keys", "click"} {
		m := playground(t, 80, 24)
		m = press(t, m, "ctrl+b")
		require.Equal(t, shell.SidebarOver, m.sh.SidebarShown())
		m = searching(t, m, "sidebar")
		if how == "keys" {
			m = press(t, m, "enter")
		} else {
			m = clickID(t, m, "row:palette:0")
		}
		assert.Nil(t, m.pal, how)
		assert.NotEqual(t, shell.SidebarOver, m.sh.SidebarShown(), how)
	}
}

func TestARowChosenOverAParkedTreeDoesWhatItSays(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secQuery))
	m = press(t, m, "enter")
	require.True(t, m.editing)
	tree := &fga.ResNode{}
	m.modeKept[0].tree = tree
	m = press(t, searching(t, m, "run a check"), "enter")
	assert.False(t, m.showRes, "the tree opened over the form")
	assert.True(t, m.editing)
	assert.Same(t, tree, m.modeKept[0].tree, "it still waits")
}

func TestPalettePasteReachesOnlyThePalette(t *testing.T) {
	m := playground(t, 150, 42)
	fetched := palettePaste{tea.PasteMsg{Content: "api logs"}}
	open := feed(t, press(t, m, "ctrl+k"), fetched)
	assert.Equal(t, "api logs", open.pal.input.Value())

	m = clickID(t, m, nav(secTuples))
	m = press(t, m, "/")
	m = feed(t, m, fetched)
	assert.Empty(t, m.tuplesList.Model.FilterValue())
}

func TestPaletteWhyOpensTheTreeThatWaits(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secQuery))
	m = press(t, m, "enter")
	require.True(t, m.editing)
	m.result, m.hasResult = queryResultMsg{badge: true}, true
	require.True(t, m.queryWhyReady(), "setup")
	m.modeKept[0].tree = &fga.ResNode{}
	m = press(t, searching(t, m, "why: show the resolution"), "enter")
	assert.True(t, m.showRes)
}

func TestPaletteKeepsBothNotes(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secTuples))
	require.NotEmpty(t, m.tuples)
	for len(m.tuples) <= tupleRowsShown {
		m.tuples = append(m.tuples, m.tuples...)
	}
	m.tuplesCapped = true
	m = searching(t, m, ":")
	screen := ansi.Strip(m.viewString())
	assert.Contains(t, screen, "more tuples match")
	assert.Contains(t, screen, "tuples loaded were searched")
}

func TestChoosingAStoreOpensItsModel(t *testing.T) {
	m := playground(t, 150, 42)
	want := m.stores[len(m.stores)-1]
	m = press(t, searching(t, m, "store: "+strings.ToLower(want.Name)), "enter")
	assert.Equal(t, want.ID, m.storeID)
	assert.Equal(t, secModel, m.section)
}

func TestPaletteBoxKeepsToHalfTheWindow(t *testing.T) {
	for _, sz := range [][2]int{{150, 42}, {110, 30}, {80, 24}, {60, 16}} {
		m := press(t, playground(t, sz[0], sz[1]), "ctrl+k")
		lines := strings.Split(ansi.Strip(m.viewString()), "\n")
		top := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "Go to or run") })
		require.GreaterOrEqual(t, top, 1, "%v: no title", sz)
		rows := 0
		for _, id := range regionIDs(m) {
			if strings.HasPrefix(id, "row:palette:") {
				rows++
			}
		}
		_, room := m.sh.MenuSize()
		if sz[1] >= 30 {
			assert.GreaterOrEqual(t, rows, 8, "%v", sz)
		} else {
			assert.GreaterOrEqual(t, rows, min(8, room-6), "%v", sz)
		}
		if sz[1] == 42 {
			_, maxRoom := m.sh.MenuSize()
			assert.Greater(t, maxRoom, 21)
			bottom := top
			for bottom < len(lines) && !strings.Contains(lines[bottom], "╰") {
				bottom++
			}
			assert.Equal(t, 23, bottom-(top-1)+1, "box height")
		}
	}
}

func TestPaletteFindsByNameAndByOtherWords(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secTuples))
	for words, want := range map[string]string{
		"delete the":  "Delete the tuple",
		"remove":      "Delete the tuple",
		"api logs":    "API Logs",
		"colour":      "Theme: ",
		"theme: nord": "Theme: nord",
	} {
		got := titles(searching(t, m, words).paletteRows(), "")
		assert.True(t, slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, want) }),
			"%q finds %v, want %q", words, got, want)
	}
}

func TestPaletteChoosesALoadedTuple(t *testing.T) {
	m := playground(t, 150, 42)
	m = clickID(t, m, nav(secTuples))
	require.NotEmpty(t, m.tuples)
	want := m.tuples[0].Key
	m = clickID(t, m, nav(secStores))
	m = searching(t, m, strings.ToLower(want.User+" "+want.Relation+" "+want.Object))
	require.NotEmpty(t, titles(m.paletteRows(), tupleGroup))
	m = press(t, m, "enter")
	assert.Nil(t, m.pal)
	assert.Equal(t, secTuples, m.section)
	sel, ok := m.selectedTuple()
	require.True(t, ok)
	assert.Equal(t, want, sel)
}

func TestPaletteSaysWhenOnlyAPartOfTheTuplesWasSearched(t *testing.T) {
	m := playground(t, 150, 42)
	m.tuplesCapped = true
	m = searching(t, m, "zzzz")
	assert.Contains(t, ansi.Strip(m.viewString()), "tuples loaded were searched")
}

func TestPalettePointerAtEverySize(t *testing.T) {
	for _, sz := range paletteSizes {
		m := playground(t, sz[0], sz[1])
		was := m.section

		open := press(t, m, "ctrl+k")
		require.NotNil(t, open.pal, "%v", sz)
		assert.Nil(t, press(t, open, "esc").pal, "%v: esc", sz)
		assert.Nil(t, press(t, open, "ctrl+k").pal, "%v: ctrl+k", sz)
		open.View()
		out := pressAt(t, open, 0, 0)
		assert.Nil(t, out.pal, "%v: press outside", sz)
		assert.Equal(t, was, out.section, "%v: press outside acted", sz)

		top := ansi.Strip(open.viewString())
		x, y := regionAt(t, open, "row:palette:0")
		down := feed(t, open, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
		assert.NotEqual(t, top, ansi.Strip(down.viewString()), "%v: the wheel does not scroll", sz)
		assert.Equal(t, open.pal.pick.Selected(), down.pal.pick.Selected(), "%v: the wheel moved the highlight", sz)

		// One press on a row runs it.
		one := searching(t, m, "api logs")
		one = clickID(t, one, "row:palette:0")
		assert.Nil(t, one.pal, "%v", sz)
		assert.Equal(t, secAPILogs, one.section, "%v", sz)
	}
}

func TestAQuestionWaitsWhileThePaletteIsOpen(t *testing.T) {
	m := playground(t, 150, 42)
	m = press(t, m, "ctrl+k")
	m.setFormErr("the write failed")
	assert.NotContains(t, ansi.Strip(m.viewString()), "the write failed")
	m = press(t, m, "a")
	require.NotNil(t, m.pal)
	assert.Equal(t, "a", m.pal.input.Value(), "typing goes to the palette")
	m = press(t, m, "esc")
	assert.Contains(t, ansi.Strip(m.viewString()), "the write failed")
}

func TestChoosingARowDoesNotAnswerAWaitingQuestion(t *testing.T) {
	m := playground(t, 150, 42)
	m = searching(t, m, "api logs")
	m.setFormErr("the write failed")
	was := m.section
	m = press(t, m, "enter")
	assert.Nil(t, m.pal)
	assert.Equal(t, was, m.section)
	assert.NotEmpty(t, m.formErr)
}

func TestLeavingThePaletteKeepsWhatWasTyped(t *testing.T) {
	leave := map[string]func(*testing.T, Model) Model{
		"esc":           func(t *testing.T, m Model) Model { return press(t, m, "esc") },
		"ctrl+k":        func(t *testing.T, m Model) Model { return press(t, m, "ctrl+k") },
		"press outside": pressOutside,
	}
	for name, out := range leave {
		m := playground(t, 150, 42)
		m = clickID(t, m, nav(secTuples))
		for _, k := range []string{"/", "a", "n", "n", "left"} {
			m = press(t, m, k)
		}
		require.True(t, m.filterTyping())
		before := ansi.Strip(m.viewString())
		m = out(t, searching(t, m, "nord"))
		assert.Equal(t, before, ansi.Strip(m.viewString()), "%s: filter", name)
		m = press(t, m, "x")
		assert.Equal(t, "anxn", m.tuplesList.Model.FilterValue(), "%s: cursor", name)

		m = playground(t, 150, 42)
		m = clickID(t, m, nav(secQuery))
		for _, k := range []string{"enter", "a", "b", "left"} {
			m = press(t, m, k)
		}
		require.True(t, m.editing)
		before = ansi.Strip(m.viewString())
		m = out(t, searching(t, m, "nord"))
		assert.Equal(t, before, ansi.Strip(m.viewString()), "%s: query field", name)
		m = press(t, m, "x")
		assert.Contains(t, m.qform.Values()[m.qform.FocusedIndex()], "axb", "%s: cursor", name)
	}
}

func TestThemePreviewFollowsTheKeysOnly(t *testing.T) {
	m := playground(t, 150, 42)
	orig := style.Active.Name
	open := searching(t, m, "theme: nord")
	assert.Equal(t, "nord", style.Active.Name, "the keys preview")
	press(t, open, "esc")
	assert.Equal(t, orig, style.Active.Name, "esc brings the theme back")

	open = searching(t, m, "theme:")
	lit := style.Active.Name
	x, y := regionAt(t, open, "row:palette:2")
	over := feed(t, open, tea.MouseMotionMsg{X: x, Y: y})
	feed(t, over, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
	assert.Equal(t, lit, style.Active.Name, "the pointer previews nothing")
	press(t, open, "esc")
	assert.Equal(t, orig, style.Active.Name)
}
