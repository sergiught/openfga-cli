package playground

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestAWriteWhoseAnswerIsLostIsSentOnceAndSaidToMayHaveArrived(t *testing.T) {
	configtest.Isolate(t)
	var arrived atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = conn.Close()
		}
	}))
	defer srv.Close()

	cl, err := client.New(config.Resolved{APIURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	origin := mutationOrigin{storeID: "01ARZ3NDEKTSV4RRFFQ69G5FAV"}
	key := openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:budget"}
	msg := writeTupleCmd(t.Context(), cl, origin, key, false)().(tupleWrittenMsg)

	if n := arrived.Load(); n != 1 {
		t.Errorf("writes received = %d, want 1", n)
	}
	if said := (newTestModel().(Model)).writeError(msg.err, "other"); !strings.Contains(said, maybeArrived) {
		t.Errorf("said %q for %v", said, msg.err)
	}
}
