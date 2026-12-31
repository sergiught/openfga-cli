package playground

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	transformer "github.com/openfga/language/pkg/go/transformer"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
)

// Display caps: the playground loads at most this many rows for the tuples and
// changes panes. A note is shown when the cap hides further rows.
const (
	tuplesDisplayCap  = 500
	changesDisplayCap = 200
	// tuplesPageSize is the /read page size the tuples pane requests; ReadAll
	// pages until the display cap is reached.
	tuplesPageSize = 100
)

// --- async messages ---

// bootNoticeMsg carries a one-time startup notice to the Update loop, where the
// toast can actually be pushed (Init's receiver mutations are discarded).
type bootNoticeMsg struct {
	text  string
	stays bool // until a key or a click, as the first-run hint does
}

type storesLoadedMsg struct {
	gen int // stores-list generation the load ran under, to drop a response
	// superseded by a newer stores dispatch — a reconnect (profile switch or
	// active-profile edit), or another same-connection refresh (manual reload,
	// create/delete) — see Model.storesGen
	stores []openfga.Store
	err    error
}

type modelLoadedMsg struct {
	storeID string // store the load ran against, to drop results from a stale store
	gen     int    // request generation the load ran under, to drop a response
	// superseded by a newer model request against the same store (e.g. two
	// quick picks in the model switcher, or "r" pressed twice in a row)
	modelID string
	graph   fga.Graph
	dsl     string
	latest  bool // the store's newest model
	older   bool // the store named a newer one; neither is set where it did not say
	err     error
}

type modelsListedMsg struct {
	storeID string // store the load ran against, to drop results from a stale store
	gen     int    // request generation the load ran under, to drop a response
	// superseded by a newer list request against the same store (e.g. the
	// model switcher closed and reopened before the first list landed) — kept
	// distinct from modelGen since picking a model must not invalidate an
	// in-flight list request, and vice versa
	models []openfga.AuthorizationModel
	err    error
	capped bool // the store holds older ones than these
	// before is the version under the last one of a capped list.
	before *openfga.AuthorizationModel
}

type tuplesLoadedMsg struct {
	storeID string // store the load ran against, to drop results from a stale store
	gen     int    // request generation the load ran under, to drop a response
	// superseded by a newer tuples load against the same store (e.g. a manual
	// reload racing the reload a tuple write already triggers)
	tuples []openfga.Tuple
	capped bool        // more rows exist than were loaded (hit the display cap)
	filter tupleFilter // the /read filter these rows are the result of
	err    error
}

type changesLoadedMsg struct {
	storeID string // store the load ran against, to drop results from a stale store
	gen     int    // request generation the load ran under, to drop a response
	// superseded by a newer changes load against the same store (e.g. a manual
	// reload racing the lazy first-entry load)
	feed changeFeed
	err  error
}

type assertionsLoadedMsg struct {
	storeID string // store the load ran against, to drop results from a stale store
	modelID string // model the load resolved to, to drop a response for a model
	// that stopped being current before it landed (see resolveAssertModel)
	gen int // request generation the load ran under, to drop a response
	// superseded by a newer assertions load against the same store/model (e.g.
	// a manual reload racing the reload a write already triggers) — kept
	// distinct from assertGen (assertion runs) since those are different
	// requests entirely
	assertions []openfga.Assertion
	err        error
}

type assertTestMsg struct {
	storeID string // store the run ran against, to drop a stale response
	modelID string // model the run ran against, to drop a stale response
	gen     int    // request generation, to drop a response superseded by a
	// newer assertion run (single or full) against the same store/model
	results []assertResult
	passed  int
	total   int
	err     error
}

// assertOneMsg carries the result of running a single assertion by index.
type assertOneMsg struct {
	storeID string // store the run ran against, to drop a stale response
	modelID string // model the run ran against, to drop a stale response
	gen     int    // request generation, to drop a response superseded by a
	// newer assertion run against the same store/model
	idx    int
	result assertResult
	err    error
}

// testsRanMsg carries the outcome of a hermetic Tests-section run (see
// runSuiteCmd) — the whole workspace, or a single file filtered via its stem.
type testsRanMsg struct {
	gen     int // the workbench runGen the run started under
	results *modeltest.Results
	err     error
	// ws is the workspace as it was read for this run.
	ws *modeltest.Workspace
	// model is the DSL the tests ran with, "" for the files' own.
	model string
	// filter is what the run was restricted to, "" for the whole suite.
	filter string
}

// testFileEditedMsg is delivered when the user's external editor (launched via
// tea.ExecProcess to edit or create a test file) exits. path is the file that
// was edited; err carries any failure from launching/running the editor.
type testFileEditedMsg struct {
	path string
	// created is set for a file that "new test" has just made.
	created bool
	err     error
}

// mutationOrigin identifies the live connection and resource selection that
// dispatched a mutation. A completion carrying an older origin is ignored.
type mutationOrigin struct {
	connGen int
	gen     int
	profile string
	server  string // its address
	storeID string
	modelID string
	// storeName is for saying where a write went once the store has been left.
	storeName string
}

// assertionsWrittenMsg reports the outcome of replacing a model's assertion set.
type assertionsWrittenMsg struct {
	origin  mutationOrigin
	modelID string
	// added is the set an add wrote, the new one last. Only the command knows it.
	added []openfga.Assertion
	// changed says set is what an edit or a delete wrote over the server's set.
	changed, deleted bool
	set              []openfga.Assertion
	// copying says set came from copying the previous version's: how many were
	// added, and how many no longer fit.
	copying         bool
	copied, dropped int
	kept            int // asked already, expecting the other answer
	err             error
}

