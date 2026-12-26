package playground

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/oklog/ulid/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/appearance"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/dsl"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
	"github.com/sergiught/openfga-cli/internal/version"
)

const modelTemplate = "model\n  schema 1.1\n\ntype user\n\ntype document\n  relations\n    define owner: [user]\n    define viewer: [user] or owner\n"

// ephemeralProfileName labels the synthetic profile a seeded `--playground` run
// is shown under, so the user can tell at a glance they're looking at throwaway
// seeded data rather than one of their real, saved profiles.
const ephemeralProfileName = "model-test (seeded)"

// sandboxProfileName labels the synthetic profile of an `ofga playground`
// sandbox session.
const sandboxProfileName = "playground"

type section int

const (
	secProfiles section = iota
	secStores
	secModel
	secTuples
	secChanges
	secQuery
	secAssertions
	secTestResults
	secAPILogs
)

var sectionNames = []string{"Profiles", "Stores", "Model", "Tuples", "Changes", "Tuple Queries", "Assertions", "Tests", "API Logs"}

// sectionSubtitles is the faint line after each section's title, in sectionNames order.
var sectionSubtitles = []string{
	"servers and their credentials",
	"isolated sets of models and tuples",
	"the types and relations that define access",
	"who has which relation to what",
	"history of tuple writes and deletes",
	"ask who can access what",
	"checks with an expected answer",
	"model test files in this workspace",
	"requests this session sent to the server",
}

// formKind identifies a full-panel form takeover.
type formKind int

const (
	formNone formKind = iota
	formCreateStore
	formWriteTuple
	formWriteAssertion
	formAddProfile
	formEditProfile
	formTupleFilter
)

var queryModes = []string{"check", "list-objects", "list-users", "list-relations"}

// queryModeIndex returns the index of mode within queryModes, defaulting to 0
// ("check") if mode isn't recognized.
func queryModeIndex(mode string) int {
	for i, m := range queryModes {
		if m == mode {
			return i
		}
	}
	return 0
}

// queryFieldCount returns how many input fields a query mode's form carries.
// list-relations takes only User and Object — the relations it tests are
// derived from the model — while the other modes take three.
func queryFieldCount(mode string) int {
	if mode == "list-relations" {
		return 2
	}
	return 3
}

// histEntry is one rerunnable query-history record. Model.history holds up
// to 5, newest first (see pushHistory).
type histEntry struct {
	mode  string
	vals  [3]string
	ok    bool
	found int // how many a list query found, or foundPublic
	ms    int64
	qctx  queryCtx // ABAC context + contextual tuples the query ran with, so rerun applies them
	stale bool     // the tuples changed since: the answer's mark is drawn grey
}

// foundPublic stands for the count of a list-users answer that includes
// "<type>:*": everyone of the type, so there is nothing to count.
const foundPublic = -1

// foundIn is how many a list query's answer found, or foundPublic. A check
// finds nothing to count.
func foundIn(msg queryResultMsg) int {
	if msg.mode == "check" {
		return 0
	}
	if slices.ContainsFunc(msg.lines, func(l string) bool { return strings.HasSuffix(l, ":*") }) {
		return foundPublic
	}
	return len(msg.lines)
}

// answerWords says what a list mode's query found: "3 objects", "no users",
// "public access".
func answerWords(mode string, found int) string {
	noun := strings.TrimSuffix(strings.TrimPrefix(mode, "list-"), "s")
	switch found {
	case foundPublic:
		return "public access"
	case 0:
		return "no " + noun + "s"
	}
	return plural(found, noun)
}

// mark is the entry's answer at a glance: ✓ or ✗ for a check, and for a list
// how many it found, or * for public access.
func (h histEntry) mark() string {
	text, c := strconv.Itoa(h.found), style.Green
	switch {
	case h.mode == "check" && h.ok:
		text = icons.I().Check
	case h.mode == "check":
		text, c = icons.I().Cross, style.Red
	case h.found == foundPublic:
		text = "*"
	case h.found == 0:
		c = style.Red
	}
	st := lipgloss.NewStyle().Foreground(c)
	if h.stale {
		// Faint as well as grey: the mono theme has no colour to lose.
		st = st.Foreground(style.Faintc).Faint(true)
	}
	return st.Render(text)
}

// keptResult is a query mode's last result, parked while another mode shows.
type keptResult struct {
	res queryResultMsg
	has bool
	// tree is a resolution tree that landed while another mode was shown; it
	// opens when its mode comes back.
	tree *fga.ResNode
	cut  bool // tree's: not every branch was checked
}

// resetKeptResults forgets every mode's result, for a store or model change.
func (m *Model) resetKeptResults() {
	m.modeKept = [4]keptResult{}
	m.qmem = nil
}

// forgetAnswers clears what queries and assertion runs answered, leaving the
// questions.
func (m *Model) forgetAnswers() {
	m.hasResult = false
	m.setResult(queryResultMsg{})
	m.modeKept = [4]keptResult{}
	m.showRes = false
	m.resFromAssert = false
	m.resTree, m.resCut = nil, false
	m.assertResults = nil
	m.assertSummary = ""
}

// dropAnswers forgets the answers a tuple change may have made wrong, those
// still in flight included. Nothing is asked again by itself: that costs
// requests.
func (m *Model) dropAnswers() {
	// Why nothing was sent does not depend on the tuples.
	refusal, refused := m.result, m.hasResult && m.result.mode == ""
	had := m.queryPendingGen != 0 || m.hasResult && !refused
	for _, k := range m.modeKept {
		had = had || k.has && k.res.mode != ""
	}
	m.cancelPath()
	m.cancelWhy()
	m.forgetAnswers()
	if refused {
		m.setResult(refusal)
		m.hasResult = true
	}
	m.queryGen++
	m.queryPendingGen = 0
	m.assertGen++
	m.assertExplain = false
	for i := range m.history {
		m.history[i].stale = true
	}
	m.answersDropped = m.answersDropped || had
	// Not the tests' toast: model tests run on their own files.
	m.toasts.Drop("assertions-result")
	m.populateAssertions()
	m.resize()
}

// confirmAction is a destructive action awaiting confirmation in a modal. The
// question reads "<action> <subject>?", with subject highlighted so it's clear
// exactly what is affected; detail is an optional faint note below it. run
// performs the action when confirmed and may mutate the model and return a cmd.
type confirmAction struct {
	title   string // the question
	action  string // what a yes does: its first word is the button
	subject string // what it is done to, and "" when the title says it all
	styled  string // subject in its own colours
	detail  string // what follows from it
	require string
	input   string
	run     func(m *Model) tea.Cmd
	// scroll is how far the dialog is scrolled when it is taller than its
	// box; scrolled is whether the user has scrolled it, which ends a typed-ID
	// confirm's opening on its prompt.
	scroll   int
	scrolled bool
	typed    bool   // something was typed or erased, so the input stays in view
	ofStore  string // the store whose data it is about, and "" for any other
}

// verb is the button that says yes.
func (c *confirmAction) verb() string {
	verb, _, _ := strings.Cut(c.action, " ")
	return verb
}

