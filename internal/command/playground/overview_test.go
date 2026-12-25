package playground

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// overviewEpoch is when the fake store's first change happened; one follows
// every second.
var overviewEpoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// overviewStub serves as many tuples and changes as a test asks for.
type overviewStub struct {
	tuples, changes int
	types           []string // object types, cycled over tuples and changes
	forbid          string   // a request path suffix answered with 403
	hang            bool     // hold every request until its caller gives up
	page            int      // tuples a read returns; 100 when unset
	ignoreStart     bool     // send changes from the first, whatever start_time says
	long            bool     // every row has a long user and object

	mu    sync.Mutex
	paths []string
}

func (s *overviewStub) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.paths)
}

func (s *overviewStub) key(i int) openfga.TupleKey {
	if s.long {
		return openfga.TupleKey{User: "user:u999999", Relation: "viewer", Object: "document:d142857"}
	}
	return openfga.TupleKey{User: "user:anne", Relation: "viewer", Object: s.types[i%len(s.types)] + ":" + strconv.Itoa(i)}
}

func (s *overviewStub) client(t *testing.T) *openfga.Client {
	t.Helper()
	if s.types == nil {
		s.types = []string{"document"}
	}
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.paths = append(s.paths, r.URL.Path)
		s.mu.Unlock()
		if s.hang {
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		if s.forbid != "" && strings.HasSuffix(r.URL.Path, s.forbid) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"forbidden","message":"no"}`))
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/authorization-models"):
			_, _ = w.Write([]byte(`{"authorization_models":[{"id":"m1","schema_version":"1.1","type_definitions":[` +
				`{"type":"user"},` +
				`{"type":"document","relations":{"viewer":{"this":{}},"owner":{"this":{}}}},` +
				`{"type":"folder","relations":{"viewer":{"this":{}}}}]}]}`))
		case strings.HasSuffix(r.URL.Path, "/read"):
			var req struct {
				Token string `json:"continuation_token"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			from, _ := strconv.Atoi(req.Token)
			var out openfga.ReadResponse
			size := cmp.Or(s.page, 100)
			for i := from; i < min(from+size, s.tuples); i++ {
				out.Tuples = append(out.Tuples, openfga.Tuple{Key: s.key(i)})
			}
			if from+size < s.tuples {
				out.ContinuationToken = strconv.Itoa(from + size)
			}
			_ = json.NewEncoder(w).Encode(out)
		case strings.HasSuffix(r.URL.Path, "/changes"):
			from, err := strconv.Atoi(r.URL.Query().Get("continuation_token"))
			if start, serr := time.Parse(time.RFC3339Nano, r.URL.Query().Get("start_time")); err != nil && serr == nil && !s.ignoreStart {
				from = max(int(start.Sub(overviewEpoch)/time.Second), 0)
			}
			var out openfga.ReadChangesResponse
			for i := from; i < min(from+100, s.changes); i++ {
				out.Changes = append(out.Changes, openfga.TupleChange{
					TupleKey: s.key(i), Operation: "TUPLE_OPERATION_WRITE",
					Timestamp: overviewEpoch.Add(time.Duration(i) * time.Second),
				})
			}
			out.ContinuationToken = strconv.Itoa(from + len(out.Changes))
			_ = json.NewEncoder(w).Encode(out)
		}
	}))
	t.Cleanup(srv.Close)
	// Runs first: a request still held would keep Close waiting.
	t.Cleanup(func() { close(release) })
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return cl
}

// overviewModel is a model on the Stores screen with n stores, the first
// selected, reading from s.
func overviewModel(t *testing.T, s *overviewStub, n int) Model {
	t.Helper()
	configtest.Isolate(t)
	nm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	m := nm.(Model)
	m.client = s.client(t)
	m.stores = nil
	for i := range n {
		m.stores = append(m.stores, openfga.Store{ID: "s" + strconv.Itoa(i), Name: "store " + strconv.Itoa(i), CreatedAt: overviewEpoch})
	}
	m.populateStores()
	m.section, m.focus = secStores, shell.FocusPanel
	return m
}