// assertionSavedMsg reports the outcome of saving a check's answer as an
// assertion.
type assertionSavedMsg struct {
	origin  mutationOrigin
	modelID string
	asked   openfga.Assertion // what was to be saved
	// same and opposite say the question was asserted already, so nothing was
	// written: with that expectation, or with the other one.
	same, opposite bool
	assertions     []openfga.Assertion // the set written, asked last
	err            error
}

// resolutionMsg carries the parsed Expand (userset) tree for a check.
type resolutionMsg struct {
	storeID string // store the load ran against, to drop a stale response
	modelID string // model the load ran against, to drop a stale response
	gen     int    // request generation, to drop a response superseded by a
	// newer resolution request against the same store/model
	root *fga.ResNode
	cut  bool // some branch was not checked
	err  error
}

type assertResult struct {
	ran      bool
	expected bool
	got      bool
	pass     bool
	label    string
	ms       int64
	errored  bool  // the run ended without an answer
	err      error // why it could not be run, when errored
}

type storeCreatedMsg struct {
	origin mutationOrigin
	store  openfga.Store
	err    error
}

type storeDeletedMsg struct {
	origin mutationOrigin
	id     string
	err    error
}

type modelAppliedMsg struct {
	copy      *modelCopy // the assertion copy that followed, nil with none
	behind    int        // assertions the version written over holds
	wasLatest bool       // that version was the newest

	origin  mutationOrigin
	sent    string // the model as it was sent
	modelID string
	err     error
	// optimized is the number of optimizer rewrites written; 0 for an editor apply.
	optimized int
}

type tupleWrittenMsg struct {
	origin  mutationOrigin
	deleted bool
	err     error
	key     openfga.TupleKey
}

type queryResultMsg struct {
	storeID string // store the query ran against, to drop a stale response
	modelID string // model the query ran against, to drop a stale response
	gen     int    // request generation, to drop a response superseded by a
	// newer query submission or rerun against the same store/model
	logged bool // a request for this answer was in the API log when it came
	title  string
	lines  []string
	ok     bool
	badge  bool
	err    error
	ms     int64     // latency of the query, from command build to result
	vals   [3]string // the three field values the query ran with, in form order
	mode   string    // mode the query ran under (from queryModes)
	qctx   queryCtx  // ABAC context + contextual tuples the query ran with (for history rerun)
	// What grants an allowed check, kept with its verdict.
	path    *accessPath
	finding bool // the search for it is running
	// ofField says a field's own validation blocked the submit: err is that
	// message and field is its index in the form.
	ofField bool
	field   int
	// unchecked are the relations list-relations could not decide, why is what
	// the server said about them, and note is why in the screen's words.
	unchecked []string
	why       error
	note      string
	top       int // the first row of a long list in view
	seq       int // tells one stored result from the next; see setResult
	// pick is the chosen name of a list, counted from 1, and 0 for none. away
	// is that the keys are elsewhere, which the choice is drawn by.
	pick int
	away bool
}

// --- command builders ---

// loadStoresCmd is the one read deliberately dispatched with the program
// context rather than the request-scoped one: the stores list is
// connection-scoped, not store-scoped, so selectStore — which renews the
// request context — must not cancel a refresh that is still current and that
// it does not re-issue. It stays protected by storesGen, and it is a single
// cheap list call, so letting a superseded one run to completion costs nothing
// worth a scope exception.
func loadStoresCmd(ctx context.Context, cl *openfga.Client, gen int) tea.Cmd {
	return func() tea.Msg {
		var stores []openfga.Store
		for st, err := range client.AllStores(ctx, cl) {
			if err != nil {
				return storesLoadedMsg{gen: gen, err: err}
			}
			stores = append(stores, st)
		}
		return storesLoadedMsg{gen: gen, stores: stores}
	}
}

// storeCheckedMsg is the server's answer about the open store, asked for when
// a list of stores did not hold it.
type storeCheckedMsg struct {
	gen     int // the stores list that raised the question
	storeID string
	name    string
	err     error
}

func checkStoreCmd(ctx context.Context, cl *openfga.Client, gen int, storeID string) tea.Cmd {
	return func() tea.Msg {
		st, err := cl.Stores.Get(ctx, storeID)
		msg := storeCheckedMsg{gen: gen, storeID: storeID, err: err}
		if err == nil {
			msg.name = st.Name
		}
		return msg
	}
}

func modelToDSL(m *openfga.AuthorizationModel) string {
	if m == nil {
		return ""
	}
	jsonBytes, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	dsl, err := transformer.TransformJSONStringToDSL(string(jsonBytes))
	if err != nil || dsl == nil {
		return ""
	}
	return *dsl
}

func loadModelCmd(ctx context.Context, cl *openfga.Client, storeID string, gen int) tea.Cmd {
	return func() tea.Msg {
		m, err := cl.AuthorizationModels.ReadLatest(ctx, openfga.WithStore(storeID))
		if err != nil {
			return modelLoadedMsg{storeID: storeID, gen: gen, err: err}
		}
		return modelLoadedMsg{storeID: storeID, gen: gen, modelID: m.ID, graph: fga.ParseModel(m), dsl: modelToDSL(m), latest: true}
	}
}

