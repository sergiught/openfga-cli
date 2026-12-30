package playground

import (
	"errors"
	"testing"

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

func TestAClickOnTheSelectedRequestKeepsItsDetails(t *testing.T) {
	m := logged(t, 150, 42, request("GET", "/stores", 200), request("POST", "/stores/1/check", 200))
	m = clickID(t, m, "do:log:1")
	require.True(t, m.panelShown())
	m = clickID(t, m, "do:log:1")
	assert.True(t, m.panelShown())
	m = keyed(t, m, "enter")
	assert.False(t, m.panelShown())
}
