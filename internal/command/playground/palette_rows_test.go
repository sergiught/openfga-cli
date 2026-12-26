package playground

import (
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func TestPaletteListsTheFourQueryModes(t *testing.T) {
	rows := map[string]string{
		"check":          "Run a check",
		"list-objects":   "List objects",
		"list-users":     "List users",
		"list-relations": "List relations",
	}
	for _, from := range []section{secProfiles, secQuery} {
		for i, mode := range queryModes {
			m := newTestModel().(Model)
			m.section, m.qmode = from, (i+1)%len(queryModes)
			m = searching(t, m, mode)
			assert.Contains(t, stripANSIView(m.viewString()), rows[mode], mode)
			row, ok := paletteRow(m, rows[mode])
			require.True(t, ok, mode)
			nm, _ := row.run(m)
			got := nm.(Model)
			assert.Equal(t, secQuery, got.section, mode)
			assert.Equal(t, shell.FocusPanel, got.focus, mode)
			assert.Equal(t, mode, queryModes[got.qmode])
			assert.True(t, got.editing, mode)
		}
	}
}

func TestStoreSwitchFromThePaletteKeepsTheSection(t *testing.T) {
	for _, sec := range []section{secStores, secModel, secTuples, secChanges, secQuery, secAssertions, secTestResults, secAPILogs} {
		m := newTestModel().(Model)
		m.section = sec
		got, _ := pickPalette(t, openPaletteOn(t, m), "Store: other")
		assert.Equal(t, "store-2", got.storeID, sectionNames[sec])
		assert.Equal(t, sec, got.section, sectionNames[sec])
	}
	// Profiles has nothing of the store's to show.
	got, _ := pickPalette(t, openPalette(t), "Store: other")
	assert.Equal(t, secModel, got.section)
}

func TestPaletteMarksTheOpenStore(t *testing.T) {
	m := newTestModel().(Model)
	m.stores = []openfga.Store{{ID: "store-1", Name: "demo"}, {ID: "store-2", Name: "other"}}
	m = searching(t, m, "store:")
	view := stripANSIView(m.viewString())
	assert.Contains(t, view, "Store: demo"+currentMark())
	assert.NotContains(t, view, "Store: other"+currentMark())
}