func loadModelByIDCmd(ctx context.Context, cl *openfga.Client, storeID, modelID string, gen int) tea.Cmd {
	return func() tea.Msg {
		m, err := cl.AuthorizationModels.Get(ctx, modelID, openfga.WithStore(storeID))
		if err != nil {
			return modelLoadedMsg{storeID: storeID, gen: gen, modelID: modelID, err: err}
		}
		// Learn whether this model is the store's newest so the top bar's
		// "(not latest)" is correct even before the full model list is loaded
		// (e.g. when restoring a persisted model on startup).
		var latest, older bool
		if newest, lerr := cl.AuthorizationModels.ReadLatest(ctx, openfga.WithStore(storeID)); lerr == nil {
			latest = newest.ID == m.ID
			older = !latest
		}
		return modelLoadedMsg{storeID: storeID, gen: gen, modelID: m.ID, graph: fga.ParseModel(m), dsl: modelToDSL(m), latest: latest, older: older}
	}
}

// modelsDisplayCap is the most versions the model picker lists. The store gives
// them newest first, each one whole, so reading them all can take seconds.
const modelsDisplayCap = 100

func loadModelsCmd(ctx context.Context, cl *openfga.Client, storeID string, gen int) tea.Cmd {
	return func() tea.Msg {
		var models []openfga.AuthorizationModel
		capped := false
		var before *openfga.AuthorizationModel
		for m, err := range cl.AuthorizationModels.All(ctx, nil, openfga.WithStore(storeID)) {
			if err != nil {
				return modelsListedMsg{storeID: storeID, gen: gen, err: err}
			}
			if len(models) == modelsDisplayCap {
				capped, before = true, &m
				break
			}
			models = append(models, m)
		}
		return modelsListedMsg{storeID: storeID, gen: gen, models: models, capped: capped, before: before}
	}
}

// tupleFilter is the tuples section's server-side /read filter. It is the same
// type the CLI's `tuples read` builds, so the two surfaces cannot drift on what
// a filter is or which ones the server will take.
type tupleFilter = fga.ReadFilter

// tupleFilters tracks the tuples section's filter across the three states it
// can be in at once. They differ only while a submit is in flight, and after
// the server refuses one.
type tupleFilters struct {
	// applied is the filter the rows in m.tuples were read with. The header,
	// the count and the empty-state hint all describe what is on screen, so
	// they read this one.
	applied tupleFilter
	// wanted is the filter the next read sends. Every reload path dispatches
	// it, so a reload racing a submit cannot drop the submitted filter.
	wanted tupleFilter
	// draft is what the form offers for editing. It outlives a rejection, so a
	// filter the server refused comes back for a fix instead of being retyped.
	draft tupleFilter
	// answered records whether the read that backed out of wanted reached the
	// server at all. Only meaningful while draft and wanted differ, and recorded
	// rather than re-read, because the connection can recover before the user
	// reopens the form — at which point a dead socket would read as a refusal.
	answered bool
	// reason is what the server said, kept for the same reason as the draft: the
	// toast carrying it has faded by the time the user reopens the form.
	reason string
}

// request records a submitted filter as the one to read with next.
func (s *tupleFilters) request(f tupleFilter) { s.wanted, s.draft = f, f }

// confirm adopts a filter the server has answered for. It is always the wanted
// one: every dispatch site bumps tuplesGen before building its load (Init is the
// exception, and it is the first, with nothing in flight to race), so at most
// one load exists per generation and older ones are dropped as stale. A draft that no longer matches
// wanted is left alone — reject() is the only thing that pulls the two apart,
// and the refused text is still owed to the user until they replace it.
func (s *tupleFilters) confirm(f tupleFilter) {
	keepDraft := s.draft != s.wanted
	s.applied, s.wanted = f, f
	if !keepDraft {
		s.draft = f
	}
}

// reject backs out of a filter the read failed on: later reloads go back to
// reading what is already on screen, while the draft keeps the user's text.
// answered separates a filter the server refused from one whose read never got
// there — the same backing out, a different thing to tell the user.
func (s *tupleFilters) reject(answered bool, reason string) {
	if s.wanted == s.applied {
		// Nothing was in flight to back out of, so this failure belongs to some
		// later read and says nothing about the draft. Recording it here would
		// relabel a filter the server refused as one that never reached it.
		return
	}
	if !s.wanted.Active() {
		// A refused clear leaves nothing to fix: keeping the blank draft would
		// offer an empty form over a filter that is still applied, with no way
		// back to it.
		s.wanted, s.draft = s.applied, s.applied
		return
	}
	s.wanted, s.answered, s.reason = s.applied, answered, reason
}

// tupleReadRequest builds the tuples pane's /read request — the same shape the
// CLI's `tuples read` sends.
func tupleReadRequest(f tupleFilter) *openfga.ReadRequest {
	return &openfga.ReadRequest{PageSize: tuplesPageSize, TupleKey: f.TupleKey()}
}

// tuplesReloadCmd builds a tuples reload. Every reload path goes through it so
// none can drift back to reading the applied filter instead of the wanted one —
// they differ only when a reload races a filter submit, which is exactly when
// the difference is hard to notice. Callers still own beginLoad and the
// generation bump, since most of them dispatch several loads at once.
func (m Model) tuplesReloadCmd() tea.Cmd {
	return loadTuplesCmd(m.ctxFor(secTuples), m.client, m.storeID, m.tupleFilters.wanted, m.tuplesGen)
}

func loadTuplesCmd(ctx context.Context, cl *openfga.Client, storeID string, f tupleFilter, gen int) tea.Cmd {
	return func() tea.Msg {
		var tuples []openfga.Tuple
		req := tupleReadRequest(f)
		capped := false
		for t, err := range cl.Tuples.ReadAll(ctx, req, openfga.WithStore(storeID)) {
			if err != nil {
				return tuplesLoadedMsg{storeID: storeID, gen: gen, err: err}
			}
			if len(tuples) >= tuplesDisplayCap {
				capped = true // at least one more row exists beyond the cap
				break
			}
			tuples = append(tuples, t)
		}
		// The filter is echoed back so the model only adopts it once the server
		// has accepted it — see the tuplesLoadedMsg handler.
		return tuplesLoadedMsg{storeID: storeID, gen: gen, tuples: tuples, capped: capped, filter: f}
	}
}

