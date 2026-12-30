package playground

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

const (
	whyUser = "user:anne"
	whyRoot = "document:roadmap#viewer"
	whyNote = "partly checked"
	whyLink = "team:eng#member viewer document:roadmap"
)

// whyStub answers Expand from trees, keyed object#relation, and a Check as
// allowed when its "user relation object" is in allow.
type whyStub struct {
	trees map[string]map[string]any
	allow []string
	fail  string // a check answered with an error
	lost  string // an object#relation whose Expand fails
	reads int
	model *fga.Graph  // the checked model, nil when unknown
	need  string      // when set, a check is allowed only if its body has it
	on    func(n int) // called with each check's number
	mu    sync.Mutex
	asked []string // checks, in order
	sent  []string // bodies of the Check and Expand requests
}

func (s *whyStub) client(t *testing.T) *openfga.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Key openfga.TupleKey `json:"tuple_key"`
		}
		_ = json.Unmarshal(body, &req)
		k := req.Key
		var out any = openfga.ReadResponse{}
		switch {
		case strings.HasSuffix(r.URL.Path, "/expand"):
			s.mu.Lock()
			s.sent = append(s.sent, string(body))
			s.mu.Unlock()
			if k.Object+"#"+k.Relation == s.lost {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			out = map[string]any{"tree": map[string]any{"root": s.trees[k.Object+"#"+k.Relation]}}
		case strings.HasSuffix(r.URL.Path, "/check"):
			q := k.User + " " + k.Relation + " " + k.Object
			s.mu.Lock()
			s.sent = append(s.sent, string(body))
			s.asked = append(s.asked, q)
			n := len(s.asked)
			s.mu.Unlock()
			if s.on != nil {
				s.on(n)
			}
			if q == s.fail {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			out = map[string]any{"allowed": slices.Contains(s.allow, q) && strings.Contains(string(body), s.need)}
		}
		if strings.HasSuffix(r.URL.Path, "/read") {
			s.mu.Lock()
			s.reads++
			s.mu.Unlock()
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return cl
}

func (s *whyStub) why(t *testing.T, qc queryCtx) resolutionMsg {
	t.Helper()
	msg := expandCmd(t.Context(), s.client(t), "s", "m", s.model, whyUser, "viewer", "document:roadmap", qc, 1)().(resolutionMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	return msg
}

func usersNode(name string, users ...string) map[string]any {
	return map[string]any{"name": name, "leaf": map[string]any{"users": map[string]any{"users": users}}}
}

func groups(n int) []string {
	g := make([]string, n)
	for i := range g {
		g[i] = fmt.Sprintf("team:t%d#member", i)
	}
	return g
}

const whyQuestion = whyUser + " viewer document:roadmap"

func TestWhyMarksAccessThroughAGroup(t *testing.T) {
	s := &whyStub{
		trees: map[string]map[string]any{whyRoot: usersNode(whyRoot, "team:eng#member")},
		allow: []string{whyQuestion, whyUser + " member team:eng", whyLink},
	}
	msg := s.why(t, queryCtx{})
	if !msg.root.Granted || msg.cut {
		t.Fatalf("granted=%v cut=%v, want the group to grant", msg.root.Granted, msg.cut)
	}
	if len(s.asked) == 0 || s.asked[0] != whyQuestion {
		t.Fatalf("the question is asked first, got %q", s.asked)
	}
}

func TestWhyMarksAConditionedGrantOnlyWhenItHolds(t *testing.T) {
	qc := queryCtx{
		context:    map[string]any{"ip": "10.0.0.1"},
		contextual: []openfga.TupleKey{{User: whyUser, Relation: "member", Object: "team:eng"}},
	}
	for name, tc := range map[string]struct {
		qc   queryCtx
		want bool
	}{"with the context": {qc, true}, "without it": {queryCtx{}, false}} {
		s := &whyStub{
			trees: map[string]map[string]any{whyRoot: usersNode(whyRoot, whyUser)},
			allow: []string{whyQuestion},
			need:  "10.0.0.1",
		}
		if got := s.why(t, tc.qc).root.Granted; got != tc.want {
			t.Errorf("%s: granted=%v, want %v", name, got, tc.want)
		}
		if tc.want {
			wantContext(t, s.sent)
		}
	}
}

// wantContext requires every Check and Expand to carry the question's context
// and contextual tuples.
func wantContext(t *testing.T, bodies []string) {
	t.Helper()
	if len(bodies) < 2 {
		t.Fatalf("want an Expand and a Check, got %q", bodies)
	}
	for _, b := range bodies {
		if !strings.Contains(b, "10.0.0.1") || !strings.Contains(b, "contextual_tuples") {
			t.Errorf("request without the context or contextual tuples: %s", b)
		}
	}
}

// resolutionOf runs cmd, and the batches in it, up to the resolution reply.
func resolutionOf(cmd tea.Cmd) (resolutionMsg, bool) {
	if cmd == nil {
		return resolutionMsg{}, false
	}
	switch msg := cmd().(type) {
	case resolutionMsg:
		return msg, true
	case tea.BatchMsg:
		for _, c := range msg {
			if r, ok := resolutionOf(c); ok {
				return r, true
			}
		}
	}
	return resolutionMsg{}, false
}

func TestWhySendsTheAssertionsContext(t *testing.T) {
	a := openfga.Assertion{
		TupleKey:         openfga.CheckRequestTupleKey{User: whyUser, Relation: "viewer", Object: "document:roadmap"},
		Expectation:      true,
		Context:          map[string]any{"ip": "10.0.0.1"},
		ContextualTuples: []openfga.TupleKey{{User: whyUser, Relation: "member", Object: "team:eng"}},
	}
	s := &whyStub{trees: map[string]map[string]any{whyRoot: usersNode(whyRoot, whyUser)}, allow: []string{whyQuestion}}
	m := queryModel(t).(Model)
	m.client = s.client(t)
	m, _ = send(t, m, assertionsLoadedMsg{modelID: "model-1", gen: m.assertLoadGen, assertions: []openfga.Assertion{a}})
	m.section, m.focus = secAssertions, shell.FocusPanel

	m, cmd := send(t, m, key("w"))
	reply, ok := resolutionOf(cmd)
	if !ok {
		t.Fatal("w sent no resolution request")
	}
	// The assertion's own check is among the bodies, and carries them too.
	wantContext(t, s.sent)

	// The result it seeds keeps them, so w from Tuple Queries sends them again.
	m, _ = send(t, m, assertOneMsg{storeID: m.storeID, modelID: m.assertModelID, gen: m.assertGen, result: assertResult{ran: true, got: true}})
	m, _ = send(t, m, reply)
	m.resFromAssert = false
	m, _ = send(t, m, key("w")) // close
	// Under the fields the answer stands only when they ask it.
	tm, _ := m.rerunHistory(histEntry{mode: "check", vals: m.result.vals, qctx: m.result.qctx})
	m = tm.(Model)
	m.queryPendingGen = 0
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 89, Height: 34})
	for name, press := range map[string]func() tea.Cmd{
		"w": func() tea.Cmd { _, c := send(t, m, key("w")); return c },
		"ctrl+w": func() tea.Cmd {
			e := m
			e.enterQueryEdit()
			_, c := send(t, e, key("ctrl+w"))
			return c
		},
	} {
		s.sent = nil
		if _, ok := resolutionOf(press()); !ok {
			t.Fatalf("%s sent no resolution request", name)
		}
		wantContext(t, s.sent)
	}
}

func TestWhyAsksAtMostThirtyTwoChecks(t *testing.T) {
	s := &whyStub{
		trees: map[string]map[string]any{whyRoot: usersNode(whyRoot, groups(200)...)},
		allow: []string{whyQuestion},
	}
	msg := s.why(t, queryCtx{})
	if len(s.asked) != whyCheckCap || whyCheckCap != 32 {
		t.Fatalf("sent %d checks, want 32", len(s.asked))
	}
	if !msg.cut || msg.root.Granted {
		t.Fatalf("cut=%v granted=%v, want cut and nothing found", msg.cut, msg.root.Granted)
	}

	m := queryAt(t, 80, 24, false, whyUser, "viewer", "document:roadmap")
	m.editing = false
	m.qform.Blur()
	m.result = queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{whyUser, "viewer", "document:roadmap"}}
	m.hasResult = true
	msg.storeID, msg.modelID, msg.gen = m.storeID, m.modelID, m.resGen
	m, _ = send(t, m, msg)
	// At 80 columns the note and the switch are whole, and the tuple keeps
	// what room is left.
	if v := plainView(m); !strings.Contains(v, whyUser) || !strings.Contains(v, "… · "+whyNote+"     Full tree    Granting path") {
		t.Fatalf("header lacks the note:\n%s", v)
	}
}