// loaded runs store s0's load and hands the model the result.
func loaded(t *testing.T, m Model) Model {
	t.Helper()
	msg := loadOverviewCmd(context.Background(), m.client, "s0", m.clock.Now())()
	nm, _ := m.Update(msg)
	return nm.(Model)
}

func overviewText(m Model) string { return ansi.Strip(m.storeOverviewBody(m.stores[0])) }

func hasOverview(id string) func(Model) bool {
	return func(m Model) bool { return m.overviews[id] != nil }
}

func TestOverviewStopsAtSeventeenRequests(t *testing.T) {
	s := &overviewStub{tuples: 1_000_000, changes: 1_000_000}
	m := overviewModel(t, s, 1)
	msg := loadOverviewCmd(context.Background(), m.client, "s0", overviewEpoch.Add(1_000_000*time.Second))()
	if got := len(s.requests()); got > 17 {
		t.Errorf("requests = %d, want at most 17", got)
	}
	nm, _ := m.Update(msg)
	m = nm.(Model)
	ov := m.overviews["s0"]
	if ov == nil || !ov.capped || ov.tuples != tuplesDisplayCap {
		t.Fatalf("overview = %+v, want capped at %d", ov, tuplesDisplayCap)
	}
	body := overviewText(m)
	plus := ansi.Strip(viz.BigNumber("500+", style.Fg)[1])
	if !strings.Contains(body, plus) {
		t.Errorf("want 500+ in big digits:\n%s", body)
	}
	if !strings.Contains(body, "Latest changes by object type") && !strings.Contains(body, "Recent changes by object type") {
		t.Errorf("capped bars should count changes:\n%s", body)
	}
	if strings.Contains(body, "Tuples by object type") {
		t.Errorf("capped bars must not claim to count tuples:\n%s", body)
	}
}

// A server is free to send short pages; they must not buy more requests.
func TestOverviewShortPagesStayWithinTheCeiling(t *testing.T) {
	s := &overviewStub{tuples: 1000, page: 10}
	m := loaded(t, overviewModel(t, s, 1))
	if got := len(s.requests()); got > 17 {
		t.Errorf("requests = %d, want at most 17", got)
	}
	if ov := m.overviews["s0"]; !ov.capped || ov.tuples != 60 {
		t.Errorf("tuples = %d capped = %v, want 60 and more to come", ov.tuples, ov.capped)
	}
}

// Away and back within the pause: the first visit's timer must send nothing,
// or the store would be read twice.
func TestComingBackWithinThePauseLoadsOnce(t *testing.T) {
	m := overviewModel(t, &overviewStub{}, 2)
	press := func(k string) {
		nm, _ := m.Update(key(k))
		m = nm.(Model)
	}
	press("down")
	first := overviewDueMsg{storeID: "s1", seq: m.overviewSeq}
	press("up")
	press("down")
	if _, cmd := m.Update(first); cmd != nil {
		t.Error("the first visit's pause should send nothing")
	}
	if _, cmd := m.Update(overviewDueMsg{storeID: "s1", seq: m.overviewSeq}); cmd == nil {
		t.Error("the current pause should load")
	}
}

func TestSmallStoreOverviewIsExact(t *testing.T) {
	s := &overviewStub{tuples: 5, changes: 5, types: []string{"folder", "document", "document"}}
	m := loaded(t, overviewModel(t, s, 1))
	ov := m.overviews["s0"]
	if ov.tuples != 5 || ov.capped || ov.types != 3 || ov.relations != 3 {
		t.Fatalf("overview = %+v, want 3 types, 3 relations, exactly 5 tuples", ov)
	}
	if want := []typeCount{{"document", 3}, {"folder", 2}}; !slices.Equal(ov.byType, want) {
		t.Errorf("byType = %v, want %v", ov.byType, want)
	}
	body := overviewText(m)
	for _, want := range []string{"Tuples by object type", "Recent changes", "s0", "created ", "user:anne viewer folder:3"} {
		if !strings.Contains(body, want) {
			t.Errorf("body misses %q:\n%s", want, body)
		}
	}
	if strings.Index(body, "document ") > strings.Index(body, "folder ") {
		t.Errorf("bars should be in order of count:\n%s", body)
	}
}

