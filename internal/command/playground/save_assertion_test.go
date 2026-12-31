package playground

import (
	"github.com/stretchr/testify/assert"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	parser "github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// saveServer is the embedded server holding one store with two models, behind a
// front that records requests and fails those whose "METHOD path" holds fail.
type saveServer struct {
	cl           *openfga.Client
	store        string
	older, newer string
	mu           sync.Mutex
	seen         []string
	fail         string
	status       int // what failing answers; 0 is 400, -1 drops the connection
}

func newSaveServer(t *testing.T) *saveServer {
	t.Helper()
	configtest.Isolate(t)
	eng, err := modeltest.NewEmbeddedEngine(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	model := parser.MustTransformDSLToProto(`model
  schema 1.1
type user
type document
  relations
    define viewer: [user]
`)
	s := &saveServer{}
	if s.store, s.older, err = eng.Setup(t.Context(), model, nil); err != nil {
		t.Fatal(err)
	}
	endpoint, stop, err := modeltest.ServeHTTP(t.Context(), eng)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	target, err := url.Parse(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := r.Method + " " + r.URL.Path
		s.mu.Lock()
		s.seen = append(s.seen, req)
		fail := s.fail != "" && strings.Contains(req, s.fail)
		status := s.status
		s.mu.Unlock()
		if fail {
			switch status {
			case -1:
				panic(http.ErrAbortHandler) // the connection drops
			case 0:
				status = http.StatusBadRequest
			}
			http.Error(w, `{"code":"validation_error","message":"refused here"}`, status)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	if s.cl, err = openfga.NewClient(front.URL, openfga.WithoutRetry()); err != nil {
		t.Fatal(err)
	}
	def, err := s.cl.AuthorizationModels.ReadLatest(t.Context(), openfga.WithStore(s.store))
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.cl.AuthorizationModels.Write(t.Context(), &openfga.WriteAuthorizationModelRequest{
		SchemaVersion: def.SchemaVersion, TypeDefinitions: def.TypeDefinitions,
	}, openfga.WithStore(s.store))
	if err != nil {
		t.Fatal(err)
	}
	s.newer = w.AuthorizationModelID
	return s
}

// sent are the recorded requests that hold part.
func (s *saveServer) sent(part string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, r := range s.seen {
		if strings.Contains(r, part) {
			out = append(out, r)
		}
	}
	return out
}

func (s *saveServer) puts() int { return len(s.sent("PUT ")) }

func (s *saveServer) failing(part string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = part
}

func (s *saveServer) stored(t *testing.T, model string) []openfga.Assertion {
	t.Helper()
	res, err := s.cl.Assertions.Read(t.Context(), model, openfga.WithStore(s.store))
	if err != nil {
		t.Fatal(err)
	}
	return res.Assertions
}

// write is someone else replacing the older model's assertions.
func (s *saveServer) write(t *testing.T, as ...openfga.Assertion) {
	t.Helper()
	err := s.cl.Assertions.Write(t.Context(), s.older,
		&openfga.WriteAssertionsRequest{Assertions: as}, openfga.WithStore(s.store))
	if err != nil {
		t.Fatal(err)
	}
}

// screen is Tuple Queries on the older model, its assertions loaded, with
// context fields holding the check of user:anne and then ctx.
func (s *saveServer) screen(t *testing.T, ctx ...string) Model {
	t.Helper()
	m := newTestModel().(Model)
	m.client, m.storeID, m.modelID = s.cl, s.store, s.older
	m.assertions, m.assertOrder = nil, nil
	tm, _ := m.Update(loadAssertionsCmd(t.Context(), s.cl, s.store, s.older, m.assertLoadGen)())
	m = tm.(Model)
	m.section, m.focus = secQuery, shell.FocusPanel
	m.qShowContext = len(ctx) > 0
	m.rebuildQueryForm()
	vals := m.qform.Values()
	copy(vals, []string{"user:anne", "viewer", "document:roadmap"})
	if len(ctx) > 0 {
		copy(vals[4:], ctx)
	}
	m.qform.SetValues(vals)
	return m
}

func answeredCheck(t *testing.T, m Model) Model {
	t.Helper()
	tm := pumpUntil(t, m, "the answer", func(m Model) bool { return m.hasResult && m.queryPendingGen == 0 }, key("ctrl+s"))
	mod := tm.(Model)
	if mod.editing || !mod.queryWhyReady() {
		t.Fatalf("no check answer on screen: %q\n%s", mod.status, plainView(mod))
	}
	return mod
}

func pressSave(t *testing.T, m Model) Model {
	t.Helper()
	return sendForm(t, openSave(t, m))
}

// submitSave opens the form and sends it, leaving the write to the caller.
func submitSave(t *testing.T, m Model) (tea.Model, tea.Cmd) {
	t.Helper()
	return openSave(t, m).Update(key("ctrl+s"))
}

func wantToast(t *testing.T, m Model, level toast.Level, text string) {
	t.Helper()
	// The reload that may follow has the status line, so the toast is read. It
	// wraps inside its border.
	said := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r >= 0x2500 && r < 0x2600 {
			return ' '
		}
		return r
	}, ansi.Strip(m.toasts.View()))), " ")
	if !strings.Contains(said, text) {
		t.Fatalf("toasts = %q, want %q", said, text)
	}
	if l := m.toasts.Levels(); len(l) == 0 || l[len(l)-1] != level {
		t.Fatalf("toast levels = %v, want %v last", l, level)
	}
}

