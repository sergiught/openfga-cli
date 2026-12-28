package tui

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// streamCut is the error of a real HTTP/2 server that reads the request and
// then drops it.
func streamCut(t *testing.T) error {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		panic(http.ErrAbortHandler)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	res, err := srv.Client().Post(srv.URL, "application/json", strings.NewReader("{}"))
	if err == nil {
		_ = res.Body.Close()
		t.Fatal("the server answered")
	}
	return err
}

// The types of these are not exported, so only their text tells.
func TestACutAnswerOfAnyKindIsALostServer(t *testing.T) {
	for name, err := range map[string]error{
		"stream": streamCut(t),
		"goaway": &url.Error{Op: "Post", URL: writeURL, Err: errors.New(
			`http2: server sent GOAWAY and closed the connection; LastStreamID=1, ErrCode=NO_ERROR, debug=""`)},
		"connection": &url.Error{Op: "Post", URL: writeURL, Err: errors.New("connection error: PROTOCOL_ERROR")},
		"idle":       &url.Error{Op: "Post", URL: writeURL, Err: errors.New("http: server closed idle connection")},
		// A body that is cut has no url.Error around it.
		"answer body": errors.New("stream error: stream ID 1; INTERNAL_ERROR; received from peer"),
	} {
		t.Run(name, func(t *testing.T) {
			f, ok := serverFailure(err)
			if !ok || f.unsent || !strings.HasSuffix(f.cause, " was cut") {
				t.Fatalf("%v: ok = %v, %+v", err, ok, f)
			}
			useIcons(t, icons.ModeUnicode)
			h := failedApply(t, 2, 1, err)
			body := h.applyBody()
			if !strings.Contains(body, flat("Event 1 may or may not have been applied.")) ||
				strings.Contains(body, flat("No events applied")) || strings.Contains(body, flat("no events applied")) {
				t.Fatalf("the report:\n%s", h.view())
			}
		})
	}
}
