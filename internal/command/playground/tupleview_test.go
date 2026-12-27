package playground

import (
	"encoding/json"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// objectStub answers reads with the tuples of one object.
type objectStub struct {
	users      []string // each holds viewer on the object asked for
	more, fail bool
	hang       bool
	refuse     string // the message a write is turned down with
	status     int    // and its status

	mu     sync.Mutex
	bodies []string
}

func (s *objectStub) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.bodies)
}

func (s *objectStub) client(t *testing.T) *openfga.Client {
	t.Helper()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.bodies = append(s.bodies, string(body))
		s.mu.Unlock()
		if s.hang {
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		if s.refuse != "" && strings.HasSuffix(r.URL.Path, "/write") {
			w.WriteHeader(s.status)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": "refused", "message": s.refuse})
			return
		}
		if s.fail {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"forbidden","message":"no"}`))
			return
		}
		var req openfga.ReadRequest
		_ = json.Unmarshal(body, &req)
		var out openfga.ReadResponse
		for _, u := range s.users {
			out.Tuples = append(out.Tuples, openfga.Tuple{Key: openfga.TupleKey{User: u, Relation: "viewer", Object: req.TupleKey.Object}})
		}
		if s.more {
			out.ContinuationToken = "next"
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return cl
}

func tupleOn(user, object string) openfga.Tuple {
	return openfga.Tuple{Key: openfga.TupleKey{User: user, Relation: "viewer", Object: object}}
}

// tuplesModel is a model on the Tuples screen with tuples loaded, reading from s.
func tuplesModel(t *testing.T, s *objectStub, w, h int, tuples ...openfga.Tuple) Model {
	t.Helper()
	configtest.Isolate(t)
	nm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: w, Height: h})
	m := nm.(Model)
	m.client = s.client(t)
	nm, _ = m.Update(tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen, tuples: tuples})
	m = nm.(Model)
	m.section, m.focus = secTuples, shell.FocusPanel
	return m
}

func send(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	nm, cmd := m.Update(msg)
	return nm.(Model), cmd
}

// startRead lets the pause on the selected tuple end and returns the load.
func startRead(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	m, _ = send(t, m, key("x")) // notices the selection
	if m.objectFor == "" {
		t.Fatal("no object is on screen")
	}
	return send(t, m, objectTuplesDueMsg{object: m.objectFor, gen: m.objectGen})
}

func readObject(t *testing.T, m Model) Model {
	t.Helper()
	m, load := startRead(t, m)
	if load == nil {
		t.Fatal("the pause ending should start a load")
	}
	m, _ = send(t, m, load())
	return m
}

// drawnTuple is what the panel says about the selected tuple.
func drawnTuple(m Model) string {
	w, h := m.panelSize()
	p := tuplesPanel(m, w, h)
	return p.Body + "\n" + p.After
}

func detailText(m Model) string {
	body := drawnTuple(m)
	return ansi.Strip(body)
}

func TestTupleDetailDrawsTheTuple(t *testing.T) {
	m := tuplesModel(t, &objectStub{}, 150, 45, tupleOn("user:anne", "document:roadmap"))
	m.tuples[0].Timestamp = time.Now().Add(-3 * time.Hour)
	body := detailText(m)
	want := ansi.Strip(viz.Tuple(tupleRef(m.tuples[0].Key), m.kvWidth()))
	for _, w := range []string{want, "Written " + localStamp(m.tuples[0].Timestamp)} {
		if !strings.Contains(body, w) {
			t.Errorf("detail misses %q:\n%s", w, body)
		}
	}
}

func TestTupleDetailShowsItsCondition(t *testing.T) {
	tu := tupleOn("user:anne", "document:roadmap")
	tu.Key.Condition = &openfga.RelationshipCondition{Name: "in_hours", Context: map[string]any{"tz": "UTC"}}
	body := detailText(tuplesModel(t, &objectStub{}, 150, 45, tu))
	for _, want := range []string{"Condition", "in_hours", `"tz":"UTC"`} {
		if !strings.Contains(body, want) {
			t.Errorf("detail misses %q:\n%s", want, body)
		}
	}
}

// A person who reads "writer" learns what else that means on the object, and
// which relations ask for more than it.
func TestTheDetailsSayWhatElseTheRelationMeans(t *testing.T) {
	m := tuplesModel(t, &objectStub{}, 150, 45, openfga.Tuple{Key: openfga.TupleKey{User: "user:anne", Relation: "writer", Object: "repo:1"}})
	m.graph = *dslGraph(t, `type repo
  relations
    define approved: [user]
    define writer: [user]
    define triager: writer
    define reader: triager
    define can_merge: writer and approved
`)
	body := detailText(m) + "\n"
	assert.Contains(t, body, "writer also means triager, reader\n")
	assert.Contains(t, body, "writer is only part of can_merge\n")

	m.tuples[0].Key.Relation = "reader"
	body = detailText(m)
	assert.NotContains(t, body, "also means")
	assert.NotContains(t, body, "only part of")
}

// Nothing of a long list is cut.
func TestTheDetailsNameEveryRelationThatFollows(t *testing.T) {
	dsl, names := "type repo\n  relations\n    define writer: [user]\n", []string{}
	for i := range 12 {
		names = append(names, "can_do_the_thing_"+strconv.Itoa(10+i))
		dsl += "    define " + names[i] + ": writer\n"
	}
	m := tuplesModel(t, &objectStub{}, 150, 45, openfga.Tuple{Key: openfga.TupleKey{User: "user:anne", Relation: "writer", Object: "repo:1"}})
	m.graph = *dslGraph(t, dsl)
	body := detailText(m)
	for _, name := range names {
		assert.Contains(t, body, name)
	}
}

// A name is one press wherever its line ends, also one with hyphens, which text
// may wrap after, and one that is wider than the panel.
func TestEveryRelationThatFollowsCanBePressed(t *testing.T) {
	tuples := []openfga.Tuple{{Key: openfga.TupleKey{User: "user:anne", Relation: "writer", Object: "repo:1"}}}
	dsl, names := "type repo\n  relations\n    define writer: [user]\n", []string{}
	for i := range 9 {
		names = append(names, "can-do-"+strings.Repeat("a-", i)+"thing-"+strconv.Itoa(10+i))
	}
	names = append(names, strings.Repeat("very_", 9)+"long")
	for _, name := range names {
		dsl += "    define " + name + ": [user] or writer\n"
		tuples = append(tuples, openfga.Tuple{Key: openfga.TupleKey{User: "user:anne", Relation: name, Object: "repo:1"}})
	}
	fresh := func() Model {
		m := tuplesModel(t, &objectStub{}, 150, 60, tuples...)
		m.graph = *dslGraph(t, dsl)
		return m
	}
	m := fresh()
	require.Greater(t, len(names[9]), m.kvWidth())

	lines := strings.Split(seen(m), "\n")
	top := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "also means") })
	require.Positive(t, top)
	for i, name := range names {
		end := name
		if i == 9 {
			end = "_long"
		}
		pressed := false
		for y := top; y < len(lines); y++ {
			if at := strings.LastIndex(lines[y], end); at >= 0 {
				got := clickAt(fresh(), ansi.StringWidth(lines[y][:at+len(end)])-1, y)
				row, _ := got.tuplesList.Selected()
				assert.Equal(t, name, got.tuples[row.Index].Key.Relation)
				pressed = true
			}
		}
		assert.True(t, pressed, "%s is not whole on one line", name)
	}
}

// The text under the buttons has the colours of the drawing over them: a user, a
// relation and an object each its own.
func TestTheDetailsColourUsersRelationsAndObjects(t *testing.T) {
	s := &objectStub{users: []string{"user:anne", "user:zed"}}
	m := readObject(t, tuplesModel(t, s, 150, 45, tupleOn("user:anne", "document:roadmap")))
	m.graph = *dslGraph(t, "type document\n  relations\n    define viewer: [user]\n    define can_share: viewer\n")
	w, h := m.panelSize()
	after := tuplesPanel(m, w, h).After
	for what, want := range map[string]string{
		"object":   viz.Fg(style.TupleObject, "document:roadmap"),
		"user":     viz.Fg(style.TupleUser, "user:zed"),
		"relation": viz.Fg(style.TupleRelation, "viewer"),
		"follows":  viz.Fg(style.TupleRelation, "can_share"),
	} {
		if !strings.Contains(after, want) {
			t.Errorf("the %s has another colour: want %q in\n%q", what, want, after)
		}
	}
}

func TestOtherTuplesComeFromTheServer(t *testing.T) {
	s := &objectStub{users: []string{"user:anne", "user:zed"}}
	m := readObject(t, tuplesModel(t, s, 150, 45, tupleOn("user:anne", "document:roadmap")))
	got := s.requests()
	if len(got) != 1 {
		t.Fatalf("requests = %v, want one", got)
	}
	var req map[string]any
	if err := json.Unmarshal([]byte(got[0]), &req); err != nil {
		t.Fatal(err)
	}
	if tk, _ := req["tuple_key"].(map[string]any); len(tk) != 1 || tk["object"] != "document:roadmap" || req["page_size"] != float64(50) {
		t.Errorf("request = %s, want only the object, 50 at most", got[0])
	}
	_, rows, _ := strings.Cut(detailText(m), objectHeading)
	// Who first, and the relation at the far edge of the same row.
	if !regexp.MustCompile(`(?m)^user:zed +viewer$`).MatchString(rows) {
		t.Errorf("a tuple outside the loaded ones is missing:\n%s", rows)
	}
	if strings.Contains(rows, "user:anne") {
		t.Errorf("the selected tuple is listed again:\n%s", rows)
	}
}

func TestOtherTuplesHeadingNamesTheObject(t *testing.T) {
	long := "document:" + strings.Repeat("x", 200)
	for _, tc := range []struct {
		w            int
		object, want string
	}{
		{150, "document:roadmap", objectHeading + " document:roadmap\n"},
		{36, "document:roadmap", objectHeading + " document:roadmap\n"},
		{150, long, objectHeading + " document:xxx"},
		{36, long, "x…x"},
	} {
		m := tuplesModel(t, &objectStub{}, tc.w, 45, tupleOn("user:anne", tc.object))
		body := detailText(m)
		if !strings.Contains(body, tc.want) {
			t.Errorf("at %d columns want %q:\n%s", tc.w, tc.want, body)
		}
		if got := lipgloss.Width(body); got > m.kvWidth() {
			t.Errorf("at %d columns the detail is %d wide in %d", tc.w, got, m.kvWidth())
		}
	}
}

func TestOtherTuplesStates(t *testing.T) {
	many := []string{"user:anne"}
	for i := range 40 {
		many = append(many, "user:"+strconv.Itoa(i))
	}
	for name, tc := range map[string]struct {
		stub      *objectStub
		want, not string
	}{
		"none":   {&objectStub{users: []string{"user:anne"}}, "none", "and "},
		"failed": {&objectStub{fail: true}, unreadable, "none"},
		"all":    {&objectStub{users: many}, "user:39", "and "},
		"more":   {&objectStub{users: []string{"user:bob"}, more: true}, "and more", "none"},
		"both":   {&objectStub{users: many, more: true}, "and more", "and 3"},
	} {
		t.Run(name, func(t *testing.T) {
			m := tuplesModel(t, tc.stub, 150, 32, tupleOn("user:anne", "document:roadmap"))
			if body := detailText(m); !strings.Contains(body, "reading…") {
				t.Errorf("before the answer:\n%s", body)
			}
			toasts := len(m.toasts.Levels())
			m = readObject(t, m)
			body := detailText(m)
			_, rows, _ := strings.Cut(body, objectHeading)
			if !strings.Contains(rows, tc.want) || strings.Contains(rows, tc.not) {
				t.Errorf("want %q and no %q:\n%s", tc.want, tc.not, body)
			}
			if len(m.toasts.Levels()) != toasts {
				t.Error("a background read must not raise a toast")
			}
		})
	}
}

// Long users give way, so the relation is always read whole.
func TestOtherTuplesKeepTheRelation(t *testing.T) {
	m := readObject(t, tuplesModel(t, &objectStub{users: []string{"user:" + strings.Repeat("x", 200)}}, 110, 45, tupleOn("user:anne", "document:roadmap")))
	_, rows, _ := strings.Cut(detailText(m), objectHeading)
	if !strings.Contains(rows, "x…x") || !strings.Contains(rows, "x  viewer") {
		t.Errorf("rows:\n%s", rows)
	}
}

func TestOtherTuplesAreAskedOncePerObject(t *testing.T) {
	s := &objectStub{}
	m := tuplesModel(t, s, 150, 45,
		tupleOn("user:anne", "document:a"), tupleOn("user:bob", "document:a"), tupleOn("user:anne", "document:b"))
	m = readObject(t, m)
	gen := m.objectGen
	m, _ = send(t, m, key("down"))
	if m.objectGen != gen {
		t.Error("another tuple on the same object must keep what is being read")
	}
	m, _ = send(t, m, key("down"))
	m = readObject(t, m)
	m, _ = send(t, m, key("up"))
	if _, load := send(t, m, objectTuplesDueMsg{object: m.objectFor, gen: gen}); load != nil {
		t.Error("an old pause should send nothing")
	}
	if len(s.requests()) != 2 {
		t.Errorf("requests = %v, want one per object", s.requests())
	}

	// What drops the cache.
	for name, drop := range map[string]func(Model) Model{
		"reload": func(m Model) Model { n, _ := send(t, m, key("r")); return n },
		"write": func(m Model) Model {
			n, _ := send(t, m, tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen)})
			return n
		},
		"store switch": func(m Model) Model { m.selectStore(openfga.Store{ID: "store-2"}); return m },
	} {
		t.Run(name, func(t *testing.T) {
			m := readObject(t, tuplesModel(t, &objectStub{fail: true}, 150, 45, tupleOn("user:anne", "document:a")))
			if m.objects["document:a"] == nil {
				t.Fatal("a failed read is cached")
			}
			if m = drop(m); m.objects["document:a"] != nil {
				t.Error("still cached")
			}
		})
	}
}

func TestLeftObjectReadIsCancelled(t *testing.T) {
	for name, leave := range map[string]func(Model) Model{
		"other object": func(m Model) Model { n, _ := send(t, m, key("down")); return n },
		"section":      func(m Model) Model { n, _ := send(t, m, key("5")); return n },
		"compact":      func(m Model) Model { n, _ := send(t, m, key("v")); return n },
		"narrow": func(m Model) Model {
			n, _ := send(t, m, tea.WindowSizeMsg{Width: 85, Height: 30})
			return n
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := &objectStub{hang: true}
			m := tuplesModel(t, s, 150, 45, tupleOn("user:anne", "document:a"), tupleOn("user:anne", "document:b"))
			m, load := startRead(t, m)
			done := make(chan tea.Msg, 1)
			go func() { done <- load() }()
			waitFor(t, "the request", func() bool { return len(s.requests()) == 1 })
			m = leave(m)
			select {
			case msg := <-done:
				m, _ = send(t, m, msg)
				if m.objects["document:a"] != nil {
					t.Error("a cancelled read must not be cached")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the read left behind was not cancelled")
			}
		})
	}
}

func TestHiddenDetailAsksNothing(t *testing.T) {
	for name, m := range map[string]Model{
		"narrow": tuplesModel(t, &objectStub{}, 85, 30, tupleOn("user:anne", "document:a")),
		"compact": func() Model {
			m := tuplesModel(t, &objectStub{}, 150, 45, tupleOn("user:anne", "document:a"))
			m.compact = true
			return m
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := send(t, m, key("x"))
			if _, load := send(t, m, objectTuplesDueMsg{object: "document:a", gen: m.objectGen}); m.objectFor != "" || load != nil {
				t.Fatalf("read for a hidden detail: objectFor = %q", m.objectFor)
			}
			show := key("tab")
			if m.compact {
				show = key("v")
			}
			m, _ = send(t, m, show)
			if m.objectFor != "document:a" {
				t.Errorf("objectFor = %q once shown", m.objectFor)
			}
		})
	}
}

// changesModel is a model on the Changes screen with one write and one delete.
func agedChangesModel(t *testing.T, at time.Time) Model {
	t.Helper()
	configtest.Isolate(t)
	nm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: 150, Height: 45})
	m := nm.(Model)
	m.section, m.focus = secChanges, shell.FocusPanel
	m, _ = send(t, m, changesLoadedMsg{storeID: m.storeID, gen: m.changesGen, feed: changeFeed{changes: []openfga.TupleChange{
		{TupleKey: tupleOn("user:anne", "document:a").Key, Operation: "TUPLE_OPERATION_WRITE", Timestamp: at},
		{TupleKey: tupleOn("user:bob", "document:b").Key, Operation: "TUPLE_OPERATION_DELETE", Timestamp: at},
	}}})
	return m
}

func rowTexts(m Model) string {
	var rows []string
	for _, it := range m.changesList.Model.VisibleItems() {
		rows = append(rows, it.(interface{ Description() string }).Description())
	}
	return strings.Join(rows, "\n")
}

// Green and red say what happened; the tuple's parts look as they do in Tuples.
func TestChangeDetailColoursOnlyTheOperation(t *testing.T) {
	m := agedChangesModel(t, time.Now())
	for i, want := range []struct {
		head, user string
		op         color.Color
	}{
		{viz.Bold(style.Green, "＋ written"), "user:anne", style.Green},
		{viz.Bold(style.Red, "－ deleted"), "user:bob", style.Red},
	} {
		m.changesList.SelectIndex(i)
		_, body := m.changePreview()
		for _, w := range []string{want.head, viz.Bold(style.TupleUser, want.user), "just now", localStamp(m.changes[i].Timestamp)} {
			if !strings.Contains(body, w) {
				t.Errorf("change %d misses %q:\n%q", i, w, body)
			}
		}
		// The drawing is the one Tuples shows, whatever happened to the tuple. Its
		// arrow is green, so only red can be looked for.
		if drawn := viz.Tuple(tupleRef(m.changes[i].TupleKey), m.kvWidth()); !strings.Contains(body, drawn) {
			t.Errorf("change %d: the tuple is not drawn as in Tuples:\n%q", i, body)
		} else if code, _, _ := strings.Cut(viz.Fg(want.op, "x"), "x"); want.op == style.Red && strings.Contains(drawn, strings.TrimSuffix(strings.TrimPrefix(code, "\x1b["), "m")) {
			t.Errorf("change %d: the tuple is in the operation's colour:\n%q", i, drawn)
		}
		if strings.Contains(body, objectHeading) {
			t.Error("the Changes detail lists no other tuples")
		}
	}
	for _, want := range []string{"written", "deleted", "just now"} {
		if rows := stripANSIView(m.changesList.View()); !strings.Contains(rows, want) {
			t.Errorf("rows miss %q:\n%s", want, rows)
		}
	}
}

func TestChangeRowsRedrawOnThemeSwitch(t *testing.T) {
	defer style.SetTheme(style.Active.Name)
	m := agedChangesModel(t, time.Now())
	m.changesList.SelectIndex(1)
	before := rowTexts(m)
	if !m.applyTheme("mono") {
		t.Fatal("no mono theme")
	}
	if rowTexts(m) == before {
		t.Error("the rows kept the old theme's colours")
	}
	if got := m.changesList.Model.Index(); got != 1 {
		t.Errorf("selection = %d, want 1", got)
	}
}

func TestChangeRowAgesKeepUp(t *testing.T) {
	now := time.Now()
	m := agedChangesModel(t, now)
	m.changesList.Model.SetFilterText("document:b")
	m.clock.SetNow(func() time.Time { return now.Add(time.Hour) })
	m, _ = send(t, m, changeAgesDueMsg{})
	rows := ansi.Strip(rowTexts(m))
	if strings.Contains(rows, "just now") || !strings.Contains(rows, "1h ago") {
		t.Errorf("ages not rebuilt:\n%s", rows)
	}
	if !m.changesList.FilterApplied() || len(m.changesList.Model.VisibleItems()) != 1 {
		t.Error("the filter was lost")
	}
	if it, ok := m.changesList.Selected(); !ok || it.Index != 1 {
		t.Errorf("selection = %+v, want the filtered change", it)
	}
	if !m.changeAgesTicking {
		t.Error("no timer for the next minute")
	}
}

func TestTupleAndChangeViewsFitTheWindow(t *testing.T) {
	long := "organization:" + strings.Repeat("長", 40) + "#member"
	users := []string{}
	for i := range 45 {
		users = append(users, long+strconv.Itoa(i))
	}
	tu := tupleOn(long, "document:"+strings.Repeat("d", 90))
	tu.Timestamp = time.Now()
	tu.Key.Condition = &openfga.RelationshipCondition{Name: "in_hours", Context: map[string]any{"tz": strings.Repeat("UTC ", 30)}}
	defer icons.Apply(icons.Current())
	for _, mode := range []icons.Mode{icons.ModeNerdFont, icons.ModeUnicode, icons.ModeOff} {
		for _, size := range [][2]int{{80, 24}, {100, 30}, {110, 32}, {150, 40}, {200, 50}} {
			icons.Apply(mode)
			m := tuplesModel(t, &objectStub{users: users, more: true}, size[0], size[1], tu)
			m.detailFull = m.splitNarrow()
			m = readObject(t, m)
			c := agedChangesModel(t, time.Now())
			c, _ = send(t, c, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			c.changes[0].TupleKey = tu.Key
			c.detailFull = c.splitNarrow()
			for screen, v := range map[string]Model{"tuples": m, "changes": c} {
				body := drawnTuple(v)
				if screen == "changes" {
					_, body = v.changePreview()
				}
				lines := strings.Split(body, "\n")
				for _, l := range lines {
					if got := lipgloss.Width(l); got > v.kvWidth() {
						t.Errorf("%v %v %s: line %d wide in %d: %q", mode, size, screen, got, v.kvWidth(), ansi.Strip(l))
					}
					if mode == icons.ModeOff && strings.ContainsAny(l, "＋－▶▼→") {
						t.Errorf("glyph with icons off: %q", ansi.Strip(l))
					}
				}
				render(t, v, screen)
			}
		}
	}
}