func anneAssertion(expect bool) openfga.Assertion {
	a := assertionOf("user:anne")
	a.Expectation = expect
	return a
}

func TestSaveADeniedCheckAsAnAssertion(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t))
	m = pressSave(t, m)

	wantToast(t, m, toast.Success, "Saved as an assertion: expects denied")
	got := s.stored(t, s.older)
	if len(got) != 1 || got[0].TupleKey != anneAssertion(false).TupleKey || got[0].Expectation {
		t.Fatalf("stored = %+v", got)
	}
	if len(m.assertions) != 1 || !m.assertionsLoaded {
		t.Fatalf("on screen = %+v", m.assertions)
	}
	tm := pump(t, m, key("esc"), key("7"))
	if v := plainView(tm.(Model)); !strings.Contains(v, "user:anne") || !strings.Contains(v, "viewer") || !strings.Contains(v, "document:roadmap") {
		t.Fatalf("Assertions does not list it:\n%s", v)
	}
}

// The model is the one the check ran with, whichever is active by now.
func TestSaveGoesToTheModelOfTheAnswer(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t))
	m.modelID = s.newer
	tm, cmd := submitSave(t, m)
	drive(t, tm, nil, cmd, "the write", func(Model) bool { return s.puts() == 1 })

	// The server has the request before it has stored it.
	waitFor(t, "the assertion", func() bool { return len(s.stored(t, s.older))+len(s.stored(t, s.newer)) > 0 })
	if len(s.stored(t, s.older)) != 1 || len(s.stored(t, s.newer)) != 0 {
		t.Fatalf("older = %+v, newer = %+v", s.stored(t, s.older), s.stored(t, s.newer))
	}
	for _, r := range s.sent("/assertions/") {
		if strings.HasPrefix(r, "PUT ") && !strings.HasSuffix(r, s.older) {
			t.Fatalf("wrote to %s", r)
		}
	}
}

