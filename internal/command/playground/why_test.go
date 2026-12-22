package playground

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

const (
	whyUser = "user:anne"
	whyRoot = "document:roadmap#viewer"
	whyNote = "not every branch was checked"
)

// whyStub answers Expand from trees, keyed object#relation, and a Check as
// allowed when its "user relation object" is in allow.
type whyStub struct {
	trees map[string]map[string]any
	allow []string
	fail  string      // a check answered with an error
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
	msg := expandCmd(t.Context(), s.client(t), "s", "m", whyUser, "viewer", "document:roadmap", qc, 1)().(resolutionMsg)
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
		allow: []string{whyQuestion, whyUser + " member team:eng"},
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
	m, _ = send(t, m, assertionsLoadedMsg{modelID: "model-1", gen: m.assertGen, assertions: []openfga.Assertion{a}})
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
	// At 80 columns the tuple is shortened to keep the whole note.
	if v := plainView(m); !strings.Contains(v, "user:anne") || !strings.Contains(v, "… · "+whyNote) {
		t.Fatalf("header lacks the note:\n%s", v)
	}
}

func TestWhyAsksEachCheckOnce(t *testing.T) {
	leaf := usersNode(whyRoot, "team:eng#member", "team:eng#member")
	s := &whyStub{
		trees: map[string]map[string]any{whyRoot: {"name": whyRoot, "union": map[string]any{
			"nodes": []any{leaf, leaf, usersNode(whyRoot, whyUser)},
		}}},
		allow: []string{whyQuestion},
	}
	msg := s.why(t, queryCtx{})
	want := []string{whyQuestion, whyUser + " member team:eng"}
	if !slices.Equal(s.asked, want) || msg.cut || !msg.root.Granted {
		t.Fatalf("asked %q cut=%v granted=%v, want %q", s.asked, msg.cut, msg.root.Granted, want)
	}
}

func TestWhyFailedCheckIsNotAnAnswer(t *testing.T) {
	for name, fail := range map[string]string{"a branch": whyUser + " member team:eng", "the question": whyQuestion} {
		s := &whyStub{
			trees: map[string]map[string]any{whyRoot: usersNode(whyRoot, "team:eng#member")},
			allow: []string{whyQuestion, whyUser + " member team:eng"},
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
	msg := expandCmd(ctx, s.client(t), "s", "m", whyUser, "viewer", "document:roadmap", queryCtx{}, 1)().(resolutionMsg)
	if !staleCancel(msg.err) || msg.root != nil || len(s.asked) > 3 {
		t.Fatalf("err=%v root=%v checks=%d, want a cancelled reply", msg.err, msg.root, len(s.asked))
	}
}

func TestWhyOpensOnTheGrantingPath(t *testing.T) {
	m := whyModel(t)
	tm, _ := m.Update(key("esc"))
	m, _ = send(t, tm.(Model), key("w"))
	m, _ = send(t, m, treeReply(m))
	if !m.showRes || !m.resPathOnly {
		t.Fatalf("showRes=%v pathOnly=%v, want the granting path", m.showRes, m.resPathOnly)
	}
	if m, _ = send(t, m, key("p")); m.resPathOnly {
		t.Fatal("p did not switch to the full tree")
	}

	// A tree that waited while the form had focus opens the same way.
	m = whyModel(t)
	m, _ = send(t, m, key("ctrl+w"))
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
	head, z := m.resHeader(0)
	vis := ansi.Strip(head)
	if !strings.HasPrefix(vis, whyQuestion+" · "+whyNote) {
		t.Fatalf("the note should follow the tuple: %q", vis)
	}
	for label, zone := range map[string][2]int{
		resToggleFull: z.full, resTogglePath: z.path, resHintToggle: z.toggle, resHintClose: z.close,
	} {
		if got := colOf(vis, label); got != zone[0] {
			t.Errorf("%s renders at col %d, zone starts at %d", label, got, zone[0])
		}
	}
}