func TestWhyAsksEachCheckOnce(t *testing.T) {
	leaf := usersNode(whyRoot, "team:eng#member", "team:eng#member")
	s := &whyStub{
		trees: map[string]map[string]any{whyRoot: {"name": whyRoot, "union": map[string]any{
			"nodes": []any{leaf, leaf, usersNode(whyRoot, whyUser)},
		}}},
		allow: []string{whyQuestion, whyUser + " member team:eng", whyLink},
	}
	msg := s.why(t, queryCtx{})
	want := []string{whyQuestion, whyUser + " member team:eng", whyLink}
	if !slices.Equal(s.asked, want) || msg.cut || !msg.root.Granted {
		t.Fatalf("asked %q cut=%v granted=%v, want %q", s.asked, msg.cut, msg.root.Granted, want)
	}
}

func TestWhyFailedCheckIsNotAnAnswer(t *testing.T) {
	for name, fail := range map[string]string{"a branch": whyUser + " member team:eng", "the question": whyQuestion} {
		s := &whyStub{
			trees: map[string]map[string]any{whyRoot: usersNode(whyRoot, "team:eng#member")},
			allow: []string{whyQuestion, whyUser + " member team:eng", whyLink},
			fail:  fail,
		}
		if msg := s.why(t, queryCtx{}); !msg.cut || msg.root.Granted {
			t.Errorf("%s failed: cut=%v granted=%v, want cut and not granted", name, msg.cut, msg.root.Granted)
		}
	}
}

