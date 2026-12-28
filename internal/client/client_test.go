package client

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/config"
)

// TestPlaintextCredentialWarning covers AUTH-2: a warning is emitted only when
// credentials would travel over cleartext http to a non-loopback host.
func TestPlaintextCredentialWarning(t *testing.T) {
	tests := []struct {
		name    string
		apiURL  string
		auth    config.Auth
		wantMsg bool
	}{
		{"http non-loopback with token", "http://api.example.com:8080", config.Auth{Method: config.AuthAPIToken, Token: "secret"}, true},
		{"http non-loopback client secret", "http://192.168.1.10:8080", config.Auth{Method: config.AuthClientCredentials, ClientSecret: "s"}, true},
		{"https non-loopback with token", "https://api.example.com", config.Auth{Method: config.AuthAPIToken, Token: "secret"}, false},
		{"http localhost", "http://localhost:8080", config.Auth{Method: config.AuthAPIToken, Token: "secret"}, false},
		{"http 127.0.0.1", "http://127.0.0.1:8080", config.Auth{Method: config.AuthAPIToken, Token: "secret"}, false},
		{"http ipv6 loopback", "http://[::1]:8080", config.Auth{Method: config.AuthAPIToken, Token: "secret"}, false},
		{"http non-loopback no auth", "http://api.example.com", config.Auth{Method: config.AuthNone}, false},
		{"http non-loopback empty method", "http://api.example.com", config.Auth{}, false},
		// AUTH-8: api_token with no token sends no credential, so no warning.
		{"http non-loopback empty token", "http://api.example.com", config.Auth{Method: config.AuthAPIToken}, false},
		// AUTH-7: the client secret / signed assertion travels to the token
		// endpoint, so a cleartext token_url must warn even when the API is https.
		{"https api, http token_url client secret", "https://api.example.com", config.Auth{Method: config.AuthClientCredentials, ClientSecret: "s", TokenURL: "http://issuer.example.com/oauth/token"}, true},
		{"https api, http token_url private key", "https://api.example.com", config.Auth{Method: config.AuthPrivateKeyJWT, KeyFile: "/k.pem", TokenURL: "http://issuer.example.com/oauth/token"}, true},
		{"https api, http token_url keyring private key", "https://api.example.com", config.Auth{Method: config.AuthPrivateKeyJWT, PrivateKey: "PEM", TokenURL: "http://issuer.example.com/oauth/token"}, true},
		{"https api and https token_url", "https://api.example.com", config.Auth{Method: config.AuthClientCredentials, ClientSecret: "s", TokenURL: "https://issuer.example.com/oauth/token"}, false},
		{"http api, https token_url still warns on bearer", "http://api.example.com", config.Auth{Method: config.AuthClientCredentials, ClientSecret: "s", TokenURL: "https://issuer.example.com/oauth/token"}, true},
		{"client credentials no secret", "https://api.example.com", config.Auth{Method: config.AuthClientCredentials, TokenURL: "http://issuer.example.com/oauth/token"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := plaintextCredentialWarning(tc.apiURL, tc.auth)
			if tc.wantMsg && got == "" {
				t.Fatalf("expected a warning, got none")
			}
			if !tc.wantMsg && got != "" {
				t.Fatalf("expected no warning, got %q", got)
			}
		})
	}
}

// TestLoadSigningKeyMethodMismatch covers AUTH-5: a key/method mismatch yields an
// actionable error instead of an opaque parse failure.
func TestLoadSigningKeyMethodMismatch(t *testing.T) {
	block := genTestRSAKeyPEM(t)

	// RSA key parsed as an EC method must fail with the actionable message.
	if _, _, err := parseSigningKey([]byte(block), "ES256"); err == nil {
		t.Fatal("expected mismatch error, got nil")
	} else if !strings.Contains(err.Error(), `does not match signing_method "ES256"`) {
		t.Fatalf("error missing actionable context: %v", err)
	}

	// RSA key with a matching method must succeed.
	if _, _, err := parseSigningKey([]byte(block), "RS256"); err != nil {
		t.Fatalf("expected RSA/RS256 to succeed, got %v", err)
	}
}

