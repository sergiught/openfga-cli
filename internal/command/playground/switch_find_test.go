package playground

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreSwitchDropsTheFindOfTheOldStore(t *testing.T) {
	beth := openfga.TupleKey{User: "user:beth", Relation: "viewer", Object: "document:plan"}
	for sec, deliver := range map[section]func(Model) tea.Msg{
		secChanges: func(m Model) tea.Msg {
			return changesLoadedMsg{gen: m.changesGen, feed: changeFeed{changes: []openfga.TupleChange{
				{TupleKey: beth, Operation: "TUPLE_OPERATION_WRITE"},
			}}}
		},
		secAssertions: func(m Model) tea.Msg {
			return assertionsLoadedMsg{gen: m.assertLoadGen, modelID: "model-2", assertions: []openfga.Assertion{
				{TupleKey: openfga.CheckRequestTupleKey{User: beth.User, Relation: beth.Relation, Object: beth.Object}},
			}}
		},
	} {
		m := newTestModel().(Model)
		m.section = sec
		m = press(t, m, "enter")
		for _, k := range []string{"/", "a", "n", "n", "e"} {
			m = press(t, m, k)
		}
		m.activeList().Model.SetFilterText("anne")
		require.True(t, m.activeList().FilterApplied(), sectionNames[sec])
		m, _ = pickPalette(t, openPaletteOn(t, m), "Store: other")
		tm, _ := m.Update(deliver(m))
		view := stripANSIView(tm.(Model).viewString())
		assert.Contains(t, view, "user:beth", sectionNames[sec])
		assert.NotContains(t, view, "/ anne", sectionNames[sec])
	}
}
