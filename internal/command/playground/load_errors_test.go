package playground

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

const loadStoreID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"

// loadServer answers every section's read, in the way its mode says: "ok",
// "nomodel", "html" (a web page where JSON belongs) or an HTTP status.
type loadServer struct {
	mode atomic.Value
	cl   *openfga.Client
	url  string

	changesReads atomic.Int32
}

func newLoadServer(t *testing.T) *loadServer {
	t.Helper()
	s := &loadServer{}
	s.mode.Store("ok")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fail := func(code int, msg string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_, _ = io.WriteString(w, `{"code":"c","message":"`+msg+`"}`)
		}
		mode := s.mode.Load().(string)
		if strings.HasSuffix(r.URL.Path, "/changes") {
			s.changesReads.Add(1)
			if mode == "changes500" {
				fail(http.StatusInternalServerError, "it broke")
				return
			}
		}
		switch mode {
		case "400":
			fail(http.StatusBadRequest, "bad filter")
			return
		case "400bare":
			w.WriteHeader(http.StatusBadRequest)
			return
		case "401":
			fail(http.StatusUnauthorized, "bad token")
			return
		case "403":
			fail(http.StatusForbidden, "not yours")
			return
		case "500":
			fail(http.StatusInternalServerError, "it broke")
			return
		case "html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<html>hello</html>")
			return
		case "text404":
			http.NotFound(w, r)
			return
		case "json404": // another service's own 404, with no code
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"Not Found"}`)
			return
		case "html404":
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "<html>nothing</html>")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		body := `{}`
		switch p := r.URL.Path; {
		case p == "/stores":
			body = `{"stores":[{"id":"` + loadStoreID + `","name":"demo"}]}`
		case strings.HasSuffix(p, "/authorization-models") && mode != "nomodel":
			body = `{"authorization_models":[{"id":"` + loadStoreID + `","schema_version":"1.1","type_definitions":[{"type":"user"}]}]}`
		case strings.HasSuffix(p, "/read"):
			body = `{"tuples":[{"key":{"user":"user:anne","relation":"owner","object":"document:roadmap"}},{"key":{"user":"user:bob","relation":"owner","object":"document:roadtrip"}}]}`
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.cl, s.url = cl, srv.URL
	return s
}

func (s *loadServer) model(t *testing.T, width, height int) Model {
	t.Helper()
	configtest.Isolate(t)
	a := cli.New(log.New(io.Discard), config.New(), "test")
	var m tea.Model = newModel(context.Background(), a, s.cl, loadStoreID, "")
	m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	mm := m.(Model)
	// Nothing else is in flight, so no spinner covers a section.
	mm.pendingLoads, mm.loading = 0, false
	mm.focus = shell.FocusPanel
	return mm
}

// loadCmd is sec's own load command.
func loadCmd(m Model, sec section) tea.Cmd {
	switch sec {
	case secStores:
		return loadStoresCmd(m.ctx, m.client, m.storesGen)
	case secModel:
		return loadModelCmd(m.reqCtx, m.client, m.storeID, m.modelGen)
	case secTuples:
		return m.tuplesReloadCmd()
	case secChanges:
		return loadChangesCmd(m.reqCtx, m.client, m.storeID, m.changesGen, time.Now())
	}
	return loadAssertionsCmd(m.reqCtx, m.client, m.storeID, m.modelID, m.assertLoadGen)
}

// reload runs sec's own load command and feeds the answer back.
func reload(t *testing.T, m Model, sec section) Model {
	t.Helper()
	tm, _ := m.Update(loadCmd(m, sec)())
	m = tm.(Model)
	m.section, m.toasts = sec, toast.New()
	return m
}

// bodyText is the section's body as one line of words.
func bodyText(m Model) string {
	return strings.Join(strings.Fields(ansi.Strip(m.sectionBody())), " ")
}

var loadedSections = []struct {
	sec  section
	what string
}{
	{secStores, "stores"}, {secModel, "model"}, {secTuples, "tuples"},
	{secChanges, "changes"}, {secAssertions, "assertions"},
}

var emptyClaims = []string{"No tuples yet", "No authorization model", "No stores yet", "No changes", "No assertions", "None on this model"}

func TestAFailedLoadSaysSoInsteadOfLookingEmpty(t *testing.T) {
	const signIn = "Check this profile's sign-in: press 1, then e"
	const url = "Is the API URL right? Press 1, then e"
	const notOpenFGA = "This address does not look like an OpenFGA API"
	s := newLoadServer(t)
	for _, tc := range []struct{ mode, reason, advice, pill string }{
		{"401", "bad token", signIn, "access refused"},
		{"403", "not yours", signIn, "access refused"},
		{"500", "The server failed. r tries again; details in 9 API Logs.", "", "server error"},
		{"400", "bad filter", "", "connected"},
		// OpenFGA always sends a code with its 404.
		{"text404", notOpenFGA, url, "server error"},
		{"json404", notOpenFGA, url, "server error"},
		{"400bare", "The server answered 400 Bad Request", "", "server error"},
		{"html", "The reply is not JSON", url, "server error"},
		{"html404", notOpenFGA, url, "server error"},
	} {
		for _, sc := range loadedSections {
			if tc.mode == "403" && sc.sec == secStores {
				continue // see TestARefusedStoreList
			}
			t.Run(tc.mode+"/"+sc.what, func(t *testing.T) {
				s.mode.Store(tc.mode)
				m := reload(t, s.model(t, 110, 32), sc.sec)
				got := bodyText(m)
				for _, want := range []string{"The " + sc.what + " could not be read", tc.reason, tc.advice, "r try again"} {
					if !strings.Contains(got, want) {
						t.Errorf("want %q in: %s", want, got)
					}
				}
				for _, no := range emptyClaims {
					if strings.Contains(got, no) {
						t.Errorf("%q claimed after a failed load: %s", no, got)
					}
				}
				if st := m.sectionStatus(); st != "" {
					t.Errorf("the heading counts what was never read: %q", st)
				}
				if tc.advice == "" && strings.Contains(got, "press 1") {
					t.Errorf("no advice expected: %s", got)
				}
				if l := m.topBar().ConnLabel; l != tc.pill {
					t.Errorf("pill = %q, want %q", l, tc.pill)
				}

				s.mode.Store("ok")
				m = reload(t, m, sc.sec)
				if got := bodyText(m); strings.Contains(got, "could not be read") {
					t.Errorf("still failed after a good reload: %s", got)
				}
				if l := m.topBar().ConnLabel; l != "connected" {
					t.Errorf("pill = %q after a good reload", l)
				}
			})
		}
	}
}

func TestAStoreWithoutAModelStillSaysSo(t *testing.T) {
	s := newLoadServer(t)
	s.mode.Store("500")
	m := reload(t, s.model(t, 110, 32), secModel)
	s.mode.Store("nomodel")
	m = reload(t, m, secModel)
	if got := bodyText(m); !strings.Contains(got, "No authorization model") {
		t.Errorf("body: %s", got)
	}
	if l := m.topBar().ConnLabel; l != "connected" {
		t.Errorf("pill = %q", l)
	}
}

func TestALoadedListStaysWhenAReloadFails(t *testing.T) {
	s := newLoadServer(t)
	m := reload(t, s.model(t, 110, 32), secTuples)
	s.mode.Store("500")
	m = reload(t, m, secTuples)
	if got := bodyText(m); !strings.Contains(got, "anne") || strings.Contains(got, "could not be read") {
		t.Errorf("body: %s", got)
	}
	if l := m.topBar().ConnLabel; l != "server error" {
		t.Errorf("pill = %q", l)
	}
}

func TestThePillWaitsForTheFirstAnswer(t *testing.T) {
	s := newLoadServer(t)
	m := s.model(t, 110, 32)
	if l := m.topBar().ConnLabel; l != "connecting…" {
		t.Errorf("pill = %q before any answer", l)
	}
}

func TestASwitchLeavesNoOldFailureBehind(t *testing.T) {
	s := newLoadServer(t)
	failed := func() Model {
		s.mode.Store("401")
		m := s.model(t, 110, 32)
		for _, sc := range loadedSections {
			m = reload(t, m, sc.sec)
		}
		return m
	}
	for name, change := range map[string]func(*Model){
		"store": func(m *Model) { m.selectStore(openfga.Store{ID: "other", Name: "other"}) },
		"profile": func(m *Model) {
			m.activateResolved(config.Resolved{Profile: "other", APIURL: "http://other"}, s.cl, "switched")
		},
	} {
		m := failed()
		change(&m)
		if l := m.topBar().ConnLabel; l != "connecting…" {
			t.Errorf("%s switch: pill = %q", name, l)
		}
		for _, sc := range loadedSections {
			if m.loadErr[sc.sec] != nil {
				t.Errorf("%s switch: %s still failed", name, sc.what)
			}
		}
	}
}

func TestTheEmbeddedServerGetsNoProfileAdvice(t *testing.T) {
	s := newLoadServer(t)
	s.mode.Store("401")
	m := s.model(t, 110, 32)
	m.ephemeralProfile = m.profile
	m = reload(t, m, secTuples)
	if got := bodyText(m); strings.Contains(got, "press 1") || !strings.Contains(got, "bad token") {
		t.Errorf("body: %s", got)
	}
}

func TestAFailedLoadFitsSmallTerminals(t *testing.T) {
	s := newLoadServer(t)
	for _, size := range [][2]int{{40, 10}, {60, 16}, {80, 24}} {
		for _, mode := range []string{"401", "html"} {
			for _, sc := range loadedSections {
				s.mode.Store(mode)
				m := reload(t, s.model(t, size[0], size[1]), sc.sec)
				view := plainView(m)
				lines := strings.Split(view, "\n")
				if len(lines) > size[1] {
					t.Errorf("%v %s %s: %d rows", size, mode, sc.what, len(lines))
				}
				for _, l := range lines {
					if ansi.StringWidth(l) > size[0] {
						t.Errorf("%v %s %s: row too wide: %q", size, mode, sc.what, l)
					}
				}
				w, h := m.contentSize()
				body := m.sectionBody()
				if n := strings.Count(body, "\n") + 1; n > h {
					t.Errorf("%v %s %s: body %d rows in %d", size, mode, sc.what, n, h)
				}
				for _, l := range strings.Split(body, "\n") {
					if ansi.StringWidth(l) > w {
						t.Errorf("%v %s %s: body row too wide: %q", size, mode, sc.what, l)
					}
				}
				for _, want := range []string{"could not", "try again"} {
					if !strings.Contains(bodyText(m), want) {
						t.Errorf("%v %s %s: %q missing: %s", size, mode, sc.what, want, bodyText(m))
					}
				}
				if testing.Verbose() && sc.sec == secAssertions {
					t.Logf("%v %s (pane %dx%d):\n%s", size, mode, w, h, view)
				}
			}
		}
	}
}

func TestARefusedStoreList(t *testing.T) {
	const advice = "This profile may not list stores. It can still use its own: press 1, then e"
	s := newLoadServer(t)
	s.mode.Store("403")

	// With a store chosen, the pill is left to what the store's own reads say.
	m := reload(t, s.model(t, 110, 32), secStores)
	if l := m.topBar().ConnLabel; l != "connecting…" {
		t.Errorf("pill = %q before any other answer", l)
	}
	if got := bodyText(m); !strings.Contains(got, "The stores could not be read") || !strings.Contains(got, advice) {
		t.Errorf("body: %s", got)
	}
	s.mode.Store("ok")
	m = reload(t, m, secTuples)
	s.mode.Store("403")
	m = reload(t, m, secStores)
	if l := m.topBar().ConnLabel; l != "connected" {
		t.Errorf("pill = %q with a store that works", l)
	}

	m = s.model(t, 110, 32)
	m.storeID = ""
	if l := reload(t, m, secStores).topBar().ConnLabel; l != "access refused" {
		t.Errorf("pill = %q with no store to work with", l)
	}

	m = s.model(t, 110, 32)
	m.ephemeralProfile = m.profile
	if got := bodyText(reload(t, m, secStores)); strings.Contains(got, "press 1") {
		t.Errorf("embedded server: %s", got)
	}

	for _, size := range [][2]int{{40, 10}, {60, 16}, {80, 24}} {
		m := reload(t, s.model(t, size[0], size[1]), secStores)
		w, h := m.contentSize()
		body := ansi.Strip(m.sectionBody())
		rows := strings.Split(body, "\n")
		if len(rows) > h || !strings.Contains(body, "try again") {
			t.Errorf("%v: %d rows in %d:\n%s", size, len(rows), h, body)
		}
		for _, l := range rows {
			if ansi.StringWidth(l) > w {
				t.Errorf("%v: too wide: %q", size, l)
			}
		}
		// Advice that does not fit says it goes on.
		if !strings.Contains(bodyText(m), advice) && !strings.Contains(body, "…") {
			t.Errorf("%v: advice cut without a mark:\n%s", size, body)
		}
		t.Logf("%v:\n%s", size, plainView(m))
	}
}

// A 429 is left as a server error until rate limits are told apart.
func TestARateLimitIsStillAServerError(t *testing.T) {
	m := newBareModel(loadStoreID)
	m.heard(&openfga.RateLimitError{ErrorResponse: &openfga.ErrorResponse{
		Response: &http.Response{StatusCode: http.StatusTooManyRequests}, Code: "rate_limit_exceeded",
	}})
	if _, l := m.connState(); l != "server error" {
		t.Errorf("pill = %q", l)
	}
}

func TestARefusedTokenRequestIsAboutTheSignIn(t *testing.T) {
	api := newLoadServer(t)
	for _, tc := range []struct {
		name, body, reason, pill, advice string
		status                           int
	}{
		{"refused", `{"error":"invalid_client","error_description":"Client authentication failed"}`,
			"The token server refused the sign-in: invalid_client: Client authentication failed", "access refused",
			"Check this profile's sign-in: press 1, then e", http.StatusUnauthorized},
		{"no error code", `secret-in-body`, "The token server refused the sign-in: 403 Forbidden", "access refused",
			"Check this profile's sign-in: press 1, then e", http.StatusForbidden},
		{"broken", `oops`, "The token server answered 500 Internal Server Error", "server error", "", http.StatusInternalServerError},
		{"gone", "", "Can't reach the token server at ", "not connected", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer tokens.Close()
			reason := tc.reason
			if tc.status == 0 {
				reason += strings.TrimPrefix(tokens.URL, "http://")
				tokens.Close()
			}
			m := api.model(t, 110, 32)
			cl, err := openfga.NewClient(api.url, openfga.WithClientCredentials(openfga.ClientCredentialsConfig{
				TokenURL: tokens.URL + "/token?key=in-query", ClientID: "id", ClientSecret: "hunter2",
			}), openfga.WithRetry(openfga.RetryConfig{MaxAttempts: 1}))
			if err != nil {
				t.Fatal(err)
			}
			m.client = cl
			for _, sc := range loadedSections {
				got := reload(t, m, sc.sec)
				body := bodyText(got)
				if !strings.Contains(body, reason) || !strings.Contains(body, tc.advice) {
					t.Errorf("%s: %s", sc.what, body)
				}
				// The load again, to read the toast and status line that reload clears.
				fed, _ := m.Update(loadCmd(m, sc.sec)())
				said := fed.(Model)
				shown := body + ansi.Strip(said.toasts.View())
				if tc.status != 0 {
					// The status line of a lost connection keeps Go's own text,
					// which quotes the token URL.
					shown += said.status + ansi.Strip(said.View().Content)
				}
				for _, never := range []string{"hunter2", "secret-in-body", "in-query", `"error"`} {
					if strings.Contains(shown, never) {
						t.Errorf("%s shows %q: %s", sc.what, never, shown)
					}
				}
				if l := got.topBar().ConnLabel; l != tc.pill {
					t.Errorf("%s: pill = %q, want %q", sc.what, l, tc.pill)
				}
			}
		})
	}
}

// The private key JWT sign-in reports its refusal as a plain message.
func TestARefusedSignedAssertionIsAboutTheSignIn(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "http://api", Err: errors.New(
		`openfga: token endpoint returned 401: {"error":"invalid_client","error_description":"bad key"}`)}
	m := newBareModel(loadStoreID)
	m.heard(err)
	if _, l := m.connState(); l != "access refused" {
		t.Errorf("pill = %q", l)
	}
	if got := m.failReason(err); got != "The token server refused the sign-in: invalid_client: bad key" {
		t.Errorf("reason = %q", got)
	}
}

func TestTheToastForAWebPageReadsAsTheBodyDoes(t *testing.T) {
	s := newLoadServer(t)
	s.mode.Store("html")
	m := s.model(t, 110, 32)
	tm, _ := m.Update(m.tuplesReloadCmd()())
	m = tm.(Model)
	if got := ansi.Strip(m.toasts.View()); !strings.Contains(got, "The reply is not JSON") || strings.Contains(got, "invalid character") {
		t.Errorf("toast: %s", got)
	}
}

func TestAStoreWithoutAKnownNameIsShownByItsID(t *testing.T) {
	s := newLoadServer(t)
	s.mode.Store("403")
	m := reload(t, s.model(t, 110, 32), secStores)
	if got := m.topBar().Store; got != midElide(loadStoreID) {
		t.Errorf("store = %q, want %q", got, midElide(loadStoreID))
	}
	m.storeID = ""
	if got := m.topBar().Store; got != "no store" {
		t.Errorf("store = %q with none chosen", got)
	}
}

// Only a sign-in that has no answer object of its own is read from its words.
func TestAnAPIErrorIsNotReadAsATokenReply(t *testing.T) {
	for _, err := range []error{
		&openfga.ErrorResponse{
			Response: &http.Response{StatusCode: http.StatusInternalServerError, Request: &http.Request{Method: "GET", URL: &url.URL{}}},
			Message:  "token endpoint returned 401: nope",
		},
		errors.New("the token endpoint returned nothing"),
	} {
		m := newBareModel(loadStoreID)
		m.heard(err)
		if _, l := m.connState(); l == "access refused" || isPermissionErr(err) {
			t.Errorf("%v: read as a refused sign-in", err)
		}
	}
}
