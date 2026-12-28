package playground

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
)

func TestAnUnreachableTokenServerIsNamedOnTheStatusLine(t *testing.T) {
	m := newBareModel(loadStoreID)
	m.toastErr("tuples", &url.Error{Op: "Get", URL: "http://api", Err: &url.Error{
		Op: "Post", URL: "https://token.example/oauth/token?audience=x", Err: errors.New("dial tcp: connection refused"),
	}})
	if want := "connection failed: Can't reach the token server at token.example"; m.status != want {
		t.Errorf("status = %q, want %q", m.status, want)
	}
}

func TestAProxysTextReplyDoesNotDoubtTheAPIURL(t *testing.T) {
	m := newBareModel(loadStoreID)
	reply := func(status int) error {
		return &openfga.ErrorResponse{Response: &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"text/plain"}}}}
	}
	for _, status := range []int{429, 502, 503} {
		if got := m.failAdvice(secTuples, reply(status)); got != "" {
			t.Errorf("%d: advice = %q", status, got)
		}
	}
	if got := m.failAdvice(secTuples, reply(404)); !strings.HasPrefix(got, "Is the API URL right?") {
		t.Errorf("404: advice = %q", got)
	}
}

func TestPickingAModelReadsItsAssertions(t *testing.T) {
	m := sizedModel(t, 110, 32)
	m.section, m.modelID = secAssertions, ""
	m.clearResourcePending()
	m.assertLoadGen++
	m.beginLoad()
	m.loadAssertions("")
	old := m.assertLoadGen

	m.modelGen++
	m, cmd := send(t, m, modelLoadedMsg{storeID: m.storeID, gen: m.modelGen, modelID: "picked", graph: sampleGraph()})
	if cmd == nil || m.assertAsked != "picked" || m.assertLoadGen == old {
		t.Fatalf("the picked model's assertions were not asked for: asked %q", m.assertAsked)
	}
}

func TestASetThatWasNotReadIsNotShownAsEmpty(t *testing.T) {
	m := sizedModel(t, 110, 32)
	m.section = secAssertions
	m.clearResourcePending()
	m.pendingLoads, m.loading = 0, false
	m.beginLoad()
	m, _ = send(t, m, assertionsLoadedMsg{storeID: m.storeID, modelID: "another", gen: m.assertLoadGen})
	if got := bodyText(m); strings.Contains(got, "None on this model") || !strings.Contains(got, "not read") {
		t.Errorf("body: %s", got)
	}
}

func TestNoTupleCountBeforeTheFirstLoadLands(t *testing.T) {
	m := sizedModel(t, 40, 20)
	m.section = secTuples
	m.tuples, m.tuplesLoaded = nil, false
	if got := m.sectionStatus(); got != "" {
		t.Errorf("status = %q", got)
	}
	m, _ = send(t, m, tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen})
	if got := m.sectionStatus(); got != "0" {
		t.Errorf("status after the load = %q", got)
	}
}

func TestLongReasonsLeaveTheRelationsThatHold(t *testing.T) {
	long := strings.Repeat("the server could not finish this check in time ", 4)
	msg := queryResultMsg{
		mode: "list-relations", vals: [3]string{"user:anne", "document:1"}, title: "relations",
		lines: []string{"can_view", "can_edit"}, unchecked: []string{"owner"},
		note: long + "\n" + long + "\n" + long,
	}
	got := ansi.Strip(listAnswer(msg, 40, 10, false))
	for _, want := range []string{"can_view", "can_edit", "could not"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
	if n := len(strings.Split(got, "\n")); n > 10 {
		t.Errorf("%d rows, want at most 10:\n%s", n, got)
	}
}

func TestAMissingValueDoesNotHideAnotherError(t *testing.T) {
	m := newBareModel(loadStoreID)
	got := m.worded(queryResultMsg{why: errors.New("failed: missing context parameters '[now]'\nresolution too complex")}).note
	for _, want := range []string{"needs now", "resolution too complex"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q: %q", want, got)
		}
	}
}

func TestALongerChainOpensTheWidenedTreeAtItsRoot(t *testing.T) {
	m := pathModel(t, &pathStub{}, 100, 40)
	m, _ = send(t, m, checkResult(m, true))
	leaf := &fga.ResNode{Name: "document:roadmap#editor", Op: fga.ResLeaf, Users: []string{"group:a#member"}, Granted: true, Via: "group:a#member", Steps: []string{"user:anne"}}
	// Under a root of its own, so the steps widen a box below it.
	m.openRes(&fga.ResNode{Name: "document:roadmap#viewer", Computed: "document:roadmap#editor", Granted: true, Children: []*fga.ResNode{leaf}}, false)
	m.result.finding = true
	chain := nodes(at("user:anne"), at("group:"+strings.Repeat("deep", 40), "member"), at("group:a", "member"), at("document:roadmap", "editor"))
	var tm tea.Model = m
	tm, _ = tm.Update(answer(m, chain))
	m = tm.(Model)
	if got, want := m.resVP.XOffset(), rootScrollX(m.resVP.GetContent(), m.resVP.Width()); got != want || want == 0 {
		t.Errorf("x offset = %d, want the root's %d", got, want)
	}
}