// Model is the task-pilot-style playground model.
type Model struct {
	cli    *cli.CLI
	client *openfga.Client
	ctx    context.Context
	// reqCtx is derived from ctx and passed to every generation-tracked async
	// read (loads, queries, resolution, assertion runs — mutations keep using
	// ctx directly, see renewReqCtx). It is renewed — cancelling the previous
	// one — whenever a whole batch of in-flight work is superseded (a store
	// or model switch, or a reconnect), so a request the generation protocol
	// has already decided to drop also stops running instead of consuming
	// API budget and holding its spinner slot until it finishes on its own.
	// Being a child of ctx, it is also cancelled for free on program
	// shutdown, so nothing needs separate teardown wiring.
	reqCtx    context.Context
	reqCancel context.CancelFunc

	recorder      *apilog.Recorder
	apiLogSel     int      // selection index into Snapshot, 0 = newest (top)
	apiLogSeen    []uint64 // the listed requests, newest first, when apiLogSel was last brought up to date
	apiLogDrawn   *apiLogFrame
	apiLogListed  *apiLogListed
	apiLogHScroll int  // horizontal scroll offset for the selected row's URL
	apiLogTab     int  // active detail sub-section (index into apiLogTabs)
	apiLogPretty  bool // pretty-print JSON bodies in the detail pane

	width, height int
	ready         bool

	// clock drives every animation: the launch entrance ("entrance" spring
	// 1→0, which slides the sidebar in and ghosts the main pane), the ambient
	// connected-dot "breathe" loop, and the graph scroll ("graph" spring). A pointer, so Model copies share it.
	clock *motion.Clock

	// lastInput is when the user last pressed a key, used the mouse or resized
	// the window; ambientPaused is set once ambientIdle passes without input
	// (see pauseAmbient/noteInput).
	lastInput     time.Time
	ambientPaused bool

	storeID       string
	storeName     string
	modelID       string
	modelIsLatest bool // current model is the store's newest
	modelIsOlder  bool // the store named a newer one when it was loaded
	// modelFollows is whether the version on screen was the latest when it was
	// loaded, so a reload moves on to a newer one. A list read since then does
	// not change it: seeing a newer version is not choosing the old one.
	modelFollows   bool
	modelReloadGen int // the modelGen of the last reload asked for
	profile        string
	apiURL         string

	section    section
	focus      shell.Focus  // FocusSidebar (tab selection) or FocusPanel (right pane)
	overFocus  shell.Focus  // the focus a sidebar lying over the content took
	compact    bool         // the side panel is hidden and rows are dense (session-only)
	detailFull bool         // narrow windows: the side panel is over the list (esc returns)
	panelFocus bool         // wide windows: the keys are in the side panel
	panelOff   int          // rows the side panel is scrolled by
	panelFor   string       // what the side panel was last about
	drawn      *shell.Panel // the panel of the frame being drawn
	sh         *shell.Shell
	version    string
	server     string // the embedded OpenFGA server's version

	spinner spinner.Model
	loading bool
	// pendingLoads counts in-flight background loads (stores, model, tuples,
	// changes, assertions, model list, resolution tree, assertion runs,
	// queries). loading mirrors "pendingLoads > 0" and is only ever changed via
	// beginLoad/endLoad, so several loads started together (e.g. Init's startup
	// batch, or selecting a store, which kicks off model+tuples+changes+
	// assertions at once) all have to land before the spinner stops — one of
	// them landing first can no longer stop it prematurely.
	pendingLoads int
	// modelGen, queryGen, resGen and assertGen are bumped whenever a request of
	// that kind is (re)dispatched. Each carries its generation on the message it
	// eventually produces, so a response from a superseded request — e.g. two
	// quick picks in the model switcher, or a query rerun before the first
	// finished — is detected and dropped instead of clobbering newer state.
	// newModel seeds these at 1 (see staleGen: 0 is reserved to mean "untagged,
	// always current" for tests/messages built without a generation).
	modelGen  int
	queryGen  int
	resGen    int
	assertGen int
	// storesGen is bumped both on reconnect (a profile switch or an edit to the
	// active profile's connection, both funneled through activateResolved) and on
	// every other stores-list dispatch (manual reload, and the refresh after
	// creating/deleting a store). It is stamped on the stores list load:
	// unlike every other load, that one has no store id of its own to check
	// staleness against, so it needs its own generation for both purposes —
	// a stores list from a connection that's since been replaced could
	// otherwise repopulate the list from the wrong server (or even auto-select
	// a store id that doesn't exist on the new one — see the storeID == ""
	// branch of storesLoadedMsg), and two same-connection refreshes (e.g. a
	// manual "r" racing the refresh a create/delete already triggers) could
	// otherwise land out of order and let the older one win.
	storesGen int
	// connGen changes whenever the resolved client/profile connection changes.
	// Every mutation captures it so an old server's completion cannot mutate
	// or persist state after a reconnect, even when store/model IDs match.
	connGen int
	// modelsGen is bumped each time the model-switcher's list is (re)loaded,
	// i.e. every time it's opened. Kept separate from modelGen: picking a model
	// bumps modelGen but must not invalidate an in-flight list request (and
	// vice versa) — they are independent requests that just happen to both
	// concern models.
	modelsGen int
	// tuplesGen and changesGen are bumped whenever their respective loads are
	// re-dispatched against the same store (a manual reload, the reload a
	// tuple write triggers, a reconnect, or the lazy first-entry load racing a
	// manual reload before it lands), so an older response landing late can't
	// clobber a newer one that already applied.
	tuplesGen  int
	changesGen int
	// assertLoadGen is bumped whenever the assertions list itself is
	// (re)loaded. Kept separate from assertGen (running the loaded assertions)
	// and resGen (a check's resolution tree): those are independent requests
	// against an already-loaded set, not reloads of the set itself.
	assertLoadGen int
	// spinnerRunning tracks whether the spinner tick loop is active, so it can
	// be stopped when idle and restarted on the next load instead of ticking
	// forever.
	spinnerRunning bool
	status         string
	mutationStatus string
	// storeGone is set when somebody else deleted the open store, until another
	// is picked.
	storeGone bool
	// deletedOpen is set when the open store was deleted here, until the list
	// says which one is open instead.
	deletedOpen bool
	// bootNotice, when set, is surfaced as an info toast once on startup (e.g. a
	// malformed pinned model id was dropped). Delivered via bootNoticeMsg because
	// Init's receiver mutations are discarded.
	bootNotice string
	// glyphHint asks Init to advertise ctrl+g once on startup. See
	// needsGlyphHint for when that is warranted.
	glyphHint bool
	// firstRun asks Init for the one-time "how to get around" hint: the config
	// file did not exist before this launch, or this is a sandbox session.
	firstRun bool
	// hintDue is set until the sandbox's hint has been shown, and hintNotice
	// is what it says first.
	hintDue    bool
	hintNotice string

	storeCreating     bool
	storeDeleting     bool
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
	queryReq         context.Context
	queryCancel      context.CancelFunc
	querySince       time.Time
	queryPendingOne  bool
	storeCreateGen   int
	storeDeleteGen   int
	modelApplyGen    int
	review           *applyReview // shown before a write, nil with none
	assertReread     string       // model whose assertions are read as it opens
	reviewedWrite    bool         // the model being written was looked at first
	tupleMutationGen int
	// tupleDraft is what the user submitted in the Write Tuple form, and
	// tupleDraftSection the section they were in: a failed write reopens the
	// form with these, unless they have moved on.
	tupleDraft        []string
	tupleDraftSection section
	// reask is the denied check the Write Tuple form was opened from.
	reask *queryResultMsg
	// lastWritten is the tuple last written from the form, to start the next
	// one from.
	lastWritten *openfga.TupleKey
	// The same for the create-store form.
	storeDraft        []string
	storeDraftSection section
	// assertDraft is the same for the assertion form, and assertDraftOf the
	// assertion it was editing, nil for a new one.
	assertDraft       []string
	assertDraftOf     *openfga.Assertion
	assertDraftAsNew  bool
	assertionWriteGen int

	toasts toast.Model

	// connLost flips the footer to a solid "connection lost" dot when the last
	// command failed with a network-level error.
	connLost bool
	// answer is how the server last answered; see heard.
	answer serverAnswer
	// rateLimitedUntil is when the SDK tries again after the API server's 429,
	// zero while it is not limiting us. apiSeen is how many captured attempts
	// have been read for it.
	rateLimitedUntil time.Time
	rateTicking      bool
	apiSeen          int
	// loadingGen is the generation of each section's load in flight, 0 for none,
	// so that r does not start a second one. assertAsked is the model that
	// Assertions load asked for. Changes has changesLoading instead.
	loadingGen  [secAPILogs + 1]int
	assertAsked string
	// loadErr is why each section's last load failed, nil after a good one.
	loadErr [secAPILogs + 1]error
	// loadSince is when each section's load was sent; loadCtx and loadStop are
	// its own context, see startWait.
	loadSince [secAPILogs + 1]time.Time
	loadCtx   [secAPILogs + 1]context.Context
	loadStop  [secAPILogs + 1]context.CancelFunc
	// outage is that a failure is waiting for the server to recover, healDue
	// that it has just answered, and healing the loads sent because of that.
	// healQuiet is set while such a load of a section off screen is handled.
	outage, healDue bool
	healQuiet       bool
	// answered is that this server has answered at least once.
	answered bool
	healing  [secAPILogs + 1]int
	// retryStoresGen is the load of the stores that retry last sent.
	retryStoresGen int

	// data + lists
	// profiles are backed by config (no async load); profileEditName holds the
	// profile being edited while the edit form is open.
	profilesList      *uilist.List
	profileEditName   string
	profileBase       config.Profile    // the profile the open edit form was filled from
	profileAuthMethod string            // auth method the open add/edit-profile form is built for
	profileTyped      map[string]string // the open form's values, by profileFieldKeys
	// saveRefused: the user has been told that choices are not being saved.
	saveRefused bool
	// movedSaid: the same, for a profile that names another server now.
	movedSaid bool

	// A seeded playground run (`model test --playground`) targets a throwaway,
	// in-process server. These fields describe that connection as a synthetic,
	// clearly-labeled EPHEMERAL profile: it is shown as the active connection so
	// the user knows they're on seeded data (not their real store), listed
	// alongside their real profiles so they can switch back to it, and — being
	// pure Model state, never in cli.Config — is never written to config.toml.
	// ephemeralProfile is "" for an ordinary (non-seeded) playground run.
	ephemeralProfile  string
	ephemeralClient   *openfga.Client
	ephemeralEndpoint string
	ephemeralStoreID  string
	ephemeralModelID  string

	// A sandbox opens on the store that was open last, told to storeOpened.
	reopenID, reopenName string
	storeOpened          func(id, name string)

	// sandboxWorkspaces is non-nil only in a `ofga playground` sandbox session:
	// per-store sample workspaces keyed by store name, applied on store
	// selection while the active profile is the sandbox's own.
	sandboxWorkspaces map[string]*modeltest.Workspace

	stores []openfga.Store
	// These record that the list, or the model, has landed at least once for
	// this connection/store. They tell loaded-and-empty from not loaded: a
	// sidebar count of 0 from none, and a set or a model that may be written
	// from one that would replace what was never read.
	storesLoaded, tuplesLoaded, changesLoaded, assertionsLoaded, modelLoaded bool

	storesList *uilist.List
	// confirm holds the destructive action awaiting a confirmation modal, or nil
	// when no modal is open. It is shared by every delete (store, tuple,
	// assertion, profile) so they all confirm the same way.
	confirm *confirmAction

	tuples       []openfga.Tuple
	tuplesList   *uilist.List
	tuplesCapped bool         // more tuples exist than are shown (hit the display cap)
	tupleFilters tupleFilters // server-side /read filter; see the type

	models       []openfga.AuthorizationModel
	modelsList   *uilist.List
	modelPicking bool
	modelsCapped bool // the picker lists only the newest modelsDisplayCap

	graph   fga.Graph
	graphVP viewport.Model
	// graphView selects the model pane renderer: 0 = node-link diagram,
	// 1 = weighted graph. Toggled with `v`.
	graphView int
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
	// graphCache keeps the routed diagram so moving the selection redraws
	// without re-routing edges. A pointer, so Model copies share it.
	graphCache *fga.DiagramCache
	// graphStale says the model on hand is not laid out yet: that waits for the
	// Model section to show it. graphLaying is the layout under way off the
	// loop, zero for none.
	graphStale  bool
	graphLaying layoutKey
	// graphWant is what a large model should look like while its old layout is
	// still drawn; nil when the picture is the right one.
	graphWant *fga.DiagramOptions
	// graphAwaited says a layout of the graph on show is wanted, and graphWaits
	// counts those waits, so that only the current one can put up its note.
	// graphReveal is where the person was when E asked for a layout, so that
	// the selected card is shown when that lands.
	graphReveal  graphPlace
	graphAwaited bool
	graphWaits   int
	// definition keeps the drawn definition between frames.
	definition *definitionCache
	// graphFocusEdges draws only the selected card's edges; large models
	// start with it on, `a` toggles it.
	graphFocusEdges bool

	// graph viewport spring scrolling: the clock's "graph" spring holds the
	// animated (fractional) scroll offset and eases toward graphTarget.
	graphTarget float64

	changesKind feedKind // how the loaded changes relate to the whole history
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
	// overviews caches what was read about each store. overviewFor is the store
	// being shown, and overviewSeq tells its pause from an older one.
	overviews      map[string]*storeOverview
	overviewFor    string
	overviewSeq    int
	overviewCancel context.CancelFunc
	// objects caches the tuples read on each object of the open store.
	// objectFor is the object on screen, and objectGen tells its pause and load
	// from older ones.
	objects      map[string]*objectTuples
	objectFor    string
	objectGen    int
	objectCancel context.CancelFunc
	// changesDrawn is when the Changes rows, which spell out each change's age,
	// were last built, and storesDrawn the Stores rows; changeAgesTicking is
	// whether a timer will rebuild the ones on screen.
	changesDrawn      time.Time
	storesDrawn       time.Time
	changeAgesTicking bool
	changes           []openfga.TupleChange
	changesList       *uilist.List

	assertions     []openfga.Assertion
	assertionsList *uilist.List
	assertResults  []assertResult
	assertSummary  string
	assertModelID  string
	verdictsGen    int // the assertion load that keeps the verdicts on screen
	// prevSet is what the model version before the one in prevKey asserts.
	prevKey string
	prevSet []openfga.Assertion
	// assertOrder is the assertion set as last written. The server hands the set
	// back in its own order; the list keeps this one, so a new assertion stays at
	// the end where it was added.
	assertOrder []openfga.Assertion
	// assertOrderNext is the set an in-flight write carries; it becomes assertOrder
	// only once the write succeeds, so a failed write leaves the order alone.
	assertOrderNext []openfga.Assertion
	formErr         string // form-validation / write error, shown in a modal for every form

	// query
	qmode        int
	qform        *field.Form
	qformWidth   int  // width the query form was last built for (see resize)
	qShowContext bool // reveal the Context (JSON) + contextual-tuples fields
	// The two context fields' text, kept while the toggle is off so turning it
	// back on restores what was typed.
	qCtxJSON, qCtxTuples string
	editing              bool // a form (query or takeover) is capturing keys
	hasResult            bool
	// modeKept holds each query mode's last result while another mode is shown,
	// indexed like queryModes; result and hasResult are the current mode's.
	modeKept [4]keptResult
	// answersDropped says a tuple change took the answers away, until the next
	// one lands.
	answersDropped bool
	// qmem remembers the query form's values by field label across mode
	// switches, so a value whose label the intermediate mode lacks survives.
	qmem   map[string]string
	result queryResultMsg
	// The one running search for a check's path; pathGen drops late answers.
	pathCancel context.CancelFunc
	pathGen    int
	// The one running Why; resGen drops late answers.
	whyCancel context.CancelFunc
	history   []histEntry // rerunnable results, newest first, capped at 5

	// check resolution tree (Expand), shown over the query result
	resVP   viewport.Model
	resTree *fga.ResNode
	showRes bool
	// resFromAssert marks a tree opened by Assertions `w`; closing it returns
	// to Assertions (the row selection is untouched). assertExplain lets the
	// matching assertOneMsg write m.result, which an inline run never does.
	resFromAssert bool
	// resTyped says the tree was asked for from a query field, so closing it
	// goes back to typing.
	resTyped bool
	// qbtn is the button under the query that has the keys, "" for the fields.
	qbtn string
	// tryAt is the offered question picked with up and down, from 1; 0 is none.
	tryAt int
	// fromTuple says the question was asked with c in Tuples, so esc goes back.
	fromTuple     bool
	assertExplain bool
	resPathOnly   bool   // collapse to just the granting branch (ACL path) vs full tree
	resCut        bool   // not every branch of resTree was checked
	resFocus      [2]int // columns of the tree's box that shows why, 0 0 for none

	// full-panel form takeover
	formKind      formKind
	form          *field.Form
	assertEditing *openfga.Assertion // the one the assertion form edits, as it was; nil = adding
	lossSaid      string             // the tuples whose conditions a save would drop, once said
	// assertAsNew: the assertion it edited is gone, so saving adds; it is
	// kept for its conditions, which the form's text can't carry.
	assertAsNew bool

	// Mouse state: the region under the pointer, the button held on something
	// draggable, the double-click guard, and whether a press beside a dialog was
	// refused because of what is typed in it.
	hover    string
	drag     *dragState
	guard    hit.Repeat
	formNote bool
	dlg      dialogState

	pal *palette // open, nil when not

	historyPicking bool
	historyList    *uilist.List
	// historyShown is what the open picker's rows were built from. pushHistory
	// prepends, so a result landing while the picker is open renumbers m.history
	// under rows the user is already reading; rerunning against this snapshot
	// keeps "the row I picked" and "the query that ran" the same thing.
	historyShown []histEntry

	// helpOpen shows the ? keybinding overlay.
	helpOpen bool
	// helpScroll is the lines the help overlay is scrolled by when it is taller
	// than the terminal.
	helpScroll int
	// errScroll is the same for the error dialog.
	errScroll int

	// wb holds the Tests-workbench state: the parsed workspace behind a seeded
	// `model test --playground` run, its file navigator tree, run results,
	// coverage, and the "new test file" prompt. See the workbench type.
	wb workbench

	// DSL model editor
	editorOpen     bool
	editor         vimedit.Editor
	editorCells    *editorCellCache // highlighted lines, recomputed once per buffer revision
	editorTop      int              // first visible logical line, managed by reflowEditorScroll
	editorErr      string
	editorDiags    []dsl.Diagnostic
	editorErrRev   uint64 // the revision editorErr is about
	lastEditorDSL  string // last DSL value diagnostics were computed for
	editorDiagRev  uint64 // editor revision diagnostics were last refreshed at
	editorApplyRev uint64 // editor revision last sent to the server
	modelDSL       string // DSL of the currently-loaded model, for edit pre-fill
	opt            optimizer

	// Assertions: the run whose answer is awaited, 0 with none, and the row it
	// is for, -1 for all of them.
	assertRunGen, assertRunIdx int
	// Tuples: the last deleted tuple, for u to write back; where each loaded
	// tuple is; and what the table's columns and ages were built from.
	deletedTuple    *openfga.TupleKey
	tupleIndex      map[string]int
	tupleNameWidths [3]int
	tuplesDrawn     time.Time
	// API Logs.
	apiLogTop     int             // the newest-first place of the list's first row
	apiLogBody    *apiLogRendered // the body the panel last coloured and wrapped
	apiLogScrolls *apiLogScrolls
	apiLogHeld    bool // the panel was pressed, so its request stays
	apiLogGone    bool // the request being read has left the log
	apiLogShut    bool // the details were closed

	apiLogFilter    string // words a listed request has to hold
	apiLogFiltering bool   // the filter is being typed

	// Tests: which part of the tree is on screen.
	testsTree *treeView
	// The results index of the frame being drawn.
	drawnResults map[string][]modeltest.TestResult

	// Tuple Queries: the first of the recent questions in view.
	recentTop int
	answers   *answerCache // the last list laid out
}