// A check that ran before the model had loaded has no model: the latest is
// meant, and when that isn't the active one the list on screen is another's.
func TestSaveOfAnAnswerWithoutAModelResolvesTheLatest(t *testing.T) {
	s := newSaveServer(t)
	m := s.screen(t)
	m.modelID = ""
	m = answeredCheck(t, m)
	m.modelID = s.older
	loads := m.assertLoadGen
	m = pressSave(t, m)

	wantToast(t, m, toast.Success, "Saved as an assertion: expects denied")
	if len(s.stored(t, s.newer)) != 1 || len(s.stored(t, s.older)) != 0 {
		t.Fatalf("older = %+v, newer = %+v", s.stored(t, s.older), s.stored(t, s.newer))
	}
	if len(m.assertions) != 0 || m.assertLoadGen != loads {
		t.Fatalf("the active model's list changed: %+v (load %d, was %d)", m.assertions, m.assertLoadGen, loads)
	}
}

func TestAModelPickedWhileSavingSaysNothing(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t))
	tm, cmd := submitSave(t, m)
	m = tm.(Model)
	m.clearResourcePending()
	m.modelID = s.newer
	before := m.toasts.Levels()
	m = drive(t, m, nil, cmd, "the save", func(Model) bool { return s.puts() == 1 }).(Model)
	// The reply follows the request the server has seen.
	m = drive(t, m, nil, nil, "the reply", func(m Model) bool { return !m.loading }).(Model)

	if got := m.toasts.Levels(); !slices.Equal(got, before) || m.assertionsWriting {
		t.Fatalf("toasts = %v (were %v), writing = %v, status %q", got, before, m.assertionsWriting, m.status)
	}
}

func TestSaveKeepsContextAndContextualTuples(t *testing.T) {
	s := newSaveServer(t)
	ctx := []string{`{"ip":"10.0.0.1"}`, "user:bob viewer document:other; user:carl viewer document:other"}
	m := answeredCheck(t, s.screen(t, ctx...))
	m = pressSave(t, m)

	got := s.stored(t, s.older)
	if len(got) != 1 || got[0].Context["ip"] != "10.0.0.1" || len(got[0].ContextualTuples) != 2 {
		t.Fatalf("stored = %+v", got)
	}

	// The same question again, as the server gave it back, whatever the order.
	got[0].ContextualTuples[0], got[0].ContextualTuples[1] = got[0].ContextualTuples[1], got[0].ContextualTuples[0]
	s.write(t, got[0])
	writes, loads := s.puts(), m.assertLoadGen
	m = pressSave(t, m)
	wantToast(t, m, toast.Info, "Already saved as an assertion")
	if s.puts() != writes || m.assertLoadGen != loads {
		t.Fatalf("writes %d->%d, load %d->%d", writes, s.puts(), loads, m.assertLoadGen)
	}
}

// What someone else added since the list was loaded is kept, ahead of ours.
func TestSaveKeepsWhatIsAlreadyThere(t *testing.T) {
	s := newSaveServer(t)
	s.write(t, assertionOf("user:a"))
	m := answeredCheck(t, s.screen(t))
	s.write(t, assertionOf("user:a"), assertionOf("user:b"))
	m = pressSave(t, m)

	const want = "user:a user:b user:anne"
	if got := assertionUsers(s.stored(t, s.older)); got != want {
		t.Fatalf("stored = %q, want %q", got, want)
	}
	if got := assertionUsers(m.assertions); got != want {
		t.Fatalf("on screen = %q, want %q", got, want)
	}
	if it, ok := m.assertionsList.Selected(); !ok || it.Index != 2 {
		t.Fatalf("selected = %+v, want ours", it)
	}
}

func TestSaveNeverChangesAnExistingAssertion(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t))
	s.write(t, assertionOf("user:a"), anneAssertion(true))
	writes := s.puts()
	m = pressSave(t, m)

	wantToast(t, m, toast.Error, "An assertion for this check expects allowed; change it in Assertions")
	if s.puts() != writes {
		t.Fatal("an assertion was written")
	}
	if got := assertionUsers(m.assertions); got != "user:a user:anne" {
		t.Fatalf("on screen = %q, want the list read again", got)
	}
	if it, ok := m.assertionsList.Selected(); !ok || it.Index != 1 {
		t.Fatalf("selected = %+v, want the assertion named", it)
	}

	other := anneAssertion(true)
	other.Context = map[string]any{"ip": "10.0.0.2"}
	s.write(t, other)
	m = pressSave(t, m)
	wantToast(t, m, toast.Success, "Saved as an assertion: expects denied")
	if got := s.stored(t, s.older); len(got) != 2 {
		t.Fatalf("another context is another question: %+v", got)
	}
}

