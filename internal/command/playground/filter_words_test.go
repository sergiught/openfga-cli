package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A small dialog shows only the first line of the subtitle, so the rule that
// the server holds the fields to comes first.
func TestTheSmallFilterDialogSaysAnObjectIsNeeded(t *testing.T) {
	m := press(t, narrowTuplesModel(t, 150), "f")
	m = sized(t, m, 40, 12)
	assert.Contains(t, seen(m), "Object needed", seen(m))
}
