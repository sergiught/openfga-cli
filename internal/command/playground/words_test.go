package playground

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

func TestOneFailureMakesOneToast(t *testing.T) {
	s := newLoadServer(t)
	s.mode.Store("500")
	m := s.model(t, 110, 32)
	for _, sc := range loadedSections {
		tm, _ := m.Update(loadCmd(m, sc.sec)())
		m = tm.(Model)
	}
	if n := len(m.toasts.Levels()); n != 1 {
		t.Errorf("toasts = %d: %s", n, ansi.Strip(m.toasts.View()))
	}
}

func TestAServerThatFailedSaysWhereToLook(t *testing.T) {
	const want = "The server failed. r tries again; details in 9 API Logs."
	s := newLoadServer(t)
	s.mode.Store("500")
	m := reload(t, s.model(t, 110, 32), secTuples)
	if got := bodyText(m); !strings.Contains(got, want) {
		t.Errorf("body: %s", got)
	}
	// A write keeps the server's own words.
	m.toasts = toast.New()
	m.toastErr("delete store", &openfga.ErrorResponse{Message: "it broke"})
	if got := ansi.Strip(m.toasts.View()); !strings.Contains(got, "it broke") {
		t.Errorf("toast: %s", got)
	}
}

// serving is a model whose every request is answered by h.
func serving(t *testing.T, h http.HandlerFunc) Model {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL, openfga.WithRetry(openfga.RetryConfig{MaxAttempts: 1}))
	if err != nil {
		t.Fatal(err)
	}
	m := newLoadServer(t).model(t, 110, 32)
	m.client = cl
	return m
}

func TestAnAddressThatIsNotTheAPISaysSo(t *testing.T) {
	m := serving(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"code":"undefined_endpoint","message":"Not Found"}`)
	})
	for _, sec := range []section{secStores, secTuples} {
		got := reload(t, m, sec)
		for _, want := range []string{"This address does not look like an OpenFGA API", "Is the API URL right? Press 1, then e"} {
			if body := bodyText(got); !strings.Contains(body, want) {
				t.Errorf("want %q in: %s", want, body)
			}
		}
		if l := got.topBar().ConnLabel; l == "connected" {
			t.Errorf("pill = %q", l)
		}
	}
}

func TestACutAnswerSaysSo(t *testing.T) {
	m := serving(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", "90")
		_, _ = io.WriteString(w, `{"stores":[`)
	})
	got := reload(t, m, secStores)
	if body := bodyText(got); !strings.Contains(body, "The connection closed before the answer was complete") {
		t.Errorf("body: %s", body)
	}
	if l := got.topBar().ConnLabel; l != "server error" {
		t.Errorf("pill = %q", l)
	}
}

func TestBeforeAnyAnswerThePillSaysNotConnected(t *testing.T) {
	const advice = "Is the server running? To use another address press 1, then e. To look around without a server, run ofga playground."
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	cl, err := openfga.NewClient(dead.URL, openfga.WithRetry(openfga.RetryConfig{MaxAttempts: 1}))
	if err != nil {
		t.Fatal(err)
	}
	s := newLoadServer(t)
	m := s.model(t, 110, 32)
	live := m.client
	m.client = cl
	got := reload(t, m, secStores)
	if l := got.topBar().ConnLabel; l != "not connected" {
		t.Errorf("pill = %q", l)
	}
	if body := bodyText(got); !strings.Contains(body, advice) {
		t.Errorf("body: %s", body)
	}
	// Once the server has answered, losing it is losing it.
	got.client = live
	got = reload(t, got, secStores)
	got.client = cl
	got = reload(t, got, secStores)
	if l := got.topBar().ConnLabel; l != "connection lost" {
		t.Errorf("pill = %q", l)
	}
	if body := bodyText(got); strings.Contains(body, "Is the server running") {
		t.Errorf("body: %s", body)
	}
}

func TestAFailedCheckAndApplySayItInPlainWords(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	cl, err := openfga.NewClient(dead.URL, openfga.WithRetry(openfga.RetryConfig{MaxAttempts: 1}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = cl.Stores.List(t.Context(), nil)
	m := newBareModel(loadStoreID)
	m.apiURL = dead.URL
	want := "Can't reach " + dead.URL
	if got := m.failureText(err, queryCtx{}); got != "error: "+want {
		t.Errorf("query: %s", got)
	}
	if got := m.writeReason(err); got != want {
		t.Errorf("write: %s", got)
	}
}

func TestAWriteWhoseAnswerWasCutShortMayHaveArrived(t *testing.T) {
	m := newBareModel(loadStoreID)
	got := m.writeError(io.ErrUnexpectedEOF, "unexpected EOF")
	for _, want := range []string{"The connection closed before the answer was complete", "may or may not have arrived"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in: %s", want, got)
		}
	}
}
