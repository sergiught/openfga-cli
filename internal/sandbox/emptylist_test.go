package sandbox

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/modeltest"
)

// The connection test takes a list without "stores" for another kind of server,
// which holds only while OpenFGA sends the key for a server with none.
func TestAnEmptyServerStillSendsItsListOfStores(t *testing.T) {
	ds, err := OpenDatastore(filepath.Join(t.TempDir(), "empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	eng, err := modeltest.NewEmbeddedEngineOn(ds, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	url, stop, err := modeltest.ServeHTTP(context.Background(), eng)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	resp, err := http.Get(url + "/stores")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"stores":[]`) {
		t.Fatalf("answer = %s", body)
	}
}