// The subtracted branch falls past the cap, so it reads as not subtracting;
// the denied question must still keep the root unmarked.
func TestWhyDeniedNeverDrawsAPath(t *testing.T) {
	const editor = "document:roadmap#editor"
	s := &whyStub{
		trees: map[string]map[string]any{
			whyRoot: {"name": whyRoot, "difference": map[string]any{
				"base":     map[string]any{"name": whyRoot, "leaf": map[string]any{"computed": map[string]any{"userset": editor}}},
				"subtract": usersNode(whyRoot, groups(40)...),
			}},
			editor: usersNode(editor, whyUser),
		},
		allow: []string{whyUser + " editor document:roadmap", whyUser + " member team:t39"},
	}
	msg := s.why(t, queryCtx{})
	if msg.root.Granted || fga.GrantedPath(msg.root) != nil || !msg.cut {
		t.Fatalf("granted=%v cut=%v, want no path for a denied check", msg.root.Granted, msg.cut)
	}
}

func TestWhyACancelledRequestStaysCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	s := &whyStub{
		trees: map[string]map[string]any{whyRoot: usersNode(whyRoot, groups(10)...)},
		on: func(n int) {
			if n == 3 {
				cancel()
			}
		},
	}
	msg := expandCmd(ctx, s.client(t), "s", "m", nil, whyUser, "viewer", "document:roadmap", queryCtx{}, 1)().(resolutionMsg)
	if !staleCancel(msg.err) || msg.root != nil || len(s.asked) > 3 {
		t.Fatalf("err=%v root=%v checks=%d, want a cancelled reply", msg.err, msg.root, len(s.asked))
	}
}

func TestWhyOpensOnTheGrantingPath(t *testing.T) {
	m := afterRun(whyModel(t))
	m, _ = send(t, m, key("w"))
	m, _ = send(t, m, treeReply(m))
	if !m.showRes || !m.resPathOnly {
		t.Fatalf("showRes=%v pathOnly=%v, want the granting path", m.showRes, m.resPathOnly)
	}
	if m, _ = send(t, m, key("p")); m.resPathOnly {
		t.Fatal("p did not switch to the full tree")
	}

	// A tree that waited while the form had focus opens the same way.
	m = afterRun(whyModel(t))
	m, _ = send(t, m, key("w"))
	m, _ = send(t, m, key("enter"))
	reply := treeReply(m)
	reply.cut = true
	m, _ = send(t, m, reply)
	m, _ = send(t, m, key("esc"))
	if !m.showRes || !m.resPathOnly || !m.resCut {
		t.Fatalf("parked: showRes=%v pathOnly=%v cut=%v", m.showRes, m.resPathOnly, m.resCut)
	}

	// The next result takes the tree, and the note, away.
	m, _ = send(t, m, queryResultMsg{storeID: m.storeID, modelID: m.modelID, gen: m.queryGen, badge: true, mode: "check"})
	if m.resTree != nil || m.resCut {
		t.Fatalf("tree=%v cut=%v after a new result", m.resTree, m.resCut)
	}
}

