package playground

import (
	"errors"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The write that is out copies what the dialog said when it was sent.
func TestAssertionsLandingUnderTheOptimizerWriteOfferNothing(t *testing.T) {
	t.Parallel()
	m := optWriting(t, false)
	list := m.assertions
	require.Contains(t, seen(m), "were not read")
	m, _ = send(t, m, key("y"))
	require.True(t, m.modelApplying)

	m = feed(t, m, assertionsLoadedMsg{gen: m.assertLoadGen, modelID: m.modelID, assertions: list})
	assert.NotContains(t, seen(m), "Copy 1 assertion", "the write copies none")

	// Sent again, it can.
	m = feed(t, m, modelAppliedMsg{
		origin: m.mutationOrigin(m.storeID, m.modelID, m.modelApplyGen), optimized: 1, err: errors.New("no"),
	})
	require.True(t, m.opt.dialog)
	assert.Contains(t, seen(m), "[x] Copy 1 assertion")
}

func TestAnAssertionSavedUnderTheReviewIsCopiedToo(t *testing.T) {
	t.Parallel()
	one := []openfga.Assertion{asks("viewer")}
	both := []openfga.Assertion{asks("viewer"), asks("owner")}
	out := func(t *testing.T) Model {
		m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, one)
		m.assertionsWriting = true
		m.assertionWriteGen++
		m, _ = save(t, m, reviewOld+"    define editor: [user]\n")
		require.NotNil(t, m.review)
		assert.NotContains(t, seen(m), "Copy 1 assertion", "the list is about to change")
		return m
	}
	t.Run("saved", func(t *testing.T) {
		m := out(t)
		m = feed(t, m, assertionsWrittenMsg{
			origin: m.mutationOrigin(m.storeID, "model-1", m.assertionWriteGen), modelID: "model-1", added: both,
		})
		assert.Contains(t, seen(m), "2 assertions are saved with the old version.")
		assert.Contains(t, seen(m), "[x] Copy 2 assertions")
	})
	t.Run("not saved", func(t *testing.T) {
		m := out(t)
		m = feed(t, m, assertionsWrittenMsg{
			origin: m.mutationOrigin(m.storeID, "model-1", m.assertionWriteGen), modelID: "model-1", err: errors.New("no"),
		})
		require.NotNil(t, m.review)
		assert.Equal(t, 1, m.review.fit)
		assert.True(t, m.review.copy)
	})
	t.Run("a list read before the save", func(t *testing.T) {
		m := out(t)
		m = feed(t, m, assertionsLoadedMsg{gen: m.assertLoadGen, modelID: "model-1", assertions: one})
		assert.False(t, m.review.assertionsRead)
	})
}

func TestTheReviewSaysThatTheOpenVersionChanged(t *testing.T) {
	m, log := olderEditing(t, 120, 36, reviewNewest, nil)
	m, _ = save(t, m, added)
	require.True(t, m.review.reading)
	asked := m.review.gen
	m.modelID, m.modelDSL = "model-9", reviewOld
	m = feed(t, m, newestModelMsg{gen: asked, id: "model-9", dsl: reviewOld})
	assert.Contains(t, seen(m), "The open version changed meanwhile")
	assert.NotContains(t, seen(m), "could not be read")
	assert.Empty(t, log.sent)
	assert.NotContains(t, seen(press(t, m, "r")), "changed meanwhile", "r looks again")
}