// genTestRSAKeyPEM generates a 2048-bit RSA key and returns it PEM-encoded
// (PKCS1) as a string, for use as a signing key in tests.
func genTestRSAKeyPEM(t *testing.T) string {
	t.Helper()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	der := x509.MarshalPKCS1PrivateKey(rsaKey)
	block := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: der})
	return string(block)
}

// TestPrivateKeyFromInlinePEM covers loading the private_key_jwt signing key
// from the resolved config's inline PrivateKey (keyring-sourced), not a file.
func TestPrivateKeyFromInlinePEM(t *testing.T) {
	pemStr := genTestRSAKeyPEM(t)
	a := config.Auth{Method: config.AuthPrivateKeyJWT, TokenURL: "http://idp/token", ClientID: "id", PrivateKey: pemStr, SigningMethod: "RS256"}
	if _, err := authOption(a); err != nil {
		t.Fatalf("inline PEM should load: %v", err)
	}
}

// TestPrivateKeyPrefersInlineOverFile covers that PrivateKey wins over KeyFile
// when both are set, so a stale/missing key_file doesn't break a profile once
// migrated to the keyring.
func TestPrivateKeyPrefersInlineOverFile(t *testing.T) {
	pemStr := genTestRSAKeyPEM(t)
	// key_file points at a non-existent path; PrivateKey must be used instead.
	a := config.Auth{Method: config.AuthPrivateKeyJWT, TokenURL: "http://idp/token", ClientID: "id", PrivateKey: pemStr, KeyFile: "/does/not/exist", SigningMethod: "RS256"}
	if _, err := authOption(a); err != nil {
		t.Fatalf("inline PEM should take precedence over key_file: %v", err)
	}
}

// TestPrivateKeyRequiresKeyOrFile covers the error path when neither the
// inline private_key nor a key_file is configured.
func TestPrivateKeyRequiresKeyOrFile(t *testing.T) {
	a := config.Auth{Method: config.AuthPrivateKeyJWT, TokenURL: "http://idp/token", ClientID: "id"}
	if _, err := authOption(a); err == nil {
		t.Fatal("private_key_jwt with neither private_key nor key_file should error")
	}
}

func TestWithCaptureRecordsThroughTransport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"stores":[]}`))
	}))
	defer srv.Close()

	rec := apilog.NewRecorder(8)
	c, err := New(config.Resolved{APIURL: srv.URL}, WithCapture(rec))
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range c.Stores.All(context.Background(), nil) { // drive one request
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(rec.Snapshot()) == 0 {
		t.Fatal("expected WithCapture to record at least one request")
	}
}

// A --header value is a gateway credential, so it must reach the server but
// never appear in a capture — which is what --debug traces and the TUI's API
// Logs pane render.
func TestCaptureRedactsConfiguredHeaderValues(t *testing.T) {
	const secret = "gateway-secret-value"
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = r.Header.Get("Cf-Access-Client-Secret")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"stores":[]}`))
	}))
	defer srv.Close()

	rec := apilog.NewRecorder(8)
	c, err := New(
		config.Resolved{APIURL: srv.URL, Headers: []string{"Cf-Access-Client-Secret: " + secret}},
		WithCapture(rec),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range c.Stores.All(context.Background(), nil) { // drive one request
		if err != nil {
			t.Fatal(err)
		}
	}

	if sent != secret {
		t.Fatalf("server saw header %q, want the configured value to be sent", sent)
	}
	entries := rec.Snapshot()
	if len(entries) == 0 {
		t.Fatal("expected a captured request")
	}
	for _, e := range entries {
		if got := e.ReqHeaders.Get("Cf-Access-Client-Secret"); strings.Contains(got, secret) {
			t.Errorf("captured header = %q, want the credential redacted", got)
		}
	}
}

func TestWithTimeoutBoundsResponseBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte(`{"stores":[]}`))
	}))
	defer srv.Close()

	c, err := New(config.Resolved{APIURL: srv.URL}, WithTimeout(20*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range c.Stores.All(context.Background(), nil) {
		if err == nil || !strings.Contains(err.Error(), "context deadline exceeded") {
			t.Fatalf("request error = %v, want timeout", err)
		}
		return
	}
	t.Fatal("expected request to time out")
}

func TestAPITokenRedirectIsRejectedBeforeCredentialForwarding(t *testing.T) {
	var destinationCalls atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		destinationCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer destination.Close()

	var sourceSawToken atomic.Bool
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sourceSawToken.Store(r.Header.Get("Authorization") == "Bearer secret")
		http.Redirect(w, r, destination.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer source.Close()

	c, err := New(config.Resolved{
		APIURL: source.URL,
		Auth:   config.Auth{Method: config.AuthAPIToken, Token: "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	requestErr := firstStoresError(c)
	if requestErr == nil || !strings.Contains(requestErr.Error(), "redirects are disabled") {
		t.Fatalf("request error = %v, want actionable redirect rejection", requestErr)
	}
	if !sourceSawToken.Load() {
		t.Fatal("test did not exercise an authenticated API request")
	}
	if destinationCalls.Load() != 0 {
		t.Fatal("API token was forwarded to the redirect destination")
	}
}

// The message names where the redirect leads, without a password on the way.
func TestRefusedRedirectHidesSecrets(t *testing.T) {
	for location, want := range map[string]string{
		"https://svc:SEC@h/x": "https://xxxxx@h/x",
		"/x?token=SEC":        "https://api.example/x?******",
		"https://u:12/SEC@h":  "an address that cannot be read",
		"https://h/?next=https%3A%2F%2Fsvc%3ASEC%40idp/x": "https://h/?******",
	} {
		rt := &rejectRedirectTransport{base: roundTripperFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": []string{location}}}, nil
		})}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://api.example/stores", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rt.RoundTrip(req); err == nil || !strings.Contains(err.Error(), " to "+want+": ") {
			t.Errorf("Location %q: %v", location, err)
		}
	}
}

func TestHTTPSDowngradeRedirectIsRejected(t *testing.T) {
	rt := &rejectRedirectTransport{base: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusTemporaryRedirect,
			Header:     http.Header{"Location": []string{"http://api.example/stores"}},
		}, nil
	})}
	req, err := http.NewRequest(http.MethodGet, "https://api.example/stores", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.RoundTrip(req); err == nil || !strings.Contains(err.Error(), "redirects are disabled") {
		t.Fatalf("downgrade redirect error = %v", err)
	}
}