// loadChangesCmd reads the latest changes, what a debugging user wants to see,
// without draining the feed. now is where the search for them starts.
func loadChangesCmd(ctx context.Context, cl *openfga.Client, storeID string, gen int, now time.Time) tea.Cmd {
	return func() tea.Msg {
		feed, err := readLatestChanges(ctx, storeChangesReader(cl, storeID), now, changesDisplayCap, changesRequestCap)
		return changesLoadedMsg{storeID: storeID, gen: gen, feed: feed, err: err}
	}
}

// startChangesLoad cancels any running changes search and marks one in flight
// for the current generation. It also settles a pending invalidation.
func (m *Model) startChangesLoad() {
	m.cancelChangesLoad()
	m.changesCtx, m.changesCancel = context.WithCancel(m.reqCtx)
	m.changesLoading = m.changesGen
	m.loadSince[secChanges] = m.clock.Now()
	m.changesStale = false
}

func (m Model) changesCmd() tea.Cmd {
	return loadChangesCmd(m.changesCtx, m.client, m.storeID, m.changesGen, m.clock.Now())
}

// loadChanges is startChangesLoad and its command, for Update.
func (m *Model) loadChanges() tea.Cmd {
	m.startChangesLoad()
	return m.changesCmd()
}

func (m *Model) cancelChangesLoad() {
	if m.changesCancel != nil {
		m.changesCancel()
	}
}

func loadAssertionsCmd(ctx context.Context, cl *openfga.Client, storeID, modelID string, gen int) tea.Cmd {
	return func() tea.Msg {
		id := modelID
		if id == "" {
			m, err := cl.AuthorizationModels.ReadLatest(ctx, openfga.WithStore(storeID))
			if err != nil {
				return assertionsLoadedMsg{storeID: storeID, gen: gen, err: err}
			}
			id = m.ID
		}
		res, err := cl.Assertions.Read(ctx, id, openfga.WithStore(storeID))
		if err != nil {
			return assertionsLoadedMsg{storeID: storeID, modelID: id, gen: gen, err: err}
		}
		return assertionsLoadedMsg{storeID: storeID, modelID: id, gen: gen, assertions: res.Assertions}
	}
}

// checkAssertion runs a single assertion's Check and scores it against the
// expectation.
func checkAssertion(ctx context.Context, cl *openfga.Client, storeID, modelID string, a openfga.Assertion) (assertResult, error) {
	var ct *openfga.ContextualTupleKeys
	if len(a.ContextualTuples) > 0 {
		ct = &openfga.ContextualTupleKeys{TupleKeys: a.ContextualTuples}
	}
	cr, err := cl.Relationships.Check(ctx, &openfga.CheckRequest{
		TupleKey: a.TupleKey, ContextualTuples: ct, Context: a.Context,
	}, openfga.WithStore(storeID), openfga.WithAuthorizationModel(modelID))
	if err != nil {
		return assertResult{}, err
	}
	return assertResult{
		ran:      true,
		label:    a.TupleKey.User + " " + a.TupleKey.Relation + " " + a.TupleKey.Object,
		expected: a.Expectation, got: cr.Allowed, pass: cr.Allowed == a.Expectation,
	}, nil
}

func runAssertionsCmd(ctx context.Context, cl *openfga.Client, storeID, modelID string, assertions []openfga.Assertion, gen int) tea.Cmd {
	return func() tea.Msg {
		results := make([]assertResult, len(assertions))
		passed := 0
		for i, a := range assertions {
			r, err := checkAssertion(ctx, cl, storeID, modelID, a)
			if err != nil {
				if endsRun(err) {
					// The run stops here: the rest were not tried.
					results[i] = assertResult{errored: true, err: err}
					return assertTestMsg{storeID: storeID, modelID: modelID, gen: gen, results: results, err: err}
				}
				// Only this one could not be evaluated: the others still run.
				r = assertResult{errored: true, err: err}
			}
			results[i] = r
			if r.pass {
				passed++
			}
		}
		return assertTestMsg{storeID: storeID, modelID: modelID, gen: gen, results: results, passed: passed, total: len(assertions)}
	}
}

// endsRun reports a failed check that says nothing about its assertion alone:
// the others would fail the same way.
func endsRun(err error) bool {
	var apiErr *openfga.ErrorResponse
	return staleCancel(err) || isConnErr(err) || isPermissionErr(err) ||
		errors.As(err, &apiErr) && apiErr.StatusCode() == http.StatusTooManyRequests
}

// runOneAssertionCmd runs a single assertion by index and reports its result.
func runOneAssertionCmd(ctx context.Context, cl *openfga.Client, storeID, modelID string, idx int, a openfga.Assertion, gen int) tea.Cmd {
	return func() tea.Msg {
		start := time.Now()
		r, err := checkAssertion(ctx, cl, storeID, modelID, a)
		r.ms = time.Since(start).Milliseconds()
		if err != nil {
			return assertOneMsg{storeID: storeID, modelID: modelID, gen: gen, idx: idx, err: err}
		}
		return assertOneMsg{storeID: storeID, modelID: modelID, gen: gen, idx: idx, result: r}
	}
}

