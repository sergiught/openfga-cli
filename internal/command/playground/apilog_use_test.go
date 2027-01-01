package playground

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// logged is a playground on API Logs that has recorded entries, the last the
// newest.
func logged(t *testing.T, w, h int, entries ...apilog.Entry) Model {
	t.Helper()
	m := playground(t, w, h)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	for _, e := range entries {
		m.recorder.Add(e)
	}
	return clickID(t, m, nav(secAPILogs))
}

func request(method, path string, status int) apilog.Entry {
	return apilog.Entry{Method: method, URL: "http://localhost:8080" + path, Status: status,
		ReqHeaders: http.Header{"Authorization": {"Bearer ***redacted***"}}, ReqBody: []byte(`{"q":"` + path + `"}`)}
}

func keyed(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	for _, k := range keys {
		nm, _ := m.Update(keyMsg(k))
		m = nm.(Model)
	}
	return m
}

func TestAPILogCopiesTheRequestAsCurl(t *testing.T) {
	m := logged(t, 150, 42, request("POST", "/stores/1/check", 200))
	assert.Contains(t, seen(m), "Copy as curl")
	text, what := m.copyText()
	assert.Contains(t, text, "curl -X POST 'http://localhost:8080/stores/1/check'")
	assert.Contains(t, text, `-H "Authorization: Bearer $TOKEN"`)
	assert.Equal(t, "the request as curl", what)
	m = keyed(t, m, "y")
	assert.Equal(t, "copied the request as curl", m.status)

	e := request("POST", "/stores/1/write", 200)
	e.ReqCut = true
	m = keyed(t, logged(t, 150, 42, e), "y")
	assert.Equal(t, "Can't copy: the request body is too long to keep whole", m.status)
}

func TestAPILogFiltersByPathMethodAndStatus(t *testing.T) {
	m := logged(t, 150, 42,
		request("POST", "/stores/1/check", 200),
		request("POST", "/stores/1/write", 400),
		request("GET", "/stores", 200))
	m = keyed(t, m, "/", "c", "h", "e", "c", "k")
	view := seen(m)
	assert.Contains(t, view, "Filter: check")
	assert.Contains(t, view, "/stores/1/check")
	assert.NotContains(t, view, "/stores/1/write")
	assert.Contains(t, view, "1 of 3")

	// Keys are letters while typing, and esc brings the rows back.
	m = keyed(t, m, "q", "9")
	assert.Contains(t, seen(m), "No request matches")
	m = keyed(t, m, "esc")
	assert.Contains(t, seen(m), "/stores/1/write")

	m = keyed(t, m, "/", "p", "o", "s", "t", "space", "4", "0", "0", "enter")
	assert.False(t, m.apiLogFiltering)
	e, ok := m.selectedAPILogEntry()
	require.True(t, ok)
	assert.Equal(t, 400, e.Status)
	m = keyed(t, m, "esc")
	assert.Empty(t, m.apiLogFilter)
}

func TestAPILogListsARequestInFlightAndKeepsTheReadOne(t *testing.T) {
	m := logged(t, 150, 42, request("GET", "/stores", 200), request("GET", "/stores/1", 200))
	m = keyed(t, m, "down") // reading the older one
	e := request("POST", "/stores/1/check", 0)
	e.ID = m.recorder.Start(e)
	nm, _ := m.Update(apiLogMsg{})
	m = nm.(Model)
	view := seen(m)
	assert.Contains(t, view, "waiting")
	got, _ := m.selectedAPILogEntry()
	assert.Equal(t, "http://localhost:8080/stores", got.URL)

	m = keyed(t, m, "up", "up")
	assert.Contains(t, seen(m), "waiting for the answer")
	assert.Contains(t, seen(m), "No answer yet.")

	e.Status = 200
	m.recorder.Add(e)
	nm, _ = m.Update(apiLogMsg{})
	m = nm.(Model)
	assert.NotContains(t, seen(m), "waiting")
}

func TestAPILogShowsAStoppedAndAFailedRequest(t *testing.T) {
	stopped := request("GET", "/stores/1", 0)
	stopped.Err, stopped.Stopped = "context canceled", true
	m := logged(t, 150, 42, stopped)
	view := seen(m)
	assert.Contains(t, view, "stopped")
	assert.NotContains(t, view, "ERR")
	assert.NotContains(t, view, "context canceled")

	failed := request("POST", "/stores/1/check", 0)
	failed.Err = "EOF"
	m = logged(t, 150, 42, failed)
	assert.Contains(t, seen(m), "transport error: EOF")
	m = keyed(t, m, "tab")
	assert.Contains(t, seen(m), "Authorization: Bearer")
	m = keyed(t, m, "tab")
	assert.Contains(t, seen(m), `"q"`)
}

func TestAPILogDetailsCloseAndTabsAreSegments(t *testing.T) {
	m := logged(t, 150, 42, request("GET", "/stores", 200))
	require.True(t, m.panelShown())
	m = clickID(t, m, "do:close-panel")
	assert.False(t, m.panelShown())
	assert.NotContains(t, seen(m), "Resp body")
	m = keyed(t, m, "enter")
	assert.True(t, m.panelShown())

	for _, w := range []int{40, 60, 100, 150, 200} {
		names, tab, rows := apiLogTabLayout(w - 4)
		for _, row := range rows {
			width := 0
			for _, i := range row {
				width += lipgloss.Width(tab(names[i], false))
			}
			assert.LessOrEqual(t, width, max(w-4, 15), "at %d", w)
		}
	}
	assert.Contains(t, ansi.Strip(apiLogTabStrip(1, 80)), "  Req Body  ")
}

func TestAKeyOpensTheRequestOfAnAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"allowed":true}`))
	}))
	defer srv.Close()
	m := playground(t, 150, 42)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	cl, err := openfga.NewClient(srv.URL,
		openfga.WithBaseTransport(apilog.Transport(http.DefaultTransport, m.recorder, srv.URL, nil)))
	require.NoError(t, err)
	m.client, m.reqCtx = cl, context.Background()
	m.storeID, m.modelID = "01ARZ3NDEKTSV4RRFFQ69G5FAV", ""
	m = clickID(t, m, nav(secQuery))

	send := m.sendQuery("check", [3]string{"user:anne", "viewer", "doc:1"}, nil, queryCtx{})
	m.qform.SetValues([]string{"user:anne", "viewer", "doc:1"})
	nm, _ := m.Update(send())
	m = nm.(Model)
	require.True(t, m.resultShown(), errors.Join(m.result.err))
	m.recorder.Add(request("GET", "/stores/1/changes", 200)) // newer than the answer's
	assert.Contains(t, seen(m), "ctrl+o request")

	m = keyed(t, m, "ctrl+o")
	assert.Equal(t, secAPILogs, m.section)
	e, ok := m.selectedAPILogEntry()
	require.True(t, ok)
	assert.Contains(t, e.URL, "/check")
	assert.Contains(t, seen(m), "user:anne")

	// A request the log has since dropped is named as that.
	m.recorder.Clear()
	m = clickID(t, m, nav(secQuery))
	m = keyed(t, m, "ctrl+o")
	assert.Equal(t, secQuery, m.section)
	assert.Equal(t, "that request is no longer in the log", m.status)
	assert.Equal(t, toast.Warn, m.toasts.Levels()[len(m.toasts.Levels())-1])
}
