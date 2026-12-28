package client

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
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

// Token requests share the base transport: one attempt, and the request is
// handed on as it came, body unread.
func TestTokenRequestsAreLeftAlone(t *testing.T) {
	for name, answer := range map[string]func() (*http.Response, error){
		"429": func() (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusTooManyRequests, Body: http.NoBody}, nil
		},
		"EOF": func() (*http.Response, error) { return nil, io.EOF },
		"refused dial": func() (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Err: errors.New("connection refused")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, "https://issuer.example/oauth/token", io.NopCloser(strings.NewReader("grant_type=client_credentials")))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			body, calls := req.Body, 0
			rt := &retryTransport{wait: noWait, base: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r != req || r.Body != body {
					t.Error("the request was copied or its body buffered")
				}
				return answer()
			})}
			resp, _ := rt.RoundTrip(req)
			if resp != nil {
				_ = resp.Body.Close()
			}
			if calls != 1 {
				t.Errorf("attempts = %d, want 1", calls)
			}
		})
	}
}

// A token request is sent again only when nothing of it was sent: a signed
// client assertion may be good for one use.
func TestATokenRequestIsSentAgainOnlyAfterAFailedDial(t *testing.T) {
	pem := genTestRSAKeyPEM(t)
	for _, c := range []struct {
		name    string
		refused int // dials of the token endpoint that fail first
		step    string
		ok      bool
	}{
		{"refused twice", 2, "", true},
		{"cut", 0, "cut", false},
		{"429", 0, "429", false},
		{"502", 0, "502", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var tokens atomic.Int32
			issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if c.step != "" {
					scriptHandler(&tokens, c.step, c.step, c.step).ServeHTTP(w, r)
					return
				}
				tokens.Add(1)
				if err := r.ParseForm(); err != nil || r.PostForm.Get("client_assertion") == "" {
					t.Errorf("the token request arrived without its body: %v", err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"access_token":"a","token_type":"Bearer","expires_in":60}`)
			}))
			defer issuer.Close()
			api, _ := scriptServer(t)

			dials := 0
			base := roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == strings.TrimPrefix(issuer.URL, "http://") {
					if dials++; dials <= c.refused {
						return nil, &net.OpError{Op: "dial", Err: errors.New("connection refused")}
					}
				}
				return http.DefaultTransport.RoundTrip(r)
			})
			auth, err := authOption(config.Auth{Method: config.AuthPrivateKeyJWT, TokenURL: issuer.URL, ClientID: "id", PrivateKey: pem, SigningMethod: "RS256"})
			if err != nil {
				t.Fatal(err)
			}
			cl, err := openfga.NewClient(api.URL, auth, openfga.WithoutRetry(), openfga.WithBaseTransport(&retryTransport{base: base, wait: noWait}))
			if err != nil {
				t.Fatal(err)
			}
			_, err = cl.Stores.Get(context.Background(), retryStore)
			if (err == nil) != c.ok {
				t.Errorf("error = %v, want success %v", err, c.ok)
			}
			if n := tokens.Load(); n != 1 {
				t.Errorf("token requests received = %d, want 1", n)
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

// --timeout is how long the user waits for a server that hangs, not a third of it.
func TestATimedOutRequestIsSentOnce(t *testing.T) {
	var arrived atomic.Int32
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		arrived.Add(1)
		<-hang
	}))
	defer srv.Close()
	defer close(hang)
	rt := &retryTransport{wait: noWait, base: baseTransport(50 * time.Millisecond)}
	if _, err := post(t, context.Background(), rt, srv.URL+"/stores/s/check"); err == nil {
		t.Error("want an error")
	}
	if n := arrived.Load(); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
}
