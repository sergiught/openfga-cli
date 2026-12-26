package playground

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/apilog"
)

// An error that never reached the server, such as a refused token, has no
// request to open.
func TestNoRequestKeyWithoutARequest(t *testing.T) {
	m := playground(t, 150, 42)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	m = clickID(t, m, nav(secQuery))
	m.queryGen = 3
	nm, _ := m.Update(queryResultMsg{gen: 3, storeID: m.storeID, modelID: m.modelID, mode: "check", err: errors.New("token endpoint answered 401")})
	m = nm.(Model)
	assert.Contains(t, seen(m), "token endpoint answered 401")
	assert.NotContains(t, seen(m), "ctrl+o")
}

// A request that only leaves the filter is still in the log.
func TestAPILogRequestLeavingTheFilterIsNotEvicted(t *testing.T) {
	m := playground(t, 150, 42)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	for range apiLogHistory {
		m.recorder.Add(request("GET", "/stores", 200))
	}
	m = clickID(t, m, nav(secAPILogs))
	m = keyed(t, m, "/", "w", "a", "i", "t", "enter")
	first := request("POST", "/stores/1/check", 0)
	first.ID = m.recorder.Start(first)
	m.recorder.Start(request("POST", "/stores/1/write", 0))
	nm, _ := m.Update(apiLogMsg{})
	m = keyed(t, nm.(Model), "down")
	first.Status = 200
	m.recorder.Add(first)
	nm, _ = m.Update(apiLogMsg{})
	m = nm.(Model)
	assert.False(t, m.apiLogGone)
	assert.NotContains(t, seen(m), "has left the log")
}

// The list is worked out once for a log and a filter, not at every call.
func TestAPILogListIsWorkedOutOncePerChange(t *testing.T) {
	m := logged(t, 150, 42, request("GET", "/stores", 200), request("POST", "/stores/1/check", 200))
	m = keyed(t, m, "/", "s", "t", "o", "r", "e", "s", "enter")
	a := m.apiLogEntries()
	seen(m)
	b := m.apiLogEntries()
	require.Len(t, a, 2)
	assert.Same(t, &a[0], &b[0])

	m.recorder.Add(request("GET", "/stores/2", 200))
	assert.Len(t, m.apiLogEntries(), 3)
	m.setAPILogFilter("check")
	assert.Len(t, m.apiLogEntries(), 1)
	m.recorder.Start(request("POST", "/stores/1/check", 0))
	assert.Len(t, m.apiLogEntries(), 2)
}

func TestAPILogFilterTakesAPaste(t *testing.T) {
	m := logged(t, 150, 42, request("GET", "/stores", 200), request("POST", "/stores/1/check", 200))
	m = keyed(t, m, "/")
	nm, _ := m.Update(tea.PasteMsg{Content: "check\n"})
	m = nm.(Model)
	assert.Equal(t, "check", m.apiLogFilter)
	assert.Contains(t, seen(m), "1 of 2")

	nm, _ = m.Update(tea.PasteMsg{Content: " POST\r\n\t200"})
	assert.Equal(t, "check POST 200", nm.(Model).apiLogFilter)
}

// Clear forgets everything, the request still waiting too, and its answer does
// not bring it back.
func TestAPILogClearForgetsAWaitingRequest(t *testing.T) {
	m := logged(t, 150, 42)
	e := request("POST", "/stores/1/check", 0)
	e.ID = m.recorder.Start(e)
	nm, _ := m.Update(apiLogMsg{})
	m = keyed(t, nm.(Model), "x")
	assert.Contains(t, seen(m), "It forgets 1 request.")
	m = keyed(t, m, "y")
	assert.NotContains(t, seen(m), "/check")
	e.Status = 200
	m.recorder.Add(e)
	assert.Empty(t, m.apiLogEntries())
}

// The log masks secrets in the query and body, and the copy has the same holes.
func TestAPILogCopyNamesWhatWasMasked(t *testing.T) {
	e := request("POST", "/stores/1/write?token=******", 200)
	e.URL = "http://localhost:8080/stores/1/write?token=%2A%2A%2A%2A%2A%2A"
	e.ReqBody = []byte(`{"client_secret":"******"}`)
	m := keyed(t, logged(t, 150, 42, e), "y")
	assert.Equal(t, "copied the request as curl: put your own values for token, client_secret where it reads ******.", m.status)
	text, _ := m.copyText()
	assert.Contains(t, text, "?token=******'")
}

// A waiting request is not one of the finished ones the log keeps.
func TestAFullAPILogWithARequestWaitingIsStillTheLast200(t *testing.T) {
	m := playground(t, 150, 42)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	for range apiLogHistory {
		m.recorder.Add(request("GET", "/stores", 200))
	}
	m.recorder.Start(request("POST", "/stores/1/check", 0))
	m = clickID(t, m, nav(secAPILogs))
	assert.Contains(t, seen(m), "last 200 + 1 waiting")
	assert.NotContains(t, seen(m), "201")

	// Filtered, the total is counted the same way.
	m.setAPILogFilter("check")
	assert.Contains(t, seen(m), "1 of 200 + 1 waiting")
	assert.NotContains(t, seen(m), "201")
}

func TestAClickOnTheSelectedRequestKeepsItsDetails(t *testing.T) {
	m := logged(t, 150, 42, request("GET", "/stores", 200), request("POST", "/stores/1/check", 200))
	m = clickID(t, m, "do:log:1")
	require.True(t, m.panelShown())
	m = clickID(t, m, "do:log:1")
	assert.True(t, m.panelShown())
	m = keyed(t, m, "enter")
	assert.False(t, m.panelShown())
}