func TestScrollingPastStoresLoadsOnlyTheLast(t *testing.T) {
	s := &overviewStub{}
	m := overviewModel(t, s, 50)
	downs := make([]tea.Msg, 49)
	for i := range downs {
		downs[i] = key("down")
	}
	m = pumpUntil(t, m, "the last store's overview", hasOverview("s49"), downs...).(Model)
	for _, p := range s.requests() {
		if !strings.HasPrefix(p, "/stores/s49/") {
			t.Fatalf("a store scrolled past was read: %s", p)
		}
	}
	if len(m.overviews) != 1 {
		t.Errorf("overviews = %d, want one", len(m.overviews))
	}

	// Leaving a load behind cancels it, whatever the way out.
	for name, leave := range map[string]func(Model) Model{
		"selection": func(m Model) Model { nm, _ := m.Update(key("up")); return nm.(Model) },
		"section": func(m Model) Model {
			nm, _ := m.gotoSection(secTuples)
			n2, _ := nm.Update(key("x"))
			return n2.(Model)
		},
		"profile": func(m Model) Model {
			m.activateResolved(config.Resolved{Profile: "other"}, m.client, "switched")
			return m
		},
		"reload": func(m Model) Model { nm, _ := m.Update(key("r")); return nm.(Model) },
	} {
		t.Run(name, func(t *testing.T) {
			hung := &overviewStub{hang: true}
			m := overviewModel(t, hung, 2)
			m.storesList.Model.Select(1)
			nm, _ := m.Update(key("x")) // notices the selection
			m = nm.(Model)
			nm, load := m.Update(overviewDueMsg{storeID: "s1", seq: m.overviewSeq})
			m = nm.(Model)
			if load == nil {
				t.Fatal("the pause ending should start a load")
			}
			done := make(chan tea.Msg, 1)
			go func() { done <- load() }()
			waitFor(t, "the request", func() bool { return len(hung.requests()) == 1 })
			m = leave(m)
			select {
			case msg := <-done:
				got, ok := msg.(overviewLoadedMsg)
				if !ok || !errors.Is(got.err, context.Canceled) {
					t.Fatalf("msg = %#v, want a cancelled load", msg)
				}
				nm, _ := m.Update(got)
				if nm.(Model).overviews["s1"] != nil {
					t.Error("a cancelled load must not be cached")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the load left behind was not cancelled")
			}
			if n := len(hung.requests()); n != 1 {
				t.Errorf("requests = %d, want none after cancelling", n)
			}
		})
	}
}

func TestNoOverviewOffTheStoresScreen(t *testing.T) {
	s := &overviewStub{}
	m := overviewModel(t, s, 2)
	m.section = secTuples
	nm, _ := m.Update(key("x"))
	if got := nm.(Model).overviewFor; got != "" {
		t.Errorf("overviewFor = %q off the Stores screen", got)
	}
}

func TestLateOverviewStaysWithItsStore(t *testing.T) {
	m := overviewModel(t, &overviewStub{}, 2)
	nm, _ := m.Update(overviewLoadedMsg{storeID: "s1", ov: &storeOverview{tuples: 7}})
	m = nm.(Model)
	if m.overviews["s1"] == nil || m.overviews["s0"] != nil {
		t.Fatalf("overviews = %v, want it filed under s1", m.overviews)
	}
	if body := overviewText(m); !strings.Contains(body, "reading store…") {
		t.Errorf("s0 must not show s1's overview:\n%s", body)
	}
}

// messagesWithin runs cmd, and the commands it batches, and returns what they
// send within d.
func messagesWithin(cmd tea.Cmd, d time.Duration) []tea.Msg {
	sent := make(chan tea.Msg, 64)
	var run func(tea.Cmd)
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		go func() {
			msg := c()
			if batch, ok := msg.(tea.BatchMsg); ok {
				for _, c := range batch {
					run(c)
				}
				return
			}
			sent <- msg
		}()
	}
	run(cmd)
	var msgs []tea.Msg
	for end := time.After(d); ; {
		select {
		case msg := <-sent:
			msgs = append(msgs, msg)
		case <-end:
			return msgs
		}
	}
}

