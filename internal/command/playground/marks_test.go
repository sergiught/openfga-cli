package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// Profiles and Stores mark the one in use the same way, and both lists are
// counted beside their title.
func TestTheOneInUseIsMarkedAlike(t *testing.T) {
	m := storesNamed(t, "first", "second")
	m.selectStore(m.stores[1])
	stores := sectionOf(m, secStores)
	stores.storesList.SelectID(m.stores[1].ID)
	assert.Contains(t, seen(sized(t, stores, 150, 42)), "● in use")

	p := sectionOf(sizedModel(t, 150, 42), secProfiles)
	p.focus = shell.FocusPanel
	p.profile = "local"
	p.ephemeralProfile = p.profile
	p.populateProfiles()
	screen := seen(p)
	assert.Contains(t, screen, "● in use")
	assert.NotContains(t, screen, "· active")
	assert.Equal(t, "2", p.sectionStatus())
}

// A panel's labels and the keys of a key table are not a third colour.
func TestPanelLabelsAreMuted(t *testing.T) {
	label := style.Subtitle.Render("Store")
	assert.Contains(t, keyValueCard([][2]string{{"Store", "x"}}, 40), label)
}
