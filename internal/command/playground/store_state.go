package playground

import (
	"context"
	"time"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
)

// storeState is all that belongs to the open store: what was read from it,
// what is being asked of it and written to it, and where the person is in its
// data. A field added here is forgotten with the store without more ado. A
// generation counter does not belong here: back at zero it would let a late
// answer pass for a new one.
type storeState struct {
	storeID   string
	storeName string
	// storeProfile is the profile the store was opened under.
	storeProfile  string
	modelID       string
	modelIsLatest bool // current model is the store's newest
	modelIsOlder  bool // the store named a newer one when it was loaded
	// modelFollows is whether the version on screen was the latest when it was
	// loaded, so a reload moves on to a newer one. A list read since then does
	// not change it: seeing a newer version is not choosing the old one.
	modelFollows bool
	// storeGone is set when somebody else deleted the open store, until another
	// is picked.
	storeGone         bool
	modelApplying     bool
	tupleMutating     bool
	assertionsWriting bool
	// pendingTupleSelect/pendingAssertionSelect hold the id of a row just written,
	// so the reload that follows re-selects it instead of jumping to the top.
	pendingTupleSelect     string
	pendingAssertionSelect string
	queryPendingGen        int
	// queryReq is the question out, querySince when it was sent and
	// queryPendingOne that it is a single request.
	queryReq        context.Context
	queryCancel     context.CancelFunc
	querySince      time.Time
	queryPendingOne bool
	assertReread    string // model whose assertions are read as it opens
	reviewedWrite   bool   // the model being written was looked at first

	// tupleDraft is what the user submitted in the Write Tuple form, and
	// tupleDraftSection the section they were in: a failed write reopens the
	// form with these, unless they have moved on.
	tupleDraft        []string
	tupleDraftSection section
	// reask is the denied check the Write Tuple form was opened from.
	reask *queryResultMsg
	// assertOf is the check the assertion form was opened from, nil for the
	// form of Assertions.
	assertOf *queryResultMsg
	// saveSent is what that form sent, kept until it is saved.
	saveSent *saveDraft
	// lastWritten is the tuple last written from the form, to start the next
	// one from.
	lastWritten *openfga.TupleKey
	// offerAgain is whether the status row names the key for it: from the write
	// until the next delete or change of section.
	offerAgain bool

	// assertDraft is the same for the assertion form, and assertDraftOf the
	// assertion it was editing, nil for a new one.
	assertDraft      []string
	assertDraftOf    *openfga.Assertion
	assertDraftAsNew bool

	// As storesLoaded, for what is read from the open store.
	tuplesLoaded, changesLoaded, assertionsLoaded, modelLoaded bool
	// changesCount is the sidebar's count of a log that a write has made old,
	// until it is read again; changesCounted is whether there is one.
	changesCount   int
	changesCounted bool

	tuples       []openfga.Tuple
	tuplesCapped bool         // more tuples exist than are shown (hit the display cap)
	tupleFilters tupleFilters // server-side /read filter; see the type
	models       []openfga.AuthorizationModel
	modelPicking bool
	modelsCapped bool // the picker lists only the newest modelsDisplayCap
	// modelBefore is the version under the last listed one of a capped list.
	modelBefore *openfga.AuthorizationModel
	// versionDiffs is what each listed version changed, once asked.
	versionDiffs map[string]versionDiff
	graph        fga.Graph
	// graphSel is the selected diagram card's type ("" when nothing is
	// selected, i.e. a small model with no relations); graphExpanded lists the
	// cards showing their relation detail; graphBounds are the cards of the last
	// diagram render.
	graphSel      string
	graphExpanded map[string]bool
	graphBounds   []fga.CardBounds
	// graphHeader is the active view's legend, split off the render and
	// pinned above the graph viewport so scrolling never hides it.
	graphHeader string
	// graphDetailRows is the height of the definition under the diagram, 0
	// with none; graphDetailTop is its first line in view, and graphDetailOf
	// the type that was scrolled.
	graphDetailRows, graphDetailTop int
	// graphTop is the pane row the diagram starts on while graphHeld, which is
	// from a card opening or closing until the next model or window size.
	graphTop      int
	graphHeld     bool
	graphDetailOf string
	// graphStale says the model on hand is not laid out yet: that waits for the
	// Model section to show it. graphLaying is the layout under way off the
	// loop, zero for none.
	graphStale  bool
	graphLaying layoutKey
	// graphWant is what a large model should look like while its old layout is
	// still drawn; nil when the picture is the right one.
	graphWant *fga.DiagramOptions
	// graphAwaited says a layout of the graph on show is wanted. graphReveal is
	// where the person was when E asked for one, so that the selected card is
	// shown when that lands.
	graphReveal  graphPlace
	graphAwaited bool
	// graphWidened is the same for an opened card, whose whole width is shown
	// when its layout lands.
	graphWidened graphPlace
	// graphFocusEdges draws only the selected card's edges; large models
	// start with it on, `a` toggles it.
	graphFocusEdges bool
	changesKind     feedKind // how the loaded changes relate to the whole history
	// changesStale is set after a tuple mutation invalidates the changes data
	// so onEnterSection's lazy load re-fires next time the tab is opened, even
	// when len(changes) == 0 would otherwise be ambiguous (never loaded vs.
	// loaded-and-genuinely-empty).
	changesStale bool
	// changesLoading is the generation of the changes search in flight, 0 for
	// none: bumping changesGen leaves it behind. changesCtx is that search's
	// own context, so replacing it stops it spending requests.
	changesLoading int
	changesCtx     context.Context
	changesCancel  context.CancelFunc
	// objects caches the tuples read on each object of the open store.
	// objectFor is the object on screen, and objectGen tells its pause and load
	// from older ones.
	objects       map[string]*objectTuples
	objectFor     string
	objectCancel  context.CancelFunc
	changes       []openfga.TupleChange
	assertions    []openfga.Assertion
	assertResults []assertResult
	assertSummary string
	assertModelID string
	// prevSet is what the model version before the one in prevKey asserts.
	prevKey string
	prevSet []openfga.Assertion
	// prevNoneFit is that this version's model takes none of prevSet.
	prevNoneFit bool
	// assertOrder is the assertion set as last written. The server hands the set
	// back in its own order; the list keeps this one, so a new assertion stays at
	// the end where it was added.
	assertOrder []openfga.Assertion
	// assertOrderNext is the set an in-flight write carries; it becomes assertOrder
	// only once the write succeeds, so a failed write leaves the order alone.
	assertOrderNext []openfga.Assertion
	hasResult       bool
	// unasked are the parts of the question changed since they were last
	// asked, or whose last run was refused or failed.
	unasked questionParts
	// modeKept holds each query mode's last result while another mode is shown,
	// indexed like queryModes; result and hasResult are the current mode's.
	modeKept [4]keptResult
	// answersDropped says a tuple change took the answers away, until the next
	// one lands.
	answersDropped bool
	// qmem remembers the query form's values by field label across mode
	// switches, so a value whose label the intermediate mode lacks survives.
	qmem    map[string]string
	result  queryResultMsg
	history []histEntry // rerunnable results, newest first, capped at 5
	resTree *fga.ResNode
	showRes bool
	// resFromAssert marks a tree opened by Assertions `w`; closing it returns
	// to Assertions (the row selection is untouched). assertExplain lets the
	// matching assertOneMsg write m.result, which an inline run never does.
	resFromAssert bool
	// resTyped says the tree was asked for from a query field, so closing it
	// goes back to typing.
	resTyped bool
	// tryAt is the offered question picked with up and down, from 1; 0 is none.
	tryAt int
	// checkedFrom is the section whose c asked the question, so esc goes back to
	// it, and secProfiles, which has no such c, with none.
	checkedFrom section
	// queryBack is set while API Logs shows the request of an answer.
	queryBack      *queryBack
	walk           *walkBack // the list the check on screen was asked from, if it was
	assertExplain  bool
	resCut         bool   // not every branch of resTree was checked
	resFocus       [2]int // columns of the tree's box that shows why, 0 0 for none
	historyPicking bool
	// historyShown is what the open picker's rows were built from. pushHistory
	// prepends, so a result landing while the picker is open renumbers m.history
	// under rows the user is already reading; rerunning against this snapshot
	// keeps "the row I picked" and "the query that ran" the same thing.
	historyShown []histEntry
	modelDSL     string // DSL of the currently-loaded model, for edit pre-fill
	// Assertions: the run whose answer is awaited, 0 with none, and the row it
	// is for, -1 for all of them.
	assertRunGen, assertRunIdx int
	// Tuples: the last deleted tuple, for u to write back; where each loaded
	// tuple is; and what the table's columns and ages were built from.
	deletedTuple *openfga.TupleKey
	// undoSaid and undoUntil are the words of its toast and when it ends.
	undoSaid        string
	undoUntil       time.Time
	tupleIndex      map[string]int
	tupleNameWidths [3]int
	tuplesDrawn     time.Time
	// Tuple Queries: the first of the recent questions in view.
	recentTop int
}

// replaceStoreState forgets all that belongs to the store that was open, and
// takes storeID, "" for none, for the open one. What still runs for the old one
// is called off; its generations stay, so that a late answer is dropped.
func (m *Model) replaceStoreState(storeID, storeName, modelID string) {
	m.cancelChangesLoad()
	m.queryStop()
	m.dropObjectTuples()
	var asked *queryResultMsg
	if m.formKind == formWriteAssertion {
		asked = m.assertOf // the open form keeps its title and words
	}
	m.storeState = storeState{storeID: storeID, storeName: storeName, modelID: modelID, storeProfile: m.profile, assertOf: asked}
	m.setResult(queryResultMsg{}) // no layout of the old answer is used again
	// A "/" find belongs to the rows it was typed against. One still being
	// typed stays, so that the next letters don't act as commands.
	for _, l := range m.storeLists() {
		if !l.SettingFilter() {
			l.ResetFilter()
		}
		// The rows too: the footer offers what a list holds.
		l.SetItems(nil)
	}
}

// storeLists are the lists of what belongs to the open store.
func (m *Model) storeLists() []*uilist.List {
	return []*uilist.List{m.tuplesList, m.changesList, m.assertionsList, m.modelsList, m.historyList}
}
