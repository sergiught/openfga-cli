package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/config"
)

const retryStore = "01ARZ3NDEKTSV4RRFFQ69G5FAV"

// scriptServer answers the nth request with steps[n-1], and every later one with
// 200. "cut" reads the request and closes the connection.
func scriptServer(t *testing.T, steps ...string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var arrived atomic.Int32
	srv := httptest.NewServer(scriptHandler(&arrived, steps...))
	t.Cleanup(srv.Close)
	return srv, &arrived
}

func scriptHandler(arrived *atomic.Int32, steps ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n := int(arrived.Add(1))
		_, _ = io.Copy(io.Discard, r.Body)
		step := ""
		if n <= len(steps) {
			step = steps[n-1]
		}
		switch step {
		case "cut":
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
		case "429":
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
		case "502":
			w.WriteHeader(http.StatusBadGateway)
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}
}

func post(t *testing.T, ctx context.Context, rt http.RoundTripper, url string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := rt.RoundTrip(req)
	if resp != nil {
		t.Cleanup(func() { _ = resp.Body.Close() })
	}
	return resp, err
}

// A write whose answer is lost goes out once, also over a kept-alive connection,
// where net/http resends what it takes to be replayable.
func TestAWriteCutAfterItWasReadGoesOutOnce(t *testing.T) {
	var writes, conns atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/write") {
			scriptHandler(&writes, "cut", "cut", "cut").ServeHTTP(w, r)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			conns.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()

	c, err := New(config.Resolved{APIURL: srv.URL, StoreID: retryStore})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Stores.Get(context.Background(), retryStore); err != nil {
		t.Fatal(err)
	}
	err = c.Tuples.Write(context.Background(), &openfga.WriteRequest{
		Writes: &openfga.WriteRequestTuples{TupleKeys: []openfga.TupleKey{{User: "user:a", Relation: "reader", Object: "doc:1"}}},
	})
	if !errors.Is(err, io.EOF) {
		t.Errorf("error = %v, want the EOF", err)
	}
	if n := writes.Load(); n != 1 {
		t.Errorf("writes received = %d, want 1", n)
	}
	if n := conns.Load(); n != 1 {
		t.Errorf("connections = %d, want 1: the write was not on a reused one", n)
	}
}

func TestRetryBudget(t *testing.T) {
	for _, c := range []struct {
		name    string
		path    string
		steps   []string
		arrived int32
		status  int // 0 for an error
	}{
		{"cut check is sent again", "/check", []string{"cut"}, 2, 200},
		{"cut check under a path prefix", "/check", []string{"cut"}, 2, 200},
		{"cut write is not", "/write", []string{"cut"}, 1, 0},
		{"429 on a write", "/write", []string{"429"}, 2, 200},
		{"502, cut and 429 share it", "/check", []string{"502", "cut", "429"}, 3, 429},
		{"429 then cut write", "/write", []string{"429", "cut"}, 2, 0},
		{"always cut", "/check", []string{"cut", "cut", "cut", "cut"}, 3, 0},
		{"always 429", "/write", []string{"429", "429", "429", "429"}, 3, 429},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, arrived := scriptServer(t, c.steps...)
			rt := &retryTransport{base: &http.Transport{}, wait: noWait}
			url := srv.URL + "/stores/s" + c.path
			if strings.Contains(c.name, "prefix") {
				url = srv.URL + "/fga/stores/s" + c.path
			}
			resp, err := post(t, context.Background(), rt, url)
			status := 0
			if err == nil {
				status = resp.StatusCode
			}
			if status != c.status {
				t.Errorf("status = %d (%v), want %d", status, err, c.status)
			}
			if n := arrived.Load(); n != c.arrived {
				t.Errorf("requests = %d, want %d", n, c.arrived)
			}
		})
	}
}

func TestRetryAfterOn429IsTheWait(t *testing.T) {
	for header, want := range map[string]time.Duration{"7": 7 * time.Second, "3600": 30 * time.Second} {
		var arrived atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if arrived.Add(1) == 1 {
				w.Header().Set("Retry-After", header)
				w.WriteHeader(http.StatusTooManyRequests)
			}
		}))
		var waited time.Duration
		rt := &retryTransport{base: &http.Transport{}, wait: func(_ context.Context, d time.Duration) error {
			waited = d
			return nil
		}}
		if _, err := post(t, context.Background(), rt, srv.URL+"/stores/s/write"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		if waited != want || arrived.Load() != 2 {
			t.Errorf("Retry-After %s: waited %v over %d requests, want %v over 2", header, waited, arrived.Load(), want)
		}
	}
}