func TestOverviewIsCachedUntilTheStoreChanges(t *testing.T) {
	s := &overviewStub{tuples: 3, changes: 3}
	m := overviewModel(t, s, 2)
	m = pumpUntil(t, m, "s0", hasOverview("s0"), key("x")).(Model)
	m = pumpUntil(t, m, "s1", hasOverview("s1"), key("down")).(Model)
	before := len(s.requests())
	nm, cmd := m.Update(key("up"))
	m = nm.(Model)
	for _, msg := range messagesWithin(cmd, 2*overviewPause) {
		if _, ok := msg.(overviewDueMsg); ok {
			t.Error("reselecting a cached store should start no pause")
		}
	}
	if got := len(s.requests()); got != before {
		t.Fatalf("reselecting a cached store sent %d requests", got-before)
	}

	origin := mutationOrigin{storeID: "s0"}
	for name, msg := range map[string]tea.Msg{
		"tuple write": tupleWrittenMsg{origin: origin},
		"model write": modelAppliedMsg{origin: origin},
		"r":           key("r"),
	} {
		m.overviews = map[string]*storeOverview{"s0": {}}
		nm, _ := m.Update(msg)
		if nm.(Model).overviews["s0"] != nil {
			t.Errorf("%s should drop the cached overview", name)
		}
	}
}

func TestOverviewFailuresAreFaintLines(t *testing.T) {
	for suffix, still := range map[string][]string{
		"/authorization-models": {"Tuples by object type", "Recent changes", "user:anne viewer document:1"},
		"/read":                 {"types", "Recent changes", "user:anne viewer document:1"},
		"/changes":              {"types", "Tuples by object type", "document "},
	} {
		t.Run(suffix, func(t *testing.T) {
			m := overviewModel(t, &overviewStub{tuples: 3, changes: 3, forbid: suffix}, 1)
			m = loaded(t, m)
			if n := len(m.toasts.Levels()); n != 0 {
				t.Errorf("toasts = %d, want none", n)
			}
			body := overviewText(m)
			for _, want := range append(still, "could not") {
				if !strings.Contains(body, want) {
					t.Errorf("body misses %q:\n%s", want, body)
				}
			}
		})
	}
}

// The bars of a big store count its changes, so a failed change read takes them
// too, and they say so.
func TestCappedOverviewSaysItsBarsCouldNotBeRead(t *testing.T) {
	m := loaded(t, overviewModel(t, &overviewStub{tuples: 1000, forbid: "/changes"}, 1))
	body := overviewText(m)
	if !strings.Contains(body, "Latest changes by object type") || strings.Count(body, unreadable) != 2 {
		t.Errorf("want the bars heading, and both parts unreadable:\n%s", body)
	}
}

