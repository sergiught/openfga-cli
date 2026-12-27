package playground

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/language/pkg/go/transformer"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/style/styletest"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// fakeGraph is a store as the search sees it. Keys are "user rel object" for
// tuples and checks, and "object#rel" for trees.
type fakeGraph struct {
	tuples  map[string]bool // value: the tuple has a condition
	trees   map[string]*fga.ResNode
	allowed map[string]bool
	failAt  int // the call that fails, counting from 1
	calls   []string
	model   *fga.Graph // nil: unknown
}

// dslGraph parses a model written in the DSL.
func dslGraph(t *testing.T, dsl string) *fga.Graph {
	t.Helper()
	js, err := transformer.TransformDSLToJSON("model\n  schema 1.1\ntype user\n" + dsl)
	if err != nil {
		t.Fatal(err)
	}
	var am openfga.AuthorizationModel
	if err := json.Unmarshal([]byte(js), &am); err != nil {
		t.Fatal(err)
	}
	am.ID = "m1"
	g := fga.ParseModel(&am)
	return &g
}

const groupModel = `type team
  relations
    define member: [user, user:*, team#member]
type folder
  relations
    define owner: [user]
    define viewer: owner
type document
  relations
    define parent: [folder]
    define viewer: [user, user:*, team#member] or viewer from parent
`

func (g *fakeGraph) call(s string) error {
	g.calls = append(g.calls, s)
	if len(g.calls) == g.failAt {
		return errors.New("rate limited")
	}
	return nil
}

