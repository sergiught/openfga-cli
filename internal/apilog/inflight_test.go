package apilog

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func post(t *testing.T, ctx context.Context, url, body string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
	require.NoError(t, err)
	return req
}

func TestARequestInFlightIsListedUntilItIsAnswered(t *testing.T) {
	rec := NewRecorder(5)
	var waiting []Entry
	rt := Transport(rtFunc(func(r *http.Request) (*http.Response, error) {
		waiting = unanswered(rec)
		return newResp(200, "{}"), nil
	}), rec, "http://api.test", nil)

	resp, err := rt.RoundTrip(post(t, WithTag(context.Background(), 7), "http://api.test/stores/1/check", `{"a":1}`))
	require.NoError(t, err)
	require.Len(t, waiting, 1)
	assert.True(t, waiting[0].Pending)
	assert.Equal(t, `{"a":1}`, string(waiting[0].ReqBody))
	assert.Equal(t, 7, waiting[0].Tag)
	assert.Zero(t, rec.Len(), "not answered yet")

	_, _ = io.ReadAll(resp.Body)
	require.NoError(t, resp.Body.Close())
	assert.Empty(t, unanswered(rec))
	require.Len(t, rec.Snapshot(), 1)
	got := rec.Snapshot()[0]
	assert.False(t, got.Pending)
	assert.Equal(t, waiting[0].ID, got.ID)
}

func TestARequestThatEndedEarlyKeepsItsBody(t *testing.T) {
	rec := NewRecorder(5)
	// The body is never read, as when nothing listens.
	rt := Transport(rtFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	}), rec, "http://api.test", nil)
	_, err := rt.RoundTrip(post(t, context.Background(), "http://api.test/stores/1/check", `{"a":1}`))
	require.Error(t, err)
	assert.Equal(t, `{"a":1}`, string(rec.Snapshot()[0].ReqBody))
}

func TestARequestWeStoppedSaysSo(t *testing.T) {
	rec := NewRecorder(5)
	ctx, cancel := context.WithCancel(context.Background())
	rt := Transport(rtFunc(func(r *http.Request) (*http.Response, error) {
		cancel()
		return nil, r.Context().Err()
	}), rec, "http://api.test", nil)
	_, err := rt.RoundTrip(post(t, ctx, "http://api.test/stores", ""))
	require.Error(t, err)
	assert.True(t, rec.Snapshot()[0].Stopped)
}

func TestRetriesAreCountedPerMethodAndBody(t *testing.T) {
	rec := NewRecorder(5)
	rt := Transport(&stubRT{err: errors.New("EOF")}, rec, "http://api.test", nil)
	send := func(method, body string) int {
		req := post(t, context.Background(), "http://api.test/stores/1/write", body)
		req.Method = method
		_, _ = rt.RoundTrip(req)
		all := rec.Snapshot()
		return all[len(all)-1].Attempt
	}
	assert.Equal(t, 1, send("POST", "a"))
	assert.Equal(t, 2, send("POST", "a"))
	assert.Equal(t, 1, send("POST", "b"), "another body is another call")
	assert.Equal(t, 1, send("PUT", "b"), "another method is another call")
}

// The token request goes through the same transport, also while it waits.
func TestARequestToAnotherHostIsNeverListed(t *testing.T) {
	rec := NewRecorder(10)
	var waiting []Entry
	rt := Transport(rtFunc(func(*http.Request) (*http.Response, error) {
		waiting = unanswered(rec)
		return newResp(200, `{"access_token":"s3cret"}`), nil
	}), rec, "http://api.example", nil)
	resp, err := rt.RoundTrip(post(t, context.Background(), "http://issuer.example/oauth/token", "client_secret=s3cret"))
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Empty(t, waiting)
	assert.Empty(t, rec.All())
}

func TestClearForgetsARequestStillWaiting(t *testing.T) {
	rec := NewRecorder(10)
	old := Entry{Method: "GET"}
	old.ID = rec.Start(old)
	rec.Clear()
	assert.Empty(t, rec.All())
	rec.Add(old)
	assert.Empty(t, rec.All())
	rec.Add(Entry{ID: rec.Start(Entry{Method: "POST"}), Method: "POST"})
	assert.Len(t, rec.All(), 1)
}

// unanswered is the requests sent and not yet answered, oldest first.
func unanswered(r *Recorder) []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.waiting)
}
