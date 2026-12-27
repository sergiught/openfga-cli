package playground

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/go-openfga/openfga"
)

// TestKeysThatDoNothingSayWhy presses each key that is refused in its state and
// looks for the reason on the drawn view.
func TestKeysThatDoNothingSayWhy(t *testing.T) {
	noStore := func(m *Model) { m.storeID = "" }
	gone := func(m *Model) { m.storeID, m.storeGone = "", true }
	for _, tc := range []struct {
		name  string
		sec   section
		setup func(*Model)
		key   string
		want  string
	}{
		{"add a tuple with no store", secTuples, noStore, "a", "Select a store first: 2 opens Stores"},
		{"filter with no store", secTuples, noStore, "f", "Select a store first: 2 opens Stores"},
		{"check a tuple with no store", secTuples, noStore, "c", "Select a store first: 2 opens Stores"},
		{"add a tuple with the store gone", secTuples, gone, "a", storeGoneSaid + "."},
		{"edit the model with no store", secModel, noStore, "e", "Select a store first: 2 opens Stores"},
		{"switch the model with no store", secModel, noStore, "m", "Select a store first: 2 opens Stores"},
		{"check a change with no store", secChanges, noStore, "c", "Select a store first: 2 opens Stores"},
		{"add an assertion with no store", secAssertions, noStore, "a", "Select a store first: 2 opens Stores"},
		{"optimize with the store gone", secModel, gone, "o", storeGoneSaid + "."},
		{"benchmark with the store gone", secModel, gone, "B", storeGoneSaid + "."},
		{"edit a model that was not read", secModel, func(m *Model) { m.modelLoaded = false }, "e", "The model could not be read. r tries again."},
		{"add an assertion to a set that was not read", secAssertions, func(m *Model) { m.assertionsLoaded = false }, "a", "The assertions could not be read. r tries again."},
		{"add an assertion to a set on its way", secAssertions, func(m *Model) { m.assertionsLoaded, m.loading = false, true }, "a", "The assertions are still loading."},
		{"run no assertions", secAssertions, func(m *Model) { m.assertions = nil; m.populateAssertions() }, "t", "No assertions to run. a adds one."},
		{"edit the ephemeral profile", secProfiles, func(m *Model) { m.adoptEphemeral("playground", m.client, "", m.storeID, "") }, "e", "The playground profile ends when you quit, so it can't be edited."},
		{"remove the ephemeral profile", secProfiles, func(m *Model) { m.adoptEphemeral("playground", m.client, "", m.storeID, "") }, "d", "so it can't be removed."},
		{"remove the profile in use", secProfiles, nil, "d", "Can't remove the active profile"},
		{"switch to the profile in use", secProfiles, func(m *Model) { m.adoptEphemeral("playground", m.client, "", m.storeID, "") }, "enter", "Already on playground."},
		{"undo while a tuple is being written", secTuples, func(m *Model) {
			m.deletedTuple, m.tupleMutating = &openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:roadmap"}, true
		}, "u", "A tuple change is still being sent. Wait for it to finish."},
		{"apply while a model is being written", secModel, func(m *Model) {
			m.editorOpen, m.modelApplying = true, true
		}, "ctrl+s", "The model is still being applied. Wait for it to finish."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := openStore(t, tc.sec)
			tm, _ := m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
			m = tm.(Model)
			if tc.setup != nil {
				tc.setup(&m)
			}
			m, _ = pressCmd(m, tc.key)
			assert.Contains(t, spaced(plainView(m)), tc.want)
		})
	}
}

// A query that fails while another mode or section is on screen has nowhere to
// draw its error.
func TestAQueryThatFailsOutOfSightSaysSo(t *testing.T) {
	m := openStore(t, secQuery)
	m.queryGen, m.queryPendingGen = 1, 1
	m.section = secStores
	tm, _ := m.Update(queryResultMsg{storeID: m.storeID, modelID: m.modelID, gen: 1, mode: "list-objects", err: errors.New("boom")})
	assert.Contains(t, spaced(plainView(tm.(Model))), "List objects failed. Queries shows why.")
}

// spaced is s with every run of blanks as one, for words a chip has wrapped.
func spaced(s string) string { return strings.Join(strings.Fields(s), " ") }

func TestAFailedQueryOfAnotherModeNamesItsTab(t *testing.T) {
	m := openStore(t, secQuery)
	m.queryGen, m.queryPendingGen = 1, 1
	tm, _ := m.Update(queryResultMsg{storeID: m.storeID, modelID: m.modelID, gen: 1, mode: "list-objects", err: errors.New("boom")})
	// The chip wraps the sentence in two.
	assert.Contains(t, plainView(tm.(Model)), "List objects failed. The list-objects")
	assert.Contains(t, plainView(tm.(Model)), "tab shows why.")
}