func (g *fakeGraph) client() pathClient {
	return pathClient{
		model: g.model,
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

// viaParent is a node reached through its "parent" tuple.
func viaParent(ref string, rels ...string) pathNode {
	return pathNode{ref: ref, rels: rels, via: "parent"}
}

func wantPath(t *testing.T, got, want accessPath) {
	t.Helper()
	// What the rules ask for besides the chain has tests of its own.
	got.needs, got.also = nil, nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("path = %+v, want %+v", got, want)
	}
}

func TestPathForADirectTupleNeedsNoExpand(t *testing.T) {
	g := &fakeGraph{model: dslGraph(t, groupModel), tuples: map[string]bool{"user:anne viewer document:1": false}}
	wantPath(t, find(g, "viewer", "document:1"), nodes(at("user:anne"), at("document:1", "viewer")))
	if len(g.calls) != 1 {
		t.Errorf("calls = %q, want the one read", g.calls)
	}
}

// A Read also returns tuples written for an older model, so a direct one ends
// the search only when the model still accepts it.
func TestPathDrawsNoTupleTheModelNoLongerAccepts(t *testing.T) {
	g := &fakeGraph{
		model: dslGraph(t, `type team
  relations
    define member: [user]
type document
  relations
    define viewer: [team#member]
`),
		tuples:  map[string]bool{"user:anne viewer document:1": false, "user:anne member team:eng": false},
		trees:   map[string]*fga.ResNode{"document:1#viewer": users("team:eng#member")},
		allowed: map[string]bool{"user:anne member team:eng": true},
	}
	wantPath(t, find(g, "viewer", "document:1"),
		nodes(at("user:anne"), at("team:eng", "member"), at("document:1", "viewer")))
}

func TestPathStopsAtADirectTupleTheModelAlsoAcceptsConditioned(t *testing.T) {
	g := &fakeGraph{model: dslGraph(t, `type document
  relations
    define viewer: [user, user with soon]

condition soon(x: int) {
  x < 1
}
`), tuples: map[string]bool{"user:anne viewer document:1": false}}
	wantPath(t, find(g, "viewer", "document:1"), nodes(at("user:anne"), at("document:1", "viewer")))
	if len(g.calls) != 1 {
		t.Errorf("calls = %q, want the one read", g.calls)
	}
}

func TestPathThroughAGroup(t *testing.T) {
	g := &fakeGraph{
		model:   dslGraph(t, groupModel),
		tuples:  map[string]bool{"user:anne member team:eng": false},
		trees:   map[string]*fga.ResNode{"document:1#viewer": users("team:eng#member")},
		allowed: map[string]bool{"user:anne member team:eng": true},
	}
	wantPath(t, find(g, "viewer", "document:1"),
		nodes(at("user:anne"), at("team:eng", "member"), at("document:1", "viewer")))
	if len(g.calls) != 4 {
		t.Errorf("calls = %q, want read, expand, check, read", g.calls)
	}
}

func TestPathThroughAParentFolder(t *testing.T) {
	g := &fakeGraph{
		model:  dslGraph(t, groupModel),
		tuples: map[string]bool{"user:anne owner folder:a": false},
		trees: map[string]*fga.ResNode{
			"document:1#viewer": node(fga.ResUnion, users(), &fga.ResNode{TTUFrom: "document:1#parent", TTUTo: []string{"folder:a#viewer"}}),
			"folder:a#viewer":   {Computed: "folder:a#owner"},
		},
		allowed: map[string]bool{"user:anne viewer folder:a": true, "user:anne owner folder:a": true},
	}
	wantPath(t, find(g, "viewer", "document:1"),
		nodes(at("user:anne"), at("folder:a", "owner", "viewer"), viaParent("document:1", "viewer")))
}

func TestPathThroughNestedGroupsWithACycleEnds(t *testing.T) {
	g := &fakeGraph{
		model: dslGraph(t, groupModel),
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
		nodes(at("user:*"), at("team:b", "member"), at("team:a", "member")))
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
			"user:anne member team:a":         true,
			"user:anne member team:b":         false,
			"team:a#member viewer document:1": true,
			"team:b#member viewer document:1": false,
		},
		trees: map[string]*fga.ResNode{
			"document:1#viewer": users("team:a#member", "team:b#member"),
			"team:a#member":     users("user:anne"),
			"team:b#member":     users("user:anne"),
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
	byWildcard := nodes(pathNode{ref: "user:*", conditional: true}, at("document:1", "viewer"))
	byWildcard.borrowed = true
	wantPath(t, find(g, "viewer", "document:1"), byWildcard)
}

func TestPathForAUsersetOrWildcardUser(t *testing.T) {
	g := &fakeGraph{
		tuples:  map[string]bool{"team:eng#member viewer document:1": false},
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

func computed(rel string) *fga.ResNode { return &fga.ResNode{Computed: "document:1#" + rel} }

func fromParent(rel string, folders ...string) *fga.ResNode {
	n := &fga.ResNode{TTUFrom: "document:1#parent"}
	for _, f := range folders {
		n.TTUTo = append(n.TTUTo, f+"#"+rel)
	}
	return n
}

func union(kids ...*fga.ResNode) *fga.ResNode { return node(fga.ResUnion, kids...) }
func both(kids ...*fga.ResNode) *fga.ResNode  { return node(fga.ResIntersection, kids...) }
func butNot(a, b *fga.ResNode) *fga.ResNode   { return node(fga.ResExclusion, a, b) }

// Expand judges neither conditions nor operators, so only a route that must
// grant is drawn. Keys in links are "user rel object", true when conditioned.
func TestPathDrawsOnlyWhatGrants(t *testing.T) {
	const eng, ops = "team:eng#member", "team:ops#member"
	inEng := "member team:eng"
	inOps := "member team:ops"
	abc := []string{"a document:1", "b document:1", "c document:1"}
	a, b, c := abc[0], abc[1], abc[2]
	viaA := nodes(at("user:anne"), at("document:1", "a", "viewer"))
	viaC := nodes(at("user:anne"), at("document:1", "c", "viewer"))
	viewer := nodes(at("user:anne"), at("document:1", "viewer"))
	viaEng := nodes(at("user:anne"), at("team:eng", "member"), at("document:1", "viewer"))
	viaOps := nodes(at("user:anne"), at("team:ops", "member"), at("document:1", "viewer"))
	viaFolder := func(f string) accessPath {
		return nodes(at("user:anne"), at(f, "viewer"), viaParent("document:1", "viewer"))
	}
	eng2 := map[string]bool{eng + " viewer document:1": true, ops + " viewer document:1": false}
	for name, tc := range map[string]struct {
		tree  *fga.ResNode
		links map[string]bool
		holds []string // "rel object" the check allows
		want  accessPath
	}{
		"nested intersection":             {union(both(computed("a"), computed("b")), computed("c")), nil, []string{a, c}, viaC},
		"nested intersection that grants": {union(both(computed("a"), computed("b")), computed("c")), nil, []string{a, b}, viaA},
		"nested exclusion":                {union(butNot(computed("a"), computed("b")), computed("c")), nil, abc, viaC},
		"nested exclusion that grants":    {union(butNot(computed("a"), computed("b")), computed("c")), nil, []string{a}, viaA},
		"direct tuple under an intersection": {
			union(both(users("user:anne"), computed("b")), computed("c")),
			map[string]bool{"user:anne viewer document:1": false}, []string{c}, viaC,
		},
		"direct tuple under an intersection that grants": {
			union(both(users("user:anne"), computed("b")), computed("c")),
			map[string]bool{"user:anne viewer document:1": false}, []string{b}, viewer,
		},
		"conditioned userset link":             {users(eng, ops), eng2, []string{inEng, inOps}, viaOps},
		"conditioned userset link that grants": {users(eng, ops), eng2, []string{inEng}, viaEng},
		"conditioned parent link": {
			fromParent("viewer", "folder:a", "folder:b"),
			map[string]bool{"folder:a parent document:1": true, "folder:b parent document:1": false},
			[]string{"viewer folder:a", "viewer folder:b"}, viaFolder("folder:b"),
		},
		"conditioned parent link that grants": {
			fromParent("viewer", "folder:a", "folder:b"),
			map[string]bool{"folder:a parent document:1": true, "folder:b parent document:1": false},
			[]string{"viewer folder:a"}, viaFolder("folder:a"),
		},
		"conditioned wildcard": {
			users("user:*", eng),
			map[string]bool{"user:* viewer document:1": true, eng + " viewer document:1": false},
			[]string{inEng}, viaEng,
		},
		"conditioned wildcard that grants": {
			users("user:*", eng),
			map[string]bool{"user:* viewer document:1": true, eng + " viewer document:1": false},
			nil, accessPath{nodes: []pathNode{{ref: "user:*", conditional: true}, viewer.nodes[1]}, borrowed: true},
		},
		"two conditioned candidates": {
			users(eng, ops),
			map[string]bool{eng + " viewer document:1": true, ops + " viewer document:1": true},
			[]string{inEng, inOps}, accessPath{},
		},
		"the one conditioned candidate left": {
			users(eng, ops),
			map[string]bool{eng + " viewer document:1": true, ops + " viewer document:1": true},
			[]string{inOps}, viaOps,
		},
		"a link no longer there does not win": {
			users(eng, ops), map[string]bool{ops + " viewer document:1": false},
			[]string{inEng, inOps}, viaOps,
		},
		"a link no longer there, alone": {users(eng), nil, []string{inEng}, viaEng},
		"exclusion hanging on a condition": {
			union(butNot(computed("a"), fromParent("banned", "folder:a")), users(eng)),
			map[string]bool{"folder:a parent document:1": true, eng + " viewer document:1": true},
			[]string{a, "banned folder:a", inEng}, accessPath{},
		},
		"exclusion hanging on a condition, alone": {
			union(butNot(computed("a"), fromParent("banned", "folder:a")), users(eng)),
			map[string]bool{"folder:a parent document:1": true, eng + " viewer document:1": true},
			[]string{a, "banned folder:a"}, viaA,
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := &fakeGraph{
				tuples:  map[string]bool{},
				allowed: map[string]bool{},
				trees:   map[string]*fga.ResNode{"document:1#viewer": tc.tree},
			}
			for k, v := range tc.links {
				g.tuples[k] = v
			}
			// Whatever is asked about further down, anne is directly in it.
			for _, on := range []string{a, b, c, inEng, inOps, "viewer folder:a", "viewer folder:b", "banned folder:a"} {
				rel, obj, _ := strings.Cut(on, " ")
				g.trees[obj+"#"+rel] = users("user:anne")
				g.tuples["user:anne "+rel+" "+obj] = false
			}
			for _, on := range tc.holds {
				g.allowed["user:anne "+on] = true
			}
			wantPath(t, find(g, "viewer", "document:1"), tc.want)
		})
	}
}

// A userset met over a conditioned link and then over a plain one is drawn over
// the plain one, and asked about once.
func TestPathAsksAboutAUsersetOnce(t *testing.T) {
	g := &fakeGraph{
		tuples: map[string]bool{
			"team:eng#member viewer document:1": true,
			"team:eng#member editor document:1": false,
			"user:anne member team:eng":         false,
		},
		trees: map[string]*fga.ResNode{
			"document:1#viewer": union(users("team:eng#member"), computed("editor")),
			"document:1#editor": users("team:eng#member"),
			"team:eng#member":   users("user:anne"),
		},
		allowed: map[string]bool{"user:anne member team:eng": true, "user:anne editor document:1": true},
	}
	wantPath(t, find(g, "viewer", "document:1"),
		nodes(at("user:anne"), at("team:eng", "member"), at("document:1", "editor", "viewer")))
	for _, once := range []string{"check user:anne member team:eng", "expand team:eng#member"} {
		if n := len(slices.DeleteFunc(slices.Clone(g.calls), func(s string) bool { return s != once })); n != 1 {
			t.Errorf("%q asked %d times: %q", once, n, g.calls)
		}
	}
}

// Only the model the check ran with says whether a direct tuple is enough.
func TestPathTrustsOnlyTheModelOfItsCheck(t *testing.T) {
	for id, wantRequests := range map[string]bool{"m1": false, "older": true} {
		s := &pathStub{}
		m := pathModel(t, s, 150, 45)
		m.graph = *dslGraph(t, groupModel)
		m.modelID = id
		msg := checkResult(m, true)
		msg.qctx.contextual = []openfga.TupleKey{{User: msg.vals[0], Relation: msg.vals[1], Object: msg.vals[2]}}
		m.startPath(&msg)()
		if got := len(s.bodies) > 0; got != wantRequests {
			t.Errorf("model %s: requests %q", id, s.bodies)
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

// withAdded is p as found by a check asked with tuples of its own.
func withAdded(p accessPath) accessPath {
	p.added = true
	return p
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
	model := dslGraph(t, groupModel)
	msg := findPathCmd(t.Context(), cl, "s", "m", model, q, qc, 7)().(pathFoundMsg)
	wantPath(t, msg.path, withAdded(nodes(at("user:anne"), at("document:1", "viewer"))))
	if len(s.bodies) != 0 || msg.gen != 7 || msg.storeID != "s" || msg.modelID != "m" {
		t.Errorf("requests %q, msg %+v", s.bodies, msg)
	}

	qc.contextual = []openfga.TupleKey{{User: "user:anne", Relation: "member", Object: "team:eng"}}
	msg = findPathCmd(t.Context(), cl, "s", "m", model, q, qc, 8)().(pathFoundMsg)
	wantPath(t, msg.path, withAdded(nodes(at("user:anne"), at("team:eng", "member"), at("document:1", "viewer"))))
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

// shownAnswer is the stored answer as laid out for the pane.
func shownAnswer(m Model) string {
	w, h := m.sh.MainSize()
	if m.result.badge {
		return m.checkCard(w, h-3)
	}
	return listAnswer(m.worded(m.result), w, 0, false)
}

func card(m Model) string { return ansi.Strip(shownAnswer(m)) }

var pathLines = []string{
	"finding the path…",
	"Not found within 40 checks",
	"Could not read the way in. ctrl+s tries again.",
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
	for _, w := range []string{"ALLOWED", "4ms", "resolution: .union"} {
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
	if !strings.Contains(got, "editor of the document also gives the user viewer") || strings.Index(got, "team:eng") > strings.LastIndex(got, "document:roadmap") {
		t.Errorf("want the chain, user first:\n%s", got)
	}

	m, _ = send(t, m, checkResult(m, false))
	wantCard("The check denies user:anne viewer on document:roadmap.", "ALLOWED")
	wantCard("DENIED")
	if m.pathCancel != nil || m.result.finding {
		t.Error("a denied check must not search")
	}

	// The Assertions screen seeds a verdict without a search.
	m.result = queryResultMsg{badge: true, ok: true, mode: "check", vals: m.result.vals}
	wantCard("ALLOWED", "The check denies")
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
		"store switch": func(t *testing.T, m Model) Model {
			m.selectStore(openfga.Store{ID: "s2"})
			return m
		},
		"picking a model": func(t *testing.T, m Model) Model {
			m.section, m.modelPicking = secModel, true
			m, _ = send(t, m, key("enter"))
			m, _ = send(t, m, modelLoadedMsg{storeID: m.storeID, gen: m.modelGen, modelID: "m2"})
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

// A query in another mode leaves the check's search alone: the path still
// arrives for the check it belongs to.
func TestPathSurvivesAQueryInAnotherMode(t *testing.T) {
	for name, run := range map[string]func(Model) Model{
		"a query": func(m Model) Model {
			nm, _ := m.rerunHistory(histEntry{mode: "list-objects", vals: [3]string{"user:bob", "viewer", "document"}})
			return nm.(Model)
		},
		"the form": func(m Model) Model {
			m.setQueryMode(1)
			m.editing = true
			m.qform.SetValues([]string{"user:bob", "viewer", "document"})
			nm, _ := m.advanceQueryForm(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			return nm.(Model)
		},
		"a refused query": func(m Model) Model {
			m.setQueryMode(1)
			m.setQueryError("bad input")
			return m
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := pathModel(t, &pathStub{}, 150, 45)
			m, _ = send(t, m, checkResult(m, true))
			msg := checkResult(m, true)
			m.startPath(&msg)
			m.result, m.hasResult = msg, true
			found := answer(m, nodes(at("user:anne"), at("team:eng", "member")))

			m = run(m)
			m.setQueryMode(0)
			m, _ = send(t, m, found)
			if !strings.Contains(card(m), "team:eng") {
				t.Errorf("path lost:\n%s", card(m))
			}
		})
	}
}

// Picking a model stops Why too, once the picked one has loaded: until then
// the question belongs to the model on screen.
func TestPickingAModelStopsWhy(t *testing.T) {
	m := pathModel(t, &pathStub{hang: true}, 150, 45)
	why := m.startWhy("m1", "user:anne", "viewer", "document:1", queryCtx{})
	done := make(chan tea.Msg)
	go func() { done <- why() }()

	m.section, m.modelPicking = secModel, true
	m, _ = send(t, m, key("enter"))
	select {
	case <-done:
		t.Fatal("Why stopped before the picked model loaded")
	default:
	}
	send(t, m, modelLoadedMsg{storeID: m.storeID, gen: m.modelGen, modelID: "m2"})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Why is still running")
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
				lines := strings.Split(shownAnswer(m), "\n")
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
	if !strings.Contains(unlit, "┄") {
		t.Errorf("the path starts unlit:\n%s", unlit)
	}
	now = now.Add(time.Minute)
	lit := card(m)
	if strings.Contains(lit, "┄") {
		t.Errorf("the path ends lit, told apart by glyph:\n%s", lit)
	}

	motion.Enable(false)
	if got := draw(); got != lit {
		t.Errorf("motion off should draw the final state at once:\n%s", got)
	}

	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("mono")
	if got := shownAnswer(m); styletest.ColourSGR.MatchString(got) {
		t.Errorf("colour under mono: %q", got)
	}
}

// The user, the relation and the object look here as they do in Tuples.
func TestCheckCardColoursTheTuplesParts(t *testing.T) {
	defer motion.Enable(motion.Enable(false))
	m := pathModel(t, &pathStub{}, 150, 45)
	user, obj := viz.Bold(style.TupleUser, "user:anne"), viz.Bold(style.TupleObject, "document:roadmap")
	m, _ = send(t, m, checkResult(m, true))
	m, _ = send(t, m, answer(m, nodes(at("user:anne"), at("team:eng", "member"), at("document:roadmap", "viewer"))))
	_, path, _ := strings.Cut(shownAnswer(m), "\n\n")
	for _, want := range []string{user, viz.Bold(style.Fg, "team:eng"), obj} {
		if !strings.Contains(path, strings.TrimSuffix(want, "\x1b[m")) {
			t.Errorf("the path misses %q:\n%q", want, path)
		}
	}
	m, _ = send(t, m, checkResult(m, false))
	_, denied, _ := strings.Cut(shownAnswer(m), "\n\n")
	// The refusal is one quiet sentence, not a drawing.
	want := strings.TrimSuffix(viz.Fg(style.Muted, "The check denies user:anne viewer on document:roadmap."), "\x1b[m")
	if !strings.Contains(denied, want) {
		t.Errorf("the refusal misses %q:\n%q", want, denied)
	}
}