func TestSaveRefusals(t *testing.T) {
	s := newSaveServer(t)
	answered := answeredCheck(t, s.screen(t))
	for name, tc := range map[string]struct {
		set  func(m *Model)
		want string
	}{
		"no answer":    {func(m *Model) { m.hasResult = false }, "Run a check first."},
		"running":      {func(m *Model) { m.queryPendingGen = 9 }, "The query is still running."},
		"list mode":    {func(m *Model) { m.setQueryMode(1) }, "Only a check can be saved as an assertion."},
		"write going":  {func(m *Model) { m.assertionsWriting = true }, "An assertion is still being saved. Wait for it to finish."},
		"edited field": {func(m *Model) { v := m.qform.Values(); v[0] = "user:bob"; m.qform.SetValues(v) }, "Run a check first."},
	} {
		m := answered
		m.rebuildQueryForm() // a form of its own: the copies share one
		m.qform.SetValues(answered.qform.Values())
		tc.set(&m)
		reads := len(s.sent("/assertions/"))
		tm := pump(t, m, key("a"))
		if got := tm.(Model).status; got != tc.want {
			t.Errorf("%s: status = %q, want %q", name, got, tc.want)
		}
		if n := len(s.sent("/assertions/")); n != reads {
			t.Errorf("%s: sent %v", name, s.sent("/assertions/")[reads:])
		}
	}
}

// A refused save leaves the write in progress to finish.
func TestSaveDuringAWriteLeavesItAlone(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t))
	tm, first := submitSave(t, m)
	tm, _ = tm.Update(key("a"))
	m = drive(t, tm, nil, first, "the save", func(m Model) bool { return !m.assertionsWriting && !m.loading }).(Model)
	wantToast(t, m, toast.Success, "Saved as an assertion: expects denied")
	if s.puts() != 1 {
		t.Fatalf("writes = %d", s.puts())
	}
}

func TestSaveFailureChangesNothing(t *testing.T) {
	s := newSaveServer(t)
	s.write(t, assertionOf("user:a"))
	m := answeredCheck(t, s.screen(t))
	s.failing("PUT ")
	loads := m.assertLoadGen
	m = pressSave(t, m)

	if m.formKind != formWriteAssertion || !strings.Contains(m.formErr, "refused here") {
		t.Fatalf("form %d, formErr %q", m.formKind, m.formErr)
	}
	if assertionUsers(m.assertions) != "user:a" || m.assertLoadGen != loads || !m.answerShown() || m.mutationStatus != "" {
		t.Fatalf("screen changed: %q, load %d->%d, formErr %q", assertionUsers(m.assertions), loads, m.assertLoadGen, m.formErr)
	}
}

// A write replaces the whole set, so nothing is written when it cannot be read.
func TestSaveWritesNothingWhenTheReadFails(t *testing.T) {
	s := newSaveServer(t)
	s.write(t, assertionOf("user:a"))
	m := answeredCheck(t, s.screen(t))
	s.failing("GET /stores/" + s.store + "/assertions/")
	m = pressSave(t, m)

	if n := s.puts(); n != 1 { // the seeding above
		t.Fatalf("writes = %d, want only the seeding one", n)
	}
	if !strings.Contains(m.formErr, "refused here") {
		t.Fatalf("formErr = %q", m.formErr)
	}
	m = pump(t, m, key("esc"), key("esc")).(Model) // the reason, then the form

	s.failing("")
	if got := assertionUsers(s.stored(t, s.older)); got != "user:a" {
		t.Fatalf("stored = %q", got)
	}
	m = pressSave(t, m)
	wantToast(t, m, toast.Success, "Saved as an assertion: expects denied")
	if got := assertionUsers(s.stored(t, s.older)); got != "user:a user:anne" {
		t.Fatalf("stored = %q", got)
	}
}

