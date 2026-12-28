package playground

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// atRest is Tuple Queries as running a query leaves it: nothing pressed since.
func atRest(t *testing.T, w, h int, mode string) Model {
	t.Helper()
	m := inMode(t, w, h, mode, buttonQueries[mode]...)
	m = press(t, press(t, m, "i"), "ctrl+s")
	require.NotZero(t, m.queryPendingGen, "%v", m.result.err)
	return reply(t, m, answerFor(mode))
}

func TestLettersAreCommandsOnceAQueryHasRun(t *testing.T) {
	for _, mode := range queryModes {
		m := atRest(t, 150, 42, mode)
		asked := slices.Clone(m.qform.Values())
		require.False(t, m.editing, mode)
		for _, got := range []Model{press(t, m, "y"), press(t, m, "H"), press(t, m, "7")} {
			assert.False(t, got.editing, mode)
			assert.Equal(t, asked, got.qform.Values(), mode)
		}
		assert.Equal(t, secAssertions, press(t, m, "7").section, mode)
		assert.True(t, press(t, m, "H").historyPicking, mode)
		if mode == "check" {
			assert.NotEqual(t, m.resGen, press(t, m, "w").resGen)
		}
	}
}

// Running frees the keys as the query is sent, not as the answer lands.
func TestARunFreesTheKeysAsItIsSent(t *testing.T) {
	m := inMode(t, 150, 42, "check", buttonQueries["check"]...)
	m = press(t, press(t, m, "i"), "ctrl+s")
	require.NotZero(t, m.queryPendingGen)
	assert.False(t, m.editing)
	assert.Equal(t, secAssertions, press(t, m, "7").section)
}

// Words typed straight after an answer start no write, of a tuple or of an
// assertion, and the question asked stays the newest in Recent. A command the
// word begins with still acts.
func TestTypingAfterAnAnswerWritesNothing(t *testing.T) {
	t.Parallel()
	for _, word := range []string{"user:anne", "anne", "team:eng", "writer", "member"} {
		m := deniedAnne(t, 150, 45)
		require.False(t, m.editing)
		asked := m.history[0].vals
		m = fieldType(t, m, word)
		assert.False(t, m.tupleMutating, word)
		assert.Equal(t, asked, m.history[0].vals, word)
	}
	for _, mode := range queryModes {
		for _, word := range []string{"user:anne", "anne", "team:eng", "writer", "member"} {
			m := atRest(t, 150, 42, mode)
			m = fieldType(t, m, word)
			assert.False(t, m.tupleMutating, "%s %s", mode, word)
			require.NotEmpty(t, m.history, "%s %s", mode, word)
			assert.Equal(t, buttonQueries[mode][0], m.history[0].vals[0], "%s %s", mode, word)
			assert.False(t, m.assertionsWriting, "%s %s", mode, word)
		}
	}
}

func TestAnUntouchedQuestionLetsDigitsThrough(t *testing.T) {
	fresh := func() Model {
		m := press(t, sizedModel(t, 150, 42), "6")
		require.True(t, m.editing)
		return m
	}
	m := fresh()
	assert.Contains(t, footer(m), "1–9 sections")
	assert.Contains(t, footer(m), "? help")
	assert.Equal(t, secAssertions, press(t, fresh(), "7").section)
	assert.True(t, press(t, fresh(), "?").helpOpen)
	closed := press(t, press(t, fresh(), "?"), "?")
	assert.True(t, closed.editing)
	next := press(t, fresh(), "]")
	assert.Equal(t, 1, next.qmode)
	assert.True(t, next.editing)
	assert.Equal(t, 3, press(t, fresh(), "[").qmode)

	begun := fieldType(t, fresh(), "user:7[]?")
	assert.Equal(t, "user:7[]?", begun.qform.Values()[0])
	assert.NotContains(t, footer(begun), "1–9 sections")

	named := fresh()
	named.graph.Types = append(slices.Clone(named.graph.Types), fga.TypeNode{Name: "7up"})
	named = press(t, named, "7")
	assert.Equal(t, secQuery, named.section)
	assert.Equal(t, "7", named.qform.Values()[0])
}

func TestAnAnsweredQuestionOpensAtRest(t *testing.T) {
	m := atRest(t, 150, 42, "check")
	back := press(t, press(t, m, "4"), "6")
	require.Equal(t, secQuery, back.section)
	assert.False(t, back.editing)
	assert.Equal(t, secAssertions, press(t, back, "7").section)
	assert.True(t, strings.HasPrefix(footer(back), "↵ edit"), footer(back))
}

