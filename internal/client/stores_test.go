package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	openfga "github.com/sergiught/go-openfga/openfga"
)

func TestAllStoresRefusesAnAnswerThatIsNotAListOfStores(t *testing.T) {
	for body, want := range map[string]error{
		`{"stores":[]}`:                nil,
		`{"stores":[{"id":"a"}]}`:      nil,
		`{}`:                           ErrNotOpenFGA,
		`{"status":"ok"}`:              ErrNotOpenFGA,
		`{"continuation_token":"abc"}`: ErrNotOpenFGA,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		cl, err := openfga.NewClient(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		var got error
		for _, err := range AllStores(context.Background(), cl) {
			got = err
		}
		srv.Close()
		if !errors.Is(got, want) {
			t.Errorf("%s: err = %v, want %v", body, got, want)
		}
	}
}
