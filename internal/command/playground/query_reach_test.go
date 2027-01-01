package playground

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func TestTheAnswersKeysActFromTheSidebar(t *testing.T) {
	t.Parallel()
	rest := func() Model {
		m := deniedAnne(t, 150, 42)
		m.leaveFields()
		m = press(t, m, "esc")
		require.Equal(t, shell.FocusSidebar, m.focus)
		return m
	}
	for _, hint := range []string{"t write tuple", "a save assertion", "w why", "y copy"} {
		assert.Contains(t, rest().statusKeys(), hint)
	}
	for key, form := range map[string]formKind{"t": formWriteTuple, "a": formWriteAssertion} {
		m := press(t, rest(), key)
		assert.Equal(t, form, m.formKind, key)
		m = press(t, m, "esc")
		assert.Equal(t, formNone, m.formKind, key)
		assert.Equal(t, shell.FocusPanel, m.focus, key)
	}
	assert.Contains(t, press(t, rest(), "y").status, "copied")
	assert.NotZero(t, press(t, rest(), "ctrl+s").queryPendingGen)

	// With no answer on screen they stay the sidebar's to ignore.
	bare := press(t, inMode(t, 150, 42, "check", buttonQueries["check"]...), "esc")
	require.Equal(t, shell.FocusSidebar, bare.focus)
	for _, key := range []string{"t", "a", "y", "ctrl+s"} {
		got := press(t, bare, key)
		assert.Equal(t, shell.FocusSidebar, got.focus, key)
		assert.Zero(t, got.queryPendingGen, key)
	}
}

func TestEnterRunsFromAQuestionFieldOnceTheContextHasText(t *testing.T) {
	on := func(context string, at int) Model {
		m := onSwitch(t, inMode(t, 150, 42, "check", buttonQueries["check"]...))
		m = press(t, m, "space")
		require.True(t, m.qShowContext)
		vals := m.qform.Values()
		vals[queryFieldCount("check")+1] = context
		m.qform.SetValues(vals)
		m.qform.FocusIndex(at)
		return m
	}
	for at := range queryFieldCount("check") {
		m := on(`{"a":1}`, at)
		assert.Contains(t, m.statusKeys(), "↵ run", at)
		assert.NotZero(t, press(t, m, "enter").queryPendingGen, at)
	}
	// Just turned on: on into the context fields.
	m := on("", 2)
	assert.NotContains(t, m.statusKeys(), "↵ run")
	got := press(t, m, "enter")
	assert.Zero(t, got.queryPendingGen)
	assert.Equal(t, 3, got.qform.FocusedIndex())
}

func TestHelpSaysHowAFieldIsEmptied(t *testing.T) {
	front, _ := atSize(t, 150, 42).helpRows()
	var keys []string
	var letters int
	for _, row := range front {
		keys = append(keys, row[0]+" "+row[1])
		if row[0] == "letters" {
			letters++
		}
	}
	assert.Contains(t, strings.Join(keys, "\n"), "ctrl+u empty the field, while editing")
	assert.Equal(t, 2, letters)

	m := press(t, inMode(t, 150, 42, "check", buttonQueries["check"]...), "i")
	assert.Empty(t, press(t, m, "ctrl+u").qform.Values()[m.qform.FocusedIndex()])
}

func TestDownGoesStraightToTheOfferedQuestions(t *testing.T) {
	m := atSize(t, 150, 42)
	seen(m)
	m = press(t, m, "i")
	seen(m)
	require.Equal(t, 0, m.qform.FocusedIndex())
	assert.Equal(t, 1, press(t, m, "down").tryAt)
}