// workbench is the Tests-section state for a seeded `model test --playground`
// run: the parsed workspace, rendered as a file navigator tree (workbench.go)
// with test files and their tests nested under them, plus run results,
// coverage, and the "new test file" prompt.
type workbench struct {
	// workspace is the parsed test workspace behind a seeded run; files are its
	// test files. results holds the tests injected by RunSeeded / produced by a
	// hermetic run.
	workspace *modeltest.Workspace
	files     []*modeltest.TestFile
	results   []modeltest.TestResult

	// treeSel is a flat cursor over the visible selectable rows (file rows +
	// test rows; the tests-dir header is a non-selectable label); see
	// wbVisibleNodes. collapsed maps a file path to whether its tests are hidden
	// (default expanded; lazily initialised).
	treeSel   int
	collapsed map[string]bool

	// running is set while a hermetic run (r/R, see runSuiteCmd) is in flight,
	// so the Tests body can show a spinner instead of the file/test list until
	// the result lands.
	running bool
	// runGen tags each hermetic run; a testsRanMsg from an older generation
	// (its workspace was swapped out mid-run) is dropped.
	runGen int
	// savedPath is the test file the editor just saved, until the run that
	// reads it has landed.
	savedPath string
	// selectPath is a new test file whose test is to be selected once it has run.
	selectPath string
	// coverageGen is the run whose coverage is to be shown when it lands.
	coverageGen int
	// selectName is the test of selectPath, "" for its first, and
	// explainSelected opens its explanation.
	selectName      string
	explainSelected bool
	// editorOpening is set while the way out of the editor is being said.
	editorOpening bool
	editorGen     int // moves on to call off the pending editor
	// ranModel is the DSL results ran with, "" for the files' own.
	ranModel string
	// covOf names the one test file coverage counts, "" for the whole suite.
	covOf string

	// coverage is the coverage report from the last hermetic run (see
	// runSuiteCmd, which always computes it), or nil before any run this
	// session. showCoverage toggles ("c") whether the Tests section renders it
	// in place of the usual file/test list. coverageErr is the reason the last
	// run could not produce a report (see modeltest.Results.CoverageError) —
	// e.g. a multi-model workspace has no single model to enumerate against —
	// backing the "coverage unavailable: <reason>" hint on "c" when coverage is
	// nil, distinguishing "not run yet" from "ran, but no coverage".
	coverage     *modeltest.Coverage
	showCoverage bool
	coverageErr  string
	// covScroll is the coverage report's wheel-scroll offset.
	covScroll int

	// unshown and hidden are the results the reveal has not reached, as of the
	// last snapReveal; zero means all are shown.
	unshown int
	hidden  map[string]bool

	// verbose toggles ("v") whether the Tests section shows the selected node's
	// explanation in the side panel. Off by default, so the tree renders
	// full-width.
	verbose bool

	// "new test file" prompt: a single-line filename input opened by "n" from
	// the Tests file list. newPromptInput holds the typed text; newPromptDir is
	// the tests directory (relative to workspace.Root) resolved from the
	// manifest's first tests: glob (or "tests" when there is none), shown
	// alongside the input and used to build the target path on submit.
	newPromptOpen  bool
	newPromptInput string
	newPromptErr   string // inline message under the input; cleared by the next edit
	newPromptDir   string
}

func newModel(ctx context.Context, cli *cli.CLI, cl *openfga.Client, storeID, modelID string) Model {
	sp := spinner.New(spinner.WithSpinner(icons.Spinner()), spinner.WithStyle(lipgloss.NewStyle().Foreground(style.Primary)))

	clock := motion.NewClock()
	// A lightly-damped spring gives scrolling momentum without overshoot.
	clock.DefineSpring("graph", 8.0, 1.0, 0.5)
	clock.DefineSpring("entrance", 7.0, 0.9, 0.01)
	// The nav glide is a quick, slightly underdamped spring: it settles in under
	// 150ms (eps is a few hundredths of a row, invisible) with a small overshoot.
	clock.DefineSpring("nav", 120.0, 0.65, 0.06)
	clock.Jump("nav", float64(secProfiles))
	// The entrance starts off-screen. When motion is off (mono theme, reduced
	// motion, or a test) the clock reports the settled end state instead, so
	// the frame boots settled with nothing to animate.
	if motion.Enabled() {
		clock.Jump("entrance", 1)
	}

	profile := cli.Config.Active
	apiURL := config.DefaultAPIURL
	if r, err := cli.Resolve(); err == nil {
		profile = r.Profile
		apiURL = r.APIURL
	}

	m := Model{
		cli:           cli,
		client:        cl,
		ctx:           ctx,
		spinner:       sp,
		sh:            shell.New(),
		clock:         clock,
		lastInput:     clock.Now(),
		section:       secProfiles,
		apiLogPretty:  true,
		apiLogDrawn:   &apiLogFrame{},
		apiLogListed:  &apiLogListed{},
		apiLogBody:    &apiLogRendered{},
		apiLogScrolls: &apiLogScrolls{},
		apiLogTab:     apiLogTabRespBody,
		version:       cli.Version,
		server:        version.Server(),
		storeID:       storeID,
		modelID:       modelID,
		profile:       profile,
		apiURL:        apiURL,
		graphCache:    &fga.DiagramCache{},
		definition:    &definitionCache{},
		loading:       true,
		pendingLoads:  initialPendingLoads(storeID),
		// Generations start at 1, not 0: 0 is reserved as the "untagged"
		// sentinel (see staleGen) so messages built by tests/code that don't
		// set a generation are never mistaken for stale. Starting real
		// generations at 1 means even the very first dispatch (Init's startup
		// load) is a comparable, supersedable generation.
		modelGen:       1,
		queryGen:       1,
		resGen:         1,
		assertGen:      1,
		storesGen:      1,
		connGen:        1,
		modelsGen:      1,
		tuplesGen:      1,
		changesGen:     1,
		assertLoadGen:  1,
		spinnerRunning: true, // Init starts the tick loop for the initial load
		status:         "loading stores…",
		profilesList:   uilist.New(),
		storesList:     uilist.New(),
		tuplesList:     uilist.New(),
		modelsList:     uilist.New(),
		changesList:    uilist.New(),
		assertionsList: uilist.New(),
		historyList:    uilist.New(),
		editor:         vimedit.New(),
		editorCells:    &editorCellCache{},
		testsTree:      &treeView{},
		answers:        &answerCache{},
		toasts:         toast.New(),
	}
	for name, l := range map[string]*uilist.List{
		"profiles": m.profilesList, "stores": m.storesList, "tuples": m.tuplesList, "models": m.modelsList,
		"changes": m.changesList, "assertions": m.assertionsList, "history": m.historyList,
	} {
		l.SetName(name)
	}
	m.sh.SetSidebarMode(m.savedSidebar())
	m.drawPalette()
	// The heading shows a section list's filter, so the lists need no row of
	// their own for it. Each input hints at what it matches on, in few words: it
	// shares the row with the section's name and the count.
	tuplePlaceholder := "match any field"
	for _, fl := range []struct {
		list        *uilist.List
		placeholder string
	}{
		{m.profilesList, "profile name"},
		{m.storesList, "name or id"},
		{m.tuplesList, tuplePlaceholder},
		{m.changesList, tuplePlaceholder},
		{m.assertionsList, tuplePlaceholder},
	} {
		fl.list.HideTitleBar()
		fl.list.SetFilterPlaceholder(fl.placeholder)
	}
	// d is delete in these sections, so it (and u) must never page the list.
	// Changes has no d command and keeps them.
	for _, l := range []*uilist.List{m.profilesList, m.storesList, m.tuplesList, m.assertionsList} {
		l.DropPageKeys("d", "u")
	}

	m.renewReqCtx()
	m.markLoading(secStores)
	if storeID != "" {
		m.markLoading(secModel, secTuples, secAssertions)
		m.assertAsked = modelID
		m.startChangesLoad() // for Init, which cannot mark it itself
	}
	m.qmode = 0
	m.populateProfiles()
	return m
}

// initialPendingLoads returns how many concurrent background loads Init()
// dispatches for a freshly constructed model: the stores list always, plus —
// when a store is already selected (e.g. restored from config) — the model,
// tuples, changes and assertions loads it also kicks off together. newModel
// seeds pendingLoads with this so the spinner started there already accounts
// for every load Init() is about to fire; keep this in sync with Init()'s cmd
// list below by hand, since Init can't mutate the model that already carries
// pendingLoads (its own local receiver copy is discarded after it returns).
func initialPendingLoads(storeID string) int {
	if storeID == "" {
		return 1 // stores only
	}
	return 5 // stores, model, tuples, changes, assertions
}

// Init kicks off initial loads.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.spinner.Tick, loadStoresCmd(m.ctxFor(secStores), m.client, m.storesGen)}
	// Pushed first so the more specific notices below stay on top of it.
	// The sandbox's hint waits for its stores, to count them.
	if m.firstRun && !m.hintDue {
		cmds = append(cmds, func() tea.Msg { return bootNoticeMsg{text: icons.ASCII(firstRunHint), stays: true} })
	}
	if m.bootNotice != "" {
		notice := m.bootNotice
		cmds = append(cmds, func() tea.Msg { return bootNoticeMsg{text: notice} })
	}
	if m.glyphHint {
		cmds = append(cmds, func() tea.Msg {
			return bootNoticeMsg{text: "glyphs: nerdfont (detected) — press ctrl+g if they show as boxes"}
		})
	}
	// The clock runs a single tick chain: only the first of these returns a
	// command; the rest ride the chain it started.
	if m.clock.Value("entrance") > 0 {
		cmds = append(cmds, m.clock.SetTarget("entrance", 0))
	}
	cmds = append(cmds, m.clock.Play("logo", logoDraw), m.clock.StartLoop("breathe", breathePeriod))
	if m.storeID != "" {
		cmds = append(cmds,
			m.startModelCmd(),
			m.tuplesReloadCmd(),
			m.changesCmd(),
			loadAssertionsCmd(m.ctxFor(secAssertions), m.client, m.storeID, m.modelID, m.assertLoadGen),
		)
	}
	return tea.Batch(cmds...)
}

// startModelCmd loads the model to show on startup, after a profile switch or on
// a reload: the specific persisted model when one is configured, otherwise the store's
// latest. Loading the persisted model keeps a deliberately-chosen older model
// selected across restarts instead of snapping back to latest.
//
// Value receiver by design: it is called from Init(), whose own mutations to
// its local model copy are discarded (bubbletea never persists Init's
// receiver), so it deliberately does not bump modelGen — it uses whatever
// generation newModel already seeded, matching initialPendingLoads' budget.
func (m Model) startModelCmd() tea.Cmd {
	if m.modelID != "" {
		return loadModelByIDCmd(m.ctxFor(secModel), m.client, m.storeID, m.modelID, m.modelGen)
	}
	return loadModelCmd(m.ctxFor(secModel), m.client, m.storeID, m.modelGen)
}

// modelIDRE matches a ULID, mirroring the SDK's own authorization-model-id
// validation so a malformed pin is recognized before it reaches the client.
var modelIDRE = regexp.MustCompile(`^[0-7][0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{25}$`)

// isPermissionErr reports whether an API error is an authentication/authorization
// rejection (HTTP 401/403), which the SDK surfaces as *openfga.AuthenticationError.
func isPermissionErr(err error) bool {
	var authErr *openfga.AuthenticationError
	return errors.As(err, &authErr) || tokenRefused(err)
}

// isCredentialsErr is isPermissionErr for a 401 only.
func isCredentialsErr(err error) bool {
	var authErr *openfga.AuthenticationError
	return errors.As(err, &authErr) && authErr.StatusCode() == http.StatusUnauthorized || tokenRefused(err)
}

// isForbiddenErr reports a request the server's own API answered with 403.
func isForbiddenErr(err error) bool {
	var authErr *openfga.AuthenticationError
	return errors.As(err, &authErr) && authErr.StatusCode() == http.StatusForbidden
}

// Run launches the playground.
func Run(ctx context.Context, cli *cli.CLI) error {
	defer cli.HoldWarnings()()
	appearance.Detect(cli)
	motion.Auto(style.Active.Name, cli.Config.MotionMode())
	r, err := cli.Resolve()
	if err != nil {
		return err
	}
	// A pinned model_id that isn't a valid ULID makes client.New reject it and
	// abort the TUI before it renders. A stale or hand-edited pin must heal like a
	// valid-but-absent one: drop it (and clear it on disk) so the client builds and
	// the Model panel loads the store's latest model, with a one-time notice.
	bootNotice := ""
	if r.ModelID != "" && !modelIDRE.MatchString(r.ModelID) {
		bootNotice = fmt.Sprintf("ignored invalid pinned model id %q — loading the store's latest model", r.ModelID)
		if cli.Overrides.APIURL == "" {
			active := cli.Config.ActiveName(cli.Overrides)
			if p, ok := cli.Config.Get(active); ok && p.ModelID == r.ModelID {
				p.ModelID = ""
				cli.Config.Set(active, p)
				if err := cli.SaveConfig(); err != nil {
					cli.Logger.Warn("failed to clear invalid pinned model id", "error", err)
				}
			}
		}
		r.ModelID = ""
	}
	rec := apilog.NewRecorder(apiLogHistory)
	cl, err := client.New(r, client.WithCapture(rec), client.WithTimeout(cli.RequestTimeout))
	if err != nil {
		return err
	}
	// On first run, materialize a starter config.toml (default profile, default
	// API URL, no store/model yet) so the file exists to be updated as the user
	// picks a store and model in the TUI. This is non-fatal — the playground can
	// still run without it, just without persisting selections — but the
	// failure must still be visible to the user rather than silently swallowed
	// at debug level.
	firstRun := !cli.Config.Existed()
	if firstRun {
		if err := cli.SaveConfig(); err != nil {
			cli.Logger.Warn("failed to write initial config", "error", err)
		}
	}
	m := newModel(ctx, cli, cl, r.StoreID, r.ModelID)
	m.bootNotice = bootNotice
	m.firstRun = firstRun
	return launch(ctx, cli, m, rec)
}