func TestOAuthTokenRedirectIsRejectedBeforeCredentialForwarding(t *testing.T) {
	var destinationCalls atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		destinationCalls.Add(1)
		_, _ = w.Write([]byte(`{"access_token":"forwarded","token_type":"Bearer"}`))
	}))
	defer destination.Close()

	var sourceSawCredentials atomic.Bool
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		_ = r.ParseForm()
		if (ok && user == "client" && pass == "secret") ||
			(r.Form.Get("client_id") == "client" && r.Form.Get("client_secret") == "secret") {
			sourceSawCredentials.Store(true)
		}
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"stores":[]}`))
	}))
	defer api.Close()

	c, err := New(config.Resolved{
		APIURL: api.URL,
		Auth: config.Auth{
			Method:       config.AuthClientCredentials,
			ClientID:     "client",
			ClientSecret: "secret",
			TokenURL:     source.URL,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	requestErr := firstStoresError(c)
	if requestErr == nil || !strings.Contains(requestErr.Error(), "redirects are disabled") {
		t.Fatalf("request error = %v, want actionable token redirect rejection", requestErr)
	}
	if !sourceSawCredentials.Load() {
		t.Fatal("test did not exercise an authenticated OAuth token fetch")
	}
	if destinationCalls.Load() != 0 {
		t.Fatal("OAuth credentials were forwarded to the redirect destination")
	}
}

func firstStoresError(c *openfga.Client) error {
	for _, err := range c.Stores.All(context.Background(), nil) {
		if err != nil {
			return err
		}
	}
	return nil
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// noWait is a wait function for tests: it never sleeps, so retry tests run instantly.
func noWait(context.Context, time.Duration) error { return nil }

// idempotentRetryServer counts requests to path and returns firstStatus on the
// first n calls, then 200 with an empty JSON object.
func idempotentRetryServer(t *testing.T, failStatus int, failCount int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if int(n) <= failCount {
			w.WriteHeader(failStatus)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	return srv, &attempts
}

// TestIdempotentRetryTransport_GETRetriedOn502 covers CLI-76 (a): a GET
// (always idempotent) is retried past a 502.
func TestIdempotentRetryTransport_GETRetriedOn502(t *testing.T) {
	srv, attempts := idempotentRetryServer(t, http.StatusBadGateway, 1)
	defer srv.Close()

	rt := &retryTransport{base: http.DefaultTransport, wait: noWait}
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/stores", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip error = %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := attempts.Load(); got != 2 {
		t.Fatalf("attempts = %d, want 2", got)
	}
}

// TestIdempotentRetryTransport_WriteNotRetriedOn502 covers CLI-76 (b): a POST
// /write is not idempotent, so a 502 must not be retried — the single 502
// response surfaces as-is.
func TestIdempotentRetryTransport_WriteNotRetriedOn502(t *testing.T) {
	srv, attempts := idempotentRetryServer(t, http.StatusBadGateway, 10)
	defer srv.Close()

	rt := &retryTransport{base: http.DefaultTransport, wait: noWait}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/stores/01ABC/write", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip error = %v", err)
	}
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (unretried)", resp.StatusCode)
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("attempts = %d, want 1 (no retry on /write)", got)
	}
}

// TestIdempotentRetryTransport_CheckRetriedOn502 covers CLI-76 (d): /check is
// a POST but read-semantics, so a 502 is retried.
func TestIdempotentRetryTransport_CheckRetriedOn502(t *testing.T) {
	srv, attempts := idempotentRetryServer(t, http.StatusBadGateway, 1)
	defer srv.Close()

	rt := &retryTransport{base: http.DefaultTransport, wait: noWait}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/stores/01ABC/check", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip error = %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := attempts.Load(); got != 2 {
		t.Fatalf("attempts = %d, want 2", got)
	}
}

// TestNewRetriesWriteOn429ButNotOn502 covers CLI-76 end-to-end through New():
// 429 retries stay in effect for every RPC (via the SDK's own retry
// transport), but a 502 on POST /write is not retried.
func TestNewRetriesWriteOn429ButNotOn502(t *testing.T) {
	t.Run("429 is retried", func(t *testing.T) {
		srv, attempts := idempotentRetryServer(t, http.StatusTooManyRequests, 1)
		defer srv.Close()

		c, err := New(config.Resolved{APIURL: srv.URL, StoreID: "01ARZ3NDEKTSV4RRFFQ69G5FAV"})
		if err != nil {
			t.Fatal(err)
		}
		err = c.Tuples.Write(context.Background(), &openfga.WriteRequest{
			Writes: &openfga.WriteRequestTuples{TupleKeys: []openfga.TupleKey{
				{User: "user:a", Relation: "reader", Object: "doc:1"},
			}},
		})
		if err != nil {
			t.Fatalf("write error = %v, want retried success", err)
		}
		if got := attempts.Load(); got != 2 {
			t.Fatalf("attempts = %d, want 2 (429 retried)", got)
		}
	})

	t.Run("502 is not retried", func(t *testing.T) {
		srv, attempts := idempotentRetryServer(t, http.StatusBadGateway, 10)
		defer srv.Close()

		c, err := New(config.Resolved{APIURL: srv.URL, StoreID: "01ARZ3NDEKTSV4RRFFQ69G5FAV"})
		if err != nil {
			t.Fatal(err)
		}
		err = c.Tuples.Write(context.Background(), &openfga.WriteRequest{
			Writes: &openfga.WriteRequestTuples{TupleKeys: []openfga.TupleKey{
				{User: "user:a", Relation: "reader", Object: "doc:1"},
			}},
		})
		if err == nil {
			t.Fatal("expected write to surface the 502 error, got nil")
		}
		if got := attempts.Load(); got != 1 {
			t.Fatalf("attempts = %d, want 1 (no retry on /write)", got)
		}
	})
}

// TestNewRetriesCheckOn502 covers CLI-76 end-to-end: /check is POST but
// read-semantics, so a 502 is retried through the full client.
func TestNewRetriesCheckOn502(t *testing.T) {
	srv, attempts := idempotentRetryServer(t, http.StatusBadGateway, 1)
	defer srv.Close()

	c, err := New(config.Resolved{APIURL: srv.URL, StoreID: "01ARZ3NDEKTSV4RRFFQ69G5FAV"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Relationships.Check(context.Background(), &openfga.CheckRequest{
		TupleKey: openfga.CheckRequestTupleKey{User: "user:a", Relation: "reader", Object: "doc:1"},
	})
	if err != nil {
		t.Fatalf("check error = %v, want retried success", err)
	}
	if got := attempts.Load(); got != 2 {
		t.Fatalf("attempts = %d, want 2 (502 retried on /check)", got)
	}
}

// TestIsIdempotentRPCExcludesTokenEndpoints is a regression test for CLI-76
// fix round 1: retryTransport also sees OAuth token-fetch traffic
// (the SDK wires WithBaseTransport's value as the base for its out-of-band
// token client too), so isIdempotentRPC must never misclassify a token
// endpoint as a retryable OpenFGA RPC — including a token URL that happens to
// collide with one of the read-semantics suffixes (e.g. ".../v1/read").
func TestIsIdempotentRPCExcludesTokenEndpoints(t *testing.T) {
	tests := []struct {
		name   string
		method string
		url    string
		want   bool
	}{
		{"oauth token endpoint", http.MethodPost, "https://issuer.example/oauth/token", false},
		{"token endpoint colliding with /read suffix", http.MethodPost, "https://issuer.example/v1/read", false},
		{"token endpoint colliding with /check suffix", http.MethodPost, "https://issuer.example/api/check", false},
		// Regression guards: real OpenFGA RPCs under /stores/ must still match.
		{"check RPC under /stores/", http.MethodPost, "https://api.example/stores/01ABC/check", true},
		{"read RPC under /stores/", http.MethodPost, "https://api.example/stores/01ABC/read", true},
		{"write RPC under /stores/ still excluded", http.MethodPost, "https://api.example/stores/01ABC/write", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(tc.method, tc.url, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := isIdempotentRPC(req); got != tc.want {
				t.Fatalf("isIdempotentRPC(%s %s) = %v, want %v", tc.method, tc.url, got, tc.want)
			}
		})
	}
}

// TestDefaultJitterStaysWithinEqualJitterBounds covers CLI-76 fix round 1
// (minor finding 2): backoff jitter must land in the documented [d/2, d)
// range so parallel idempotent retries (e.g. a BatchCheckAll fan-out hitting
// a shared 5xx) spread out instead of retrying in lockstep, without ever
// exceeding or collapsing the base backoff.
func TestDefaultJitterStaysWithinEqualJitterBounds(t *testing.T) {
	d := 4 * time.Second
	half := d / 2
	saw := map[time.Duration]bool{}
	for i := 0; i < 200; i++ {
		got := defaultJitter(d)
		if got < half || got >= d {
			t.Fatalf("defaultJitter(%v) = %v, want in [%v, %v)", d, got, half, d)
		}
		saw[got] = true
	}
	if len(saw) < 2 {
		t.Fatalf("defaultJitter(%v) returned the same value %d/200 times; expected randomization", d, 200)
	}
}

// TestIdempotentRetryTransportAppliesJitterToBackoff covers CLI-76 fix round
// 1 (minor finding 2): RoundTrip must run each backoff duration through the
// configured jitter function before waiting on it, rather than waiting on
// the raw exponential backoff directly.
func TestIdempotentRetryTransportAppliesJitterToBackoff(t *testing.T) {
	srv, _ := idempotentRetryServer(t, http.StatusBadGateway, 1)
	defer srv.Close()

	const fixedJittered = 7 * time.Millisecond
	var gotWait time.Duration
	rt := &retryTransport{
		base: http.DefaultTransport,
		wait: func(_ context.Context, d time.Duration) error {
			gotWait = d
			return nil
		},
		jitter: func(time.Duration) time.Duration { return fixedJittered },
	}
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/stores", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.RoundTrip(req); err != nil {
		t.Fatalf("RoundTrip error = %v", err)
	}
	if gotWait != fixedJittered {
		t.Fatalf("wait received %v, want the jittered value %v", gotWait, fixedJittered)
	}
}

func TestMeterCountsRequestsToTheAPIHostOnly(t *testing.T) {
	var status atomic.Int64
	status.Store(http.StatusOK)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(status.Load()))
	}))
	defer api.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer other.Close()

	m := &Meter{}
	apiURL, _ := url.Parse(api.URL)
	tr := &meterTransport{base: http.DefaultTransport, meter: m, host: apiURL.Host}
	do := func(target string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, target, nil)
		resp, err := tr.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}

	do(api.URL)
	if m.Requests() != 1 || m.RateLimited() != 0 {
		t.Fatalf("after a 200: %d requests, %d limited", m.Requests(), m.RateLimited())
	}
	status.Store(http.StatusTooManyRequests)
	do(api.URL)
	if m.Requests() != 2 || m.RateLimited() != 1 {
		t.Fatalf("after a 429: %d requests, %d limited", m.Requests(), m.RateLimited())
	}
	do(other.URL)
	if m.Requests() != 2 || m.RateLimited() != 1 {
		t.Fatalf("another host was counted: %d requests, %d limited", m.Requests(), m.RateLimited())
	}

	api.Close()
	req, _ := http.NewRequest(http.MethodGet, api.URL, nil)
	if _, err := tr.RoundTrip(req); err == nil {
		t.Fatal("want a transport error")
	}
	if m.Requests() != 3 || m.RateLimited() != 1 {
		t.Fatalf("after an error: %d requests, %d limited", m.Requests(), m.RateLimited())
	}
}

func TestWithMeterCountsClientRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"stores":[]}`))
	}))
	defer srv.Close()

	m := &Meter{}
	c, err := New(config.Resolved{APIURL: srv.URL}, WithMeter(m))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.Stores.List(context.Background(), nil)
	if m.Requests() != 1 {
		t.Fatalf("requests = %d, want 1", m.Requests())
	}
}

