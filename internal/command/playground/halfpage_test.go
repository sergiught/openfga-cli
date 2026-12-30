package playground

import (
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
)

func TestHalfPagesInEveryList(t *testing.T) {
	const n = 60
	fill := func(l *uilist.List) {
		items := make([]uilist.Item, n)
		for i := range items {
			items[i] = uilist.Item{TitleText: "row " + itoa(i), ID: itoa(i), Index: i}
		}
		l.SetItems(items)
		l.Model.Select(0)
	}
	lists := map[section]func(Model) *uilist.List{
		secProfiles:   func(m Model) *uilist.List { return m.profilesList },
		secStores:     func(m Model) *uilist.List { return m.storesList },
		secTuples:     func(m Model) *uilist.List { return m.tuplesList },
		secChanges:    func(m Model) *uilist.List { return m.changesList },
		secAssertions: func(m Model) *uilist.List { return m.assertionsList },
	}
	for sec, list := range lists {
		m := newTestModel().(Model)
		m.tuples = []openfga.Tuple{{Key: annesTuple}}
		m.section = sec
		m = press(t, m, "enter")
		require.Equal(t, sec, m.section)
		fill(list(m))
		m = press(t, m, "ctrl+d")
		at := list(m).Model.Index()
		assert.Greater(t, at, 1, "%s: ctrl+d", sectionNames[sec])
		assert.Less(t, at, n/2, "%s: half a page, not the end", sectionNames[sec])
		m = press(t, m, "ctrl+u")
		assert.Zero(t, list(m).Model.Index(), "%s: ctrl+u", sectionNames[sec])
		assert.Contains(t, stripANSIView(m.helpBody()), "ctrl+d/u", sectionNames[sec])

		// While a filter is typed the keys are the field's.
		m = press(t, m, "ctrl+d")
		at = list(m).Model.Index()
		m = press(t, m, "/")
		require.True(t, list(m).SettingFilter(), sectionNames[sec])
		before := list(m).Model.Index()
		m = press(t, m, "ctrl+u")
		m = press(t, m, "ctrl+d")
		assert.Equal(t, before, list(m).Model.Index(), "%s: moved while typing (was %d)", sectionNames[sec], at)
	}
}
