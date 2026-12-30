package playground

import (
	"errors"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
)

// openModel has the open store answer with a model.
func openModel(t *testing.T, m Model, id string) Model {
	t.Helper()
	lm, err := modeltest.LoadModelBytes([]byte(reviewOld))
	require.NoError(t, err)
	m = feed(t, m, modelLoadedMsg{storeID: m.storeID, gen: m.modelGen, modelID: id, dsl: reviewOld, graph: fga.ParseModel(lm.SDK), latest: true})
	require.True(t, m.modelLoaded)
	return m
}

// The text of a write that failed after its store was left waits there.
func TestTheTextOfALateFailureWaitsInItsStore(t *testing.T) {
	m, origin := writingModel(t)
	sent, home := m.editor.Value(), m.storeID
	closed, _ := m.closeEditor(true)
	m = closed.(Model)
	_ = m.selectStore(openfga.Store{ID: "store-2", Name: "other"})
	refused := modelAppliedMsg{origin: origin, sent: sent, err: errors.New("refused by the server")}
	m = feed(t, m, refused)
	assert.Contains(t, toastWords(m), "Your text is kept: e opens it in that store.")

	// Another store's editor opens on its own model, and leaves the text waiting.
	m = openModel(t, panelOf(m, secModel), "model-9")
	m = press(t, m, "e")
	require.True(t, m.editorOpen, seen(m))
	assert.NotEqual(t, sent, m.editor.Value())
	closed, _ = m.closeEditor(true)
	m = closed.(Model)

	_ = m.selectStore(openfga.Store{ID: home, Name: "demo"})
	m = press(t, openModel(t, panelOf(m, secModel), "model-1"), "e")
	require.True(t, m.editorOpen, seen(m))
	assert.Equal(t, sent, m.editor.Value())
	assert.Contains(t, seen(m), "refused by the server")

	// Closed, it is gone, as the question before it says.
	closed, _ = m.closeEditor(true)
	m = press(t, closed.(Model), "e")
	assert.NotEqual(t, sent, m.editor.Value())
}

// Each store keeps its own text.
func TestAnotherStoresFailureLeavesTheKeptTextAlone(t *testing.T) {
	m, origin := writingModel(t)
	sent, home := m.editor.Value(), m.storeID
	closed, _ := m.closeEditor(true)
	m = closed.(Model)
	_ = m.selectStore(openfga.Store{ID: "store-2", Name: "other"})
	m = feed(t, m, modelAppliedMsg{origin: origin, sent: sent, err: errors.New("refused by the server")})
	m.editorSent, m.editorErr = "the text of store-2", "refused as well"
	m.keepUnapplied()

	for store, want := range map[string]string{home: sent, "store-2": "the text of store-2"} {
		_ = m.selectStore(openfga.Store{ID: store, Name: store})
		m = press(t, openModel(t, panelOf(m, secModel), "model-1"), "e")
		require.True(t, m.editorOpen, seen(m))
		assert.Equal(t, want, m.editor.Value())
		closed, _ := m.closeEditor(true)
		m = closed.(Model)
	}
}

func TestTheTextOfAFailedWriteOutlivesANewerVersion(t *testing.T) {
	for name, late := range map[string]bool{"before the answer": true, "after it": false} {
		t.Run(name, func(t *testing.T) {
			m, origin := writingModel(t)
			sent := m.editor.Value()
			closed, _ := m.closeEditor(true)
			m = panelOf(closed.(Model), secModel)
			refused := modelAppliedMsg{origin: origin, sent: sent, err: errors.New("refused by the server")}
			if !late {
				m = feed(t, m, refused)
			}
			m = openModel(t, m, "model-7")
			if late {
				m = feed(t, m, refused)
				assert.Contains(t, toastWords(m), "e opens your text again.")
			}
			m = press(t, m, "e")
			require.True(t, m.editorOpen, seen(m))
			assert.Equal(t, sent, m.editor.Value())
			assert.Contains(t, seen(m), "refused by the server")
		})
	}
}

