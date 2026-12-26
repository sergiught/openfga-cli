package playground

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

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
