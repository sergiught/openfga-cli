package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// With the panel in front esc goes back to the list, so the Stop button names no
// key until esc would stop again. It still works by click.
func TestATitleButtonNamesItsKeyOnlyWhileTheKeyPressesIt(t *testing.T) {
	m := sized(t, review(t, referenceDSL(t)).(Model), 80, 24)
	front := press(t, m, "tab")
	m.opt.running, front.opt.running = true, true
	assert.Contains(t, seen(m), "Stop esc")

	out := seen(front)
	assert.NotContains(t, out, "Stop esc")
	assert.Contains(t, out, "Stop")
	assert.Contains(t, out, "esc list")
}