// launch applies the icon theme, wires the API-log recorder's repaint notify,
// and runs the tea program for a fully-built model. Shared by Run and
// RunSeeded. The program is bound to the interrupt-aware context so Ctrl-C /
// SIGINT tears the TUI down cleanly and cancels any in-flight requests.
// needsGlyphHint reports whether startup should advertise ctrl+g.
//
// The hint exists because ctrl+g is the recovery key for a UI that looks
// broken, so requiring the user to find it in the ? overlay first inverts the
// dependency: someone staring at boxes has no reason to believe help holds the
// answer.
//
// It is deliberately narrow. An explicitly configured rung needs no hint — the
// user chose it. And the unicode and off rungs always render, so hinting there
// would nag every default launch about a problem that cannot occur. Only a
// GUESSED nerdfont can turn into boxes or question marks, because no reliable
// way to detect a Nerd Font exists (see icons.Detect).
func needsGlyphHint(parsed, resolved icons.Mode) bool {
	return parsed == icons.ModeAuto && resolved == icons.ModeNerdFont
}

func launch(ctx context.Context, cli *cli.CLI, m Model, rec *apilog.Recorder) error {
	defer cli.HoldWarnings()()
	m.recorder = rec
	mode := icons.Parse(cli.Config.IconsMode())
	icons.Apply(mode)
	m.glyphHint = needsGlyphHint(mode, icons.Current())
	p := tea.NewProgram(m, tea.WithContext(ctx), tea.WithFilter(hit.Filter))
	if rec != nil {
		rec.SetNotify(func() { p.Send(apiLogMsg{}) })
	}
	_, err := p.Run()
	return err
}

// SeedOptions configures RunSeeded: an SDK client already pointed at an
// ephemeral endpoint (e.g. `model test --playground`), the seeded store/model ids,
// optional test results to open on, and the endpoint string for a boot notice.
type SeedOptions struct {
	Client    *openfga.Client
	StoreID   string
	ModelID   string
	Results   []modeltest.TestResult // may be empty (pure explore)
	Endpoint  string                 // for a boot notice
	Workspace *modeltest.Workspace   // parsed workspace behind this seed, for the workbench
}

// RunSeeded launches the playground against an injected, already-built client
// (rather than one resolved from config), with any test results preloaded.
// When results are present it opens on the Test Results section; otherwise it
// opens on the default section. It writes config only when the user explicitly
// presses ctrl+g: that sets a global display preference rather than persisting
// anything about the ephemeral store/model this run was seeded with.
func RunSeeded(ctx context.Context, cli *cli.CLI, o SeedOptions) error {
	appearance.Detect(cli)
	motion.Auto(style.Active.Name, cli.Config.MotionMode())
	m := newSeededModel(ctx, cli, o)
	return launch(ctx, cli, m, apilog.NewRecorder(apiLogHistory))
}

// newSeededModel builds (but does not launch) the playground Model for a seeded
// `--playground` run: an injected client pointed at an ephemeral in-process
// server, presented under a clearly-labeled ephemeral profile. Split out from
// RunSeeded so the construction is unit-testable without a TTY.
func newSeededModel(ctx context.Context, cli *cli.CLI, o SeedOptions) Model {
	// A seeded run targets an ephemeral server, never the active profile's real
	// one. Setting the override URL is exactly the guard persistModel/persistStore
	// check, so it keeps them from writing these ephemeral ids onto the saved
	// profile's config.toml.
	cli.Overrides.APIURL = o.Endpoint
	m := newModel(ctx, cli, o.Client, o.StoreID, o.ModelID)
	m.wb.results = o.Results
	if o.Workspace != nil {
		m.wb.workspace = o.Workspace
		m.wb.files = o.Workspace.TestFiles
	}
	if len(o.Results) > 0 {
		m.section = secTestResults
		// Open the navigator on the first failing test's node (its file is
		// expanded by default), so the most actionable test is highlighted the
		// moment the panel opens; an all-pass suite lands on the first node.
		m.wb.treeSel = 0
		if failIdx := firstFailedTest(o.Results); !o.Results[failIdx].Passed {
			m.wb.treeSel = m.wbNodeForTest(o.Results[failIdx].Name)
		}
		m.clampWbTreeSel()
	}
	// Present the seeded connection as a distinct EPHEMERAL profile and make it
	// the active one, so the Profiles panel doesn't show the user's real saved
	// profile as if it were full of seeded data. The ephemeral profile is pure
	// Model state (never added to cli.Config), so it can never be written to
	// config.toml — even if the user switches profiles mid-session.
	m.adoptEphemeral(ephemeralProfileName, o.Client, o.Endpoint, o.StoreID, o.ModelID)
	if o.Endpoint != "" {
		m.bootNotice = "seeded playground at " + o.Endpoint
	}
	return m
}

// adoptEphemeral presents an injected client as the active ephemeral profile
// called name. The profile is pure Model state (never added to cli.Config).
func (m *Model) adoptEphemeral(name string, cl *openfga.Client, endpoint, storeID, modelID string) {
	m.ephemeralProfile = name
	m.ephemeralClient = cl
	m.ephemeralEndpoint = endpoint
	m.ephemeralStoreID = storeID
	m.ephemeralModelID = modelID
	m.profile = name
	m.populateProfiles()
	if endpoint != "" {
		m.apiURL = endpoint
	}
}

// SandboxOptions configures RunSandbox: the embedded sandbox server's endpoint
// and the sample workspaces keyed by store name.
type SandboxOptions struct {
	Endpoint   string
	Workspaces map[string]*modeltest.Workspace
	// StoreID and StoreName are the store open when the last playground ended,
	// and StoreOpened hears of each store opened in this one.
	StoreID, StoreName string
	StoreOpened        func(id, name string)
	// Notice, when set, is said at startup, ahead of the first-run hint.
	Notice string
}

// RunSandbox launches the playground against the embedded sandbox server,
// presented under the synthetic `playground` profile. Nothing about it is ever
// written to config.toml.
func RunSandbox(ctx context.Context, cli *cli.CLI, o SandboxOptions) error {
	appearance.Detect(cli)
	motion.Auto(style.Active.Name, cli.Config.MotionMode())
	rec := apilog.NewRecorder(apiLogHistory)
	cl, err := newSandboxClient(cli, o.Endpoint, rec)
	if err != nil {
		return err
	}
	return launch(ctx, cli, newSandboxModel(ctx, cli, cl, o), rec)
}

// newSandboxClient builds the client for the sandbox server, with the API-log
// recorder wired in so the API Logs tab shows its calls. The sandbox has no
// auth, so a bare resolved config with just the URL is enough.
func newSandboxClient(cli *cli.CLI, endpoint string, rec *apilog.Recorder) (*openfga.Client, error) {
	return client.New(config.Resolved{APIURL: endpoint}, client.WithCapture(rec), client.WithTimeout(cli.RequestTimeout))
}

// newSandboxModel builds (but does not launch) the sandbox Model. No store is
// preselected, so first-store adoption opens the first store; it opens on the
// Stores section. Like newSeededModel it pins cli.Overrides.APIURL, the guard
// that keeps persistStore/persistModel off the real config.
func newSandboxModel(ctx context.Context, cli *cli.CLI, cl *openfga.Client, o SandboxOptions) Model {
	cli.Overrides.APIURL = o.Endpoint
	m := newModel(ctx, cli, cl, "", "")
	m.section = secStores
	m.sandboxWorkspaces = o.Workspaces
	if m.sandboxWorkspaces == nil {
		m.sandboxWorkspaces = map[string]*modeltest.Workspace{}
	}
	// Real profiles may already own the name; two rows with one ID would make
	// the sandbox row delete or shadow the real profile.
	name := sandboxProfileName
	for i := 1; ; i++ {
		if _, taken := cli.Config.Get(name); !taken {
			break
		}
		name = sandboxProfileName + " (sandbox)"
		if i > 1 {
			name = fmt.Sprintf("%s (sandbox %d)", sandboxProfileName, i)
		}
	}
	m.adoptEphemeral(name, cl, o.Endpoint, "", "")
	m.firstRun, m.hintDue, m.hintNotice = true, true, o.Notice
	m.reopenID, m.reopenName, m.storeOpened = o.StoreID, o.StoreName, o.StoreOpened
	return m
}

// applySandboxWorkspace syncs the workbench with the current store in a sandbox
// session: on the playground profile it loads the sample workspace for the
// store's name; on any other profile (or an unknown store) it clears it. It is
// a no-op outside sandbox mode. Model state only, never config.
func (m *Model) applySandboxWorkspace() {
	if m.sandboxWorkspaces == nil {
		return
	}
	var ws *modeltest.Workspace
	if m.profile == m.ephemeralProfile {
		ws = m.sandboxWorkspaces[m.storeName]
	}
	if ws == m.wb.workspace {
		return // a stores reload must not wipe results for the same store
	}
	m.wb.workspace, m.wb.files = ws, nil
	if ws != nil {
		m.wb.files = ws.TestFiles
	}
	// Results, coverage and any in-flight run belong to the old workspace.
	m.wb.results = nil
	m.clock.Play(testRevealID, 0)
	m.snapReveal()
	m.wb.treeSel = 0
	if m.testsTree != nil {
		*m.testsTree = treeView{}
	}
	m.wb.coverage, m.wb.showCoverage, m.wb.coverageErr = nil, false, ""
	m.wb.covScroll = 0
	m.wb.savedPath = ""
	m.forgetSelect()
	m.wb.running = false
	m.wb.runGen++
}

// rememberSandboxWorkspace records a reloaded workspace (after a test file was
// edited, created or deleted) as the current store's, so a later
// applySandboxWorkspace restores it rather than the startup snapshot.
func (m *Model) rememberSandboxWorkspace() {
	if m.sandboxWorkspaces != nil && m.profile == m.ephemeralProfile && m.wb.workspace != nil {
		m.sandboxWorkspaces[m.storeName] = m.wb.workspace
	}
}

// --- sizing ---

func (m *Model) resize() {
	// A selection that was in view stays in view at the new size.
	if m.apiLogSelInView() {
		defer m.selectAPILog(m.apiLogSel)
	}
	// The shell sizes the main pane from its chrome (sidebar column, top
	// rows), which View normally fills in, so set it before measuring.
	m.sh.SetSidebar(m.sidebarNav())
	m.sh.SetTop("", "", "")
	m.sh.SetSize(m.width, m.height)
	w, h := m.sh.MainSize()
	// The lists stand beside the side panel, or take the whole row without it.
	var side *shell.Panel
	if !m.compact {
		side = &shell.Panel{}
	}
	m.sh.SetPanel(side)
	lw, _ := m.sh.ListSize()
	m.profilesList.SetSize(lw, h)
	sh := h
	if gone := m.goneNote(lw); gone != "" {
		sh = max(h-1-strings.Count(gone, "\n"), 1)
	}
	m.storesList.SetSize(lw, sh)
	m.storesList.SetCompact(true)
	m.profilesList.SetTwoLine(lw < profileTableMin)
	m.storesList.SetTwoLine(lw < profileTableMin)
	m.refreshProfileRows() // what a name gets depends on the width
	m.refreshStoreRows()
	m.tuplesList.SetSize(lw, h)
	// What a row holds depends on how wide the list is.
	changesW, assertionsW := m.changesList.Model.Width(), m.assertionsList.Model.Width()
	m.layoutTuples()
	m.changesList.SetSize(lw, h)
	// The assertions panel reserves one line for the pass/fail tally, but only
	// once a run has produced one.
	ah := h
	if m.assertHasResults() {
		ah = h - 1
	}
	if ah < 1 {
		ah = 1
	}
	m.assertionsList.SetSize(lw, ah)
	if changesW != lw {
		m.populateChanges()
	}
	if assertionsW != lw {
		m.populateAssertions()
	}
	// Dialog-hosted lists (model switcher, history) must fit the modal's
	// interior budget, not the full main pane — otherwise the dialog grows
	// taller than the terminal and its rounded corners clip off-screen.
	dw, dh := m.sh.DialogSize()
	if dh > 12 {
		dh = 12
	}
	m.modelsList.SetSize(dw, dh)
	m.historyList.SetSize(dw, dh)
	if m.form != nil {
		m.fitForm()
	}
	if m.graphVP.Width() == 0 {
		// First time: create the viewport and populate it.
		m.graphVP = viewport.New(viewport.WithWidth(w), viewport.WithHeight(h))
		if len(m.graph.Types) > 0 {
			m.staleGraph()
		}
	} else {
		// Resize: update dimensions, preserving the scroll offset where the
		// diagram is laid out as before.
		oldW, oldExpanded := m.graphVP.Width(), maps.Clone(m.graphExpanded)
		m.graphVP.SetWidth(w)
		m.graphVP.SetHeight(m.graphBodyHeight())
		if len(m.graph.Types) > 0 {
			m.graphVP.SetContent(m.renderGraph())
			m.keepGraphInView(oldW != w || !maps.Equal(oldExpanded, m.graphExpanded))
		}
	}
	// A resize can shrink the editor height enough to push the cursor's line
	// outside the visible window; reflow now so it doesn't sit off-screen
	// until the next keypress.
	if m.editorOpen {
		m.reflowEditorScroll()
	}
	// Resolution viewport: below the header line and its blank row.
	rh := h - 1 - resGap(h)
	if rh < 1 {
		rh = 1
	}
	if m.resVP.Width() == 0 {
		m.resVP = viewport.New(viewport.WithWidth(w), viewport.WithHeight(rh))
	} else {
		before := m.resVP
		m.resVP.SetWidth(w)
		m.resVP.SetHeight(rh)
		m.resVP.SetYOffset(m.resVP.YOffset()) // back in range of a taller pane
		if m.showRes && before.Width() != w {
			m.refreshResVP()
			// A tree too wide for both sizes is laid out as before: a reader who
			// panned it away from its root keeps their place.
			x := before.XOffset()
			before.SetXOffset(openingX(before.GetContent(), before.Width(), m.resFocus[0], m.resFocus[1]))
			if x != before.XOffset() && m.resVP.GetContent() == before.GetContent() {
				m.resVP.SetXOffset(x)
			}
		}
	}
	// Async loads (assertions, etc.) call resize() too, at the same terminal
	// size — only a change of the form's width (the terminal's, or between one
	// column and two) requires rebuilding the query form.
	// Rebuilding unconditionally would call qform.Init(), which refocuses field
	// 0 and drops the cursor blink, yanking focus away from whatever field the
	// user is mid-typing in. When a rebuild IS needed, the mode/context is
	// unchanged here, so the fields line up 1:1 and the focused index carries
	// over via FocusIndex.
	if fw := m.queryFormWidth(); m.qform == nil {
		m.rebuildQueryForm()
		m.qformWidth = fw
	} else if fw != m.qformWidth {
		m.rebuildQueryFormKeeping()
		m.qformWidth = fw
	}
	// A resize that leaves the form's width alone does not rebuild it; it
	// still needs the new height.
	m.qform.SetHeight(h - 2)
}