// The meter sits below the retry layers, so a request they resend is counted
// each time it is sent.
func TestMeterCountsARequestResentByTheRetryLayerTwice(t *testing.T) {
	srv, attempts := idempotentRetryServer(t, http.StatusBadGateway, 1)
	defer srv.Close()

	m := &Meter{}
	u, _ := url.Parse(srv.URL)
	rt := &retryTransport{base: &meterTransport{base: http.DefaultTransport, meter: m, host: u.Host}, wait: noWait}
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/stores", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip error = %v", err)
	}
	_ = resp.Body.Close()
	if attempts.Load() != 2 || m.Requests() != 2 {
		t.Fatalf("attempts = %d, metered = %d, want 2 and 2", attempts.Load(), m.Requests())
	}
}

// A missing condition value and a store without a model are answered with a 500
// that no retry can change.
func TestNoRetryForAnAnswerThatCannotChange(t *testing.T) {
	const marker = `{"code":"internal_error","message":"tuple 'document:1#viewer@user:anne' is missing context parameters '[current_time]'"}`
	for _, c := range []struct {
		name     string
		status   int
		body     string
		attempts int32
	}{
		{"missing context", http.StatusInternalServerError, marker, 1},
		{"no model", http.StatusInternalServerError, `{"code":2020,"message":"No authorization models found for store '01MAKZ0000000000000000000A'"}`, 1},
		{"another 500", http.StatusInternalServerError, `{"message":"it broke"}`, retryMaxAttempts},
		{"another status", http.StatusBadGateway, marker, retryMaxAttempts},
		{"longer than the peek", http.StatusInternalServerError, strings.Repeat("x", retryPeekLimit) + marker, retryMaxAttempts},
		// What was peeked is put back in front of the rest.
		{"final answer longer than the peek", http.StatusInternalServerError, marker + strings.Repeat("x", retryPeekLimit), 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			var attempts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				attempts.Add(1)
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, c.body)
			}))
			defer srv.Close()

			rt := &retryTransport{base: http.DefaultTransport, wait: noWait}
			req, err := http.NewRequest(http.MethodPost, srv.URL+"/stores/s/check", strings.NewReader(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			resp, err := rt.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			got, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if n := attempts.Load(); n != c.attempts {
				t.Errorf("requests = %d, want %d", n, c.attempts)
			}
			if string(got) != c.body {
				t.Errorf("body is %d bytes, want %d", len(got), len(c.body))
			}
		})
	}
}

func TestLocalHost(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": true, "LOCALHOST": true, "127.0.0.1": true, "127.9.9.9": true, "::1": true,
		"": false, "localhost.example.com": false, "10.0.0.1": false, "api.example.com": false,
	} {
		if got := LocalHost(host); got != want {
			t.Errorf("LocalHost(%q) = %v, want %v", host, got, want)
		}
	}
}
