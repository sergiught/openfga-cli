package shell

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// The keycap of an empty state is a button: the line takes a press as its key.
func TestAnEmptyStatesKeyTakesAPress(t *testing.T) {
	_, m := hit.Scan(EmptyState("", "Nothing yet", "No key here\n[a] add one", 40, 10), "", nil)
	assert.Equal(t, []string{"key:a"}, m.IDs())
}