func TestASaveThatEndsInALeftStoreSaysWhere(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t))
	tm, cmd := submitSave(t, m)
	m = tm.(Model)
	m.storeID = "store-2"
	msg := cmd()
	var queue []tea.Msg
	enqueueMsg(msg, &queue, nil)
	for _, msg := range queue {
		tm, _ = m.Update(msg)
		m = tm.(Model)
	}
	wantToast(t, m, toast.Success, "Assertions saved in store")
	if len(m.assertions) != 0 {
		t.Fatalf("assertions %+v", m.assertions)
	}
}

func TestSaveFromTheSidebarSendsNothing(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t))
	m.focus = shell.FocusSidebar
	got := pump(t, m, key("a")).(Model)
	if got.focus != shell.FocusPanel || got.formKind != formWriteAssertion || len(s.sent("/assertions/")) != 1 {
		t.Fatalf("focus = %v, form %v, sent %v", got.focus, got.formKind, s.sent("/assertions/"))
	}
}

func TestSaveDoesNothingInTheResolutionTree(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t))
	m = pumpUntil(t, m, "the tree", func(m Model) bool { return m.showRes }, key("w")).(Model)
	m = pump(t, m, key("a")).(Model)
	if !m.showRes || len(s.sent("/assertions/")) != 1 {
		t.Fatalf("showRes = %v, sent %v", m.showRes, s.sent("/assertions/"))
	}
}

// An assertion `w` is explaining shows an answer of the assertions' model, so
// that is where "a" looks.
func TestSaveAnExplainedAssertion(t *testing.T) {
	for expect, want := range map[bool]string{
		false: "Already saved as an assertion",
		true:  "An assertion for this check expects allowed; change it in Assertions",
	} {
		s := newSaveServer(t)
		s.write(t, anneAssertion(expect))
		s.failing("/expand") // the tree never opens, so the assertion stays explained
		m := s.screen(t)
		m.section = secAssertions
		m = pumpUntil(t, m, "the verdict", func(m Model) bool { return m.hasResult && !m.loading }, key("w")).(Model)
		if !m.explaining() || m.result.modelID != s.older {
			t.Fatalf("explaining = %v, model %q", m.explaining(), m.result.modelID)
		}
		m = pressSave(t, m)
		level := toast.Info
		if expect {
			level = toast.Error
		}
		wantToast(t, m, level, want)
	}
}

func TestSaveHintOnlyWithACheckAnswer(t *testing.T) {
	s := newSaveServer(t)
	m := s.screen(t)
	hinted := func(m Model) bool { return slices.Contains(offered(m), "a save assertion") }
	listed := func(m Model) bool {
		_, ok := paletteRow(m, "Save as assertion")
		return ok
	}
	assert.False(t, hinted(m), "hinted before there is an answer")
	assert.False(t, listed(m), "in the palette before there is an answer")
	m = answeredCheck(t, m)
	assert.True(t, hinted(m))
	// The key acts from the sidebar too; while typing it is the palette that
	// saves.
	side := m
	side.focus = shell.FocusSidebar
	assert.True(t, hinted(side))
	assert.True(t, listed(side))
	m.editing = true
	assert.False(t, hinted(m), "a types while editing")
	assert.True(t, listed(m))
}

// The footer offers the save and keeps the hints after it.
func TestSaveHintFitsTheFooter(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t))
	tm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	lines := strings.Split(plainView(tm.(Model)), "\n")
	assert.Contains(t, lines[len(lines)-1], "a save assertion")
	assert.Contains(t, lines[len(lines)-1], "y copy")
	assert.Contains(t, lines[len(lines)-1], "? help")
}