func TestDeniedWhyOpensOnTheFullTree(t *testing.T) {
	m := whyModel(t)
	m.resPathOnly = true // left over from an earlier tree
	m, _ = send(t, m, key("ctrl+w"))
	reply := treeReply(m)
	reply.root.Granted = false
	m, _ = send(t, m, reply)
	if !m.showRes || m.resPathOnly {
		t.Fatalf("showRes=%v pathOnly=%v, want the full tree", m.showRes, m.resPathOnly)
	}
}

func TestWhyHeaderZonesWithTheNote(t *testing.T) {
	m := Model{sh: shell.New(), resCut: true}
	m.sh.SetSize(120, 30)
	m.result.vals = [3]string{whyUser, "viewer", "document:roadmap"}
	head, regions := hit.Scan(m.resHeader(), "", nil)
	vis := ansi.Strip(head)
	if !strings.HasPrefix(vis, whyQuestion+" · "+whyNote) {
		t.Fatalf("the note should follow the tuple: %q", vis)
	}
	for id, label := range map[string]string{"do:path:full": resToggleFull, "do:path:acl": resTogglePath} {
		if r, ok := regions.Find(id); !ok || r.X != colOf(vis, label)-2 || r.W != len(label)+4 {
			t.Errorf("%s renders at col %d, region = %v", label, colOf(vis, label), r)
		}
	}
}

func computedNode(name, userset string) map[string]any {
	return map[string]any{"name": name, "leaf": map[string]any{"computed": map[string]any{"userset": userset}}}
}

func ttuNode(name, tupleset string, parents ...string) map[string]any {
	computed := make([]any, len(parents))
	for i, p := range parents {
		computed[i] = map[string]any{"userset": p}
	}
	return map[string]any{"name": name, "leaf": map[string]any{
		"tupleToUserset": map[string]any{"tupleset": tupleset, "computed": computed},
	}}
}

const whyParent = "document:roadmap#parent"

func TestWhySkipsAGroupWhoseLinkFails(t *testing.T) {
	s := &whyStub{
		trees: map[string]map[string]any{whyRoot: usersNode(whyRoot, "team:a#member", "team:b#member")},
		allow: []string{
			whyQuestion, whyUser + " member team:a", whyUser + " member team:b",
			"team:b#member viewer document:roadmap",
		},
	}
	root := s.why(t, queryCtx{}).root
	path := fga.GrantedPath(root)
	if root.Via != "team:b#member" || path == nil || !slices.Equal(path.Users, []string{"team:b#member"}) {
		t.Fatalf("via=%q path=%+v, want only the second group", root.Via, path)
	}
}

func TestWhySkipsAParentWhoseLinkFails(t *testing.T) {
	s := &whyStub{
		trees: map[string]map[string]any{
			whyRoot:           ttuNode(whyRoot, whyParent, "folder:x#viewer", "folder:y#viewer"),
			"folder:x#viewer": usersNode("folder:x#viewer", whyUser),
			"folder:y#viewer": usersNode("folder:y#viewer", whyUser),
		},
		allow: []string{
			whyQuestion, whyUser + " viewer folder:x", whyUser + " viewer folder:y",
			"folder:y parent document:roadmap",
		},
	}
	path := fga.GrantedPath(s.why(t, queryCtx{}).root)
	if path == nil || len(path.Children) != 1 || path.Children[0].Name != "folder:y#viewer" {
		t.Fatalf("path = %+v, want folder:y alone", path)
	}
}

