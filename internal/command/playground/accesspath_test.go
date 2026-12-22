package playground

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
)

// fakeGraph is a store as the search sees it. Keys are "user rel object" for
// tuples and checks, and "object#rel" for trees.
type fakeGraph struct {
	tuples  map[string]bool // value: the tuple has a condition
	trees   map[string]*fga.ResNode
	allowed map[string]bool
	failAt  int // the call that fails, counting from 1
	calls   []string
}

func (g *fakeGraph) call(s string) error {
	g.calls = append(g.calls, s)
	if len(g.calls) == g.failAt {
		return errors.New("rate limited")
	}
	return nil
}

func (g *fakeGraph) client() pathClient {
	return pathClient{
		direct: func(user, rel, obj string) (bool, bool, error) {
			err := g.call("read " + user + " " + rel + " " + obj)
			conditioned, ok := g.tuples[user+" "+rel+" "+obj]
			return ok, conditioned, err
		},
		expand: func(rel, obj string) (*fga.ResNode, error) {
			err := g.call("expand " + obj + "#" + rel)
			if n := g.trees[obj+"#"+rel]; n != nil {
				return n, err
			}
			return &fga.ResNode{}, err
		},
		check: func(user, rel, obj string) (bool, error) {
			err := g.call("check " + user + " " + rel + " " + obj)
			return g.allowed[user+" "+rel+" "+obj], err
		},
	}
}

func users(u ...string) *fga.ResNode { return &fga.ResNode{Users: u} }

func node(op fga.ResOp, kids ...*fga.ResNode) *fga.ResNode {
	return &fga.ResNode{Op: op, Children: kids}
}

func nodes(n ...pathNode) accessPath { return accessPath{nodes: n} }

func at(ref string, rels ...string) pathNode { return pathNode{ref: ref, rels: rels} }

func find(g *fakeGraph, rel, obj string) accessPath {
	return findPath(g.client(), "user:anne", rel, obj, pathRequestCap)
}

func wantPath(t *testing.T, got, want accessPath) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("path = %+v, want %+v", got, want)
	}
}

func TestPathForADirectTupleNeedsNoExpand(t *testing.T) {
	g := &fakeGraph{tuples: map[string]bool{"user:anne viewer document:1": false}}
	wantPath(t, find(g, "viewer", "document:1"), nodes(at("user:anne"), at("document:1", "viewer")))
	if len(g.calls) != 1 {
		t.Errorf("calls = %q, want the one read", g.calls)
	}
}

func TestPathThroughAGroup(t *testing.T) {
	g := &fakeGraph{
		tuples:  map[string]bool{"user:anne member team:eng": false},
		trees:   map[string]*fga.ResNode{"document:1#viewer": users("team:eng#member")},
		allowed: map[string]bool{"user:anne member team:eng": true},
	}
	wantPath(t, find(g, "viewer", "document:1"),
		nodes(at("user:anne"), at("team:eng", "member"), at("document:1", "viewer")))
}

func TestPathThroughAParentFolder(t *testing.T) {
	g := &fakeGraph{
		tuples: map[string]bool{"user:anne owner folder:a": false},
		trees: map[string]*fga.ResNode{
			"document:1#viewer": node(fga.ResUnion, users(), &fga.ResNode{TTUFrom: "document:1#parent", TTUTo: []string{"folder:a#viewer"}}),
			"folder:a#viewer":   {Computed: "folder:a#owner"},
		},
		allowed: map[string]bool{"user:anne viewer folder:a": true, "user:anne owner folder:a": true},
	}
	wantPath(t, find(g, "viewer", "document:1"),
		nodes(at("user:anne"), at("folder:a", "owner", "viewer"), at("document:1", "viewer")))
}

