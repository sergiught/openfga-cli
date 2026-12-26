package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func TestTheAnswersKeysActFromTheSidebar(t *testing.T) {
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