// (a but not banned from parent) or c, where the parent link and the group
// link on c both fail: only a grants.
func TestWhyBannedThroughAFailedLinkIsNotBanned(t *testing.T) {
	const a, c, banned = "document:roadmap#a", "document:roadmap#c", "folder:x#banned"
	s := &whyStub{
		trees: map[string]map[string]any{
			whyRoot: {"name": whyRoot, "union": map[string]any{"nodes": []any{
				map[string]any{"name": whyRoot, "difference": map[string]any{
					"base":     computedNode(whyRoot, a),
					"subtract": ttuNode(whyRoot, whyParent, banned),
				}},
				computedNode(whyRoot, c),
			}}},
			a:      usersNode(a, whyUser),
			c:      usersNode(c, "team:eng#member"),
			banned: usersNode(banned, whyUser),
		},
		allow: []string{
			whyQuestion, whyUser + " a document:roadmap",
			whyUser + " member team:eng", whyUser + " banned folder:x",
		},
	}
	path := fga.GrantedPath(s.why(t, queryCtx{}).root)
	if path == nil || len(path.Children) != 1 {
		t.Fatalf("path = %+v, want the but-not branch alone", path)
	}
	not := path.Children[0]
	if not.Op != fga.ResExclusion || len(not.Children) != 1 || not.Children[0].Computed != a {
		t.Fatalf("exclusion = %+v, want its base a alone", not)
	}
}

func TestWhyWithoutConditionsAsksNoLinks(t *testing.T) {
	s := &whyStub{
		trees: map[string]map[string]any{
			whyRoot: {"name": whyRoot, "union": map[string]any{"nodes": []any{
				usersNode(whyRoot, "team:eng#member"),
				ttuNode(whyRoot, whyParent, "folder:x#viewer"),
			}}},
			"folder:x#viewer": usersNode("folder:x#viewer", whyUser),
		},
		allow: []string{whyQuestion, whyUser + " member team:eng", whyUser + " viewer folder:x"},
	}
	want := []string{whyQuestion, whyUser + " member team:eng", whyUser + " viewer folder:x"}
	m := queryAt(t, 80, 24, false, whyUser, "viewer", "document:roadmap")
	m.client = s.client(t)
	m.editing = false
	m.qform.Blur()
	m.graph = *dslGraph(t, groupModel)
	m.result = queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{whyUser, "viewer", "document:roadmap"}}
	m.hasResult = true
	for id, links := range map[string]int{"m1": 0, "another": 2} {
		m.modelID, s.asked = id, nil
		_, cmd := send(t, m, key("w"))
		if _, ok := resolutionOf(cmd); !ok {
			t.Fatal("w sent no resolution request")
		}
		if len(s.asked) != len(want)+links {
			t.Errorf("model %s asked %q, want %d link checks", id, s.asked, links)
		}
	}
}

// Expand is sent the contextual tuples and names their parents, so nothing is
// read.
func TestWhyShowsAContextualParent(t *testing.T) {
	s := &whyStub{
		trees: map[string]map[string]any{
			whyRoot:           ttuNode(whyRoot, whyParent, "folder:x#viewer"),
			"folder:x#viewer": usersNode("folder:x#viewer", whyUser),
		},
		allow: []string{whyQuestion, whyUser + " viewer folder:x", "folder:x parent document:roadmap"},
	}
	qc := queryCtx{contextual: []openfga.TupleKey{{User: "folder:x", Relation: "parent", Object: "document:roadmap"}}}
	path := fga.GrantedPath(s.why(t, qc).root)
	if path == nil || len(path.Children) != 1 || s.reads != 0 {
		t.Fatalf("path = %+v reads = %d, want the contextual parent and no Read", path, s.reads)
	}
}

func TestWhyFailedExpandSetsTheNote(t *testing.T) {
	const editor = "document:roadmap#editor"
	lost := &whyStub{
		trees: map[string]map[string]any{whyRoot: computedNode(whyRoot, editor)},
		allow: []string{whyQuestion, whyUser + " editor document:roadmap"},
		lost:  editor,
	}
	// A chain of relations longer than the tree may recurse.
	deep := &whyStub{
		trees: map[string]map[string]any{whyRoot: computedNode(whyRoot, "document:roadmap#r0")},
		allow: []string{whyQuestion},
	}
	for i := range resolveMaxDepth + 2 {
		name := fmt.Sprintf("document:roadmap#r%d", i)
		deep.trees[name] = computedNode(name, fmt.Sprintf("document:roadmap#r%d", i+1))
	}
	for name, s := range map[string]*whyStub{"a failed Expand": lost, "a truncated tree": deep} {
		if !s.why(t, queryCtx{}).cut {
			t.Errorf("%s did not set cut", name)
		}
	}
}

const beforeCondition = `
condition before(x: int) {
  x < 1
}
`