func TestTabFromRestGoesToTheAnswerThenTheFields(t *testing.T) {
	m := atRest(t, 150, 42, "check")
	seen(m)
	on := press(t, m, "tab")
	assert.Equal(t, whyID, on.qbtn)
	assert.False(t, on.editing)
	back := press(t, m, "shift+tab")
	assert.True(t, back.editing)
	assert.Equal(t, len(back.qform.Values())-1, back.qform.FocusedIndex())

	list := atRest(t, 150, 42, "list-objects")
	seen(list)
	first := press(t, list, "tab")
	assert.True(t, first.editing)
	assert.Equal(t, 2, first.qform.FocusedIndex(), "the type, which the sentence starts with")
}

// Going onto a button from rest moves nothing, in a short window too.
func TestAButtonLeavesTheAnswerItsRows(t *testing.T) {
	for _, size := range [][2]int{{60, 16}, {80, 24}} {
		m := atRest(t, size[0], size[1], "check")
		before := strings.Split(seen(m), "\n")
		on := press(t, m, "tab")
		require.Equal(t, whyID, on.qbtn, "%v", size)
		after := strings.Split(seen(on), "\n")
		require.Len(t, after, len(before))
		// All but the status row.
		for i := range before[:len(before)-1] {
			assert.Equal(t, unmarked(before[i]), unmarked(after[i]), "%v row %d", size, i)
		}
	}
}

// unmarked is a row without the mark of the focused button.
func unmarked(s string) string { return strings.TrimRight(strings.ReplaceAll(s, "❯", " "), " ") }

func TestARefusedRunKeepsTheCaretWhereTheFaultIs(t *testing.T) {
	m := press(t, inMode(t, 150, 42, "check", "anne", "viewer", "document:roadmap"), "i")
	m = press(t, m, "ctrl+s")
	require.Zero(t, m.queryPendingGen)
	require.True(t, m.result.ofField, "%v", m.result.err)
	assert.True(t, m.editing)
	assert.Equal(t, m.result.field, m.qform.FocusedIndex())

	away := press(t, press(t, m, "esc"), "enter")
	assert.Equal(t, shell.FocusPanel, away.focus)
	assert.True(t, away.editing)
	assert.Equal(t, m.result.field, away.qform.FocusedIndex())
}

// The context switch is among the fields and draws no caret.
func TestTheContextSwitchTakesLettersAsCommands(t *testing.T) {
	m := press(t, inMode(t, 150, 42, "check", buttonQueries["check"]...), "i")
	for range len(buttonQueries["check"]) {
		if m.qform.FocusedIndex() == queryFieldCount("check") {
			break
		}
		m = press(t, m, "tab")
	}
	require.Equal(t, queryFieldCount("check"), m.qform.FocusedIndex())

	assert.Equal(t, secAssertions, press(t, m, "7").section)
	assert.True(t, press(t, m, "?").helpOpen)
}

func TestAnUntouchedQuestionNamesTheDigitsInANarrowRow(t *testing.T) {
	for _, w := range []int{50, 60, 70, 80, 120} {
		m := press(t, sizedModel(t, w, 24), "6")
		require.True(t, m.untouched())
		rows := strings.Split(plainView(m), "\n")
		row := rows[len(rows)-1]
		assert.Contains(t, row, "1–9 sections", "%d", w)
		if w >= 80 {
			assert.Less(t, strings.Index(row, "tab next field"), strings.Index(row, "1–9 sections"), "%d", w)
		}
	}
}

// onSwitch is a check's answer on screen with the caret moved on to the
// context switch.
func onSwitch(t *testing.T, m Model) Model {
	t.Helper()
	m = press(t, m, "i")
	for range queryFieldCount("check") {
		if m.qform.FocusedIndex() == queryFieldCount("check") {
			break
		}
		m = press(t, m, "tab")
	}
	require.Equal(t, queryFieldCount("check"), m.qform.FocusedIndex())
	require.True(t, m.editing)
	return m
}

func TestTheContextSwitchNamesTheKeysThatActThere(t *testing.T) {
	m := onSwitch(t, atRest(t, 150, 42, "check"))
	view := seen(m)
	for _, b := range m.checkButtons() {
		assert.NotEmpty(t, b.Key, b.Label)
	}
	hints := footer(m)
	for _, want := range []string{"space toggle", "w why"} {
		assert.Contains(t, hints, want, view)
	}
	_, tail := m.footerActions()
	assert.Contains(t, tail, "? help", view)
	assert.NotContains(t, hints, "after esc")

	denied := onSwitch(t, deniedAnne(t, 40, 12))
	assert.NotContains(t, footer(denied), "after esc")
}

// deniedAnne has been denied reader on document:1.
func deniedAnne(t *testing.T, w, h int) Model {
	t.Helper()
	vals := [3]string{"user:anne", "viewer", "document:1"}
	m := inMode(t, w, h, "check", vals[:]...)
	m.client = (&whyStub{}).client(t)
	m.history = []histEntry{{mode: "check", vals: vals}}
	return withAnswer(m, queryResultMsg{vals: vals, ms: 14})
}