// setResPathOnly switches the resolution view between the full tree and the
// collapsed ACL path, re-rendering and resetting the scroll. Shared by the `p`
// key and a click on the header toggle.
func (m *Model) setResPathOnly(pathOnly bool) {
	m.resPathOnly = pathOnly
	m.refreshResVP()
	m.resVP.SetYOffset(0)
}

// refreshResVP re-renders the resolution viewport for the current mode: the
// full tree, or (ACL path) collapsed to just the branch that grants the user.
func (m *Model) refreshResVP() {
	if m.resTree == nil {
		return
	}
	// vals carry the query the resolution ran for: [user, relation, object].
	user, relation, object := m.result.vals[0], m.result.vals[1], m.result.vals[2]
	if p := m.result.path; p != nil {
		fga.AddChain(m.resTree, p.chain())
	}
	tree := m.resTree
	if m.resPathOnly {
		tree = fga.GrantedPath(tree)
	}
	none := "no granting path — this relation doesn't resolve to the user"
	// A search that stopped short, or an allowed check, can't say there is none.
	switch p := m.result.path; {
	case p != nil && p.tooBig:
		none = notFoundWords()
	case m.resCut:
		none = "not every branch was checked"
	case m.result.ok:
		none = "no path to draw here"
	}
	body := lipgloss.Wrap(style.Faint.Render(none), m.resVP.Width(), "")
	m.resFocus = [2]int{}
	if tree != nil {
		body, m.resFocus[0], m.resFocus[1] = fga.DrawResolution(tree, user, object, relation)
	}
	body = centreIfFits(body, m.resVP.Width())
	m.resVP.SetContent(body)
	// A tree wider than the pane starts left-aligned (nothing clipped at column
	// 0) unless that would hide the root, the box the reader looks for first:
	// then it opens scrolled to the root, and toward the branch that decided as
	// far as the root allows. A narrower tree is centred instead.
	m.resVP.SetXOffset(openingX(body, m.resVP.Width(), m.resFocus[0], m.resFocus[1]))
}

// --- list population ---

// sparkBadge marks the seeded profile: the spark glyph, or "*" with glyphs off.
func sparkBadge() string {
	if icons.Current() == icons.ModeOff {
		return "*"
	}
	return style.IconSpark
}

func (m *Model) populateProfiles() {
	names := m.cli.Config.ProfileNames()
	var items []uilist.Item
	// A seeded (`--playground`) run prepends a synthetic ephemeral profile, so
	// the user sees they're on throwaway seeded data — with a ✦ badge — rather
	// than mistaking their real active profile for one now full of seeded rows.
	// It lives only in this list (never in cli.Config), so it is never persisted.
	if m.ephemeralProfile != "" {
		desc := safeText(m.ephemeralEndpoint)
		if m.ephemeralProfile == m.profile {
			desc = "active · " + desc
		}
		items = append(items, uilist.Item{
			TitleText: sparkBadge() + " " + safeText(m.ephemeralProfile),
			DescText:  desc,
			Filter:    safeText(m.ephemeralProfile),
			ID:        m.ephemeralProfile,
			Index:     len(items),
			Cells: profileCells(m.ephemeralProfile == m.profile, sparkBadge()+" "+safeText(m.ephemeralProfile),
				safeText(m.ephemeralEndpoint), "", m.ephemeralStoreID),
		})
	}
	for _, name := range names {
		p, _ := m.cli.Config.Get(name)
		safeName := safeText(name)
		desc := safeURL(p.APIURL)
		if u := m.addressInUse(name); u != "" {
			desc = safeURL(u)
		}
		cells := profileCells(name == m.profile, safeName, desc, safeText(p.ResolvedAuth().Method), p.StoreID)
		if name == m.profile {
			desc = "active · " + desc
		}
		items = append(items, uilist.Item{TitleText: safeName, DescText: desc, Filter: safeName, ID: name, Index: len(items), Cells: cells})
	}
	m.setProfileColumns(items)
	m.profilesList.SetItems(items)
	m.profilesList.SelectID(m.profile)
}

// refreshProfileRows redraws the Profiles rows after a profile's store changed,
// keeping the highlighted row.
func (m *Model) refreshProfileRows() {
	sel, ok := m.profilesList.Selected()
	m.populateProfiles()
	if ok {
		m.profilesList.SelectID(sel.ID)
	}
}

func (m *Model) populateStores() {
	m.storesList.SetItems(m.storeItems())
	m.selectCurrentStore()
}

// storeItems builds the one-line Stores rows: the name on the left and the
// middle-elided ID right-aligned and faint, filterable on the full ID.
func (m *Model) storeItems() []uilist.Item {
	w := max(m.storesList.Model.Width()-4, 1) // selection bar, padding, gap before a scrollbar
	items := make([]uilist.Item, len(m.stores))
	for i, s := range m.stores {
		name, id := safeText(s.Name), safeText(s.ID)
		title, short := name, midElide(id)
		if s.ID == m.storeID {
			title += " " + activeMark(true)
		}
		if gap := w - lipgloss.Width(title) - lipgloss.Width(short); gap >= 2 {
			title += strings.Repeat(" ", gap) + style.Faint.Render(short)
		}
		items[i] = uilist.Item{TitleText: title, DescText: id, Filter: name + " " + id, ID: s.ID, Index: i,
			Cells: m.storeCells(s)}
	}
	m.setStoreColumns(items)
	m.storesDrawn = m.clock.Now()
	return items
}

// midElide shortens a long ID (a 26-character ULID) to its first 6 and last 4
// characters around an ellipsis; shorter strings are returned unchanged.
func midElide(id string) string {
	r := []rune(id)
	if len(r) <= 11 {
		return id
	}
	return string(r[:6]) + "…" + string(r[len(r)-4:])
}

// elideMiddle shortens a name to n runes, keeping both of its ends.
func elideMiddle(s string, n int) string {
	r := []rune(s)
	if len(r) <= n || n < 3 {
		return s
	}
	head := n / 2
	return string(r[:head]) + "…" + string(r[len(r)-(n-1-head):])
}

// refreshStoreRows re-lays the Stores rows for the current pane width, keeping
// the highlighted row.
func (m *Model) refreshStoreRows() {
	sel, ok := m.storesList.Selected()
	m.storesList.SetItems(m.storeItems())
	if ok {
		m.storesList.SelectID(sel.ID)
	}
}

func (m *Model) selectCurrentStore() {
	m.storesList.SelectID(m.storeID)
}

// tupleContains reports whether the loaded rows include this tuple — i.e. the
// server returned it, whatever the "/" find is currently showing.
func (m Model) tupleContains(id string) bool {
	for _, t := range m.tuples {
		if fga.FormatTuple(t.Key) == id {
			return true
		}
	}
	return false
}

func (m *Model) populateTuples() {
	now := m.clock.Now()
	m.tuplesDrawn = now
	m.tupleIndex = make(map[string]int, len(m.tuples))
	m.tupleNameWidths = [3]int{}
	items := make([]uilist.Item, len(m.tuples))
	for i, t := range m.tuples {
		user, rel, object := safeText(t.Key.User), safeText(t.Key.Relation), safeText(t.Key.Object)
		written := ""
		if !t.Timestamp.IsZero() {
			written = ago(now, t.Timestamp)
		}
		for c, name := range []string{user, rel, object} {
			m.tupleNameWidths[c] = max(m.tupleNameWidths[c], lipgloss.Width(name))
		}
		m.tupleIndex[tupleRowKey(t.Key)] = i
		items[i] = uilist.Item{
			TitleText: user,
			DescText:  rel + " " + icons.Arrow() + " " + object,
			Cells:     []string{user, rel, object, written},
			Filter:    safeText(fga.FormatTuple(t.Key)),
			ID:        fga.FormatTuple(t.Key),
			Index:     i,
		}
	}
	m.layoutTuples()
	m.tuplesList.SetItems(items)
	if m.pendingTupleSelect != "" {
		id := m.pendingTupleSelect
		found := m.tuplesList.SelectID(id)
		m.pendingTupleSelect = ""
		// The row the user just wrote is not on screen: without this the pane is
		// byte-identical under a "wrote …" toast, and the write looks lost. Which
		// filter to blame depends on why it is missing — SelectID searches what
		// the "/" find leaves visible, so a row the server did return but the find
		// hides is not the /read filter's doing.
		if !found && !m.tupleMutating {
			switch {
			case !m.tupleContains(id) && m.tupleFilters.applied.Active():
				m.status = "written — the active filter hides it (press f)"
			case m.tupleContains(id):
				m.status = "written — the / filter hides it"
			case m.tuplesCapped:
				m.status = "written — beyond the " + itoa(tuplesDisplayCap) + " rows shown (press f to narrow)"
			}
		}
	}
}

// versionName is what a message calls the model version id: by the time it was
// written, which its ULID holds.
func versionName(id string) string {
	if u, err := ulid.ParseStrict(id); err == nil {
		return "model version written " + localStamp(u.Timestamp())
	}
	return "model version " + short(safeText(id))
}

func (m *Model) populateModels() {
	items := make([]uilist.Item, len(m.models))
	for i, md := range m.models {
		// The marks first: a narrow dialog cuts the row from the right.
		var parts []string
		if i == 0 {
			parts = append(parts, "latest")
		}
		if md.ID == m.modelID {
			parts = append(parts, "open")
		}
		// A version's ID is a ULID, so it holds the time it was written.
		if u, err := ulid.ParseStrict(md.ID); err == nil {
			parts = append(parts, localStamp(u.Timestamp()))
		}
		// The schema last: it is what a narrow dialog can best do without.
		desc := strings.Join(append(parts, "schema "+safeText(md.SchemaVersion)), " · ")
		id := safeText(md.ID)
		items[i] = uilist.Item{TitleText: id, DescText: desc, Filter: id, ID: md.ID, Index: i}
	}
	m.modelsList.SetItems(items)
}

// assertHasResults reports whether any assertion has a verdict or an error (and
// thus a tally to show).
func (m Model) assertHasResults() bool {
	for _, r := range m.assertResults {
		if r.ran || r.errored {
			return true
		}
	}
	return false
}

// closeRes closes the resolution tree. A tree opened from Assertions returns
// there, on the same row; one opened from Tuple Queries stays in Tuple Queries.
func (m *Model) closeRes() {
	m.showRes = false
	if m.resFromAssert {
		m.resFromAssert = false
		m.section = secAssertions
	}
	if m.resTyped {
		m.enterQueryEdit()
	}
}

func assertResultWord(r assertResult) string {
	if r.pass {
		return "assertion passed"
	}
	return "assertion FAILED (got " + boolWord(r.got) + ")"
}

// populateHistory refills the rerun picker. Rows mirror the one-line history
// strip's notation so the two read the same.
func (m *Model) populateHistory() {
	// A filter is a property of one visit to the picker, not of the picker:
	// handleHistoryPicker takes esc before the list can cancel its own filter,
	// so without this the next open reappears silently narrowed.
	m.historyList.ResetFilter()
	m.historyShown = append([]histEntry(nil), m.history...)
	m.historyList.SetItems(m.historyItems())
}

// historyItems is the picker's rows for the entries it was opened on.
func (m *Model) historyItems() []uilist.Item {
	items := make([]uilist.Item, len(m.historyShown))
	for i, h := range m.historyShown {
		verdict := " · " + answerWords(h.mode, h.found)
		if h.mode == "check" {
			verdict = " · denied"
			if h.ok {
				verdict = " · allowed"
			}
		}
		items[i] = uilist.Item{
			TitleText: safeText(histNotation(h)),
			DescText:  h.mode + verdict,
			Filter:    h.mode + " " + histNotation(h),
			ID:        itoa(i),
			Index:     i,
		}
	}
	return items
}

func (m *Model) rebuildQueryForm() {
	_, h := m.contentSize()
	m.qform = buildQueryForm(queryModes[m.qmode], m.queryFormWidth(), m.qShowContext, m.graph)
	m.qform.SetHeight(h - 2)
	m.qform.Init()
	m.refreshQuerySuggestions()
	if !m.editing || m.qbtn != "" {
		m.qform.Blur()
	}
}

// rebuildQueryFormKeeping rebuilds the query form for the current mode and
// model while keeping its values, carets and focused field. Callers must not
// have changed the mode, so the fields line up one to one.
func (m *Model) rebuildQueryFormKeeping() {
	if m.qform == nil {
		m.rebuildQueryForm()
		return
	}
	vals := m.qform.Values()
	carets := m.qform.Carets()
	focus := m.qform.FocusedIndex()
	m.rebuildQueryForm()
	m.qform.SetValues(vals)
	m.qform.SetCarets(carets)
	m.qform.FocusIndex(focus)
	m.refreshQuerySuggestions()
	if !m.editing || m.qbtn != "" {
		m.qform.Blur()
	}
}

