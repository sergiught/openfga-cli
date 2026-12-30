package playground

import (
	"net/http"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/apilog"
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