// runSuiteCmd reads ws's files again and runs its tests (or, with filter set,
// just those matching it — see modeltest.FileStem) against a fresh embedded
// OpenFGA engine, hermetic from and independent of the seeded/live server this
// playground session is otherwise connected to. filter is passed straight
// through to modeltest.Options.Run. model, when set, is the DSL of the model the
// tests run with in place of the files' own.
func runSuiteCmd(ctx context.Context, ws *modeltest.Workspace, model, filter string, gen int) tea.Cmd {
	return func() tea.Msg {
		ws, err := modeltest.Reload(ws)
		if err != nil {
			return testsRanMsg{gen: gen, err: err}
		}
		res := &modeltest.Results{}
		if ws.HasTests(filter) {
			var serverOpts map[string]any
			if ws.Manifest != nil {
				serverOpts = ws.Manifest.Server
			}
			eng, err := modeltest.NewEmbeddedEngine(serverOpts)
			if err != nil {
				return testsRanMsg{gen: gen, err: err}
			}
			defer func() { _ = eng.Close() }()

			opts := modeltest.Options{Run: filter, Coverage: true, Engine: eng}
			if model != "" {
				if opts.Model, err = modeltest.LoadModelBytes([]byte(model)); err != nil {
					return testsRanMsg{gen: gen, err: err}
				}
			}
			res, err = modeltest.Run(ctx, ws, opts)
			if err != nil {
				return testsRanMsg{gen: gen, err: err}
			}
		}
		unread := ws.Unread(filter)
		res.Tests = append(res.Tests, unread...)
		res.Summary.Total += len(unread)
		res.Summary.Failed += len(unread)
		return testsRanMsg{gen: gen, ws: ws, results: res, model: model, filter: filter}
	}
}

// changeAssertionCmd is an edit or, with now nil, a delete of was. A write
// replaces the whole set with no version check, so the set is read first and
// only that entry is changed: what others added meanwhile stays. If was is not
// there as it was, nothing is written.
func changeAssertionCmd(ctx context.Context, cl *openfga.Client, origin mutationOrigin, was openfga.Assertion, now *openfga.Assertion) tea.Cmd {
	return func() tea.Msg {
		out := assertionsWrittenMsg{origin: origin, modelID: origin.modelID, changed: true, deleted: now == nil}
		if out.modelID == "" {
			m, err := cl.AuthorizationModels.ReadLatest(ctx, openfga.WithStore(origin.storeID))
			if err != nil {
				out.err = err
				return out
			}
			out.modelID = m.ID
		}
		res, err := cl.Assertions.Read(ctx, out.modelID, openfga.WithStore(origin.storeID))
		if err != nil {
			out.err = err
			return out
		}
		set := res.Assertions
		i := indexAssertion(set, was)
		switch {
		case i < 0 && now == nil:
			out.err = errDeleteGone
			return out
		case i < 0:
			out.err = errEditGone
			return out
		case now == nil:
			set = slices.Delete(set, i, i+1)
		default:
			set[i] = *now
		}
		req := &openfga.WriteAssertionsRequest{Assertions: set}
		if out.err = cl.Assertions.Write(ctx, out.modelID, req, openfga.WithStore(origin.storeID)); out.err == nil {
			out.set = set
		}
		return out
	}
}

// goneError is a sentence shown as it is: the entry a write was for is not on
// the server any more.
type goneError string

func (e goneError) Error() string { return string(e) }

const (
	errEditGone   goneError = "This assertion was changed or deleted on the server; nothing saved."
	errDeleteGone goneError = "This assertion was changed or deleted on the server; nothing deleted."
)

// saveAsNew follows errEditGone where the form is still open.
const saveAsNew = "Save again to add yours as a new one."

// addAssertionCmd is the form's add: a goes after the assertions origin's model
// holds now. A write replaces the whole set, and the list on screen may be
// empty or old, so the set is read first.
func addAssertionCmd(ctx context.Context, cl *openfga.Client, origin mutationOrigin, a openfga.Assertion) tea.Cmd {
	return func() tea.Msg {
		id := origin.modelID
		if id == "" {
			m, err := cl.AuthorizationModels.ReadLatest(ctx, openfga.WithStore(origin.storeID))
			if err != nil {
				return assertionsWrittenMsg{origin: origin, err: err}
			}
			id = m.ID
		}
		res, err := cl.Assertions.Read(ctx, id, openfga.WithStore(origin.storeID))
		if err != nil {
			return assertionsWrittenMsg{origin: origin, modelID: id, err: err}
		}
		set := append(res.Assertions, a)
		req := &openfga.WriteAssertionsRequest{Assertions: set}
		if err := cl.Assertions.Write(ctx, id, req, openfga.WithStore(origin.storeID)); err != nil {
			return assertionsWrittenMsg{origin: origin, modelID: id, err: err}
		}
		return assertionsWrittenMsg{origin: origin, modelID: id, added: set}
	}
}

// saveAssertionCmd adds a to the assertions of origin's model, unless one asks
// the same question already. A write replaces the whole set, so it is read
// first.
func saveAssertionCmd(ctx context.Context, cl *openfga.Client, origin mutationOrigin, a openfga.Assertion) tea.Cmd {
	return func() tea.Msg {
		out := assertionSavedMsg{origin: origin, modelID: origin.modelID, asked: a}
		if out.modelID == "" {
			m, err := cl.AuthorizationModels.ReadLatest(ctx, openfga.WithStore(origin.storeID))
			if err != nil {
				out.err = err
				return out
			}
			out.modelID = m.ID
		}
		res, err := cl.Assertions.Read(ctx, out.modelID, openfga.WithStore(origin.storeID))
		if err != nil {
			out.err = err
			return out
		}
		asked, opposite := assertionQuestion(a), false
		for _, have := range res.Assertions {
			if assertionQuestion(have) != asked {
				continue
			}
			if have.Expectation == a.Expectation {
				out.same = true
				return out
			}
			opposite = true
		}
		if opposite {
			out.opposite = true
			return out
		}
		set := append(res.Assertions, a)
		req := &openfga.WriteAssertionsRequest{Assertions: set}
		if out.err = cl.Assertions.Write(ctx, out.modelID, req, openfga.WithStore(origin.storeID)); out.err == nil {
			out.assertions = set
		}
		return out
	}
}

