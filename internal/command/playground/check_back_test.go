package playground

import (
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func TestEscAfterCheckFromAChangeGoesBackToIt(t *testing.T) {
	m := openStore(t, secChanges)
	m = sized(t, m, 150, 42)
	m.changesGen++
	m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, feed: changeFeed{changes: []openfga.TupleChange{
		{TupleKey: ownerTuple("user:anne")}, {TupleKey: ownerTuple("user:bob")},
	}}})
	m = press(t, m, "j")
	row := m.changesList.Model.Index()
	require.Equal(t, 1, row)

	m = press(t, m, "c")
	require.Equal(t, secQuery, m.section)
	// A second question in between keeps the way back.
	m = press(t, press(t, m, "i"), "ctrl+s")
	require.False(t, m.editing)
	m = press(t, m, "esc")

	assert.Equal(t, secChanges, m.section)
	assert.Equal(t, shell.FocusPanel, m.focus)
	assert.Equal(t, row, m.changesList.Model.Index())
}
