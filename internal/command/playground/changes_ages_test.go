package playground

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// The list and the panel beside it give one age for one change, however long
// ago its rows were first drawn.
func TestAChangeHasOneAgeOnScreen(t *testing.T) {
	for _, c := range []struct {
		drawnAt, later time.Duration
		want           string
	}{
		{0, 59 * time.Second, "just now"},
		{0, 61 * time.Second, "1m ago"},
		{30 * time.Second, 40 * time.Second, "1m ago"},
		{59*time.Minute + 30*time.Second, 31 * time.Second, "1h ago"},
	} {
		at := time.Now()
		now := at.Add(c.drawnAt)
		m := playground(t, 150, 45)
		m.clock.SetNow(func() time.Time { return now })
		m.section, m.focus = secChanges, shell.FocusPanel
		m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, feed: changeFeed{changes: []openfga.TupleChange{
			{TupleKey: toastKey, Operation: "TUPLE_OPERATION_WRITE", Timestamp: at},
		}}})
		now = now.Add(c.later)
		m = feed(t, m, changeAgesDueMsg{})
		ages := 0
		for _, age := range []string{"just now", "1m ago", "59m ago", "1h ago"} {
			n := strings.Count(seen(m), age)
			if age == c.want {
				ages = n
				continue
			}
			assert.Zero(t, n, "%v after %v: %q\n%s", c.later, c.drawnAt, age, seen(m))
		}
		assert.Equal(t, 2, ages, "%v after %v: the row and the panel say %q\n%s", c.later, c.drawnAt, c.want, seen(m))
	}
}

// Nobody has to press a key for an age to move on.
func TestAnAgeMovesOnByItself(t *testing.T) {
	m := playground(t, 150, 45)
	m.section = secChanges
	now := time.Now()
	m.clock.SetNow(func() time.Time { return now })
	m.changes, m.changesLoaded = []openfga.TupleChange{{TupleKey: toastKey, Timestamp: now.Add(-59900 * time.Millisecond)}}, true
	m.populateChanges()
	m.changeAgesTicking = false
	cmd := m.syncChangeAges()
	require.NotNil(t, cmd)
	due := make(chan tea.Msg, 1)
	go func() { due <- cmd() }()
	select {
	case msg := <-due:
		assert.IsType(t, changeAgesDueMsg{}, msg)
	case <-time.After(5 * time.Second):
		t.Fatal("the screen is not redrawn when the age changes")
	}
}

func TestAgesKeepTheTupleUnderTheCursorInAFilteredList(t *testing.T) {
	m := playground(t, 150, 30)
	m.section, m.focus = secTuples, shell.FocusPanel
	now := time.Now()
	m.clock.SetNow(func() time.Time { return now })
	m.tuples = nil
	for i := range 100 {
		tu := tupleOn("user:u"+strconv.Itoa(i), "document:a")
		tu.Timestamp = now
		m.tuples = append(m.tuples, tu)
	}
	m.populateTuples()
	m.tuplesList.Model.SetFilterText("document")
	m.tuplesList.Model.Select(70)
	now = now.Add(time.Minute)
	m = feed(t, m, changeAgesDueMsg{})
	assert.Equal(t, 70, m.tuplesList.Model.Index())
}

// wroteTuple is Tuples right after a tuple was written from the form.
func wroteTuple(t *testing.T, w, h int) Model {
	t.Helper()
	m := playground(t, w, h)
	m = keyed(t, m, "4")
	m.tupleDraft = []string{toastKey.User, toastKey.Relation, toastKey.Object, "", ""}
	return feed(t, m, tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), key: toastKey})
}

const anotherHint = "A another like it"

func TestTheFooterOffersAnotherAfterAWrite(t *testing.T) {
	for _, size := range [][2]int{{141, 38}, {80, 24}} {
		m := wroteTuple(t, size[0], size[1])
		// The toast takes most of a narrow row while it is up.
		m.toasts.Drop(anotherToast)
		assert.Contains(t, seen(m), anotherHint, "%v", size)

		assert.NotContains(t, seen(keyed(t, m, "5")), anotherHint, "another section")
		assert.NotContains(t, seen(keyed(t, m, "5", "4")), anotherHint, "back again")

		gone := feed(t, m, tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), key: toastKey, deleted: true})
		assert.NotContains(t, seen(gone), anotherHint, "after a delete")
		// The key still works, from help and the palette.
		assert.Equal(t, formWriteTuple, keyed(t, keyed(t, m, "5", "4"), "A").formKind)
	}
}

// The first enter on a filled form moves on: what it would skip is a limit.
func TestEnterOnTheUserOfAnotherDoesNotWrite(t *testing.T) {
	m := keyed(t, wroteTuple(t, 141, 38), "A", "u", "enter")
	assert.Equal(t, formWriteTuple, m.formKind)
	assert.False(t, m.tupleMutating)
}

func changesBadge(m Model) string {
	n, _ := navBadge(m.sidebarNav(), "Changes")
	return n
}

func TestTheChangesCountStaysAfterAWrite(t *testing.T) {
	m := inTuples(t)
	require.Equal(t, "1", changesBadge(m))
	write := func(m Model, err error) Model {
		return feed(t, m, tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), key: toastKey, err: err})
	}
	m = write(m, nil)
	assert.Equal(t, "2", changesBadge(m))
	m = write(m, nil)
	assert.Equal(t, "3", changesBadge(m))

	// While it is being read again, and when that read fails, it is still there.
	m = keyed(t, m, "5")
	assert.Equal(t, "3", changesBadge(m))
	m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, err: errors.New("boom")})
	assert.Equal(t, "3", changesBadge(m))

	// A write on screen raises it too, and what is read replaces it.
	m = write(m, nil)
	assert.Equal(t, "4", changesBadge(m))
	m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, feed: changeFeed{changes: []openfga.TupleChange{{TupleKey: toastKey}}}})
	assert.Equal(t, "1", changesBadge(m))
}

func TestARefusedWriteDoesNotRaiseTheChangesCount(t *testing.T) {
	m := inTuples(t)
	m = feed(t, m, tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), key: toastKey, deleted: true,
		err: errors.New("cannot delete a tuple which does not exist")})
	assert.Equal(t, "1", changesBadge(m))
}

func TestACappedChangesCountStaysCapped(t *testing.T) {
	m := inTuples(t)
	m.changesKind = feedLatest
	m = feed(t, m, tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), key: toastKey})
	assert.Equal(t, "200+", changesBadge(m))
}