func TestARefusedDialIsSentAgain(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()

	var arrived atomic.Int32
	srv := httptest.NewUnstartedServer(scriptHandler(&arrived))
	defer srv.Close()
	rt := &retryTransport{base: &http.Transport{}, wait: func(context.Context, time.Duration) error {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return err
		}
		_ = srv.Listener.Close()
		srv.Listener = l
		srv.Start()
		return nil
	}}
	resp, err := post(t, context.Background(), rt, "http://"+addr+"/stores/s/write")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || arrived.Load() != 1 {
		t.Errorf("status = %d, writes = %d, want 200 and 1", resp.StatusCode, arrived.Load())
	}
}

func TestCancelEndsTheRetryWait(t *testing.T) {
	for _, step := range []string{"429", "502", "cut"} {
		t.Run(step, func(t *testing.T) {
			srv, arrived := scriptServer(t, step, step, step)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			rt := &retryTransport{base: &http.Transport{}, wait: func(ctx context.Context, d time.Duration) error {
				cancel()
				return defaultWait(ctx, d)
			}}
			start := time.Now()
			_, err := post(t, ctx, rt, srv.URL+"/stores/s/check")
			if !errors.Is(err, context.Canceled) || arrived.Load() != 1 {
				t.Errorf("error = %v after %d requests, want canceled after 1", err, arrived.Load())
			}
			if d := time.Since(start); d > 500*time.Millisecond {
				t.Errorf("took %v", d)
			}
		})
	}
}

// tokenAnswer is an issuer's answer with a token that is good for lifetime.
func tokenAnswer(w http.ResponseWriter, token string, lifetime int) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(w, `{"access_token":%q,"token_type":"Bearer","expires_in":%d}`, token, lifetime)
}

// A call that is sent again asks for its token again: the one it had may have
// expired during the wait.
func TestARetryRefreshesAnExpiredToken(t *testing.T) {
	for _, method := range []string{config.AuthClientCredentials, config.AuthPrivateKeyJWT} {
		t.Run(method, func(t *testing.T) {
			t.Parallel() // each waits out a real Retry-After
			var tokens atomic.Int32
			issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				// oauth2 takes a token for expired 10 seconds early.
				tokenAnswer(w, fmt.Sprintf("t%d", tokens.Add(1)), 11)
			}))
			defer issuer.Close()
			var sent []string
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sent = append(sent, r.Header.Get("Authorization"))
				if len(sent) == 1 {
					w.Header().Set("Retry-After", "2")
					w.WriteHeader(http.StatusTooManyRequests)
					return
				}
				_, _ = io.WriteString(w, `{}`)
			}))
			defer api.Close()
			cl, err := New(config.Resolved{APIURL: api.URL, Auth: config.Auth{Method: method, TokenURL: issuer.URL, ClientID: "id", ClientSecret: "s", PrivateKey: genTestRSAKeyPEM(t), SigningMethod: "RS256"}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := cl.Stores.Get(context.Background(), retryStore); err != nil {
				t.Fatal(err)
			}
			if want := []string{"Bearer t1", "Bearer t2"}; !slices.Equal(sent, want) {
				t.Errorf("sent %q, want %q", sent, want)
			}
		})
	}
}

