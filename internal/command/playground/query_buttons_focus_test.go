package playground

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/stretchr/testify/assert"
)

// The context toggle is the last field and takes no letters, so one typed on a
// button goes to the last field that does.
func TestALetterTypedOnAButtonIsNotLostInTheContextToggle(t *testing.T) {
	m := inMode(t, 150, 42, "check", buttonQueries["check"]...)
	// Typed and not asked: the question is unfinished.
	m = press(t, press(t, m, "i"), "u")
	for m.qbtn == "" {
		m = press(t, m, "tab")
	}
	before := m.qform.Values()[2]

	m = press(t, m, "x")

	assert.Empty(t, m.qbtn)
	assert.Equal(t, before+"x", m.qform.Values()[2])
}

// A resize that takes the focused button off the screen gives the keys back to
// a field.
func TestAButtonAResizeHidesGivesTheFocusBack(t *testing.T) {
	m := inMode(t, 150, 42, "check", buttonQueries["check"]...)
	m = press(t, m, "i")
	for m.qbtn == "" {
		m = press(t, m, "tab")
	}
	kept, _ := send(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	assert.Equal(t, m.qbtn, kept.qbtn, "a button still drawn keeps the focus")

	m, _ = send(t, m, tea.WindowSizeMsg{Width: 80, Height: 10})

	assert.Empty(t, m.qbtn)
	assert.NotContains(t, m.statusKeys(), "↵ press")
}