// The model has a condition elsewhere. A check on the group says no, because
// the group has no b, but the model accepts it without a condition.
func TestWhyDrawsAGroupInsideAnAnd(t *testing.T) {
	const b = "document:roadmap#b"
	s := &whyStub{
		model: dslGraph(t, `type team
  relations
    define member: [user]
type document
  relations
    define other: [user with before]
    define b: [user]
    define viewer: [user, team#member] and b
`+beforeCondition),
		trees: map[string]map[string]any{
			whyRoot: {"name": whyRoot, "intersection": map[string]any{"nodes": []any{
				usersNode(whyRoot, "team:eng#member"),
				computedNode(whyRoot, b),
			}}},
			b: usersNode(b, whyUser),
		},
		allow: []string{whyQuestion, whyUser + " member team:eng", whyUser + " b document:roadmap"},
	}
	msg := s.why(t, queryCtx{})
	path := fga.GrantedPath(msg.root)
	if path == nil || len(path.Children) != 2 || !slices.Equal(path.Children[0].Users, []string{"team:eng#member"}) {
		t.Fatalf("path = %+v, want the group and b", path)
	}
	if msg.cut || slices.Contains(s.asked, whyLink) {
		t.Fatalf("cut=%v asked %q, want the model to vouch for the link", msg.cut, s.asked)
	}
}

func TestWhyConditionedLinkInsideAnAndSetsTheNote(t *testing.T) {
	const b, c = "document:roadmap#b", "document:roadmap#c"
	s := &whyStub{
		model: dslGraph(t, `type team
  relations
    define member: [user]
type document
  relations
    define b: [user]
    define c: [user]
    define viewer: ([team#member with before] and b) or c
`+beforeCondition),
		trees: map[string]map[string]any{
			whyRoot: {"name": whyRoot, "union": map[string]any{"nodes": []any{
				map[string]any{"name": whyRoot, "intersection": map[string]any{"nodes": []any{
					usersNode(whyRoot, "team:eng#member"),
					computedNode(whyRoot, b),
				}}},
				computedNode(whyRoot, c),
			}}},
			b: usersNode(b, whyUser),
			c: usersNode(c, whyUser),
		},
		allow: []string{
			whyQuestion, whyUser + " member team:eng",
			whyUser + " b document:roadmap", whyUser + " c document:roadmap",
		},
	}
	msg := s.why(t, queryCtx{})
	path := fga.GrantedPath(msg.root)
	if path == nil || len(path.Children) != 1 || path.Children[0].Computed != c || !msg.cut {
		t.Fatalf("path = %+v cut=%v, want c alone and the note", path, msg.cut)
	}
}

func TestWhySkipsAPublicEntryThatFails(t *testing.T) {
	s := &whyStub{
		trees: map[string]map[string]any{whyRoot: usersNode(whyRoot, "user:*", "team:eng#member")},
		allow: []string{whyQuestion, whyUser + " member team:eng", whyLink},
	}
	msg := s.why(t, queryCtx{})
	if msg.root.Via != "team:eng#member" || msg.cut {
		t.Fatalf("via=%q cut=%v, want the group", msg.root.Via, msg.cut)
	}
}

// heldWhy presses w on a result, after before if given, and leaves that Why
// waiting on its first check: its reply arrives on the returned channel once it
// stops sending.
func heldWhy(t *testing.T, before ...func(Model) Model) (*whyStub, Model, <-chan resolutionMsg) {
	t.Helper()
	held, release := make(chan struct{}), make(chan struct{})
	s := &whyStub{
		trees: map[string]map[string]any{whyRoot: usersNode(whyRoot, "team:eng#member")},
		allow: []string{whyQuestion, whyUser + " member team:eng", whyLink},
		on: func(n int) {
			if n == 1 {
				close(held)
				<-release
			}
		},
	}
	m := whyModel(t)
	m.client = s.client(t)
	t.Cleanup(func() { close(release) }) // before the server closes
	m, _ = send(t, m, key("esc"))
	for _, f := range before {
		m = f(m)
	}
	m, cmd := send(t, m, key("w"))
	reply := make(chan resolutionMsg, 1)
	go func() {
		msg, _ := resolutionOf(cmd)
		reply <- msg
	}()
	<-held
	return s, m, reply
}

