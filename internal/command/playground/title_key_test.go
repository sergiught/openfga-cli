package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

// titleKey is the key the heading's button labelled label stands for.
func titleKey(t *testing.T, m Model, label string) string {
	t.Helper()
	for _, b := range m.titleButtons() {
		if b.Label == label {
			return b.Key
		}
	}
	require.Fail(t, "no button "+label)
	return ""
}

// With the panel in front esc goes back to the list, so the Stop button stands
// for no key until esc would stop again. It still works by click.
func TestATitleButtonNamesItsKeyOnlyWhileTheKeyPressesIt(t *testing.T) {
	m := sized(t, review(t, referenceDSL(t)).(Model), 80, 24)
	front := press(t, m, "tab")
	m.opt.running, front.opt.running = true, true
	assert.Equal(t, "esc", titleKey(t, m, "Stop"))

	// The button is not its key: a press stops the run from in front too.
	front.opt.freed = new(bool)
	assert.False(t, clickText(t, front, "Stop").opt.running)

	assert.Empty(t, titleKey(t, front, "Stop"))
	out := seen(front)
	assert.Contains(t, out, "Stop")
	assert.Contains(t, out, "esc list")
}

// In Insert and Visual mode and on an open line esc stays in the editor, so
// Close stands for no key there. A press still closes.
func TestCloseNamesEscOnlyWhileEscCloses(t *testing.T) {
	for _, typed := range []string{"", "v", ":", "/"} {
		m := editorOn(t, numberedModel(8), 150, 42)
		if typed != "" {
			m = keysIn(t, normalMode(t, m), typed)
		}
		assert.Empty(t, titleKey(t, m, "Close"), "after %q", typed)
		assert.NotContains(t, m.statusKeys(), "esc close", "after %q", typed)
		assert.False(t, clickText(t, m, "Close").editorOpen, "after %q", typed)
	}
	m := normalMode(t, editorOn(t, numberedModel(8), 150, 42))
	assert.Equal(t, "esc", titleKey(t, m, "Close"))
	assert.Contains(t, m.statusKeys(), "esc close")
}

// Enter only closes a blank filter, so there is nothing to apply.
func TestApplyIsHintedOnlyOnceAFilterHasText(t *testing.T) {
	configtest.Isolate(t)
	m := keysIn(t, sized(t, newTestModel().(Model), 150, 42), "/")
	require.True(t, m.filterTyping(), seen(m))
	assert.Equal(t, []string{"esc cancel"}, m.statusKeys())
	assert.NotContains(t, seen(m), "apply")

	m = keysIn(t, m, "a")
	assert.Equal(t, []string{"↵ apply", "esc cancel"}, m.statusKeys())
}