// indexAssertion is where set holds a, or -1. Empty and absent are one thing
// and numbers count by value: what was just saved differs that way from the
// server's copy of it.
func indexAssertion(set []openfga.Assertion, a openfga.Assertion) int {
	want := assertionQuestion(a)
	return slices.IndexFunc(set, func(b openfga.Assertion) bool {
		return b.Expectation == a.Expectation && assertionQuestion(b) == want
	})
}

// assertionQuestion is what a asks, as one comparable string: its tuple, its
// context and its contextual tuples in any order. An empty one is none.
func assertionQuestion(a openfga.Assertion) string {
	// Marshalling cannot fail: every value here was decoded from JSON.
	tuples := make([]string, len(a.ContextualTuples))
	for i, t := range a.ContextualTuples {
		b, _ := json.Marshal(t)
		tuples[i] = string(b)
	}
	slices.Sort(tuples)
	if len(a.Context) == 0 {
		a.Context = nil
	}
	b, _ := json.Marshal([]any{a.TupleKey, a.Context, tuples})
	return string(b)
}

func createStoreCmd(ctx context.Context, cl *openfga.Client, origin mutationOrigin, name string) tea.Cmd {
	return func() tea.Msg {
		st, err := cl.Stores.Create(ctx, &openfga.CreateStoreRequest{Name: name})
		if err != nil {
			return storeCreatedMsg{origin: origin, err: err}
		}
		return storeCreatedMsg{origin: origin, store: *st}
	}
}

func deleteStoreCmd(ctx context.Context, cl *openfga.Client, origin mutationOrigin, id string) tea.Cmd {
	return func() tea.Msg {
		if err := cl.Stores.Delete(ctx, id); err != nil {
			return storeDeletedMsg{origin: origin, id: id, err: err}
		}
		return storeDeletedMsg{origin: origin, id: id}
	}
}

func writeTupleCmd(ctx context.Context, cl *openfga.Client, origin mutationOrigin, key openfga.TupleKey, del bool) tea.Cmd {
	return func() tea.Msg {
		var req *openfga.WriteRequest
		if del {
			req = &openfga.WriteRequest{Deletes: &openfga.WriteRequestTuples{TupleKeys: []openfga.TupleKey{key}}}
		} else {
			req = &openfga.WriteRequest{Writes: &openfga.WriteRequestTuples{TupleKeys: []openfga.TupleKey{key}}}
		}
		if err := cl.Tuples.Write(ctx, req, openfga.WithStore(origin.storeID), openfga.WithAuthorizationModel(origin.modelID)); err != nil {
			return tupleWrittenMsg{origin: origin, key: key, err: err, deleted: del}
		}
		return tupleWrittenMsg{origin: origin, key: key, deleted: del}
	}
}

// Recursive resolution safety bounds: how deep ExpandTree recurses and how many
// extra Expand calls it may make in total, so a deep or cyclic model can't fan
// the tree (and the API traffic) out without limit.
const (
	resolveMaxDepth = 8
	resolveMaxNodes = 64
)

// whyCheckCap is how many Checks one tree may send, the question included.
const whyCheckCap = 32

// startWhy stops the running Why and begins one for the question asked of
// modelID, with a context of its own.
func (m *Model) startWhy(modelID, user, relation, object string, qc queryCtx) tea.Cmd {
	m.cancelWhy()
	ctx, cancel := context.WithCancel(m.reqCtx)
	m.whyCancel = cancel
	qc.known = m.knownTuples(qc.contextual)
	return expandCmd(ctx, m.client, m.storeID, modelID, m.graphFor(modelID), user, relation, object, qc, m.resGen)
}

// cancelWhy stops the running Why and disowns its answer.
func (m *Model) cancelWhy() {
	if m.whyCancel != nil {
		m.whyCancel()
		m.whyCancel = nil
	}
	m.resGen++
}

