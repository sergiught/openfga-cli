package playground

import (
	"testing"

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

