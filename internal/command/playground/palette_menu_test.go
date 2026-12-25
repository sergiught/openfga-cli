package playground

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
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
		for _, a := range m.actions() {
			// The keys that only say what typing does, and the palette itself,
			// are not rows.
			if a.on == onTyping || a.words == "" && a.name == "" {
				continue
			}
			if a.when == nil || a.when(m) {
				assert.True(t, slices.ContainsFunc(rows, func(c paletteCmd) bool { return c.title == a.name }),
					"%s: %q applies and is not listed", sectionNames[sec], a.name)
			} else if a.name != "" {
				assert.False(t, slices.ContainsFunc(rows, func(c paletteCmd) bool {
					return c.title == a.name && strings.HasPrefix(c.group, "This ")
				}), "%s: %q cannot run and is listed", sectionNames[sec], a.name)
			}
		}
		assert.Equal(t, sectionNames, titles(rows, "Go to"), sectionNames[sec])
		assert.Contains(t, titles(rows, "Do"), "Help", sectionNames[sec])
		assert.Contains(t, titles(rows, "Switch to"), "Store: "+m.stores[0].Name, sectionNames[sec])
		assert.Empty(t, titles(rows, tupleGroup), "tuples wait for a word")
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
