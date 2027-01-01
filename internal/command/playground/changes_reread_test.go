package playground

import (
	"errors"
	"testing"
	"time"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoppingTheReReadOfChangesReadsThemOnTheNextVisit(t *testing.T) {
	m := rereadingChanges(t)
	require.True(t, m.sectionLoading(secChanges))
	m = press(t, m, "esc")
	require.False(t, m.sectionLoading(secChanges))
	assertReadOnTheNextVisit(t, m)
}

func TestAFailedReReadOfChangesReadsThemOnTheNextVisit(t *testing.T) {
	m := rereadingChanges(t)
	m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, err: errors.New("boom")})
	assertReadOnTheNextVisit(t, m)
}

// rereadingChanges is Changes with a row, being read again after a write.
func rereadingChanges(t *testing.T) Model {
	t.Helper()
	m := openStore(t, secChanges)
	m = sized(t, m, 150, 42)
	m.changesGen++
	m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, feed: changeFeed{changes: []openfga.TupleChange{{TupleKey: toastKey}}}})
	m.pendingLoads, m.loading = 0, false
	m = feed(t, m, tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), key: toastKey})
	m.loadSince[secChanges] = m.clock.Now().Add(-time.Hour)
	return m
}

func assertReadOnTheNextVisit(t *testing.T, m Model) {
	t.Helper()
	nm, _ := m.gotoSection(secTuples)
	nm, _ = nm.(Model).gotoSection(secChanges)
	assert.True(t, nm.(Model).sectionLoading(secChanges))
}

func TestAFailedReadOfChangesIsSaidWhileSomethingElseLoads(t *testing.T) {
	m := openStore(t, secChanges)
	m = sized(t, m, 150, 42)
	m.pendingLoads, m.loading = 0, false
	m.changes, m.changesLoaded = nil, false
	m.populateChanges()
	m.beginLoad() // something else
	m.beginLoad() // the changes
	m.changesGen++
	m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, err: errors.New("boom")})
	require.True(t, m.loading)
	assert.Contains(t, seen(m), "The changes could not be read")
}
