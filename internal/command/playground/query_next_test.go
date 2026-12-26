package playground

import (
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
		assert.Equal(t, 2, m.qform.FocusedIndex(), k)
	}
	back, _ := answeredFrom(t, "check", 2).Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	assert.Equal(t, "document:roadma", back.(Model).qform.Values()[2])

	// Without an answer to this question a letter goes on where it was.
	half := inMode(t, 150, 42, "check", asked...)
	half.qform.FocusIndex(2)
	half = press(t, press(t, half, "i"), "esc")
	assert.Equal(t, "document:roadmapz", fieldType(t, half, "z").qform.Values()[2])

	failed := answeredFrom(t, "check", 2)
	failed.result.err = assert.AnError
	assert.Equal(t, "document:roadmapz", fieldType(t, failed, "z").qform.Values()[2])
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
	assert.Contains(t, plainView(m), "after an answer, typing starts the next question in the first field")
}

// g, j and k scroll only what runs off; else a question may start with them.
func TestALetterThatScrollsStartsAQuestionWhereNothingRunsOff(t *testing.T) {
	for _, mode := range []string{"check", "list-objects"} {
		for _, word := range []string{"group:eng", "john", "kim", "Gary"} {
			m := atRest(t, 150, 42, mode)
			seen(m)
			assert.Equal(t, word, fieldType(t, m, word).qform.Values()[0], "%s %s", mode, word)
		}
	}

	m := inMode(t, 110, 32, "list-objects", buttonQueries["list-objects"]...)
	m = press(t, press(t, m, "i"), "ctrl+s")
	long := answerFor("list-objects")
	for i := range 200 {
		long.lines = append(long.lines, "document:"+strconv.Itoa(i))
	}
	m = reply(t, m, long)
	seen(m)
	for _, k := range []string{"j", "G"} {
		got := press(t, m, k)
		assert.False(t, got.editing, k)
		assert.Positive(t, got.result.top, k)
	}
}