func TestOverviewFitsThePane(t *testing.T) {
	types := []string{"document", "folder", "a", "b", "c", "d", "e", "f", "g", strings.Repeat("長", 60)}
	for _, mode := range []icons.Mode{icons.ModeNerdFont, icons.ModeUnicode, icons.ModeOff} {
		for _, size := range [][2]int{{80, 24}, {100, 30}, {120, 40}, {200, 50}} {
			defer icons.Apply(icons.Current())
			icons.Apply(mode)
			s := &overviewStub{tuples: 40, changes: 40, types: types}
			m := overviewModel(t, s, 1)
			m.stores[0].Name = strings.Repeat("name ", 40)
			nm, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m = nm.(Model)
			now := time.Unix(1000, 0)
			m.clock.SetNow(func() time.Time { return now })
			defer motion.Enable(motion.Enable(true))
			m = loaded(t, m)
			m.detailFull = m.splitNarrow()
			start := now
			for _, p := range []time.Duration{0, overviewBars / 2, overviewBars} {
				now = start.Add(p)
				lines := strings.Split(m.storeOverviewBody(m.stores[0]), "\n")
				for _, l := range lines {
					if got := lipgloss.Width(l); got > m.kvWidth() {
						t.Errorf("%v %v: line %d wide in %d: %q", mode, size, got, m.kvWidth(), ansi.Strip(l))
					}
					if mode == icons.ModeOff && strings.ContainsAny(l, "＋－▶▼") {
						t.Errorf("glyph with icons off: %q", ansi.Strip(l))
					}
				}
				render(t, m, "stores overview")
			}
			motion.Enable(false)
			now = start
			first := m.storeOverviewBody(m.stores[0])
			now = start.Add(time.Hour / 100000)
			if first != m.storeOverviewBody(m.stores[0]) {
				t.Errorf("%v %v: motion off should draw the final state at once", mode, size)
			}
		}
	}
}

// A server that ignores the start time shows only where its history begins.
func TestOldestChangesAreNotCalledRecent(t *testing.T) {
	s := &overviewStub{tuples: 1_000_000, changes: 1_000_000, ignoreStart: true}
	m := loaded(t, overviewModel(t, s, 1))
	if ov := m.overviews["s0"]; ov.feed.kind != feedOldest {
		t.Fatalf("feed kind = %v, want the oldest changes", ov.feed.kind)
	}
	body := overviewText(m)
	if !strings.Contains(body, "First changes") || strings.Contains(body, "Recent changes") {
		t.Errorf("want the rows under First changes:\n%s", body)
	}
	if strings.Contains(body, "by object type") {
		t.Errorf("want no bars:\n%s", body)
	}
}

