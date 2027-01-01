package list

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// A heading is not a choice, so it is not drawn as one under the pointer.
func TestAHeadingRowIsNoButton(t *testing.T) {
	l := New()
	l.SetItems([]Item{
		{TitleText: "NEW", Heading: true},
		{TitleText: "New blank mapping"},
	})
	l.SetName("t")
	l.SetSize(40, 12)
	_, m := hit.Scan(l.View(), "", nil)
	assert.Contains(t, m.IDs(), "row:t:1")
	assert.NotContains(t, m.IDs(), "row:t:0")
}