func TestPathThroughNestedGroupsWithACycleEnds(t *testing.T) {
	g := &fakeGraph{
		trees: map[string]*fga.ResNode{
			"team:a#member": users("team:b#member"),
			"team:b#member": users("team:a#member"),
		},
		allowed: map[string]bool{"user:anne member team:a": true, "user:anne member team:b": true},
	}
	wantPath(t, find(g, "member", "team:a"), accessPath{})
	if len(g.calls) > 6 {
		t.Errorf("calls = %q, a visited set was asked again", g.calls)
	}

	g.trees["team:b#member"] = users("team:a#member", "user:*")
	wantPath(t, find(g, "member", "team:a"),
		nodes(at("user:anne"), at("team:b", "member"), at("team:a", "member")))
}

func TestPathWithHundredsOfGroupsStopsAtTheCap(t *testing.T) {
	var groups []string
	for i := range 500 {
		groups = append(groups, "team:"+itoa(i)+"#member")
	}
	g := &fakeGraph{trees: map[string]*fga.ResNode{"document:1#viewer": users(groups...)}}
	wantPath(t, find(g, "viewer", "document:1"), accessPath{tooBig: true})
	if len(g.calls) != pathRequestCap {
		t.Errorf("%d calls, want %d", len(g.calls), pathRequestCap)
	}
}

func TestPathPrefersAnUnconditionedRoute(t *testing.T) {
	g := &fakeGraph{
		tuples: map[string]bool{
			"user:anne member team:a": true,
			"user:anne member team:b": false,
		},
		trees: map[string]*fga.ResNode{
			"document:1#viewer": users("team:a#member", "team:b#member"),
			"team:a#member":     users("user:anne"),
		},
		allowed: map[string]bool{"user:anne member team:a": true, "user:anne member team:b": true},
	}
	wantPath(t, find(g, "viewer", "document:1"),
		nodes(at("user:anne"), at("team:b", "member"), at("document:1", "viewer")))

	// With no other grant the conditioned tuple is the path.
	delete(g.allowed, "user:anne member team:b")
	wantPath(t, find(g, "viewer", "document:1"),
		nodes(at("user:anne"), at("team:a", "member"), at("document:1", "viewer")))
}

func TestPathIgnoresTheSubtractedBranch(t *testing.T) {
	g := &fakeGraph{
		trees: map[string]*fga.ResNode{"document:1#viewer": node(fga.ResExclusion,
			users(), users("user:anne"))},
	}
	wantPath(t, find(g, "viewer", "document:1"), accessPath{})

	// An intersection follows its first granting child.
	g.trees["document:1#viewer"] = node(fga.ResIntersection,
		&fga.ResNode{Computed: "document:1#editor"}, users("user:*"))
	wantPath(t, find(g, "viewer", "document:1"), nodes(at("user:anne"), at("document:1", "viewer")))
}

func TestPathForAUsersetOrWildcardUser(t *testing.T) {
	g := &fakeGraph{
		trees:   map[string]*fga.ResNode{"document:1#viewer": users("team:eng#member")},
		allowed: map[string]bool{"team:eng#member member team:eng": true},
	}
	wantPath(t, findPath(g.client(), "team:eng#member", "viewer", "document:1", pathRequestCap),
		nodes(at("team:eng#member"), at("document:1", "viewer")))

	// A wildcard of the type does not cover a userset of it.
	g = &fakeGraph{trees: map[string]*fga.ResNode{"document:1#viewer": users("team:*")}}
	wantPath(t, findPath(g.client(), "team:eng#member", "viewer", "document:1", pathRequestCap), accessPath{})
}

func TestPathStopsAtTheFirstFailure(t *testing.T) {
	for failAt := 1; failAt <= 3; failAt++ {
		g := &fakeGraph{
			failAt: failAt,
			trees:  map[string]*fga.ResNode{"document:1#viewer": users("team:a#member", "team:b#member")},
		}
		wantPath(t, find(g, "viewer", "document:1"), accessPath{failed: true})
		if len(g.calls) != failAt {
			t.Errorf("fail at %d: %q, asked again after a refusal", failAt, g.calls)
		}
	}
}

