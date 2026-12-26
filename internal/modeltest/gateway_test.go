package modeltest

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	parser "github.com/openfga/language/pkg/go/transformer"
)

func gatewayServer(t *testing.T) (endpoint, storeID string) {
	t.Helper()
	ctx := context.Background()
	eng, err := NewEmbeddedEngine(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	model := parser.MustTransformDSLToProto("model\n  schema 1.1\ntype user\ntype doc\n  relations\n    define viewer: [user]")
	storeID, _, err = SetupStore(ctx, eng, "shop", model, []*openfgav1.TupleKey{})
	if err != nil {
		t.Fatal(err)
	}
	endpoint, stop, err := ServeHTTP(ctx, eng)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	return endpoint, storeID
}

func call(t *testing.T, req *http.Request) (int, string) {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestServeHTTPAnswersACallersMistakeAsARealServerDoes(t *testing.T) {
	endpoint, store := gatewayServer(t)
	req, _ := http.NewRequest(http.MethodPost, endpoint+"/stores/"+store+"/write",
		strings.NewReader(`{"writes":{"tuple_keys":[{"user":"user:anne","relation":"viewer","object":"person:1"}]}}`))
	code, body := call(t, req)
	if code != http.StatusBadRequest || !strings.Contains(body, `"code":"type_not_found"`) && !strings.Contains(body, `"code":"validation_error"`) {
		t.Fatalf("code = %d, body = %s; want 400 with OpenFGA's code", code, body)
	}
}
