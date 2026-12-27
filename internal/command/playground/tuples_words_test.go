package playground

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// "Also on" grows when its rows arrive; what is known already stands above it
// and does not move.
func TestWrittenStandsAboveTheOtherTuples(t *testing.T) {
	m := tuplesModel(t, &objectStub{}, 150, 45, tupleOn("user:anne", "document:roadmap"))
	m.tuples[0].Timestamp = time.Now().Add(-time.Hour)
	body := detailText(m)
	written, others := strings.Index(body, "Written "), strings.Index(body, objectHeading)
	require.GreaterOrEqual(t, written, 0, body)
	assert.Less(t, written, others, body)
}

func TestChangesSaysItsOrder(t *testing.T) {
	for _, w := range []int{141, 80} {
		m := sectionOf(twoRowsEach(t, w), secChanges)
		assert.Contains(t, paneRows(m)[0], "newest first", "width %d", w)
	}
}

// Names too long for the list give way together, and the last one stops short
// of the panel beside it.
func TestLongChangeNamesBothGiveWayAndLeaveACellFree(t *testing.T) {
	key := openfga.TupleKey{
		User:     "organization:openfga-engineering-platform#member",
		Relation: "member",
		Object:   "repository:openfga/language-and-editor-tools",
	}
	for _, size := range [][2]int{{141, 38}, {150, 45}} {
		m := sizedModel(t, size[0], size[1])
		m.section, m.focus = secChanges, shell.FocusPanel
		m = feed(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, feed: changeFeed{changes: []openfga.TupleChange{
			{TupleKey: key, Operation: "TUPLE_OPERATION_WRITE", Timestamp: time.Now()},
		}}})
		m = sized(t, m, size[0], size[1])
		bx, _ := m.sh.MainBodyOrigin()
		lw, _ := m.sh.ListSize()
		row := ansi.Cut(screenLine(seen(m), "organ"), bx, bx+lw)
		fields := strings.Fields(row)
		require.GreaterOrEqual(t, len(fields), 4, "size %v: %q", size, row)
		user, object := fields[len(fields)-3], fields[len(fields)-1]
		assert.Contains(t, user, "…", "size %v: %q", size, row)
		assert.Contains(t, object, "…", "size %v: %q", size, row)
		assert.True(t, strings.HasSuffix(row, " "), "size %v: no free cell in %q", size, row)
	}
}

func TestFIsTheServerFilterWhateverIsLoaded(t *testing.T) {
	for _, size := range [][2]int{{141, 38}, {80, 24}} {
		m := sized(t, tuplesModel(t, &objectStub{}, size[0], size[1], someTuples()...), size[0], size[1])
		m.tuplesCapped = true
		screen := seen(m)
		assert.Contains(t, screen, "f server filter", "size %v\n%s", size, screen)
		assert.NotContains(t, screen, "narrow", "size %v", size)
	}
}

// A tuple that only a "but not" reads is not without effect: it says what it
// takes away.
func TestATupleThatExcludesSaysWhatItTakesAway(t *testing.T) {
	g := dslGraph(t, `type document
  relations
    define banned: [user]
    define editor: [user]
    define owner: [user]
    define viewer: (editor but not banned) or owner
    define public_viewer: [user:*] but not banned
`)
	for _, w := range []int{150, 110} {
		banned := tupleOn("user:anne", "document:roadmap")
		banned.Key.Relation = "banned"
		m := tuplesModel(t, &objectStub{}, w, 45, banned)
		m.graph = *g
		said := strings.Join(strings.Fields(detailText(m)), " ")
		assert.Contains(t, said, "banned here takes away public_viewer.", "width %d", w)
		assert.Contains(t, said, "banned here can take away viewer.", "width %d", w)

		banned.Key.Relation = "editor"
		m = tuplesModel(t, &objectStub{}, w, 45, banned)
		m.graph = *g
		assert.NotContains(t, detailText(m), "takes away", "width %d", w)
	}
}