// cycleQueryMode advances the active query mode by dir (+1 next, -1 previous),
// wrapping around, and rebuilds the form for the new mode. Each value moves to
// the field with the same label in the new mode (a type field with no value of
// its own takes its id's type, other fields with no match start empty), and the
// context fields follow. Centralizing the wrap keeps the
// backward direction from underflowing.
func (m *Model) cycleQueryMode(dir int) {
	n := len(queryModes)
	m.setQueryMode((m.qmode + dir + n) % n)
}

// showParkedTree opens the resolution tree that landed while the form had
// focus, another mode or another section was on screen. It never opens over a
// focused form: the tree waits until the user is off it.
func (m *Model) showParkedTree() {
	if m.section != secQuery || m.editing || m.qmode != 0 {
		return
	}
	tree, cut := m.modeKept[0].tree, m.modeKept[0].cut
	if tree == nil {
		return
	}
	m.modeKept[0].tree, m.modeKept[0].cut = nil, false
	m.openRes(tree, cut)
}

// graphFor is the loaded graph when it is modelID's, and nil otherwise: only
// the model a check ran with says anything about its tuples.
func (m *Model) graphFor(modelID string) *fga.Graph {
	if g := m.graph; g.ModelID() != "" && g.ModelID() == modelID {
		return &g
	}
	return nil
}

// openRes shows a resolution tree, on the granting path when there is one.
func (m *Model) openRes(tree *fga.ResNode, cut bool) {
	m.resTree, m.resCut = tree, cut
	m.showRes = true
	m.setResPathOnly(fga.GrantedPath(tree) != nil)
}

// setQueryMode switches to query mode i and rebuilds the form, carrying values
// and carets to the field with the same label and the context fields along. The
// focus goes with its label too.
func (m *Model) setQueryMode(i int) {
	m.qbtn = ""
	oldMode := queryModes[m.qmode]
	var oldVals []string
	var oldCarets []int
	focus := 0
	if m.qform != nil {
		oldVals, oldCarets = m.qform.Values(), m.qform.Carets()
		focus = m.qform.FocusedIndex()
	}
	oldLabels, _ := queryLabels(oldMode, m.graph)
	if oldVals != nil {
		if m.qmem == nil {
			m.qmem = map[string]string{}
		}
		for j := 0; j < queryFieldCount(oldMode); j++ {
			if oldLabels[j] != "" {
				m.qmem[oldLabels[j]] = oldVals[j]
			}
			// A type the id already says is not remembered, so it follows the id.
			if src, ok := typeSources[oldLabels[j]]; ok && (oldVals[j] == "" || oldVals[j] == typeFromID(oldLabels[j], m.qmem[src])) {
				delete(m.qmem, oldLabels[j])
			}
		}
	}
	// A field's own error is about the values on screen, which may be corrected
	// under the other mode, so it is dropped rather than parked.
	if m.result.ofField && i != m.qmode {
		m.setResult(queryResultMsg{})
		m.hasResult, m.status = false, ""
	}
	// Park the shown result with the mode it belongs to and bring back the
	// target mode's own, so a mode switch never throws a result away.
	m.modeKept[m.qmode].res, m.modeKept[m.qmode].has = m.result, m.hasResult
	m.qmode = i
	m.setResult(m.modeKept[i].res)
	m.hasResult = m.modeKept[i].has
	m.showParkedTree()
	m.rebuildQueryForm()
	if oldVals == nil {
		return
	}
	vals, carets := m.qform.Values(), m.qform.Carets()
	newMode := queryModes[m.qmode]
	newLabels, _ := queryLabels(newMode, m.graph)
	for i := 0; i < queryFieldCount(newMode); i++ {
		if newLabels[i] == "" {
			continue
		}
		v, ok := m.qmem[newLabels[i]]
		if src, isType := typeSources[newLabels[i]]; isType && !ok {
			v = typeFromID(newLabels[i], m.qmem[src])
			ok = v != ""
		}
		if ok {
			vals[i], carets[i] = v, -1
		}
		for j := 0; j < queryFieldCount(oldMode); j++ {
			if oldLabels[j] == newLabels[i] {
				vals[i], carets[i] = oldVals[j], oldCarets[j]
			}
		}
	}
	// The context toggle and its fields sit after the mode's inputs.
	oldN, newN := queryFieldCount(oldMode), queryFieldCount(newMode)
	for k := 0; oldN+k < len(oldVals) && newN+k < len(vals); k++ {
		vals[newN+k], carets[newN+k] = oldVals[oldN+k], oldCarets[oldN+k]
	}
	m.qform.SetValues(vals)
	// The toggle and context fields follow the mode's inputs, so they stay
	// focused across the n=3 / n=2 boundary (FocusIndex clamps the end). An
	// input keeps its label when the new mode has a field with that label.
	if focus >= oldN {
		focus += newN - oldN
	} else if oldLabels[focus] != "" {
		if i := slices.Index(newLabels[:newN], oldLabels[focus]); i >= 0 {
			focus = i
		}
	}
	m.qform.FocusIndex(focus)
	m.qform.SetCarets(carets)
	if !m.editing {
		m.qform.Blur()
	}
	m.refreshQuerySuggestions()
}

// setQueryError shows msg as the persistent query error in the panel body
// (red) until the next query; a field's own error also goes when that field is
// edited or the mode is switched. Every query error — an API failure,
// bad context / contextual tuples, or missing fields — is surfaced this way
// (not as a transient toast) so error presentation is consistent.
// It does not touch loading/pendingLoads itself: most callers invoke this
// before any load has begun (a form validation failure), so clearing it here
// unconditionally would wrongly stop the spinner for an unrelated in-flight
// load. Callers that do begin a load before validating (rerunHistory) must
// call endLoad themselves alongside this.
func (m *Model) setQueryError(msg string) {
	m.queryGen++ // an earlier run's answer must not replace the error
	m.queryPendingGen = 0
	if m.qmode == 0 {
		m.cancelPath()
		m.cancelWhy()
	}
	m.setResult(queryResultMsg{err: errors.New(msg)})
	m.hasResult = true
	m.answersDropped = false
	m.showRes = false
	m.resFromAssert = false
	m.resTree, m.resCut = nil, false
	if m.qmode == 0 {
		m.modeKept[0].tree, m.modeKept[0].cut = nil, false
	}
	m.status = "query failed"
}

// enterQueryEdit focuses the query form so the field last used captures typing,
// guarding on a selected store. It returns the field's cursor-blink command
// (nil when there is no store yet).
func (m *Model) enterQueryEdit() tea.Cmd {
	if m.storeID == "" {
		return m.sayNoStore()
	}
	m.editing, m.resTyped, m.qbtn = true, false, ""
	m.resFromAssert = false                           // under the fields, they now decide it
	cmd := m.qform.FocusIndex(m.qform.FocusedIndex()) // the field last used
	m.refreshQuerySuggestions()
	return cmd
}

// pushHistory records a query result at the front of the history, newest
// first, capped at 5 entries. A query asked again moves to the front with its
// new answer.
func (m *Model) pushHistory(h histEntry) {
	kept := []histEntry{h}
	for _, e := range m.history {
		if e.mode != h.mode || e.vals != h.vals || !sameContext(e.qctx, h.qctx) {
			kept = append(kept, e)
		}
	}
	m.history, m.recentTop = kept, 0
	if len(m.history) > 5 {
		m.history = m.history[:5]
	}
}

// --- store selection ---

// dropResultToasts takes down the query, assertion and test results: they describe
// the store and model they ran against, so they must not outlive either.
func (m *Model) dropResultToasts() {
	m.toasts.Drop("query-result")
	m.toasts.Drop("assertions-result")
	m.toasts.Drop("tests-result")
	m.lastWritten = nil
	m.toasts.Drop(anotherToast)
}

// storeInUse is whether something is open that belongs to the open store and
// would act on it, so a late answer must not switch stores under it.
func (m Model) storeInUse() bool {
	switch m.formKind {
	case formWriteTuple, formTupleFilter, formWriteAssertion:
		return true
	}
	return m.confirm != nil || m.editorOpen || m.pal != nil || m.modelPicking || m.historyPicking ||
		m.opt.view != optNone ||
		// A store switch empties these lists' filters, and the letters typed
		// next would act as commands.
		m.filterTyping() && (m.section == secTuples || m.section == secChanges || m.section == secAssertions)
}

// firstStore is the store adopted when none is chosen: the one open when the
// last sandbox ended, by ID, else by name (fresh samples get new IDs), else the
// first of the list.
func (m Model) firstStore() openfga.Store {
	for _, s := range m.stores {
		if s.ID == m.reopenID {
			return s
		}
	}
	for _, s := range m.stores {
		if s.Name == m.reopenName {
			return s
		}
	}
	return m.stores[0]
}

func (m *Model) selectStore(s openfga.Store) tea.Cmd {
	// Every store-scoped read generation is bumped and all four loads
	// re-dispatched below, so no store-scoped request in flight survives this
	// call as current — cancel it outright rather than letting it run to
	// completion just to be dropped on arrival. The stores list is the one read
	// this must not reach, which is why loadStoresCmd rides m.ctx instead.
	m.renewReqCtx()
	m.stopOptimizer()
	m.clearResourcePending()
	m.dropObjectTuples()
	m.dropResultToasts()
	wasGone := m.storeGone
	m.storeID, m.storeGone = s.ID, false
	if wasGone {
		m.resize()
	}
	m.refreshStoreRows() // the mark moves
	m.storeName = s.Name
	if m.sandboxWorkspaces != nil && m.profile == m.ephemeralProfile {
		m.ephemeralStoreID = s.ID
		if m.storeOpened != nil {
			m.storeOpened(s.ID, s.Name)
		}
	}
	m.applySandboxWorkspace()
	m.modelID = ""
	m.modelIsLatest = false
	m.graph, m.modelDSL, m.modelLoaded = fga.Graph{}, "", false
	m.models = nil // the previous store's models must not linger in the picker
	m.tuples, m.tuplesCapped, m.tuplesLoaded = nil, false, false
	m.tupleFilters.reset()
	m.forgetDelete()
	// A "/" find belongs to the rows it was typed against, the same as the /read
	// filter cleared beside it.
	m.tuplesList.ResetFilter()
	m.changesList.ResetFilter()
	m.assertionsList.ResetFilter()
	m.changes, m.changesLoaded, m.changesKind = nil, false, feedExact
	m.assertions, m.assertOrder, m.assertionsLoaded = nil, nil, false
	m.assertResults = nil
	m.forgetFailures()
	m.history = nil
	m.hasResult = false
	m.setResult(queryResultMsg{})
	m.resetKeptResults()
	m.rebuildQueryForm()
	// A failed persist must never be reported as a clean "loaded store" success
	// (and must not be silently clobbered by that status a moment later) — see
	// persistStore's doc comment.
	var extra tea.Cmd
	m.status = "loaded store " + s.Name
	if err := m.persistStore(); err != nil {
		extra = m.choiceNotSaved(err)
	}
	m.refreshProfileRows()
	// Bump every per-kind generation before dispatching: staleStore alone
	// isn't enough to protect a store re-selection cycle (A -> B -> A) — once
	// the store is back to A, a still-in-flight request from the *original* A
	// selection matches the current store id again and, without its own
	// generation bump, would look just as current as the new A selection's
	// request and could overwrite it. This covers both the four loads
	// dispatched immediately below and the categories that aren't redispatched
	// here (model list, query, resolution, assertion run) but could still have
	// a stale in-flight request from the previous store selection.
	m.modelGen++
	m.modelsGen++
	m.tuplesGen++
	m.changesGen++
	m.assertLoadGen++
	m.queryGen++
	m.cancelWhy()
	m.assertGen++
	// Four concurrent loads start together here; begin each so the spinner
	// stays on until all four have landed, not just the first.
	m.beginLoad()
	m.beginLoad()
	m.beginLoad()
	m.beginLoad()
	m.markLoading(secModel, secTuples)
	changes := m.loadChanges()
	return tea.Batch(extra,
		loadModelCmd(m.ctxFor(secModel), m.client, m.storeID, m.modelGen),
		m.tuplesReloadCmd(),
		changes,
		m.loadAssertions(m.modelID),
	)
}

// clearResourcePending invalidates work tied to the selected store/model while
// preserving connection-wide store creation/deletion. Late completions retain
// their origin and are dropped without disturbing newer work.
//
// It deliberately does NOT renew the request context. This function bumps only
// the three *mutation* generations, so the store-scoped reads in flight (tuples,
// changes) are still current by the generation protocol — and its non-selectStore
// callers (a model switch) re-dispatch only the model. Cancelling here would kill
// a live tuples load that nothing re-issues, stranding the pane empty and, since
// staleCancel drops cancellations silently, with no feedback at all. Cancellation
// belongs where the whole batch is superseded *and* redispatched: selectStore and
// activateResolved. See renewReqCtx.
func (m *Model) clearResourcePending() {
	m.modelApplyGen++
	m.tupleMutationGen++
	m.assertionWriteGen++
	m.modelApplying = false
	m.tupleMutating = false
	m.assertionsWriting = false
	m.queryPendingGen = 0
	if !m.storeCreating && !m.storeDeleting {
		m.mutationStatus = ""
	}
	m.setAssertions(nil)
	m.assertOrder, m.assertionsLoaded = nil, false
	m.loadErr[secAssertions] = nil
	m.assertModelID = ""
	m.dropKeptAssertion()
	m.forgetAnswers()
	m.populateAssertions()
	m.history = nil
	m.resetKeptResults()
	m.answersDropped = false
}

// errServerMoved: the profile no longer names the server connected to, so the
// ids held are not its own.
var errServerMoved = errors.New("the profile points at another server")

