package playground

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fieldType(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m = press(t, m, string(r))
	}
	return m
}

// answered is a query run from a field and answered, with the keys left where
// running it left them.
func askedFromField(t *testing.T, mode string) Model {
	t.Helper()
	m := inMode(t, 150, 42, mode, buttonQueries[mode]...)
	m = press(t, press(t, m, "i"), "ctrl+s")
	require.NotZero(t, m.queryPendingGen, "%v", m.result.err)
	return reply(t, m, answerFor(mode))
}

func TestOpeningTupleQueriesStartsTyping(t *testing.T) {
	m := atSize(t, 150, 42)
	m = press(t, m, "esc")
	m = press(t, press(t, m, "esc"), "4")
	m = press(t, m, "6")
	assert.True(t, m.editing)
}

func TestTypingAfterAnAnswerGoesIntoTheFields(t *testing.T) {
	for _, mode := range queryModes {
		m := askedFromField(t, mode)
		for _, text := range []string{"user:anne", "writer", "mhy"} {
			m = fieldType(t, m, text)
			assert.Contains(t, strings.Join(m.qform.Values(), "|"), text, mode)
		}
		assert.Equal(t, mode, queryModes[m.qmode])
		assert.False(t, m.assertionsWriting, mode)
		assert.False(t, m.historyPicking || m.helpOpen || m.showRes || m.pal != nil, mode)
		assert.Len(t, m.assertions, 1, mode)
	}
}

func TestEscFromTheFieldsFreesTheLetterKeys(t *testing.T) {
	free := func() Model {
		m := press(t, askedFromField(t, "check"), "esc")
		require.False(t, m.editing)
		return m
	}
	view := seen(free())
	for _, hint := range []string{"w why", "a save assertion", "y copy", "H recent", "mode"} {
		assert.Contains(t, view, hint)
	}
	assert.True(t, press(t, free(), "a").assertionsWriting)
	assert.NotEqual(t, free().resGen, press(t, free(), "w").resGen)
	assert.Equal(t, 1, press(t, free(), "m").qmode)
	assert.True(t, press(t, free(), "H").historyPicking)
	assert.False(t, press(t, free(), "y").editing)

	m := free()
	at, before := m.qform.FocusedIndex(), m.qform.Values()[m.qform.FocusedIndex()]
	m = press(t, m, "u")
	assert.True(t, m.editing)
	assert.Equal(t, at, m.qform.FocusedIndex())
	assert.Equal(t, before+"u", m.qform.Values()[at])
}