// An optimizer write has no text of the person's.
func TestALateOptimizerFailureOffersNoText(t *testing.T) {
	m, origin := writingModel(t)
	_ = m.selectStore(openfga.Store{ID: "store-2", Name: "other"})
	m = feed(t, m, modelAppliedMsg{origin: origin, sent: "x", optimized: 2, err: errors.New("refused by the server")})
	assert.NotContains(t, toastWords(m), "Your text")
	assert.Empty(t, m.editorKept)
}

// The warning promises a quit only where the next ctrl+c quits.
func TestTheQuitWarningDoesNotPromiseWhatAQuestionFollows(t *testing.T) {
	m := editing(t, 141, 38, nil, nil)
	m.editor.SetValue(reviewOld + "    define editor: [user]\n")
	m.tupleMutating = true
	m, quit := pressQuits(t, m, "ctrl+c")
	require.False(t, quit)
	assert.Contains(t, toastText(m), "A write is still on its way.")
	assert.NotContains(t, toastText(m), "again quits")
	m, quit = pressQuits(t, m, "ctrl+c")
	require.False(t, quit)
	require.NotNil(t, m.confirm)
	_, quit = pressQuits(t, m, "ctrl+c")
	assert.True(t, quit)
}

// The form of a write that was left behind has no part in an undo.
func TestAnUndoIsNotTakenForAnEarlierForm(t *testing.T) {
	m := panelOf(playground(t, 141, 38), secTuples)
	k := ownerTuple("user:anne")
	m.tupleDraft, m.deletedTuple = []string{"user:bob", "owner", "document:1"}, &k
	nm, _ := m.undoDelete()
	m = nm.(Model)
	m = feed(t, m, tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), key: k})
	assert.Contains(t, toastText(m), "Tuple restored")
}

// Deleting an assertion over a connection that broke says it may have worked.
func TestAFailedAssertionDeleteSaysItMayHaveArrived(t *testing.T) {
	m := panelOf(playground(t, 141, 38), secAssertions)
	origin := m.mutationOrigin(m.storeID, m.assertModelID, m.assertionWriteGen)
	failed := feed(t, m, assertionsWrittenMsg{origin: origin, modelID: m.assertModelID, err: netErr("read")})
	assert.Contains(t, failed.formErr, maybeArrived)
	copied := feed(t, m, assertionsWrittenMsg{origin: origin, modelID: m.assertModelID, copying: true, err: netErr("read")})
	assert.Equal(t, copyFailedWords(netErr("read")), copied.formErr)
}

// Two servers may hold a store of one ID: the text of one is not offered in the
// other.
func TestTheKeptTextStaysWithItsProfile(t *testing.T) {
	for name, late := range map[string]bool{"answered before the switch": false, "answered after it": true} {
		t.Run(name, func(t *testing.T) {
			m, origin := writingModel(t)
			sent, home, store, address := m.editor.Value(), m.profile, m.storeID, m.apiURL
			closed, _ := m.closeEditor(true)
			m = closed.(Model)
			refused := modelAppliedMsg{origin: origin, sent: sent, err: errors.New("refused by the server")}
			to := func(profile, url string) {
				_ = m.activateResolved(config.Resolved{Profile: profile, APIURL: url, StoreID: store}, m.client, "switched")
				m = press(t, openModel(t, panelOf(m, secModel), "model-1"), "e")
				require.True(t, m.editorOpen, seen(m))
			}
			if !late {
				m = feed(t, m, refused)
			}
			to("production", "http://production")
			if late {
				closed, _ = m.closeEditor(true)
				m = feed(t, closed.(Model), refused)
				assert.Contains(t, toastWords(m), "Your text is kept: e opens it in that store.")
				m = press(t, m, "e")
			}
			assert.NotEqual(t, sent, m.editor.Value(), "another server's text")
			closed, _ = m.closeEditor(true)
			m = closed.(Model)

			to(home, address)
			assert.Equal(t, sent, m.editor.Value())
		})
	}
}
