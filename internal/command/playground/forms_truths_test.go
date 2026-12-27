package playground

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func TestUpModeIsNamedOnTheFirstFieldOnly(t *testing.T) {
	for _, size := range [][2]int{{141, 38}, {80, 24}, {60, 16}} {
		for _, mode := range queryModes {
			m := press(t, inMode(t, size[0], size[1], mode), "i")
			m.qform.FocusIndex(m.firstField())
			assert.Contains(t, footer(m), "↑ mode", "%s at %v", mode, size)
			for i := range queryFieldCount(mode) {
				if i == m.firstField() {
					continue
				}
				m.qform.FocusIndex(i)
				assert.NotContains(t, footer(m), "↑ mode", "%s field %d at %v", mode, i, size)
			}
		}
	}
}

// inUserField is a check being typed into the user field, which held user when
// it got the focus.
func inUserField(t *testing.T, user string) Model {
	t.Helper()
	m := inMode(t, 150, 42, "check")
	m.graph = fga.Graph{Types: []fga.TypeNode{{Name: "user"}, {Name: "team"}}}
	m.rebuildQueryForm()
	m.qform.SetValues([]string{user})
	m = press(t, m, "i")
	require.Zero(t, m.qform.FocusedIndex())
	return m
}

func userField(m Model) string { return m.qform.Values()[0] }

func TestAStrayColonLeavesTheIDWhole(t *testing.T) {
	for _, held := range []string{"user:superuser", "team:devteam"} {
		m := inUserField(t, held)
		assert.Equal(t, held+":", userField(fieldType(t, m, ":")))
	}
}

func TestASecondValueTypedAfterTheFirstReplacesIt(t *testing.T) {
	for _, held := range []string{"user:super", "user:superuser"} {
		m := fieldType(t, inUserField(t, held), "user:anne")
		assert.Equal(t, "user:anne", userField(m), "typed after %s", held)

		pasted := feed(t, inUserField(t, held), tea.PasteMsg{Content: "user:anne"})
		assert.Equal(t, "user:anne", userField(pasted), "pasted after %s", held)
	}
}

// The value a field got the focus with is read again each time it gets it.
func TestASecondValueIsSplitAfterComingBackToTheField(t *testing.T) {
	m := fieldType(t, inUserField(t, ""), "user:anne")
	m = press(t, press(t, m, "esc"), "i")
	assert.Equal(t, "team:core", userField(fieldType(t, m, "team:core")))
}

func TestAFieldTypedIntoEmptyNeverSplits(t *testing.T) {
	m := fieldType(t, inUserField(t, ""), "user:superuser:")
	assert.Equal(t, "user:superuser:", userField(m))
}

func TestACursorKeyAndSaveLeaveTheValueAlone(t *testing.T) {
	// The ":" goes in before the end, which makes what follows the first value
	// look like a second one.
	m := fieldType(t, inUserField(t, "user:anne"), "userbob")
	for range 3 {
		m = press(t, m, "left")
	}
	m = press(t, m, ":")
	const typed = "user:anneuser:bob"
	require.Equal(t, typed, userField(m))
	for _, k := range []string{"end", "right", "ctrl+s"} {
		m = press(t, m, k)
		assert.Equal(t, typed, userField(m), "after %s", k)
	}
}

func TestAPickerSaysWhatEnterDoesUnderAFilter(t *testing.T) {
	for _, c := range []struct {
		name, open, word, find string
		sec                    section
		picking                func(Model) bool
	}{
		{"models", "m", "↵ load", "2", secModel, func(m Model) bool { return m.modelPicking }},
		{"open model", "m", "↵ close", "1", secModel, func(m Model) bool { return m.modelPicking }},
		{"history", "H", "↵ rerun", "anne", secQuery, func(m Model) bool { return m.historyPicking }},
	} {
		for _, typed := range []string{"", c.find} {
			m := newTestModel().(Model)
			m = feed(t, m, tea.WindowSizeMsg{Width: 141, Height: 38})
			m = feed(t, m, storesLoadedMsg{stores: []openfga.Store{{ID: "store-1", Name: "demo"}}})
			m = feed(t, m, modelLoadedMsg{modelID: "model-1", graph: sampleGraph()})
			m = feed(t, m, modelsListedMsg{storeID: m.storeID, gen: m.modelsGen, models: []openfga.AuthorizationModel{
				{ID: "model-2", SchemaVersion: "1.1"}, {ID: "model-1", SchemaVersion: "1.1"},
			}})
			m.section, m.focus = c.sec, shell.FocusPanel
			m.history = []histEntry{{mode: "check", vals: [3]string{"user:anne", "viewer", "document:roadmap"}}}
			m = fieldType(t, press(t, press(t, m, c.open), "/"), typed)
			require.True(t, m.filterTyping(), "%s:\n%s", c.name, seen(m))
			// With nothing typed, "open model" stands on the newest version.
			word := c.word
			if typed == "" && c.name == "open model" {
				word = "↵ load"
			}
			assert.Contains(t, footer(m), word, "%s %q", c.name, typed)
			assert.NotContains(t, footer(m), "apply", c.name)
			assert.False(t, c.picking(press(t, m, "enter")), "%s %q: enter takes the row", c.name, typed)
		}
		m := newTestModel().(Model)
		m.section, m.focus = c.sec, shell.FocusPanel
		m.history = []histEntry{{mode: "check", vals: [3]string{"user:anne", "viewer", "document:roadmap"}}}
		m = fieldType(t, press(t, press(t, m, c.open), "/"), "zzzz")
		require.True(t, m.filterTyping(), c.name)
		assert.Contains(t, footer(m), "esc cancel", c.name)
		assert.NotContains(t, footer(m), "↵", "%s: no row, nothing for enter to take", c.name)
	}
}

func TestWriteAnotherNamesItsKey(t *testing.T) {
	for _, size := range [][2]int{{141, 38}, {80, 24}, {60, 16}} {
		m := keyed(t, playground(t, size[0], size[1]), "4")
		require.Equal(t, secTuples, m.section)
		m.offerAnother(toastKey, "tuple written")
		view := seen(m)
		assert.Contains(t, view, "Write another (A)", "at %v", size)
		assert.Contains(t, view, "Tuple written", "at %v", size)
	}
}
