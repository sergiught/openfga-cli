package playground

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"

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
