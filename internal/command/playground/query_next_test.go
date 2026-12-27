package playground

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func TestTypingAfterAnAnswerStartsTheNextQuestion(t *testing.T) {
	for _, mode := range queryModes {
		word := "user:bob"
		if mode == "list-users" { // its first field asks for a type alone
			word = "team"
		}
		next := append([]string{word}, buttonQueries[mode][1:]...)
		asked := answeredFrom(t, mode, len(buttonQueries[mode])-1)
		m := fieldType(t, asked, word)
		require.True(t, m.editing, mode)
		assert.Equal(t, next, m.qform.Values()[:len(next)], mode)
		assert.Zero(t, m.qform.FocusedIndex(), mode)
		m = press(t, m, "ctrl+s")
		require.NotZero(t, m.queryPendingGen, "%s: %v", mode, m.result.err)

		tm, _ := answeredFrom(t, mode, 1).Update(tea.PasteMsg{Content: word})
		assert.Equal(t, next, tm.(Model).qform.Values()[:len(next)], "%s pasted", mode)

		// From the button that has the keys too.
		on := answeredFrom(t, mode, 1)
		seen(on)
		if on = press(t, on, "tab"); on.qbtn != "" {
			assert.Equal(t, next, fieldType(t, on, word).qform.Values()[:len(next)], "%s button", mode)
		}
	}
}

// answeredFrom is atRest with the question run from the field at.
func answeredFrom(t *testing.T, mode string, at int) Model {
	t.Helper()
	m := inMode(t, 150, 42, mode, buttonQueries[mode]...)
	m.qform.FocusIndex(at)
	m = press(t, press(t, m, "i"), "ctrl+s")
	require.NotZero(t, m.queryPendingGen, "%v", m.result.err)
	return reply(t, m, answerFor(mode))
}

func TestGoingBackToTheFieldsKeepsTheirText(t *testing.T) {
	asked := buttonQueries["check"]
	for _, k := range []string{"enter", "i"} {
		m := press(t, answeredFrom(t, "check", 2), k)
		assert.Equal(t, asked, m.qform.Values()[:3], k)
		assert.Zero(t, m.qform.FocusedIndex(), k)
	}
	back, _ := answeredFrom(t, "check", 2).Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	assert.Equal(t, "document:roadma", back.(Model).qform.Values()[2])

}

// A command letter acts, and the question it was asked with is in Recent.
func TestAWordThatStartsWithACommandKeepsTheQuestionInRecent(t *testing.T) {
	asked := answeredFrom(t, "check", 2)
	m := fieldType(t, asked, "member")
	assert.NotZero(t, m.qmode)
	require.NotEmpty(t, asked.history)
	assert.Equal(t, asked.history, m.history)
}

func TestTheHelpSaysTypingStartsTheNextQuestion(t *testing.T) {
	m := atRest(t, 150, 42, "check")
	m = press(t, m, "?")
	assert.Contains(t, plainView(m), "after an answer, a new question")
}

// Letters are text in Tuple Queries, also where something runs off: the arrows
// and paging keys scroll it.
func TestLettersNeverScrollTheAnswerOrRecent(t *testing.T) {
	// Built anew each time: copies of a Model share its form.
	long := func() Model {
		m := inMode(t, 110, 32, "list-objects", buttonQueries["list-objects"]...)
		m = press(t, press(t, m, "i"), "ctrl+s")
		answer := answerFor("list-objects")
		for i := range 200 {
			answer.lines = append(answer.lines, "document:"+strconv.Itoa(i))
		}
		return reply(t, m, answer)
	}
	recent := func() Model {
		m := checked(t, 150, 42, true)
		m.history = recentChecks(60)
		return m
	}

	for name, build := range map[string]func() Model{"long list": long, "long recent": recent} {
		m := build()
		seen(m)
		require.True(t, m.answers.scrolls, name)
		for _, word := range []string{"group:eng", "john", "kim", "Gary"} {
			at := build()
			seen(at)
			got := fieldType(t, at, word)
			assert.Equal(t, word, got.qform.Values()[0], "%s %s", name, word)
			assert.Zero(t, got.result.top+got.recentTop, "%s %s", name, word)
		}
		// down goes into a list; these two only scroll.
		for _, k := range []string{"pgdown", "end"} {
			got := press(t, m, k)
			assert.False(t, got.editing, "%s %s", name, k)
			assert.Positive(t, got.result.top+got.recentTop, "%s %s", name, k)
		}
	}
}

