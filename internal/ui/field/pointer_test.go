package field

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// ‹ goes back and › on, as the arrow keys beside them do.
func TestASelectsArrowsGoTheirOwnWay(t *testing.T) {
	f := named(NewSelect("Method", []string{"one", "two", "three"}, 0))
	for _, step := range []struct{ arrow, want string }{
		{"‹", "three"}, {"‹", "two"}, {"›", "three"}, {"›", "one"},
	} {
		x, y := cellOf(t, f, step.arrow)
		press(t, f, x, y)
		assert.Equal(t, step.want, f.Values()[0], "after %s", step.arrow)
	}
	x, y := cellOf(t, f, "one")
	press(t, f, x, y)
	assert.Equal(t, "two", f.Values()[0], "a press on the choice moves on, as space does")
}
