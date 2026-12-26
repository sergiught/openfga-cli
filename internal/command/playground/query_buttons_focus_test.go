package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The context toggle is the last field and takes no letters, so one typed on a
// button goes to the last field that does.
func TestALetterTypedOnAButtonIsNotLostInTheContextToggle(t *testing.T) {
	m := inMode(t, 150, 42, "check", buttonQueries["check"]...)
	m = press(t, m, "i")
	for m.qbtn == "" {
		m = press(t, m, "tab")
	}
	before := m.qform.Values()[2]

	m = press(t, m, "x")

	assert.Empty(t, m.qbtn)
	assert.Equal(t, before+"x", m.qform.Values()[2])
}