// expandCmd fetches the Expand (userset) tree for object#relation, parses it,
// and marks the branch that grants `user` (resolving each branch with a live
// Check) so the tree can highlight the resolution path. qc is the question's
// context and contextual tuples, so conditions are judged as the engine did.
// model is the checked model, nil when unknown.
func expandCmd(ctx context.Context, cl *openfga.Client, storeID, modelID string, model *fga.Graph, user, relation, object string, qc queryCtx, gen int) tea.Cmd {
	return func() tea.Msg {
		// cut says some branch was not checked, or parents may be missing.
		cut := false
		var firstErr error
		// expand fetches one level of resolution for object#relation, so
		// ExpandTree can splice nested branches in place of dead-end leaves.
		expand := func(obj, rel string) *fga.ResNode {
			er, eerr := cl.Relationships.Expand(ctx, &openfga.ExpandRequest{
				TupleKey:         openfga.CheckRequestTupleKey{Relation: rel, Object: obj},
				ContextualTuples: contextualTupleKeys(qc.contextual),
				Context:          qc.context,
			}, openfga.WithStore(storeID), openfga.WithAuthorizationModel(modelID))
			if eerr != nil {
				firstErr = cmp.Or(firstErr, eerr)
				cut = true
				return nil
			}
			sub, ok := fga.ParseResolution(er.Tree)
			if !ok {
				cut = true
				return nil
			}
			return sub
		}

		root := expand(object, relation)
		if root == nil {
			return resolutionMsg{storeID: storeID, modelID: modelID, gen: gen, err: cmp.Or(firstErr, errors.New("empty resolution tree"))}
		}
		// Recursively resolve computed-userset and tuple-to-userset leaves so the
		// tree shows nested branches, not one-level dead ends.
		// No tupleset: Expand, sent the contextual tuples, names every parent.
		if fga.ExpandTree(root, object+"#"+relation, expand, nil, resolveMaxDepth, resolveMaxNodes) {
			cut = true
		}
		// ExpandTree does not count a cycle, but a parent beside opened ones
		// that was not opened was not checked either.
		cut = cut || fga.AnyUnopened(root)

		// A branch whose check is over the cap or fails reads as not granting,
		// and cut says it was not checked.
		answers := map[openfga.CheckRequestTupleKey]bool{}
		// missed counts the checks asked for and not answered.
		missed, failed := 0, map[openfga.CheckRequestTupleKey]bool{}
		check := func(u, rel, obj string) bool {
			key := openfga.CheckRequestTupleKey{User: u, Relation: rel, Object: obj}
			if allowed, ok := answers[key]; ok {
				if failed[key] {
					missed++
				}
				return allowed
			}
			if len(answers) == whyCheckCap {
				cut = true
				missed++
				return false
			}
			cr, cerr := cl.Relationships.Check(ctx, &openfga.CheckRequest{
				TupleKey:         key,
				ContextualTuples: contextualTupleKeys(qc.contextual),
				Context:          qc.context,
			}, openfga.WithStore(storeID), openfga.WithAuthorizationModel(modelID))
			if cerr != nil {
				cut, failed[key] = true, true
				missed++
			}
			answers[key] = cerr == nil && cr.Allowed
			return answers[key]
		}
		// The question goes first: a skipped "but not" branch must not draw a
		// path for a check that is denied.
		allowed := check(user, relation, object)
		// A link the model never conditions holds. Any other is asked about,
		// and as a check covers the whole relation, a no for an entry that is
		// only part of the rule leaves that branch unjudged.
		link := func(subject, rel, obj string, part bool) bool {
			if model != nil && model.PlainLink(subject, rel, obj) || check(subject, rel, obj) {
				return true
			}
			if part {
				cut = true
				missed++
			}
			return false
		}
		notDenied := allowed || failed[openfga.CheckRequestTupleKey{User: user, Relation: relation, Object: object}]
		fga.MarkGranted(root, user, fga.GrantResolver{Check: check, CheckDirectLeaves: true, Link: link, Missed: func() int { return missed }, Tuples: qc.known})
		root.Granted, root.NotDenied = root.Granted && allowed, notDenied
		// A cancelled request leaves a half-checked tree nobody asked to see.
		if err := ctx.Err(); err != nil {
			return resolutionMsg{storeID: storeID, modelID: modelID, gen: gen, err: err}
		}
		return resolutionMsg{storeID: storeID, modelID: modelID, gen: gen, root: root, cut: cut}
	}
}

func checkCmd(ctx context.Context, cl *openfga.Client, storeID, modelID, user, relation, object string, qc queryCtx, gen int) tea.Cmd {
	start := time.Now()
	return func() tea.Msg {
		req := &openfga.CheckRequest{
			TupleKey:         openfga.CheckRequestTupleKey{User: user, Relation: relation, Object: object},
			ContextualTuples: contextualTupleKeys(qc.contextual),
			Context:          qc.context,
		}
		if qc.fresh {
			req.Consistency = openfga.ConsistencyHigherConsistency
		}
		res, err := cl.Relationships.Check(ctx, req, openfga.WithStore(storeID), openfga.WithAuthorizationModel(modelID))
		ms := time.Since(start).Milliseconds()
		if err != nil {
			return queryResultMsg{storeID: storeID, modelID: modelID, gen: gen, err: err, ms: ms, vals: [3]string{user, relation, object}, mode: "check", qctx: qc}
		}
		lines := []string{user + " " + relation + " " + object}
		if res.Resolution != "" {
			lines = append(lines, "resolution: "+res.Resolution)
		}
		return queryResultMsg{storeID: storeID, modelID: modelID, gen: gen, title: "Check", lines: lines, ok: res.Allowed, badge: true, ms: ms, vals: [3]string{user, relation, object}, mode: "check", qctx: qc}
	}
}

func listObjectsCmd(ctx context.Context, cl *openfga.Client, storeID, modelID, typ, relation, user string, qc queryCtx, gen int) tea.Cmd {
	start := time.Now()
	return func() tea.Msg {
		res, err := cl.Relationships.ListObjects(ctx, &openfga.ListObjectsRequest{
			Type: typ, Relation: relation, User: user,
			ContextualTuples: contextualTupleKeys(qc.contextual),
			Context:          qc.context,
		}, openfga.WithStore(storeID), openfga.WithAuthorizationModel(modelID))
		ms := time.Since(start).Milliseconds()
		if err != nil {
			return queryResultMsg{storeID: storeID, modelID: modelID, gen: gen, err: err, ms: ms, vals: [3]string{user, relation, typ}, mode: "list-objects", qctx: qc}
		}
		title := user + " can " + relation + " these " + typ + " objects:"
		vals := [3]string{user, relation, typ}
		// The server makes a list side by side, in a new order on every run.
		slices.Sort(res.Objects)
		return queryResultMsg{storeID: storeID, modelID: modelID, gen: gen, title: title, lines: res.Objects, ms: ms, vals: vals, mode: "list-objects", qctx: qc}
	}
}

