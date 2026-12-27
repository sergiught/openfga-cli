package playground

import (
	"io"
	"strings"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/config"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
)

// The rows of the store that was left are gone with it: the footer over a lost
// server offers nothing to do with them.
func TestASwitchToALostServerLeavesNoRowsBehind(t *testing.T) {
	for name, k := range map[string]string{"tuples": "4", "changes": "5", "assertions": "7"} {
		t.Run(name, func(t *testing.T) {
			m, a, _ := newTestSandbox(t)
			m = sized(t, m, 150, 42)
			m.selectStore(openfga.Store{ID: "s1", Name: "github"})
			m.modelID = "model-1"
			m = feed(t, m, tuplesLoadedMsg{storeID: "s1", gen: m.tuplesGen, tuples: []openfga.Tuple{{Key: toastKey}}})
			m.changesGen++
			m = feed(t, m, changesLoadedMsg{storeID: "s1", gen: m.changesGen, feed: changeFeed{changes: []openfga.TupleChange{{TupleKey: toastKey}}}})
			m = feed(t, m, assertionsLoadedMsg{storeID: "s1", modelID: "model-1", gen: m.assertLoadGen, assertions: []openfga.Assertion{{TupleKey: openfga.CheckRequestTupleKey{User: toastKey.User, Relation: toastKey.Relation, Object: toastKey.Object}}}})
			m.models = []openfga.AuthorizationModel{{ID: "model-1"}}
			m.populateModels()
			m.historyList.SetItems([]uilist.Item{{TitleText: "check"}})
			for _, l := range m.storeLists() {
				require.NotEmpty(t, l.Model.Items())
			}

			a.Config.Set("real", config.Profile{APIURL: "http://127.0.0.1:1"})
			require.NoError(t, a.Config.Save())
			m.switchProfile("real")
			m = feed(t, m, storesLoadedMsg{gen: m.storesGen, err: unreachable()})
			m = keyed(t, m, k)

			v := strings.Join(strings.Fields(seen(m)), " ")
			assert.Contains(t, v, "r tries again")
			for _, no := range []string{"open details", "/ filter"} {
				assert.NotContains(t, v, no)
			}
			for _, l := range m.storeLists() {
				assert.Empty(t, l.Model.Items())
			}
		})
	}
}

// undoneInChanges clicks Undo while Changes is open, and lets the write land.
func undoneInChanges(t *testing.T, changes []openfga.TupleChange) Model {
	t.Helper()
	m := openStore(t, secChanges)
	m = sized(t, m, 150, 42)
	m.changesGen++
	m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, feed: changeFeed{changes: changes}})
	m.offerUndo(toastKey, "tuple deleted")
	m = clickID(t, m, "do:undo-tuple")
	require.True(t, m.tupleMutating)
	return feed(t, m, tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), key: toastKey})
}

func TestAnUndoInChangesReadsThemAgain(t *testing.T) {
	change := func(user string) openfga.TupleChange {
		k := toastKey
		k.User = user
		return openfga.TupleChange{TupleKey: k}
	}
	t.Run("no rows", func(t *testing.T) {
		m := undoneInChanges(t, nil)
		require.Equal(t, m.changesGen, m.changesLoading, "not read again")
		assert.NotContains(t, seen(m), "No changes yet")
		assert.Contains(t, seen(m), "loading changes")

		m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, feed: changeFeed{changes: []openfga.TupleChange{change("user:zoe")}}})
		assert.Contains(t, seen(m), "user:zoe")
	})
	t.Run("the cursor stays on its row", func(t *testing.T) {
		m := openStore(t, secChanges)
		m = sized(t, m, 150, 42)
		m.changesGen++
		old := []openfga.TupleChange{change("user:bob"), change("user:cat")}
		m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, feed: changeFeed{changes: old}})
		m = press(t, m, "down")
		was, _ := m.selectedChange()
		m.offerUndo(toastKey, "tuple deleted")
		m = clickID(t, m, "do:undo-tuple")
		m = feed(t, m, tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), key: toastKey})
		assert.Contains(t, seen(m), "user:bob", "the rows stay while they are read")
		m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, feed: changeFeed{changes: append([]openfga.TupleChange{change("user:new")}, old...)}})
		now, _ := m.selectedChange()
		assert.Equal(t, was, now)
	})
	t.Run("the load fails", func(t *testing.T) {
		m := undoneInChanges(t, nil)
		// The tuples were asked for by the same write.
		m = feed(t, m, tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen})
		m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, err: io.ErrUnexpectedEOF})
		assert.NotContains(t, seen(m), "No changes yet")
		assert.Contains(t, seen(m), "The changes could not be read")
	})
}

func TestChangesNeverReadAreNotSaidToBeNone(t *testing.T) {
	m := openStore(t, secChanges)
	m = sized(t, m, 150, 42)
	m.changes, m.changesLoaded = nil, false
	assert.NotContains(t, seen(m), "No changes yet")
}

func TestAnUndoByKeyTakesWriteAnotherAway(t *testing.T) {
	m := inTuples(t)
	m.offerUndo(toastKey, "tuple deleted")
	m.offerAnother(toastKey, "tuple written")
	m = keyed(t, m, "u")
	require.True(t, m.tupleMutating)
	assert.NotContains(t, toastWords(m), "Write another")
}

func TestUndoLosesItsKeyWhenTuplesIsLeftDuringAChange(t *testing.T) {
	m := inTuples(t)
	m.offerUndo(toastKey, "tuple deleted")
	m.tupleMutating = true
	m = keyed(t, m, "esc", "5")
	assert.False(t, namesUndosKey(t, m))

	// The undo on its way has no toast to come back.
	m = inTuples(t)
	m.offerUndo(toastKey, "tuple deleted")
	m = keyed(t, m, "u", "esc", "5")
	assert.NotContains(t, toastWords(m), "Undo")
}

func TestUpperFirstOfNothing(t *testing.T) {
	assert.Empty(t, upperFirst(""))
}

func TestQuittingWhileAssertionsAreCopiedSaysSo(t *testing.T) {
	const notCopied = "The assertions may then not be copied."
	for _, copies := range []bool{true, false} {
		m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, []openfga.Assertion{{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: "owner", Object: "document:plan"}, Expectation: true}})
		m.client, _ = modelServer(t, reviewOld, "")
		m.editor.SetValue(reviewOld + "    define editor: [user]\n")
		nm, _ := m.writeModel(&applyReview{assertions: m.assertions, copy: copies})
		m = press(t, nm.(Model), "ctrl+c")
		require.NotNil(t, m.confirm)
		assert.Equal(t, copies, strings.Contains(flat(m), notCopied), flat(m))
	}
}

func TestAnApplyThatMayHaveArrivedIsSaidSoByTheEditorAndTheQuestion(t *testing.T) {
	const maybe = "The write may or may not have arrived."
	// The question stands over the write as it fails, or is asked after.
	for name, askFirst := range map[string]bool{"asked before": true, "asked after": false} {
		t.Run(name, func(t *testing.T) {
			m, origin := writingModel(t)
			if askFirst {
				m = press(t, m, "ctrl+c")
			}
			m = feed(t, m, modelAppliedMsg{origin: origin, err: io.ErrUnexpectedEOF})
			if !askFirst {
				assert.Contains(t, flat(m), maybe, "editor")
				m = press(t, m, "ctrl+c")
			}
			require.NotNil(t, m.confirm)
			assert.Contains(t, flat(m), maybe)
			assert.NotContains(t, flat(m), notApplied)
		})
	}
}
