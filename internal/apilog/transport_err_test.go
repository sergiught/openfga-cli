package apilog

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

type failingRT struct{ err error }

func (f failingRT) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestTransportRedactsTheError(t *testing.T) {
	rec := NewRecorder(1)
	rt := Transport(failingRT{errors.New(`Post "https://i/t?client_secret=QSEC": refused`)}, rec, "https://api.example", nil)
	req, _ := http.NewRequest(http.MethodGet, "https://api.example/stores", nil)
	if _, err := rt.RoundTrip(req); err == nil { //nolint:bodyclose // there is no response
		t.Fatal("no error")
	}
	if got := rec.Snapshot(); len(got) != 1 || strings.Contains(got[0].Err, "QSEC") {
		t.Fatalf("entries = %+v", got)
	}
}
