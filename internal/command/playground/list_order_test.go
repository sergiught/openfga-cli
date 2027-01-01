package playground

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The server makes its lists side by side, so their order is new on every run.
func TestAListAnswerStandsInOneOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"objects":["doc:b","doc:c","doc:a"],"users":[`+
			`{"object":{"type":"user","id":"bob"}},{"wildcard":{"type":"user"}},{"object":{"type":"user","id":"anne"}}]}`)
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	require.NoError(t, err)
	const store, model = "01ARZ3NDEKTSV4RRFFQ69G5FAV", "01ARZ3NDEKTSV4RRFFQ69G5FAW"

	users := listUsersCmd(context.Background(), cl, store, model, "doc:a", "viewer", "user", queryCtx{}, 1)().(queryResultMsg)
	require.NoError(t, users.err)
	assert.Equal(t, []string{"user:*", "user:anne", "user:bob"}, users.lines)

	objects := listObjectsCmd(context.Background(), cl, store, model, "doc", "viewer", "user:anne", queryCtx{}, 1)().(queryResultMsg)
	require.NoError(t, objects.err)
	assert.Equal(t, []string{"doc:a", "doc:b", "doc:c"}, objects.lines)
}