// persistStore records the selected store on the active profile and saves,
// clearing the profile's model id (a new store invalidates the old model; the
// model that loads next re-records it). No-op when the profile already reflects
// this store with no model, so an ordinary launch doesn't rewrite the file.
// Returns any save failure so the caller can avoid reporting a false success —
// it never reports success itself (it has no status/toast of its own), leaving
// that entirely to the caller.
func (m *Model) persistStore() error {
	if m.cli.Overrides.APIURL != "" {
		// The connection came from a one-shot --api-url override, not the saved
		// profile URL. Writing this server's store/model ids onto that profile
		// would point the next flagless launch at the wrong server / a
		// nonexistent store, so don't persist them.
		return nil
	}
	active := m.profile
	p, ok := m.cli.Config.Get(active)
	if !ok {
		return nil
	}
	if p.StoreID == m.storeID && p.ModelID == "" {
		return nil
	}
	if !sameServer(p.APIURL, m.apiURL) {
		return errServerMoved
	}
	prev := p
	p.StoreID = m.storeID
	p.ModelID = ""
	m.cli.Config.Set(active, p)
	if err := m.saveConfig(); err != nil {
		// Roll back the in-memory profile so it doesn't diverge from what's
		// actually persisted on disk.
		m.cli.Config.Set(active, prev)
		return err
	}
	return nil
}

// persistModel records the loaded model id on the active profile and saves.
// No-op when unchanged, so reloading an already-recorded model on launch
// doesn't rewrite the file. Returns any save failure so the caller can avoid
// reporting a false success.
func (m *Model) persistModel() error {
	if m.cli.Overrides.APIURL != "" {
		// See persistStore: a flag URL override must not write ids back onto the
		// saved profile.
		return nil
	}
	active := m.profile
	p, ok := m.cli.Config.Get(active)
	if !ok {
		return nil
	}
	if p.ModelID == m.modelID {
		return nil
	}
	if !sameServer(p.APIURL, m.apiURL) {
		return errServerMoved
	}
	prev := p
	p.ModelID = m.modelID
	m.cli.Config.Set(active, p)
	if err := m.saveConfig(); err != nil {
		m.cli.Config.Set(active, prev)
		return err
	}
	return nil
}

// saveConfig persists the config, returning any write failure so every caller
// must explicitly decide how to surface it — none may report a success
// status/toast once this has returned an error (see beginLoad/endLoad's sibling
// helper below, configSaveErrCmd, which every caller uses to do so
// consistently). It skips the write when the config has no resolved on-disk
// location, so it never guesses a path.
func (m *Model) saveConfig() error {
	if m.cli.Config.Path() == "" {
		return nil
	}
	merges := m.cli.Config.Merges()
	err := m.cli.SaveConfig()
	m.saveRefused = m.saveRefused && err != nil
	if m.cli.Config.Merges() != merges {
		m.refreshProfileRows()
	}
	return err
}

func (m *Model) saveConfigWithSecretCleanup(profile string, all bool, fields ...string) (bool, error) {
	if m.cli.Config.Path() == "" {
		return true, nil
	}
	return m.cli.SaveConfigWithSecretCleanup(profile, all, fields...)
}

// readAfterClash reads the config again after another program changed what we
// were saving, so that the list shows its values and the next save applies to
// them. Every caller has put its own change back by then.
func (m *Model) readAfterClash(err error) {
	var clash *config.ConflictError
	if !errors.As(err, &clash) {
		return
	}
	// A file that can't be read now leaves what is held, and the next save says
	// why.
	if m.cli.Config.Reload() == nil {
		m.populateProfiles()
	}
}

// choiceNotSaved says that the store or model opened will not be remembered.
// It says so once until a save works again: the file that refused one choice
// refuses the next, and the session goes on with each.
func (m *Model) choiceNotSaved(err error) tea.Cmd {
	if errors.Is(err, errServerMoved) {
		if m.movedSaid {
			return nil
		}
		m.movedSaid = true
		return m.wbStatus(toast.Error, "the choice was not remembered: profile "+safeText(m.profile)+" now points at another server")
	}
	// A clash is about one value, not the file, so each is said.
	var clash *config.ConflictError
	if m.saveRefused && !errors.As(err, &clash) {
		return nil
	}
	m.saveRefused = true
	return m.configSaveErrCmd(err)
}

// configSaveErrCmd records a config-save failure as the visible status line
// and returns a command that also pushes it as an error toast, so a failed
// persist is never invisible and never quietly overwritten by a
// success-looking status set immediately after (the bug this fixes: callers
// used to set this status and then unconditionally overwrite it with a
// success message on the very next line).
func (m *Model) configSaveErrCmd(err error) tea.Cmd {
	m.readAfterClash(err)
	m.status = "config not saved: " + err.Error()
	return m.toasts.Push(toast.Error, m.status)
}

// cycleIcons advances the glyph rung nerdfont -> unicode -> off and persists
// the result. It is the escape hatch for a wrong auto-detect guess: no
// reliable Nerd Font probe exists, so some users will land on a rung their
// font can't render, and they need a fix that costs one keystroke rather than
// a trip to the docs.
//
// Cycling always writes a concrete rung, which takes the user out of auto
// permanently — an explicit choice outranks a guess. Setting icons = "auto"
// by hand restores detection.
func (m *Model) cycleIcons() tea.Cmd {
	next := map[icons.Mode]icons.Mode{
		icons.ModeNerdFont: icons.ModeUnicode,
		icons.ModeUnicode:  icons.ModeOff,
		icons.ModeOff:      icons.ModeNerdFont,
	}[icons.Current()]
	names := map[icons.Mode]string{
		icons.ModeNerdFont: "nerdfont",
		icons.ModeUnicode:  "unicode",
		icons.ModeOff:      "off",
	}
	icons.Apply(next)
	m.spinner.Spinner = icons.Spinner()
	m.redraw()
	name := names[next]

	m.cli.Config.Icons = name
	if err := m.saveConfig(); err != nil {
		return m.configSaveErrCmd(err)
	}
	m.status = "glyphs: " + name
	return m.toasts.Push(toast.Info, m.status+" — saved")
}

// setTheme applies the named theme, redraws what caches its colours and
// persists it. mono implies no motion, matching motion.Auto.
func (m *Model) setTheme(name string) tea.Cmd {
	if !m.applyTheme(name) {
		return nil
	}
	m.cli.Config.Theme = name
	if err := m.saveConfig(); err != nil {
		return m.configSaveErrCmd(err)
	}
	m.status = "theme: " + name
	return m.toasts.Push(toast.Info, m.status+" — saved")
}

// applyTheme switches the live theme without persisting it (the palette
// previews with it); it reports whether the theme exists.
func (m *Model) applyTheme(name string) bool {
	if !style.SetTheme(name) {
		return false
	}
	motion.Auto(name, m.cli.Config.MotionMode())
	// The spinner caches its colour at construction.
	m.spinner.Style = lipgloss.NewStyle().Foreground(style.Primary)
	m.redraw()
	return true
}

// redraw draws again everything that caches styled text or glyphs, after the
// theme or the glyph set changes. Each list keeps its cursor, page and find.
func (m *Model) redraw() {
	lists := []*uilist.List{m.profilesList, m.storesList, m.tuplesList, m.modelsList, m.changesList, m.assertionsList, m.historyList}
	at := make([]int, len(lists))
	for i, l := range lists {
		if l != nil {
			at[i] = l.Model.Index()
			l.Restyle()
		}
	}
	// A row waiting to be selected after a reload is left for that reload.
	tupleSelect, assertionSelect := m.pendingTupleSelect, m.pendingAssertionSelect
	m.pendingTupleSelect, m.pendingAssertionSelect = "", ""
	if m.profilesList != nil {
		m.populateProfiles()
	}
	if m.storesList != nil {
		m.storesList.SetItems(m.storeItems())
	}
	if m.tuplesList != nil {
		m.populateTuples()
	}
	if m.changesList != nil {
		m.populateChanges()
	}
	if m.assertionsList != nil {
		m.populateAssertions()
	}
	if m.historyList != nil {
		m.historyList.SetItems(m.historyItems())
	}
	m.pendingTupleSelect, m.pendingAssertionSelect = tupleSelect, assertionSelect
	for i, l := range lists {
		if l != nil {
			l.Model.Select(at[i])
		}
	}
	// The graph, the query form, the open resolution tree and the API log
	// detail are rendered once, too.
	if m.graphVP.Width() != 0 && len(m.graph.Types) > 0 {
		m.graphVP.SetContent(m.renderGraph())
	}
	if m.qform != nil {
		m.rebuildQueryFormKeeping()
	}
	if m.showRes {
		m.refreshResVP()
	}
}

// toggleMotion flips animation on or off and persists the choice.
func (m *Model) toggleMotion() tea.Cmd {
	state := "off"
	var start tea.Cmd
	if motion.Enabled() {
		m.cli.Config.Motion = "off"
		motion.Enable(false)
	} else {
		m.cli.Config.Motion = ""
		motion.Auto(style.Active.Name, "")
		state = "on"
		if !motion.Enabled() {
			state = "off (disabled by the theme or environment)"
		} else {
			// Restart the ambient loop so the online dot breathes at once.
			start = m.clock.StartLoop("breathe", breathePeriod)
		}
	}
	if err := m.saveConfig(); err != nil {
		return tea.Batch(m.configSaveErrCmd(err), start)
	}
	m.status = "motion: " + state
	return tea.Batch(m.toasts.Push(toast.Info, m.status+" — saved"), start)
}

// switchProfile makes name the active profile and reconnects to it.
func (m *Model) switchProfile(name string) tea.Cmd {
	// The ephemeral (seeded) profile isn't in cli.Config, so it can't be
	// resolved or persisted the normal way; reconnect to its in-process server
	// directly instead.
	if name == m.ephemeralProfile {
		if name == m.profile {
			return m.wbStatus(toast.Info, "Already on "+name+".")
		}
		return m.switchToEphemeral()
	}
	if name == m.profile && name == m.cli.Config.Active {
		return m.wbStatus(toast.Info, "Already on profile "+name+".")
	}
	prevOverride := m.cli.Overrides.Profile
	m.cli.Overrides.Profile = name
	// In a seeded session cli.Overrides.APIURL is pinned to the ephemeral
	// endpoint (the guard that keeps seeded ids out of config). Switching to a
	// real profile must actually reach that profile's own server, so lift the
	// pin before resolving; restore it on any failure so a rolled-back switch
	// leaves the ephemeral connection intact.
	prevAPIURL := m.cli.Overrides.APIURL
	if m.ephemeralProfile != "" {
		m.cli.Overrides.APIURL = ""
	}
	r, cl, err := m.resolvedClient()
	if err != nil {
		m.cli.Overrides.Profile = prevOverride
		m.cli.Overrides.APIURL = prevAPIURL
		return m.toastErr("profile", err)
	}
	prevActive := m.cli.Config.Active
	if err := m.cli.Config.Use(name); err != nil {
		m.cli.Overrides.Profile = prevOverride
		m.cli.Overrides.APIURL = prevAPIURL
		return m.toastErr("profile", err)
	}
	saveErr := m.saveConfig()
	if saveErr != nil {
		// The file still names the old one. The session switches all the same:
		// it is the choice that was not kept.
		_ = m.cli.Config.Use(prevActive)
	}
	// An explicit in-TUI switch is more recent than the process's initial
	// --profile/OPENFGA_PROFILE selection. Record it as a session override so
	// Resolve cannot silently reconnect to the old environment-selected
	// profile while the UI claims the newly selected profile is active.
	m.cli.Overrides.Profile = name
	m.profile = name
	cmd := m.activateResolved(r, cl, "switched to profile "+name)
	if saveErr != nil {
		m.readAfterClash(saveErr)
		return tea.Batch(cmd, m.wbStatus(toast.Error,
			"switched to "+name+" for this session; the choice was not saved: "+saveErr.Error()))
	}
	return cmd
}

// switchToEphemeral reconnects the seeded playground back to its throwaway,
// in-process server, presenting it under the ephemeral profile. It re-pins the
// API-URL override (the persist guard) and reuses the seeded client; it never
// touches config on disk.
func (m *Model) switchToEphemeral() tea.Cmd {
	m.cli.Overrides.APIURL = m.ephemeralEndpoint
	r := config.Resolved{
		Profile: m.ephemeralProfile,
		APIURL:  m.ephemeralEndpoint,
		StoreID: m.ephemeralStoreID,
		ModelID: m.ephemeralModelID,
	}
	return m.activateResolved(r, m.ephemeralClient, "switched to "+m.ephemeralProfile)
}

func (m *Model) resolvedClient() (config.Resolved, *openfga.Client, error) {
	r, err := m.cli.Resolve()
	if err != nil {
		return config.Resolved{}, nil, err
	}
	cl, err := client.New(r, client.WithCapture(m.recorder), client.WithTimeout(m.cli.RequestTimeout))
	return r, cl, err
}