// What went wrong with the token request decides whether the call is made
// again. Each time, a new assertion is signed: one may be good for one use.
func TestACallWhoseTokenRequestFailed(t *testing.T) {
	pem := genTestRSAKeyPEM(t)
	for _, c := range []struct {
		name   string
		refuse error // what the first two token requests fail with, unsent
		step   string
		write  bool
		tokens int32
		ok     bool
	}{
		{name: "refused twice", refuse: &net.OpError{Op: "dial", Err: errors.New("connection refused")}, write: true, tokens: 1, ok: true},
		{name: "read, cut", step: "cut", tokens: 2, ok: true},
		{name: "write, cut", step: "cut", write: true, tokens: 1},
		{name: "429", step: "429", tokens: 1},
		{name: "502", step: "502", tokens: 1},
		{name: "unknown certificate", refuse: errors.New("x509: certificate signed by unknown authority")},
	} {
		t.Run(c.name, func(t *testing.T) {
			var tokens atomic.Int32
			assertions := map[string]bool{}
			issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil || r.PostForm.Get("client_assertion") == "" {
					t.Errorf("the token request arrived without its body: %v", err)
				}
				assertions[r.PostForm.Get("client_assertion")] = true
				if c.step != "" && tokens.Load() == 0 {
					scriptHandler(&tokens, c.step).ServeHTTP(w, r)
					return
				}
				tokens.Add(1)
				tokenAnswer(w, "a", 60)
			}))
			defer issuer.Close()
			api, _ := scriptServer(t)

			tries := 0
			base := roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == strings.TrimPrefix(issuer.URL, "http://") {
					if tries++; tries <= 2 && c.refuse != nil {
						return nil, c.refuse
					}
				}
				return http.DefaultTransport.RoundTrip(r)
			})
			auth, err := authOption(config.Auth{Method: config.AuthPrivateKeyJWT, TokenURL: issuer.URL, ClientID: "id", PrivateKey: pem, SigningMethod: "RS256"})
			if err != nil {
				t.Fatal(err)
			}
			inner, err := openfga.NewClient(api.URL, auth, openfga.WithoutRetry(), openfga.WithBaseTransport(base))
			if err != nil {
				t.Fatal(err)
			}
			path := "/check"
			if c.write {
				path = "/write"
			}
			_, err = post(t, context.Background(), &retryTransport{base: inner.Transport(), wait: noWait}, api.URL+"/stores/s"+path)
			if (err == nil) != c.ok {
				t.Errorf("error = %v, want success %v", err, c.ok)
			}
			if n := tokens.Load(); n != c.tokens || len(assertions) != int(n) {
				t.Errorf("token requests received = %d with %d assertions, want %d of each", n, len(assertions), c.tokens)
			}
			if c.refuse != nil && !c.ok && tries != 1 {
				t.Errorf("token requests made = %d, want 1", tries)
			}
		})
	}
}

// A dial that fails leaves the body unread and an early answer may cut it short,
// so the log cannot tell a retry by what was sent.
func TestTheLogNumbersEveryAttempt(t *testing.T) {
	calls := 0
	base := roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		switch calls {
		case 1:
			return nil, &net.OpError{Op: "dial", Err: errors.New("connection refused")}
		case 2:
			_, _ = io.CopyN(io.Discard, r.Body, 1)
			return &http.Response{StatusCode: http.StatusTooManyRequests, Body: http.NoBody}, nil
		}
		_, _ = io.Copy(io.Discard, r.Body)
		return &http.Response{StatusCode: http.StatusBadRequest, Body: http.NoBody}, nil
	})
	rec := apilog.NewRecorder(8)
	rt := &retryTransport{wait: noWait, base: apilog.Transport(base, rec, "https://api.example", nil)}
	for range 2 { // the second time, the call is a new one
		resp, err := post(t, context.Background(), rt, "https://api.example/stores/s/write")
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close() // which is when the log takes the answer
	}
	var got []int
	for _, e := range rec.Snapshot() {
		got = append(got, e.Attempt)
	}
	if want := []int{1, 2, 3, 1}; !slices.Equal(got, want) {
		t.Errorf("attempts = %v, want %v", got, want)
	}
}

// --timeout is how long the user waits for a server that hangs, not a third of
// it, also when it hangs in the middle of an answer that would be asked again.
func TestATimedOutRequestIsSentOnce(t *testing.T) {
	for _, status := range []int{0, http.StatusInternalServerError, http.StatusBadGateway, http.StatusTooManyRequests} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			var arrived atomic.Int32
			hang := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				arrived.Add(1)
				if status != 0 {
					w.WriteHeader(status)
					_, _ = io.WriteString(w, `{"code":`)
					w.(http.Flusher).Flush()
				}
				<-hang
			}))
			defer srv.Close()
			defer close(hang)
			rt := &retryTransport{wait: noWait, base: baseTransport(50 * time.Millisecond)}
			if _, err := post(t, context.Background(), rt, srv.URL+"/stores/s/check"); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("error = %v, want the timeout", err)
			}
			if n := arrived.Load(); n != 1 {
				t.Errorf("requests = %d, want 1", n)
			}
		})
	}
}