// A narrow window shows the list alone, so nothing is read until tab opens the
// overview, and going back gives the load up.
func TestNarrowListReadsNothing(t *testing.T) {
	for name, hide := range map[string]tea.Msg{
		"tab back": key("tab"),
		"esc":      key("esc"),
	} {
		t.Run(name, func(t *testing.T) {
			s := &overviewStub{hang: true}
			m := overviewModel(t, s, 3)
			send := func(msg tea.Msg) tea.Cmd {
				nm, cmd := m.Update(msg)
				m = nm.(Model)
				return cmd
			}
			send(tea.WindowSizeMsg{Width: 80, Height: 24})
			for _, k := range []string{"down", "down", "up"} {
				send(key(k))
				if send(overviewDueMsg{storeID: "s1", seq: m.overviewSeq}) != nil {
					t.Error("a pause ending under the list alone should send nothing")
				}
			}
			if m.overviewFor != "" {
				t.Fatalf("overviewFor = %q while only the list shows", m.overviewFor)
			}

			send(key("tab"))
			load := send(overviewDueMsg{storeID: "s1", seq: m.overviewSeq})
			if load == nil {
				t.Fatal("tab should start the pause and then the load")
			}
			done := make(chan tea.Msg, 1)
			go func() { done <- load() }()
			waitFor(t, "the request", func() bool { return len(s.requests()) == 1 })
			send(hide)
			select {
			case msg := <-done:
				if got, ok := msg.(overviewLoadedMsg); !ok || !errors.Is(got.err, context.Canceled) {
					t.Fatalf("msg = %#v, want a cancelled load", msg)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("going back to the list did not cancel the load")
			}
		})
	}
}

func TestNarrowTabLoadsOnce(t *testing.T) {
	s := &overviewStub{tuples: 3, changes: 3}
	m := overviewModel(t, s, 3)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	pumpUntil(t, nm, "s0", hasOverview("s0"), key("tab"))
	models := 0
	for _, p := range s.requests() {
		if strings.HasSuffix(p, "/authorization-models") {
			models++
		}
	}
	if models != 1 {
		t.Errorf("requests = %v, want one load", s.requests())
	}
}

// Shrinking the window until only the list shows gives the load up too.
func TestShrinkingToTheListCancelsTheLoad(t *testing.T) {
	m := overviewModel(t, &overviewStub{hang: true}, 1)
	nm, _ := m.Update(key("x"))
	nm, load := nm.Update(overviewDueMsg{storeID: "s0", seq: nm.(Model).overviewSeq})
	if load == nil {
		t.Fatal("the pause ending should start a load")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- load() }()
	nm.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	select {
	case msg := <-done:
		if got, ok := msg.(overviewLoadedMsg); !ok || !errors.Is(got.err, context.Canceled) {
			t.Fatalf("msg = %#v, want a cancelled load", msg)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shrinking the window did not cancel the load")
	}
}

func TestOverviewHasRoomInAWidePanel(t *testing.T) {
	s := &overviewStub{tuples: 1_000_000, changes: 1_000_000, long: true}
	m := overviewModel(t, s, 1)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 200, Height: 36})
	m = nm.(Model)
	now := overviewEpoch.Add(1_000_000 * time.Second)
	m.clock.SetNow(func() time.Time { return now })
	m = loaded(t, m)
	body := overviewText(m)
	if plus := ansi.Strip(viz.BigNumber("500+", style.Fg)[1]); !strings.Contains(body, plus) {
		t.Errorf("want big numbers:\n%s", body)
	}
	row := "user:u999999 viewer document:d142857"
	i := strings.Index(body, row)
	if i < 0 {
		t.Fatalf("want the whole row %q:\n%s", row, body)
	}
	if rest, _, _ := strings.Cut(body[i+len(row):], "\n"); !strings.HasSuffix(strings.TrimSpace(rest), "ago") && strings.TrimSpace(rest) != "just now" {
		t.Errorf("row ends %q, want its age", rest)
	}
}

// The side panel is at its narrowest, 40, in a 126-column window.
func TestOverviewHasRoomInTheNarrowestPanel(t *testing.T) {
	s := &overviewStub{tuples: 1_000_000, changes: 1_000_000, long: true}
	m := overviewModel(t, s, 1)
	m = sized(t, m, 126, 42)
	now := overviewEpoch.Add(1_000_000 * time.Second)
	m.clock.SetNow(func() time.Time { return now })
	m = loaded(t, m)
	require.LessOrEqual(t, m.kvWidth(), 40, "the narrowest panel beside a list")
	body := overviewText(m)
	assert.Contains(t, body, ansi.Strip(viz.BigNumber("500+", style.Fg)[1]), "big numbers")
	assert.Contains(t, body, "only the first 500 tuples were read")
	lines := strings.Split(body, "\n")
	i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "user:u999999") })
	require.Positive(t, i, body)
	assert.Regexp(t, `user:u999999 +(\S+ ago|just now)$`, lines[i], "the age stands beside the user")
	assert.Equal(t, "viewer document:d142857", strings.TrimSpace(lines[i+1]), body)
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	for d, want := range map[time.Duration]string{
		-time.Hour: "just now", 59 * time.Second: "just now", 5 * time.Minute: "5m ago", 3 * time.Hour: "3h ago",
		2 * day: "2d ago", 125 * day: "4mo ago", 364 * day: "11mo ago", 400 * day: "1y ago",
	} {
		if got := ago(now, now.Add(-d)); got != want {
			t.Errorf("ago(%v) = %q, want %q", d, got, want)
		}
	}
}
