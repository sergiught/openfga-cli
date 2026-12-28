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

func TestServeHTTPRefusesAWebPage(t *testing.T) {
	endpoint, _ := gatewayServer(t)
	port := endpoint[strings.LastIndex(endpoint, ":")+1:]
	for _, c := range []struct {
		host, origin string
		want         int
	}{
		{"", "", http.StatusOK},
		{"127.0.0.1:" + port, "", http.StatusOK},
		{"localhost:1", "", http.StatusOK},
		{"localhost", "", http.StatusOK},
		{"[::1]:" + port, "", http.StatusOK},
		{"[::1]", "", http.StatusOK},
		{"evil.example", "", http.StatusForbidden},
		{"127.0.0.1.evil.example:" + port, "", http.StatusForbidden},
		{"", "https://evil.example", http.StatusForbidden},
		{"", "null", http.StatusForbidden},
		{"", endpoint, http.StatusForbidden},
	} {
		req, _ := http.NewRequest(http.MethodGet, endpoint+"/stores", nil)
		req.Host = c.host
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		if code, body := call(t, req); code != c.want {
			t.Errorf("Host %q Origin %q: code = %d, want %d (%s)", c.host, c.origin, code, c.want, body)
		}
	}
}

func TestServeHTTPAnswersWithARealServersStatusAndHealth(t *testing.T) {
	endpoint, store := gatewayServer(t)
	for _, c := range []struct {
		method, path, body string
		want               int
		has                string
	}{
		{http.MethodGet, "/healthz", "", http.StatusOK, `"SERVING"`},
		{http.MethodPost, "/stores", `{"name":"other"}`, http.StatusCreated, `"id"`},
		{
			http.MethodPost, "/stores/" + store + "/authorization-models",
			`{"schema_version":"1.1","type_definitions":[{"type":"user"}]}`, http.StatusCreated, `"authorization_model_id"`,
		},
		{http.MethodDelete, "/stores/" + store, "", http.StatusNoContent, ""},
	} {
		req, _ := http.NewRequest(c.method, endpoint+c.path, strings.NewReader(c.body))
		if code, body := call(t, req); code != c.want || !strings.Contains(body, c.has) {
			t.Errorf("%s %s: code = %d, body = %s; want %d", c.method, c.path, code, body, c.want)
		}
	}
}
