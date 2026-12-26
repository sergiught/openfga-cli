package playground

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
)

// largeModel is a 100-type model on show, its first layout landed.
func largeModel(t *testing.T) Model {
	t.Helper()
	m := loadedModel(t, chainGraph(100, "t"))
	m, laid := pressForLayout(t, m, "3")
	require.NotNil(t, laid)
	return feed(t, m, laid)
}

// A layout of a large model takes a second, so no key may make one on the
// loop: it is counted as Take counts it, without a clock.
func TestALargeModelIsNeverLaidOutAgainOnTheLoop(t *testing.T) {
	for _, k := range []string{"enter", "a", "E", "tab"} {
		m := largeModel(t)
		if k == "E" {
			require.True(t, m.graphFocusEdges)
		}
		n := m.graphCache.Layouts()
		m, laid := pressForLayout(t, m, k)
		assert.Equal(t, n, m.graphCache.Layouts(), "%s laid the model out on the loop", k)
		require.NotNil(t, laid, "%s: no command lays the model out", k)
		assert.Contains(t, seen(waited(t, m)), layingOut, "%s says nothing", k)
		assert.Contains(t, seen(m), "t00", "%s took the old picture away", k)
		m = feed(t, m, laid)
		assert.Equal(t, n+1, m.graphCache.Layouts(), "%s", k)
		assert.Nil(t, m.graphWant, "%s: the layout that landed was not taken", k)
	}
}

func TestAThemeChangeDoesNotLayALargeModelOutOnTheLoop(t *testing.T) {
	theme, moving := style.Active.Name, motion.Enabled()
	t.Cleanup(func() {
		style.SetTheme(theme)
		motion.Enable(moving)
	})
	for view := range 2 {
		m := largeModel(t)
		if view == 1 {
			var laid any
			m, laid = pressForLayout(t, m, "v")
			m = feed(t, m, laid)
		}
		n := m.graphCache.Layouts()
		require.True(t, m.applyTheme("dracula"))
		assert.Equal(t, n, m.graphCache.Layouts(), "view %d", view)
		lay := m.showGraph()
		require.NotNil(t, lay, "view %d", view)
		m = feed(t, m, layoutIn(lay))
		assert.Equal(t, n+1, m.graphCache.Layouts(), "view %d", view)
		require.True(t, m.applyTheme(theme))
	}
}

const layingOut = "Laying out the graph…"

// waited is m once the pause before the note on a layout is over.
func waited(t *testing.T, m Model) Model {
	t.Helper()
	nm, cmd := m.Update(graphWaitMsg{n: m.graphWaits})
	m = nm.(Model)
	// The note must not run out while the layout is still wanted: whatever
	// this asks for is answered, its expiry too if it has one.
	var answer func(tea.Cmd)
	answer = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				answer(c)
			}
		case graphLaidMsg:
		default:
			m = feed(t, m, msg)
		}
	}
	answer(cmd)
	return m
}

// The note on a layout is up while one is wanted and gone as soon as none is.
func TestTheNoteOnALayoutStaysAsLongAsTheWait(t *testing.T) {
	m := largeModel(t)
	m, laid := pressForLayout(t, m, "enter")
	assert.NotContains(t, seen(m), layingOut, "a layout done at once flashes no note")
	m = waited(t, m)
	require.Contains(t, seen(m), layingOut)
	assert.NotContains(t, seen(feed(t, m, laid)), layingOut, "the layout landed")

	// Shut again before the card's layout landed: none is wanted any more.
	back, _ := pressForLayout(t, m, "enter")
	assert.NotContains(t, seen(back), layingOut, "no layout is wanted")

	// A wait that is over when the note's pause ends says nothing.
	m, laid = pressForLayout(t, largeModel(t), "enter")
	n := m.graphWaits
	m = feed(t, m, laid)
	m = feed(t, m, graphWaitMsg{n: n})
	assert.NotContains(t, seen(m), layingOut)
}

// Keys keep working while a layout is out, and one for a state since left is
// never shown.
func TestASecondPressBeforeTheLayoutLandedWins(t *testing.T) {
	m := largeModel(t)
	before := m.graphVP.View()
	m, opened := pressForLayout(t, m, "enter")
	require.NotNil(t, opened)
	m, back := pressForLayout(t, m, "enter")
	assert.Nil(t, back, "the shut card's layout is still held")
	n := m.graphCache.Layouts()
	m = feed(t, m, opened)
	assert.Equal(t, n, m.graphCache.Layouts(), "a state already left was shown")
	assert.Equal(t, before, m.graphVP.View())
}

// One layout is made at a time: presses while it is out start none, and when it
// is back only what is wanted by then is laid out.
func TestOneLayoutIsMadeAtATime(t *testing.T) {
	m := largeModel(t)
	n := m.graphCache.Layouts()
	m, first := pressForLayout(t, m, "tab")
	require.NotNil(t, first)
	for i := range 19 {
		var more tea.Msg
		m, more = pressForLayout(t, m, "tab")
		require.Nil(t, more, "tab %d started a layout beside the one running", i+2)
	}
	nm, cmd := m.Update(first)
	m = nm.(Model)
	last := layoutIn(cmd)
	require.NotNil(t, last, "what is wanted now was never laid out")
	nm, cmd = m.Update(last)
	m = nm.(Model)
	assert.Nil(t, layoutIn(cmd))
	assert.Nil(t, m.graphWant)
	assert.Equal(t, n+1, m.graphCache.Layouts(), "a state already left was taken")
}

// The note is about the diagram, so another section never shows it.
func TestTheNoteOnALayoutStaysInTheModelSection(t *testing.T) {
	// Left before the pause was over.
	m, laid := pressForLayout(t, largeModel(t), "enter")
	require.NotNil(t, laid)
	n := m.graphWaits
	m = feed(t, m, key("4"))
	require.Equal(t, secTuples, m.section)
	m = feed(t, m, graphWaitMsg{n: n})
	assert.NotContains(t, seen(m), layingOut, "the pause ended after leaving")

	// Left with the note up; a resize then makes the answer too old.
	m, laid = pressForLayout(t, largeModel(t), "enter")
	m = waited(t, m)
	require.Contains(t, seen(m), layingOut)
	m = feed(t, m, key("4"))
	assert.NotContains(t, seen(m), layingOut, "left the section")
	m = feed(t, m, tea.WindowSizeMsg{Width: 130, Height: 32})
	m = feed(t, m, laid)
	assert.NotContains(t, seen(m), layingOut, "after a resize")
}

// A wait that begins while away gets its note once the person is back.
func TestAWaitBegunAwayFromTheModelGetsItsNote(t *testing.T) {
	theme, moving := style.Active.Name, motion.Enabled()
	t.Cleanup(func() {
		style.SetTheme(theme)
		motion.Enable(moving)
	})
	m := feed(t, largeModel(t), key("4"))
	require.True(t, m.applyTheme("dracula"))
	m = feed(t, m, key("x"))

	nm, cmd := m.Update(key("3"))
	m = nm.(Model)
	var pause tea.Msg
	var find func(tea.Cmd)
	find = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				find(c)
			}
		case graphWaitMsg:
			pause = msg
		}
	}
	find(cmd)
	require.NotNil(t, pause, "no pause was started before the note")
	assert.Contains(t, seen(feed(t, m, pause)), layingOut)
}