// pathStub answers the search's three requests.
type pathStub struct {
	hang   bool
	mu     sync.Mutex
	bodies []string
}

func (s *pathStub) client(t *testing.T) *openfga.Client {
	t.Helper()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.bodies = append(s.bodies, r.URL.Path+" "+string(body))
		s.mu.Unlock()
		if s.hang {
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		var out any = openfga.ReadResponse{}
		switch {
		case strings.HasSuffix(r.URL.Path, "/expand"):
			out = map[string]any{"tree": map[string]any{"root": map[string]any{
				"leaf": map[string]any{"users": map[string]any{"users": []string{"team:eng#member"}}},
			}}}
		case strings.HasSuffix(r.URL.Path, "/check"):
			out = map[string]any{"allowed": true}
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

// A contextual tuple for the question itself answers without a request; the
// other requests carry the question's context and contextual tuples.
func TestPathUsesAContextualTuple(t *testing.T) {
	s := &pathStub{}
	cl := s.client(t)
	q := [3]string{"user:anne", "viewer", "document:1"}
	qc := queryCtx{
		context:    map[string]any{"ip": "10.0.0.1"},
		contextual: []openfga.TupleKey{{User: "user:anne", Relation: "viewer", Object: "document:1"}},
	}
	msg := findPathCmd(t.Context(), cl, "s", "m", q, qc, 7)().(pathFoundMsg)
	wantPath(t, msg.path, nodes(at("user:anne"), at("document:1", "viewer")))
	if len(s.bodies) != 0 || msg.gen != 7 || msg.storeID != "s" || msg.modelID != "m" {
		t.Errorf("requests %q, msg %+v", s.bodies, msg)
	}

	qc.contextual = []openfga.TupleKey{{User: "user:anne", Relation: "member", Object: "team:eng"}}
	msg = findPathCmd(t.Context(), cl, "s", "m", q, qc, 8)().(pathFoundMsg)
	wantPath(t, msg.path, nodes(at("user:anne"), at("team:eng", "member"), at("document:1", "viewer")))
	for _, b := range s.bodies {
		if !strings.Contains(b, "/read ") && !strings.Contains(b, "contextual_tuples") {
			t.Errorf("request without the contextual tuples: %s", b)
		}
		if strings.Contains(b, "/check ") && !strings.Contains(b, "10.0.0.1") {
			t.Errorf("check without the context: %s", b)
		}
	}
}

func pathModel(t *testing.T, s *pathStub, w, h int) Model {
	t.Helper()
	configtest.Isolate(t)
	m, _ := send(t, newTestModel().(Model), tea.WindowSizeMsg{Width: w, Height: h})
	m.client = s.client(t)
	m.section = secQuery
	m.storeID, m.modelID = "s1", "m1"
	return m
}

func checkResult(m Model, ok bool) queryResultMsg {
	return queryResultMsg{
		storeID: m.storeID, modelID: m.modelID, gen: m.queryGen, badge: true, ok: ok, mode: "check", ms: 4,
		vals:  [3]string{"user:anne", "viewer", "document:roadmap"},
		lines: []string{"user:anne viewer document:roadmap", "resolution: .union"},
	}
}

func answer(m Model, p accessPath) pathFoundMsg {
	return pathFoundMsg{storeID: m.storeID, modelID: m.modelID, gen: m.pathGen, path: p}
}

func card(m Model) string { return ansi.Strip(m.renderResult()) }

var pathLines = []string{
	"finding the path…",
	"the path is too big to draw",
	"the path could not be read",
	"no path to draw: the answer depends on context or contextual tuples",
}

func TestCheckCardStates(t *testing.T) {
	m := pathModel(t, &pathStub{}, 150, 45)
	m, _ = send(t, m, checkResult(m, true))
	wantCard := func(want string, not ...string) {
		t.Helper()
		got := card(m)
		if !strings.Contains(got, want) {
			t.Errorf("card misses %q:\n%s", want, got)
		}
		for _, l := range append(pathLines, not...) {
			if l != want && strings.Contains(got, l) {
				t.Errorf("card should not say %q:\n%s", l, got)
			}
		}
	}
	wantCard("finding the path…", "DENIED")
	for _, w := range []string{"ALLOWED", "user:anne has viewer on document:roadmap", "4ms", "resolution: .union"} {
		if !strings.Contains(card(m), w) {
			t.Errorf("card misses %q:\n%s", w, card(m))
		}
	}

	for i, p := range []accessPath{{tooBig: true}, {failed: true}, {}} {
		m, _ = send(t, m, checkResult(m, true))
		m, _ = send(t, m, answer(m, p))
		wantCard(pathLines[i+1])
	}

	m, _ = send(t, m, checkResult(m, true))
	m, _ = send(t, m, answer(m, nodes(at("user:anne"), at("team:eng", "member"), at("document:roadmap", "editor", "viewer"))))
	got := card(m)
	if !strings.Contains(got, "editor "+icons.Arrow()+" viewer") || strings.Index(got, "team:eng") > strings.LastIndex(got, "document:roadmap") {
		t.Errorf("want the chain, user first:\n%s", got)
	}

	m, _ = send(t, m, checkResult(m, false))
	wantCard("no path", "ALLOWED")
	wantCard("DENIED")
	if m.pathCancel != nil || m.result.finding {
		t.Error("a denied check must not search")
	}

	// The Assertions screen seeds a verdict without a search.
	m.result = queryResultMsg{badge: true, ok: true, mode: "check", vals: m.result.vals}
	wantCard("ALLOWED", "no path")
}

func TestPathComesBackWithItsCheck(t *testing.T) {
	m := pathModel(t, &pathStub{}, 150, 45)
	m, _ = send(t, m, checkResult(m, true))
	m.setQueryMode(1)
	m, _ = send(t, m, answer(m, nodes(at("user:anne"), at("team:eng", "member"))))
	if m.result.path != nil {
		t.Error("the path landed on another mode's result")
	}
	m.setQueryMode(0)
	if !strings.Contains(card(m), "team:eng") {
		t.Errorf("path lost:\n%s", card(m))
	}
}

func TestLatePathIsDropped(t *testing.T) {
	for name, supersede := range map[string]func(*testing.T, Model) Model{
		"rerun": func(t *testing.T, m Model) Model {
			nm, _ := m.rerunHistory(histEntry{mode: "check", vals: [3]string{"user:bob", "viewer", "document:1"}})
			return nm.(Model)
		},
		"another mode's query": func(t *testing.T, m Model) Model {
			m.setQueryMode(1)
			nm, _ := m.rerunHistory(histEntry{mode: "list-objects", vals: [3]string{"document", "viewer", "user:bob"}})
			m = nm.(Model)
			m.setQueryMode(0)
			return m
		},
		"store switch": func(t *testing.T, m Model) Model {
			m.selectStore(openfga.Store{ID: "s2"})
			return m
		},
		"model switch": func(t *testing.T, m Model) Model {
			m, _ = send(t, m, modelLoadedMsg{storeID: m.storeID, gen: m.modelGen, modelID: "m2"})
			return m
		},
		"profile switch": func(t *testing.T, m Model) Model {
			m.activateResolved(config.Resolved{}, m.client, "switched")
			return m
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := &pathStub{hang: true}
			m := pathModel(t, s, 150, 45)
			msg := checkResult(m, true)
			search := m.startPath(&msg)
			m.result, m.hasResult = msg, true
			late := answer(m, nodes(at("user:anne"), at("team:late", "member")))
			done := make(chan tea.Msg)
			go func() { done <- search() }()

			m = supersede(t, m)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("the replaced search is still running")
			}
			m, _ = send(t, m, late)
			if m.result.path != nil || m.result.finding || m.modeKept[0].res.finding || m.modeKept[0].res.path != nil {
				t.Errorf("late path kept: %+v", m.result)
			}
		})
	}
}

func TestCheckCardFitsThePane(t *testing.T) {
	long := strings.Repeat("x", 90)
	var chain []pathNode
	chain = append(chain, at("user:"+long))
	for i := range 30 {
		chain = append(chain, at("folder:"+itoa(i)+long, "owner", "editor", long, "viewer"))
	}
	chain = append(chain, at("document:last\x1b]0;title\x07", "viewer"))
	short := []pathNode{at("user:anne"), at("team:eng", "member"), at("document:1", "viewer")}

	for _, mode := range []icons.Mode{icons.ModeUnicode, icons.ModeOff} {
		old := icons.Current()
		icons.Apply(mode)
		t.Cleanup(func() { icons.Apply(old) })
		for _, size := range [][2]int{{80, 24}, {100, 30}, {200, 60}} {
			m := pathModel(t, &pathStub{}, size[0], size[1])
			w, h := m.contentSize()
			fits := func(what string) {
				t.Helper()
				lines := strings.Split(m.renderResult(), "\n")
				if len(lines) > h-3 {
					t.Errorf("%v %v %s: %d rows in %d", mode, size, what, len(lines), h-3)
				}
				for _, l := range lines {
					if got := lipgloss.Width(l); got > w {
						t.Errorf("%v %v %s: line %d wide in %d: %q", mode, size, what, got, w, ansi.Strip(l))
					}
					if strings.Contains(l, "\x1b]0") {
						t.Errorf("unsanitised name: %q", l)
					}
					if mode == icons.ModeOff && strings.ContainsAny(ansi.Strip(l), "●○✗✓→▶") {
						t.Errorf("%v %s: glyph with icons off: %q", size, what, ansi.Strip(l))
					}
				}
				render(t, m, what)
			}
			for _, ok := range []bool{true, false} {
				msg := checkResult(m, ok)
				msg.vals = [3]string{"user:" + long, long, "document:" + long}
				m, _ = send(t, m, msg)
				fits("verdict")
			}
			for _, p := range []accessPath{{tooBig: true}, {failed: true}, {}, nodes(short...), nodes(chain...)} {
				m, _ = send(t, m, checkResult(m, true))
				m, _ = send(t, m, answer(m, p))
				fits("path")
			}
			got := card(m)
			if !strings.Contains(got, "user:xxx") || !strings.Contains(got, "document:last") || !strings.Contains(got, " more …") {
				t.Errorf("%v %v: a long path keeps both ends:\n%s", mode, size, got)
			}
		}
	}
}

func TestPathIsFinishedWithMotionOff(t *testing.T) {
	m := pathModel(t, &pathStub{}, 150, 45)
	now := time.Unix(1000, 0)
	m.clock.SetNow(func() time.Time { return now })
	p := nodes(at("user:anne"), at("team:eng", "member"), at("document:1", "viewer"))
	draw := func() string {
		m, _ = send(t, m, checkResult(m, true))
		m, _ = send(t, m, answer(m, p))
		return card(m)
	}

	defer motion.Enable(motion.Enable(true))
	unlit := draw()
	if strings.Contains(unlit, "●") || !strings.Contains(unlit, "○") {
		t.Errorf("the path starts unlit:\n%s", unlit)
	}
	now = now.Add(time.Minute)
	lit := card(m)
	if strings.Contains(lit, "○") || !strings.Contains(lit, "●") {
		t.Errorf("the path ends lit, told apart by glyph:\n%s", lit)
	}

	motion.Enable(false)
	if got := draw(); got != lit {
		t.Errorf("motion off should draw the final state at once:\n%s", got)
	}

	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("mono")
	if got := m.renderResult(); strings.Contains(got, "38;") || strings.Contains(got, "48;") {
		t.Errorf("colour under mono: %q", got)
	}
}
