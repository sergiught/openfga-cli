package playground

import (
	"strings"
	"testing"
	"time"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func TestStoresAreATableThatDropsCreatedFirst(t *testing.T) {
	m := playground(t, 150, 42)
	m.section, m.focus = secStores, shell.FocusPanel
	m.stores = []openfga.Store{{
		ID: "01MA55ABCDEFGHJKMNPQRSGB9Q", Name: "a-store-with-a-rather-long-name",
		CreatedAt: time.Now().Add(-72 * time.Hour),
	}}
	m.populateStores()
	for _, want := range []string{"Name", "ID", "Created"} {
		lineWith(t, m, want)
	}
	row := lineWith(t, m, "01MA55…GB9Q")
	assert.Contains(t, row, "a-store-with-a-rather-long-name")
	assert.Contains(t, row, "3d ago")

	// Two lines a store once the columns no longer fit.
	m = sized(t, m, 60, 16)
	assert.NotContains(t, seen(m), "Created")
	assert.Contains(t, seen(m), "a-store-with-a-rather-long-name")
	assert.Contains(t, seen(m), "01MA55…GB9Q")

	m = sized(t, m, 80, 24)
	assert.Contains(t, lineWith(t, m, "a-store-with"), "01MA55…GB9Q")
	assert.False(t, strings.Contains(seen(m), "01MA55ABCDEFGHJKMNPQRSGB9Q"))
}

func TestTheStoreButtonsStandAboveTheOverview(t *testing.T) {
	m := overviewModel(t, &overviewStub{tuples: 40, changes: 40}, 1)
	m = loaded(t, sized(t, m, 150, 42))
	screen := seen(m)
	at := func(text string) int {
		i := strings.Index(screen, text)
		assert.GreaterOrEqual(t, i, 0, "%q\n%s", text, screen)
		return i
	}
	assert.Less(t, at("Copy ID"), at("Recent changes"))
	assert.Less(t, at("Open"), at("Copy ID"))
	assert.Less(t, at("Copy ID"), at("Delete"))
}