func (m *Model) activateResolved(r config.Resolved, cl *openfga.Client, status string) tea.Cmd {
	// Reconnecting supersedes every in-flight generation-tracked read against
	// the old connection; cancel its request context outright rather than
	// waiting for the generation bumps below to make each response stale on
	// arrival.
	m.renewReqCtx()
	m.connGen++
	m.stopOptimizer()
	m.storeCreateGen++
	m.storeDeleteGen++
	m.modelApplyGen++
	m.tupleMutationGen++
	m.assertionWriteGen++
	m.client = cl
	m.profile = r.Profile
	m.apiURL = r.APIURL
	m.movedSaid = false

	// Reset every per-connection field, then adopt the profile's store/model.
	m.dropResultToasts()
	m.storeID, m.storeGone, m.deletedOpen = r.StoreID, false, false
	m.storeName = ""
	m.resize() // Stores takes back the row that said a store was gone
	m.applySandboxWorkspace()
	m.modelID = r.ModelID
	m.modelIsLatest, m.modelIsOlder, m.modelFollows = false, false, false
	m.stores, m.storesLoaded = nil, false
	m.dropOverviews()
	m.dropObjectTuples()
	m.graph, m.modelDSL, m.modelLoaded = fga.Graph{}, "", false
	m.models = nil
	m.tuples, m.tuplesCapped, m.tuplesLoaded = nil, false, false
	m.tupleFilters.reset()
	m.forgetDelete()
	// A "/" find belongs to the rows it was typed against, the same as the /read
	// filter cleared beside it.
	m.tuplesList.ResetFilter()
	m.changes, m.changesLoaded, m.changesKind = nil, false, feedExact
	m.assertions, m.assertOrder, m.assertionsLoaded = nil, nil, false
	m.assertResults = nil
	m.assertSummary = ""
	m.dropKeptAssertion()
	m.history = nil
	m.hasResult = false
	m.setResult(queryResultMsg{})
	m.resetKeptResults()
	m.showRes = false
	m.resFromAssert = false
	m.resTree, m.resCut = nil, false
	m.answersDropped = false
	m.forgetFailures()
	m.answered = false
	m.answer = answerNone // nothing has been heard from this server
	m.storeCreating = false
	m.storeDeleting = false
	m.modelApplying = false
	m.tupleMutating = false
	m.assertionsWriting = false
	m.mutationStatus = ""
	m.queryPendingGen = 0
	m.rebuildQueryForm()
	m.populateProfiles()
	m.populateStores()
	m.status = status

	// Reconnecting fires the same batch of concurrent loads Init() does on
	// first launch (see initialPendingLoads); begin exactly that many so the
	// spinner stays on until all of them land. Bump every per-kind generation
	// this batch (re)dispatches, plus every generation that isn't redispatched
	// here but could still have a request in flight from before the reconnect
	// (the model list, a query, a resolution tree, an assertion run): unlike
	// Init() (a value receiver whose mutations never persist), this is a
	// pointer receiver, so it can — and should — invalidate every one of them.
	// This matters even when the store/model ids happen to be unchanged (e.g.
	// editing the active profile's URL keeps the same persisted store and
	// model ids) — a response from the old connection landing late would
	// otherwise pass every storeID/modelID check and clobber the new
	// connection's view with stale data from a different server. storesGen
	// additionally covers the stores list itself, which has no store id of its
	// own to check.
	m.beginLoad()
	m.storesGen++
	m.modelGen++
	m.tuplesGen++
	m.changesGen++
	m.assertLoadGen++
	m.modelsGen++
	m.queryGen++
	m.cancelWhy()
	m.assertGen++
	m.markLoading(secStores)
	cmds := []tea.Cmd{loadStoresCmd(m.ctxFor(secStores), m.client, m.storesGen)}
	if m.storeID != "" {
		m.beginLoad()
		m.beginLoad()
		m.beginLoad()
		m.beginLoad()
		m.markLoading(secModel, secTuples)
		changes := m.loadChanges()
		cmds = append(cmds,
			m.startModelCmd(),
			m.tuplesReloadCmd(),
			changes,
			m.loadAssertions(m.modelID),
		)
	}
	return tea.Batch(cmds...)
}

// currentStoreName resolves the active store's display name, preferring the
// cached name (set on selection) and otherwise looking it up in the loaded
// stores list — so the footer labels the store as soon as the list arrives.
func (m Model) currentStoreName() string {
	if m.storeName != "" {
		return m.storeName
	}
	for _, s := range m.stores {
		if s.ID == m.storeID {
			return s.Name
		}
	}
	return ""
}

// staleStore reports whether an async load's result belongs to a store other
// than the one now selected — i.e. it was dispatched before a store switch and
// landed late. Such results must be dropped so a previous store's tuples,
// changes, model or assertions don't overwrite the current store's view. A
// blank tag (msg.storeID == "") is treated as current for backward-compatible
// tests that construct messages without a store id.
func staleStore(msgStore, current string) bool {
	return msgStore != "" && msgStore != current
}

// staleModel reports whether an async load's result belongs to a model other
// than the one now active — e.g. a query or assertion run was in flight when
// the user switched models. Same zero-value bypass as staleStore: a blank
// msgModel is treated as current, for tests/messages that don't set one.
func staleModel(msgModel, current string) bool {
	return msgModel != "" && msgModel != current
}

// staleModelKnown is like staleModel but additionally treats an unknown
// current model (current == "", nothing active yet) as "can't tell, don't
// reject" rather than "stale". It's used to compare a response against
// m.modelID (the actively selected model) in handlers whose primary
// comparator is a different, section-local model id (e.g. assertModelID)
// that may legitimately lag m.modelID until that section reloads — a bare
// staleModel(msg.modelID, m.modelID) would wrongly flag every response as
// stale before any model has ever been selected.
func staleModelKnown(msgModel, current string) bool {
	return current != "" && msgModel != "" && msgModel != current
}

// staleGen reports whether an async load's result was superseded by a newer
// request of the same kind against the same store (e.g. the user reselected a
// model, or reran a query, before the previous one finished). A zero msgGen is
// treated as current for backward-compatible tests/messages that don't set a
// generation, so only requests built by the gen-aware command constructors
// actually get checked.
func staleGen(msgGen, current int) bool {
	return msgGen != 0 && msgGen != current
}

// staleCancel reports whether an async read failed only because its
// request-scoped context was cancelled — i.e. renewReqCtx superseded it. That
// is the same category as the staleXxx checks above (this response is no
// longer wanted), not a failure: the user asked for something newer, so it is
// dropped silently instead of surfacing as an error toast, an emptied pane or
// a spurious "connection failed" status.
func staleCancel(err error) bool {
	return errors.Is(err, context.Canceled)
}

func (m Model) mutationOrigin(storeID, modelID string, gen ...int) mutationOrigin {
	mutationGen := 0
	if len(gen) > 0 {
		mutationGen = gen[0]
	}
	name := ""
	if storeID == m.storeID {
		name = m.storeName
	}
	return mutationOrigin{
		storeName: name,
		connGen:   m.connGen,
		gen:       mutationGen,
		profile:   m.profile,
		storeID:   storeID,
		modelID:   modelID,
	}
}

// staleMutation keeps zero-valued origins accepted for compatibility with
// direct unit-test messages, while every real command carries full identity.
func (m Model) staleMutation(origin mutationOrigin, currentGen int) bool {
	if origin.connGen != 0 && origin.connGen != m.connGen {
		return true
	}
	if origin.gen != 0 && origin.gen != currentGen {
		return true
	}
	if origin.profile != "" && origin.profile != m.profile {
		return true
	}
	if staleStore(origin.storeID, m.storeID) {
		return true
	}
	return staleModelKnown(origin.modelID, m.modelID)
}

// renewReqCtx cancels the previous request-scoped context (if any) and
// installs a fresh one derived from m.ctx, so every command still running
// under the old context loses it and returns early instead of running to
// completion.
//
// Only call it where a whole batch of in-flight work is both superseded and
// re-dispatched: selectStore (bumps all eight store-scoped read generations,
// restarts the four loads) and activateResolved (reconnect). Cancelling
// somewhere that invalidates only *part* of what's in flight would kill live
// requests nothing re-issues — see clearResourcePending for the case that bit
// us, and loadStoresCmd for the read kept off this context for the same
// reason. It is also called once from newModel to install the first context.
func (m *Model) renewReqCtx() {
	if m.reqCancel != nil {
		m.reqCancel()
	}
	m.reqCtx, m.reqCancel = context.WithCancel(m.ctx)
	m.cancelPath()
	m.cancelEditor() // its file belongs to the store or connection before
}

// beginLoad registers one more in-flight async load, keeping the spinner
// (loading) on until every one of them has completed. Callers that dispatch
// several concurrent commands as one logical action (e.g. selecting a store
// fires four loads at once) must call this once per command — a single call
// covering all of them would let the spinner stop the moment the first of
// several sibling responses lands, while the others are still in flight.
func (m *Model) beginLoad() {
	m.pendingLoads++
	m.loading = true
}

// endLoad marks one in-flight async load as finished. It must be called
// unconditionally for every completion message — including ones dropped as
// stale — since the request genuinely finished and its slot must be freed;
// leaving it pending would strand the spinner on.
func (m *Model) endLoad() {
	if m.pendingLoads > 0 {
		m.pendingLoads--
	}
	m.loading = m.pendingLoads > 0
}

// loadGen is the generation a current load of sec carries.
func (m Model) loadGen(sec section) int {
	switch sec {
	case secStores:
		return m.storesGen
	case secModel:
		return m.modelGen
	case secTuples:
		return m.tuplesGen
	case secAssertions:
		return m.assertLoadGen
	}
	return m.changesGen
}

// markLoading notes a load sent for each of secs under its current generation.
// Bumping a generation leaves the mark behind, so a replaced load blocks nothing.
func (m *Model) markLoading(secs ...section) {
	for _, sec := range secs {
		m.loadingGen[sec] = m.loadGen(sec)
		m.startWait(sec)
	}
}

// loadAssertions marks and builds the load of modelID's assertions, which may
// not be the model in the header yet, so r compares with the one asked for.
func (m *Model) loadAssertions(modelID string) tea.Cmd {
	m.markLoading(secAssertions)
	m.assertAsked = modelID
	return loadAssertionsCmd(m.ctxFor(secAssertions), m.client, m.storeID, modelID, m.assertLoadGen)
}

// loadLanded clears sec's mark when the answer is that of the marked load.
func (m *Model) loadLanded(sec section, gen int) {
	if !staleGen(gen, m.loadGen(sec)) {
		m.loadingGen[sec] = 0
	}
}

// sectionLoading reports a load in flight that r would only repeat.
func (m Model) sectionLoading(sec section) bool {
	if sec == secChanges {
		return m.changesLoading == m.changesGen
	}
	// Assertions belong to a model: a load that named another one is replaced.
	if sec == secAssertions && m.assertAsked != "" && m.assertAsked != m.modelID {
		return false
	}
	return m.loadingGen[sec] == m.loadGen(sec)
}

// addressInUse is the server this session talks to when a flag or the
// environment points the active profile somewhere else than it was saved with,
// and "" for any other profile.
func (m Model) addressInUse(profile string) string {
	p, _ := m.cli.Config.Get(profile)
	if profile != m.profile || m.apiURL == "" || p.APIURL == "" || p.APIURL == m.apiURL {
		return ""
	}
	return m.apiURL
}

// activeAPIURL is the API URL the current connection targets: a one-shot flag
// override if present, otherwise the active profile's saved URL. Used to name
// the unreachable server in the error empty-state.
func (m Model) activeAPIURL() string {
	if m.apiURL != "" {
		return m.apiURL
	}
	return config.DefaultAPIURL
}

func boolWord(b bool) string {
	if b {
		return "allowed"
	}
	return "denied"
}

func short(id string) string {
	if len(id) > 14 {
		return id[:10] + "…"
	}
	return id
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	if reason := tokenReason(err); reason != "" {
		return reason
	}
	// An API error's own text is "METHOD URL: status code message"; the
	// server's message is what the user can act on.
	var apiErr *openfga.ErrorResponse
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.Message != "":
			return safeMultiline(apiErr.Message)
		case apiErr.Code != "":
			return safeMultiline(apiErr.Code)
		}
	}
	return safeMultiline(apilog.RedactText(err.Error()))
}

// tupleWriteErrStr is errStr for a failed tuple write. When the server says the
// tuple already exists it leads with that in the TUI's tuple notation, built
// from what the user submitted, and keeps the server's text below as detail.
// The match is on the message because a server that reports the failure as an
// internal error sends no error code to match on.
func tupleWriteErrStr(err error, draft []string) string {
	raw := errStr(err)
	var apiErr *openfga.ErrorResponse
	if !errors.As(err, &apiErr) || !strings.Contains(apiErr.Message, "cannot write a tuple which already exists") || len(draft) < 3 {
		return raw
	}
	key, perr := tupleKeyFromDraft(draft)
	if perr != nil {
		return raw
	}
	return "tuple " + fga.FormatTuple(key) + " already exists"
}

// tupleKeyFromDraft builds the tuple a Write Tuple form submission stands for,
// condition included, so the write and any message about it share one key.
func tupleKeyFromDraft(vals []string) (openfga.TupleKey, error) {
	key, err := fga.ParseTuple(vals[0], vals[1], vals[2])
	if err != nil {
		return key, err
	}
	// The condition fields exist only for models with conditions.
	if len(vals) >= 5 {
		cond, err := parseCondition(vals[3], vals[4])
		if err != nil {
			return key, err
		}
		key.Condition = cond
	}
	return key, nil
}

func safeText(s string) string {
	return style.SanitizeValue(s)
}

// safeURL is a server's address made safe to draw, without any password in it.
func safeURL(raw string) string {
	return safeText(cli.RedactedURL(raw))
}

func safeMultiline(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = safeText(lines[i])
	}
	return strings.Join(lines, "\n")
}

// isConnErr reports whether err looks like a network-level failure (refused
// connection, DNS lookup failure, timeout) rather than a normal API error
// response (validation, auth, not-found, …), which the SDK returns as typed
// *openfga.ErrorResponse variants carrying an actual HTTP status. There is no
// existing error-classification helper in the codebase to key off, so this is
// a minimal heuristic: first the idiomatic net.Error check (matches the
// *url.Error the standard http.Client wraps transport failures in), then a
// substring fallback for anything that slips through unwrapped.
func isConnErr(err error) bool {
	if err == nil {
		return false
	}
	// A token server that answered was reached, though the error comes wrapped
	// as a transport one.
	if _, _, ok := tokenAnswer(err); ok {
		return false
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{
		"connection refused", "no such host", "network is unreachable",
		"i/o timeout", "connection reset", "broken pipe",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// dropKeptAssertion forgets the original of a refused edit. Not while its form
// is open: the save takes the tuples' conditions from it.
func (m *Model) dropKeptAssertion() {
	if m.assertAsNew && m.formKind != formWriteAssertion {
		m.assertEditing, m.assertAsNew = nil, false
	}
}