func listUsersCmd(ctx context.Context, cl *openfga.Client, storeID, modelID, object, relation, userType string, qc queryCtx, gen int) tea.Cmd {
	start := time.Now()
	// "team#member" asks for a userset. A "#" with no relation after it stays in
	// the type, so the server refuses it rather than answer for the bare type.
	filter := openfga.UserTypeFilter{Type: userType}
	if typ, rel, _ := strings.Cut(userType, "#"); rel != "" {
		filter = openfga.UserTypeFilter{Type: typ, Relation: rel}
	}
	return func() tea.Msg {
		res, err := cl.Relationships.ListUsers(ctx, &openfga.ListUsersRequest{
			Object:           openfga.FGAObjectRelation{Object: object},
			Relation:         relation,
			UserFilters:      []openfga.UserTypeFilter{filter},
			ContextualTuples: contextualTupleKeys(qc.contextual),
			Context:          qc.context,
		}, openfga.WithStore(storeID), openfga.WithAuthorizationModel(modelID))
		ms := time.Since(start).Milliseconds()
		if err != nil {
			return queryResultMsg{storeID: storeID, modelID: modelID, gen: gen, err: err, ms: ms, vals: [3]string{userType, relation, object}, mode: "list-users", qctx: qc}
		}
		title := "users with " + relation + " on " + object + ":"
		vals := [3]string{userType, relation, object}
		lines := make([]string, 0, len(res.Users))
		for _, u := range res.Users {
			lines = append(lines, formatUserEntry(u))
		}
		slices.Sort(lines) // as for list-objects
		return queryResultMsg{storeID: storeID, modelID: modelID, gen: gen, title: title, lines: lines, ms: ms, vals: vals, mode: "list-users", qctx: qc}
	}
}

// listRelationsCmd tests user against each of relations on object and reports
// the ones that hold, and the ones the server could not decide: the SDK's
// ListRelations would read those as "no". The relations are resolved from the
// model by the caller so the command stays independent of the graph.
func listRelationsCmd(ctx context.Context, cl *openfga.Client, storeID, modelID, user, object string, relations []string, qc queryCtx, gen int) tea.Cmd {
	start := time.Now()
	return func() tea.Msg {
		checks := make([]openfga.BatchCheckItem, len(relations))
		for i, rel := range relations {
			// By position: a relation name may not be a legal correlation ID.
			checks[i] = openfga.BatchCheckItem{
				TupleKey:         openfga.CheckRequestTupleKey{User: user, Relation: rel, Object: object},
				ContextualTuples: contextualTupleKeys(qc.contextual),
				Context:          qc.context,
				CorrelationID:    strconv.Itoa(i),
			}
		}
		res, err := cl.Relationships.BatchCheckAll(ctx, &openfga.BatchCheckRequest{Checks: checks},
			openfga.WithStore(storeID), openfga.WithAuthorizationModel(modelID))
		ms := time.Since(start).Milliseconds()
		msg := queryResultMsg{storeID: storeID, modelID: modelID, gen: gen, ms: ms, vals: [3]string{user, object, ""}, mode: "list-relations", qctx: qc}
		if err != nil {
			msg.err = err
			return msg
		}
		var said []string
		for i, rel := range relations {
			item, ok := res.Result[strconv.Itoa(i)]
			why := "the server sent no result for a relation"
			switch {
			case ok && item.Error == nil:
				if item.Allowed {
					msg.lines = append(msg.lines, rel)
				}
				continue
			case ok:
				if m, _ := item.Error["message"].(string); m != "" {
					why = m
				} else {
					why = "the server could not check a relation"
				}
			}
			msg.unchecked = append(msg.unchecked, rel)
			if !slices.Contains(said, why) {
				said = append(said, why)
			}
		}
		if len(said) > 0 {
			msg.why = errors.New(strings.Join(said, "\n"))
		}
		// With nothing that holds, "no relation" would be a claim nobody made.
		if len(msg.lines) == 0 && msg.why != nil {
			msg.err = msg.why
			return msg
		}
		msg.title = user + " has these relations on " + object + ":"
		return msg
	}
}

func applyModelCmd(ctx context.Context, cl *openfga.Client, origin mutationOrigin, dsl string) tea.Cmd {
	return func() tea.Msg {
		jsonStr, err := transformer.TransformDSLToJSON(dsl)
		if err != nil {
			return modelAppliedMsg{origin: origin, err: err}
		}
		var req openfga.WriteAuthorizationModelRequest
		if err := json.Unmarshal([]byte(jsonStr), &req); err != nil {
			return modelAppliedMsg{origin: origin, err: err}
		}
		res, err := cl.AuthorizationModels.Write(ctx, &req, openfga.WithStore(origin.storeID))
		if err != nil {
			return modelAppliedMsg{origin: origin, err: err}
		}
		return modelAppliedMsg{origin: origin, modelID: res.AuthorizationModelID}
	}
}

func formatUserEntry(u openfga.User) string {
	switch {
	case u.Object != nil:
		return u.Object.Type + ":" + u.Object.ID
	case u.Userset != nil:
		return u.Userset.Type + ":" + u.Userset.ID + "#" + u.Userset.Relation
	case u.Wildcard != nil:
		return u.Wildcard.Type + ":*"
	default:
		return "?"
	}
}