// stopped requires the held Why to have given up without another request.
func stopped(t *testing.T, s *whyStub, reply <-chan resolutionMsg) resolutionMsg {
	t.Helper()
	select {
	case msg := <-reply:
		s.mu.Lock()
		defer s.mu.Unlock()
		if !staleCancel(msg.err) || len(s.asked) != 1 {
			t.Fatalf("err=%v asked %q, want it cancelled after one check", msg.err, s.asked)
		}
		return msg
	case <-time.After(5 * time.Second):
		t.Fatal("the replaced Why is still running")
		return resolutionMsg{}
	}
}

func TestAnotherWhyStopsTheRunningOne(t *testing.T) {
	s, m, reply := heldWhy(t)
	before := m.pendingLoads - 1
	m, cmd := send(t, m, key("w"))
	first := stopped(t, s, reply)
	second, ok := resolutionOf(cmd)
	if !ok || second.err != nil {
		t.Fatalf("second Why: ok=%v err=%v", ok, second.err)
	}
	m, _ = send(t, m, first)
	if m.showRes {
		t.Fatal("the replaced tree opened")
	}
	m, _ = send(t, m, second)
	if !m.showRes || m.resTree != second.root || m.pendingLoads != before {
		t.Fatalf("showRes=%v pending=%d, want the second tree and %d loads", m.showRes, m.pendingLoads, before)
	}
}

func TestANewCheckStopsTheRunningWhy(t *testing.T) {
	for name, run := range map[string]func(*testing.T, Model) Model{
		"from the history": func(_ *testing.T, m Model) Model {
			tm, _ := m.rerunHistory(histEntry{mode: "check", vals: [3]string{"user:bob", "viewer", "document:roadmap"}})
			return tm.(Model)
		},
		"from the form": func(t *testing.T, m Model) Model {
			gen := m.queryGen
			for range 8 {
				if m.queryGen != gen {
					return m
				}
				m, _ = send(t, m, key("enter"))
			}
			t.Fatal("the form sent no check")
			return m
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, m, reply := heldWhy(t)
			m = run(t, m)
			m, _ = send(t, m, stopped(t, s, reply))
			// Even a tree that had already landed is stale by now.
			late := resolutionMsg{storeID: m.storeID, modelID: m.modelID, gen: m.resGen - 1, root: &fga.ResNode{Name: whyRoot}}
			m, _ = send(t, m, late)
			if m.showRes || m.resTree != nil || m.modeKept[0].tree != nil {
				t.Fatalf("showRes=%v tree=%v kept=%v, want the replaced tree dropped", m.showRes, m.resTree, m.modeKept[0].tree)
			}
		})
	}
}

func TestAQueryInAnotherModeKeepsTheRunningWhy(t *testing.T) {
	s := &whyStub{
		trees: map[string]map[string]any{whyRoot: usersNode(whyRoot, whyUser)},
		allow: []string{whyQuestion},
	}
	m := whyModel(t)
	m.client = s.client(t)
	m, _ = send(t, m, key("esc"))
	m, cmd := send(t, m, key("w"))
	tm, _ := m.rerunHistory(histEntry{mode: "list-objects", vals: [3]string{whyUser, "viewer", "document"}})
	m = tm.(Model)
	m, _ = send(t, m, queryResultMsg{storeID: m.storeID, modelID: m.modelID, gen: m.queryGen, mode: "list-objects"})
	msg, ok := resolutionOf(cmd)
	if !ok || msg.err != nil {
		t.Fatalf("ok=%v err=%v, want the tree to land", ok, msg.err)
	}
	m, _ = send(t, m, msg)
	if m.modeKept[0].tree != msg.root {
		t.Fatal("the tree was not kept for check mode")
	}
}