// onObject has the caret back in a check's Object.
func onObject(t *testing.T, m Model) Model {
	t.Helper()
	m = press(t, m, "i")
	m.qform.FocusIndex(2)
	return m
}

// edited is a check asked and answered whose Object was typed on since.
func edited(t *testing.T) Model {
	t.Helper()
	return fieldType(t, onObject(t, answeredFrom(t, "check", 2)), "z")
}

func TestTypingStartsTheNextQuestionWheneverThisOneWasAsked(t *testing.T) {
	asked := func() Model { return answeredFrom(t, "check", 2) }
	pending := press(t, press(t, fieldType(t, onObject(t, asked()), "z"), "ctrl+s"), "u")
	assert.Equal(t, []string{"u", "viewer", "document:roadmapz"}, pending.qform.Values()[:3])
	msg := answerFor("check")
	msg.storeID, msg.modelID, msg.gen = pending.storeID, pending.modelID, pending.queryGen
	msg.mode, msg.vals = "check", [3]string{"user:anne", "viewer", "document:roadmapz"}
	late := feed(t, pending, msg)
	assert.False(t, late.answerShown(), "the old answer beside the new question")

	for name, clear := range map[string]func(*Model){
		"a tuple was deleted":     (*Model).dropAnswers,
		"another model picked":    (*Model).forgetAnswers,
		"the answer went unshown": func(m *Model) { m.hasResult = false },
	} {
		m := asked()
		clear(&m)
		assert.Equal(t, "u", press(t, m, "u").qform.Values()[0], name)
	}

	switched := press(t, asked(), "m")
	assert.Equal(t, "u", press(t, switched, "u").qform.Values()[0], "carried to another mode")
}

func TestTypingNeverReplacesWhatWasNotAsked(t *testing.T) {
	kept := func(name string, m Model) {
		t.Helper()
		require.False(t, m.editing, name)
		seen(m)
		before := m.qform.Values()[0]
		got := press(t, m, "u").qform.Values()
		assert.True(t, strings.HasPrefix(got[0], before), "%s: %q", name, got[0])
		assert.Contains(t, strings.Join(got, "|"), "document:roadmapz", name)
	}
	kept("esc", press(t, edited(t), "esc"))

	onButton := edited(t)
	seen(onButton)
	for range 4 {
		if onButton.qbtn == "" {
			onButton = press(t, onButton, "tab")
		}
	}
	require.NotEmpty(t, onButton.qbtn)
	got := press(t, onButton, "u").qform.Values()
	assert.Equal(t, "user:anne", got[0], "button")

	away := press(t, press(t, edited(t), "esc"), "esc")
	require.Equal(t, shell.FocusSidebar, away.focus)
	kept("sidebar", press(t, away, "enter"))

	kept("another section", press(t, press(t, press(t, edited(t), "esc"), "7"), "6"))
	switched := press(t, press(t, edited(t), "esc"), "m")
	kept("mode switch", press(t, switched, "["))
	inOther := press(t, switched, "u")
	assert.Equal(t, "user:anne", inOther.qform.Values()[0], "edited, then carried")

	// Refused, or failed: unfinished too.
	refused := press(t, press(t, inMode(t, 150, 42, "check", "user:anne", "", "document:x"), "i"), "ctrl+s")
	require.Error(t, refused.result.err)
	refused = press(t, refused, "esc")
	assert.True(t, strings.HasPrefix(press(t, refused, "u").qform.Values()[0], "user:anne"))

	failed := press(t, press(t, inMode(t, 150, 42, "check", buttonQueries["check"]...), "i"), "ctrl+s")
	bad := answerFor("check")
	bad.err = assert.AnError
	failed = reply(t, failed, bad)
	failed.dropAnswers()
	assert.Equal(t, "user:anneu", press(t, failed, "u").qform.Values()[0])
}

func TestWhyIsNamedOnTheContextSwitchInANarrowRow(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {60, 16}} {
		m := onSwitch(t, atRest(t, size[0], size[1], "check"))
		rows := strings.Split(plainView(m), "\n")
		assert.Contains(t, rows[len(rows)-1], "w why", "%v", size)
	}
}
