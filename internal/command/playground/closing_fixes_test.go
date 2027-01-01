package playground

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/modeltest"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

// A query still out when its store goes is called off.
func TestAQueryIsCalledOffWhenItsStoreGoes(t *testing.T) {
	configtest.Isolate(t)
	for name, leave := range map[string]func(*Model){
		"another store": func(m *Model) { m.replaceStoreState("store-2", "other", "") },
		"deleted here":  func(m *Model) { m.closeStore() },
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestModel().(Model)
			m.queryReq, m.queryCancel = context.WithCancel(context.Background())
			sent := m.queryReq
			leave(&m)
			assert.ErrorIs(t, sent.Err(), context.Canceled)
		})
	}
}

// Nothing waits for a request whose answer would be dropped, and esc no longer
// reaches it, so it is called off with the question.
func TestADroppedQuestionIsCalledOff(t *testing.T) {
	configtest.Isolate(t)
	for name, drop := range map[string]func(*Model){
		"a tuple was written": func(m *Model) { m.dropAnswers() },
		"another model":       func(m *Model) { m.clearResourcePending() },
		"a question not sent": func(m *Model) { m.setQueryError("fill in the user") },
		"an assertion explained": func(m *Model) {
			m.section = secAssertions
			nm, _, _ := assertionsKeys(*m, key("w"))
			*m = nm.(Model)
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestModel().(Model)
			m.setAssertions([]openfga.Assertion{{TupleKey: openfga.CheckRequestTupleKey{User: "user:a", Relation: "viewer", Object: "doc:1"}}})
			m.populateAssertions()
			_ = m.sendQuery("check", [3]string{"user:a", "viewer", "doc:1"}, nil, queryCtx{})
			sent := m.queryReq
			require.NoError(t, sent.Err())
			drop(&m)
			assert.Zero(t, m.queryPendingGen)
			assert.ErrorIs(t, sent.Err(), context.Canceled)
		})
	}
}

// A run of the assertions sends a request for each, so one that is given up stops.
func TestADroppedAssertionRunIsCalledOff(t *testing.T) {
	configtest.Isolate(t)
	for name, drop := range map[string]func(*Model){
		"a tuple was written":    func(m *Model) { m.dropAnswers() },
		"the assertions changed": func(m *Model) { m.setAssertions(nil) },
		"another run":            func(m *Model) { m.beginAssertRun(-1) },
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestModel().(Model)
			m.setAssertions([]openfga.Assertion{{}})
			m.beginAssertRun(-1)
			sent := m.assertReq
			require.NoError(t, sent.Err())
			drop(&m)
			assert.ErrorIs(t, sent.Err(), context.Canceled)
		})
	}
}

// A request that fails before it is sent cannot have arrived.
func TestAWriteThatWasNeverSentIsNotSaidToMayHaveArrived(t *testing.T) {
	get := func(c *http.Client, url string) error {
		res, err := c.Post(url, "application/json", strings.NewReader("{}"))
		if err == nil {
			_ = res.Body.Close()
		}
		require.Error(t, err)
		return err
	}
	secure := httptest.NewTLSServer(http.NotFoundHandler())
	defer secure.Close()
	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = silent.Close() }()
	slowTLS := &http.Client{Transport: &http.Transport{TLSHandshakeTimeout: 50 * time.Millisecond}}
	notTLS, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = notTLS.Close() }()
	go func() {
		if conn, err := notTLS.Accept(); err == nil {
			_, _ = conn.Write([]byte("220 mail server ready\r\n"))
			time.Sleep(time.Second)
			_ = conn.Close()
		}
	}()

	for name, err := range map[string]error{
		"bad certificate":   get(&http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}}, secure.URL),
		"handshake timeout": get(slowTLS, "https://"+silent.Addr().String()),
		"https to http":     get(&http.Client{}, strings.Replace(plain.URL, "http:", "https:", 1)),
		"not TLS":           get(&http.Client{}, "https://"+notTLS.Addr().String()),
		"unknown scheme":    get(&http.Client{}, "ftp://example.test/x"),
	} {
		assert.False(t, mayHaveArrived(err), "%s: %v", name, err)
	}
	// What broke once the request was on its way stays in doubt.
	assert.True(t, mayHaveArrived(netErr("read")))
}

// The recent questions do not take back that the answer scrolls.
func TestRecentQuestionsKeepThatTheAnswerScrolls(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.history = recentChecks(1)
	m.answers.scrolls = true
	require.NotEmpty(t, m.recentRows(80, 10))
	assert.True(t, m.answers.scrolls)
}

// With the keys in the sidebar, ? says how to get a section's own.
func TestHelpFromTheSidebarSaysHowToGetASectionsKeys(t *testing.T) {
	configtest.Isolate(t)
	defer icons.Apply(icons.Current())
	states := walkStates(t)
	for _, sec := range sectionNames {
		m := states["sidebar focus "+sec](t, 100, 40)
		require.Equal(t, shell.FocusSidebar, m.focus, sec)
		front, _ := m.helpRows()
		body := ansi.Strip(m.helpBody())
		if sec == "Tuple Queries" {
			assert.Contains(t, body, "open the section for its keys")
			continue
		}
		assert.NotContains(t, body, "open the section for its keys", sec)
		assert.Greater(t, len(front), 1, "%s: ? lists next to nothing", sec)
	}
}

// Under "but not", a reason says whether the arm took the grant away.
func TestAFailedTestSaysWhetherButNotBlocked(t *testing.T) {
	leaf := func(label string, result bool) *modeltest.ExplainNode {
		return &modeltest.ExplainNode{Label: label, Result: result}
	}
	node := &modeltest.ExplainNode{Label: "document:1#viewer", Reason: "exclusion", Children: []*modeltest.ExplainNode{
		leaf("editor", true), leaf("banned", true), leaf("muted", false),
	}}
	out := ansi.Strip(whyFailed(modeltest.AssertionResult{
		Kind: "check", Expected: true, Got: false, Explain: &modeltest.Explain{Tree: node},
	}))
	assert.Contains(t, out, "editor [allowed]")
	assert.Contains(t, out, "banned [blocks]")
	assert.Contains(t, out, "muted [doesn't block]")
}

// Before a run the note on the model has no result to stand beside.
func TestTheNoteOnTheModelIsASentenceBeforeARun(t *testing.T) {
	configtest.Isolate(t)
	m := sized(t, seedWorkbenchModel(t, copyDocsWorkspace(t)), 150, 42)
	m.ephemeralProfile, m.profile = "seeded", "seeded"
	m.modelDSL = "model\n  schema 1.1\ntype user\n"
	m.sandboxWorkspaces = map[string]*modeltest.Workspace{}
	assert.Contains(t, seen(m), "Tests run with the open store's model.")
}