// A check's answer stops any Why begun while it ran. The keys no longer begin
// one then, so the test clears the pending mark to get one going.
func TestAChecksAnswerStopsTheWhyBegunWhileItRan(t *testing.T) {
	running := func(m Model) Model {
		tm, _ := m.rerunHistory(histEntry{mode: "check", vals: [3]string{"user:bob", "viewer", "document:roadmap"}})
		m = tm.(Model)
		m.queryPendingGen = 0
		m.qform.SetValues(m.result.vals[:]) // w explains only what the fields ask
		return m
	}
	answer := queryResultMsg{badge: true, mode: "check", vals: [3]string{"user:bob", "viewer", "document:roadmap"}}
	for name, tc := range map[string]struct {
		mode  int // the query mode on screen when the answer lands
		reply queryResultMsg
	}{
		"on screen": {0, answer},
		"parked":    {1, answer},
		"a failure": {0, queryResultMsg{err: errors.New("boom")}},
	} {
		t.Run(name, func(t *testing.T) {
			s, m, reply := heldWhy(t, running)
			m.setQueryMode(tc.mode)
			r := tc.reply
			r.storeID, r.modelID, r.gen = m.storeID, m.modelID, m.queryGen
			m, _ = send(t, m, r)
			m, _ = send(t, m, stopped(t, s, reply))
			if m.showRes || m.resTree != nil || m.modeKept[0].tree != nil {
				t.Fatalf("showRes=%v tree=%v kept=%v, want the old tree dropped", m.showRes, m.resTree, m.modeKept[0].tree)
			}
		})
	}
}

func TestAnotherModelStopsTheRunningWhy(t *testing.T) {
	s, m, reply := heldWhy(t)
	m, _ = send(t, m, modelLoadedMsg{storeID: m.storeID, gen: m.modelGen, modelID: "another"})
	stopped(t, s, reply)
}

func TestWhySaysWhyItsFirstRequestFailed(t *testing.T) {
	s := &whyStub{lost: whyRoot}
	msg := expandCmd(t.Context(), s.client(t), "s", "m", nil, whyUser, "viewer", "document:roadmap", queryCtx{}, 1)().(resolutionMsg)
	if msg.err == nil || !strings.Contains(msg.err.Error(), "400") {
		t.Fatalf("err = %v, want the server's answer", msg.err)
	}
}

// A parent left out because it leads back was not opened, and the tree says it
// was only partly checked.
func TestWhyIsPartlyCheckedWhenAParentLeadsBack(t *testing.T) {
	s := &whyStub{trees: map[string]map[string]any{
		whyRoot: {"name": whyRoot, "leaf": map[string]any{"tupleToUserset": map[string]any{
			"tupleset": "document:roadmap#parent",
			"computed": []map[string]any{{"userset": whyRoot}, {"userset": "folder:a#viewer"}},
		}}},
		"folder:a#viewer": usersNode("folder:a#viewer"),
	}}
	if !s.why(t, queryCtx{}).cut {
		t.Fatal("want the tree marked as partly checked")
	}
}

// cappedTree is viewer from parent but not banned, over 40 parents each granting
// through a team: more groups than one tree may check, and only the last, which
// is not reached, holds the user.
func cappedTree(allowed bool) *whyStub {
	const via, banned = "document:roadmap#via", "document:roadmap#banned"
	s := &whyStub{trees: map[string]map[string]any{banned: usersNode(banned)}}
	var computed []map[string]any
	for i := range 40 {
		ref, team := fmt.Sprintf("folder:f%d#viewer", i+1), fmt.Sprintf("team:t%d", i+1)
		computed = append(computed, map[string]any{"userset": ref})
		s.trees[ref] = usersNode(ref, team+"#member")
	}
	s.trees[whyRoot] = map[string]any{"name": whyRoot, "difference": map[string]any{
		"base": map[string]any{"name": whyRoot, "leaf": map[string]any{"tupleToUserset": map[string]any{
			"tupleset": "document:roadmap#parent", "computed": computed,
		}}},
		"subtract": map[string]any{"name": whyRoot, "leaf": map[string]any{"computed": map[string]any{"userset": banned}}},
	}}
	if allowed {
		s.allow = []string{whyQuestion}
	}
	return s
}

// A branch the tree could not check is not said to be missing, whatever the
// answer.
func TestWhyClaimsNothingItDidNotCheck(t *testing.T) {
	for _, allowed := range []bool{true, false} {
		msg := cappedTree(allowed).why(t, queryCtx{})
		if !msg.cut {
			t.Fatal("setup: want a tree cut by the check cap")
		}
		out := ansi.Strip(fga.RenderResolution(msg.root, whyUser, "document:roadmap", "viewer"))
		if strings.Contains(out, "missing") || strings.Contains(out, "block") {
			t.Errorf("allowed %v: claims what was not checked:\n%s", allowed, out)
		}
	}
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

func users(u ...string) *fga.ResNode { return &fga.ResNode{Users: u} }

func node(op fga.ResOp, kids ...*fga.ResNode) *fga.ResNode {
	return &fga.ResNode{Op: op, Children: kids}
}
