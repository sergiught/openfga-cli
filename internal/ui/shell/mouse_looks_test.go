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

// Nothing opens or changes on a press of the file's name, so it must not light.
func TestTheFileNameInThePathTakesNoPress(t *testing.T) {
	s := New()
	s.SetSize(160, 40)
	s.SetTopBar(TopBar{File: "auth0.yaml", Model: "model.fga"})
	_, m := hit.Scan(s.renderTopBar(), "", nil)
	assert.Equal(t, []string{"crumb:model"}, m.IDs())
}
