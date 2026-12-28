// Package client constructs a configured go-openfga client from resolved config.
package client

import (
	"bytes"
	"context"
	"crypto"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/readlimit"
)

// DefaultRequestTimeout bounds each HTTP exchange, including reading its body.
const DefaultRequestTimeout = 30 * time.Second

// baseTransport returns the network-level transport placed beneath the SDK's
// auth/retry chain. It clones the standard transport (keeping proxy, dial, and
// TLS defaults) and adds a response-header timeout.
func baseTransport(timeout time.Duration) http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = timeout
	base := http.RoundTripper(&rejectRedirectTransport{base: t})
	if timeout <= 0 {
		return base
	}
	return &timeoutTransport{base: base, timeout: timeout}
}

// Option configures optional client behavior layered on top of the resolved
// config (e.g. request capture for the TUI).
type Option func(*options)

type options struct {
	capture apilog.Sink
	timeout time.Duration
	meter   *Meter
}

// Meter counts the HTTP requests a client sends to the API and how many of
// them were answered 429. The zero value is ready to use.
type Meter struct {
	requests, rateLimited atomic.Int64
}

// Requests is how many requests have been sent.
func (m *Meter) Requests() int { return int(m.requests.Load()) }

// RateLimited is how many requests were answered HTTP 429.
func (m *Meter) RateLimited() int { return int(m.rateLimited.Load()) }

// WithMeter counts every request sent to the API URL's host into m.
func WithMeter(m *Meter) Option {
	return func(o *options) { o.meter = m }
}

// meterTransport counts sends to one host. It reads nothing but the status code.
type meterTransport struct {
	base  http.RoundTripper
	meter *Meter
	host  string
}

func (t *meterTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// The same base transport carries OAuth token requests, which are not store requests.
	if req.URL.Host != t.host {
		return t.base.RoundTrip(req)
	}

	t.meter.requests.Add(1)

	resp, err := t.base.RoundTrip(req)
	if err == nil && resp.StatusCode == http.StatusTooManyRequests {
		t.meter.rateLimited.Add(1)
	}

	return resp, err
}

// WithCapture records every HTTP request/response into rec by wrapping the base
// transport. The playground passes a Recorder to back its API Logs view; the
// CLI passes a TraceWriter under --debug to stream the exchange to stderr.
func WithCapture(rec apilog.Sink) Option {
	return func(o *options) { o.capture = rec }
}

// WithTimeout sets the maximum duration of each HTTP exchange. Zero disables
// the deadline for callers that intentionally use a long-lived endpoint.
func WithTimeout(timeout time.Duration) Option {
	return func(o *options) { o.timeout = timeout }
}

type timeoutTransport struct {
	base    http.RoundTripper
	timeout time.Duration
}

type rejectRedirectTransport struct {
	base http.RoundTripper
}

func (t *rejectRedirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	location := resp.Header.Get("Location")
	if resp.StatusCode >= 300 && resp.StatusCode < 400 && location != "" {
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
		destination := "an address that cannot be read"
		if u, err := req.URL.Parse(location); err == nil && !apilog.UnreadableUserinfo(u.String()) {
			destination = apilog.RedactURL(u)
		}
		return nil, fmt.Errorf("refusing HTTP redirect from %s to %s: redirects are disabled to prevent credential forwarding; configure the final API or OAuth token URL",
			apilog.RedactURL(req.URL), destination)
	}
	return resp, nil
}

func (t *timeoutTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(req.Context(), t.timeout)
	resp, err := t.base.RoundTrip(req.Clone(ctx))
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.Body == nil {
		cancel()
		return resp, nil
	}
	resp.Body = &cancelReadCloser{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

type cancelReadCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (r *cancelReadCloser) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if err != nil {
		r.cancel()
	}
	return n, err
}

func (r *cancelReadCloser) Close() error {
	r.cancel()
	return r.ReadCloser.Close()
}

// idempotentRetryMaxAttempts, idempotentRetryMinWait, and idempotentRetryMaxWait
// mirror the SDK's own retry defaults (see go-openfga's defaultRetryConfig),
// so 5xx retries on safe RPCs behave the same as the 429 retries the SDK
// already performs on every request.
const (
	idempotentRetryMaxAttempts = 3
	idempotentRetryMinWait     = time.Second
	idempotentRetryMaxWait     = 30 * time.Second
)

// idempotentRetryStatus is the set of 5xx statuses retried by
// idempotentRetryTransport, mirroring the finding's original RetryableStatus
// list minus 429 (429 is retried for every request by the SDK's own retry
// transport regardless of idempotency, since rate-limiting is always safe to
// retry).
var idempotentRetryStatus = map[int]bool{
	http.StatusInternalServerError: true,
	http.StatusBadGateway:          true,
	http.StatusServiceUnavailable:  true,
	http.StatusGatewayTimeout:      true,
}

// idempotentRetryTransport retries 5xx responses, but only for requests whose
// RPC is safe to repeat.
//
// The SDK's own WithRetry(RetryConfig{RetryableStatus: ...}) applies its
// status list to every request uniformly — it has no notion of which RPC is
// being called, so it cannot tell POST /write from POST /check. Retrying a
// 5xx on /write is dangerous: if a proxy or the connection fails *after* the
// server already committed the write, the retry replays the same write and
// fails with "already exists", turning a successful write into a reported
// failure while under-counting what was actually committed (CLI-76). So this
// client does not opt in to the SDK's global 5xx retry at all (see New,
// below); instead this transport retries 5xx only for requests it can prove
// are idempotent or read-only by RPC path:
//
//   - all GET/HEAD requests
//   - POST requests to the read-semantics RPCs OpenFGA models as POST:
//     /check, /expand, /list-objects, /list-users, /batch-check, /read
//
// Everything else (POST /write, POST /stores, DELETE /stores/{id}, PUT
// .../assertions, POST /authorization-models, ...) gets a single attempt for
// a 5xx and lets the error surface. 429 and transient network failures are
// retried unconditionally for every request by the SDK's own retry
// transport, which wraps this one — this transport only ever sees and acts
// on 5xx status codes.
//
// This transport also sees OAuth token-fetch traffic: the SDK wires
// WithBaseTransport's value as the base for its out-of-band token client too
// (openfga.go's buildTransport: "tokenClient := &http.Client{Transport: base,
// ...}"), bypassing the auth/header layers but not this one. That is safe
// only because isIdempotentRPC requires the /stores/ prefix before matching
// any suffix — a token endpoint's path is never rooted there, so token
// fetches always take the non-retry fast path with no body buffering. If the
// suffix list here is ever broadened, re-verify it can't collide with a
// plausible token URL path (see TestIsIdempotentRPCExcludesTokenEndpoints).
type idempotentRetryTransport struct {
	base http.RoundTripper
	// wait is injectable for tests; nil uses the real timer/select wait.
	wait func(ctx context.Context, d time.Duration) error
	// jitter randomizes a backoff duration; nil uses defaultJitter. Injectable
	// for tests so wiring can be asserted without relying on real randomness.
	jitter func(d time.Duration) time.Duration
}

func (t *idempotentRetryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !isIdempotentRPC(req) {
		return t.base.RoundTrip(req)
	}

	waitFn := t.wait
	if waitFn == nil {
		waitFn = defaultWait
	}
	jitterFn := t.jitter
	if jitterFn == nil {
		jitterFn = defaultJitter
	}
	getBody, err := replayableBody(req)
	if err != nil {
		return nil, err
	}

	var resp *http.Response
	for attempt := 0; attempt < idempotentRetryMaxAttempts; attempt++ {
		r2 := req.Clone(req.Context())
		if getBody != nil {
			body, berr := getBody()
			if berr != nil {
				return nil, berr
			}
			r2.Body = body
		}
		resp, err = t.base.RoundTrip(r2)
		if err != nil {
			// Transport-level errors (connection resets, timeouts, ...) are
			// left to the SDK's own retry transport, which retries them for
			// every request regardless of idempotency.
			return resp, err
		}
		lastAttempt := attempt == idempotentRetryMaxAttempts-1
		if lastAttempt || !idempotentRetryStatus[resp.StatusCode] {
			return resp, nil
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if werr := waitFn(req.Context(), jitterFn(idempotentRetryBackoff(attempt))); werr != nil {
			return nil, werr
		}
	}
	return resp, nil
}

// isIdempotentRPC reports whether req is safe to retry on a 5xx: any GET/HEAD,
// or a POST to one of the read-semantics RPCs OpenFGA models as POST. This
// transport also sees OAuth token-fetch requests (see the type's doc
// comment), which are POSTs to an entirely different host/path — the
// /stores/ prefix check below exists specifically to keep a token endpoint
// whose path happens to end in a colliding suffix (e.g. .../v1/read) from
// being misclassified as a retryable OpenFGA RPC.
func isIdempotentRPC(req *http.Request) bool {
	switch req.Method {
	case http.MethodGet, http.MethodHead:
		return true
	case http.MethodPost:
		if !strings.HasPrefix(req.URL.Path, "/stores/") {
			return false
		}
		for _, suffix := range []string{"/check", "/expand", "/list-objects", "/list-users", "/batch-check", "/read"} {
			if strings.HasSuffix(req.URL.Path, suffix) {
				return true
			}
		}
	}
	return false
}

// idempotentRetryBackoff returns exponential backoff for the given attempt
// (0-indexed), capped at idempotentRetryMaxWait.
func idempotentRetryBackoff(attempt int) time.Duration {
	d := idempotentRetryMinWait << attempt
	if d > idempotentRetryMaxWait {
		d = idempotentRetryMaxWait
	}
	return d
}

// defaultJitter applies equal jitter to a backoff duration, returning a value
// in [d/2, d). Fan-outs that issue several parallel idempotent requests
// (e.g. BatchCheckAll) would otherwise all back off on the identical fixed
// schedule and retry a shared 5xx in lockstep; jitter spreads them out.
func defaultJitter(d time.Duration) time.Duration {
	if d <= 1 {
		return d
	}
	half := d / 2
	//nolint:gosec // G404: backoff jitter is not security-sensitive; a weak RNG is fine.
	return half + time.Duration(rand.Int63n(int64(d-half)))
}

// defaultWait blocks for d or until ctx is cancelled, returning ctx.Err() in
// the latter case.
func defaultWait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	select {
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// replayableBody returns a function that reconstructs req's body for each
// retry attempt, or nil when there is nothing to replay. It prefers the
// stdlib's GetBody (no extra copy) and falls back to buffering the body once.
// The original req.Body is closed.
func replayableBody(req *http.Request) (func() (io.ReadCloser, error), error) {
	if req.Body == nil || req.Body == http.NoBody {
		return req.GetBody, nil
	}
	if req.GetBody != nil {
		_ = req.Body.Close()
		return req.GetBody, nil
	}
	bodyBytes, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return nil, err
	}
	return func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(bodyBytes)), nil
	}, nil
}

// New builds an *openfga.Client from a resolved configuration. The store and
// authorization-model IDs are registered as client defaults so per-call
// overrides remain optional.
// storeIDRE matches a Crockford base32 ULID, mirroring the SDK's own check so
// the CLI can decide whether an ID is usable before handing it over (the SDK
// rejects a bad one by failing client construction, which is too blunt for
// commands that never touch a store).
var storeIDRE = regexp.MustCompile(`^[0-7][0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{25}$`)

// ValidStoreID reports whether id is a well-formed store ID.
func ValidStoreID(id string) bool { return storeIDRE.MatchString(id) }

// ValidateStoreID returns a usage error describing a malformed store ID, naming
// the configuration layer it came from so the user knows what to fix. source is
// config.Resolved's StoreIDSource.
func ValidateStoreID(id, source string) error {
	if ValidStoreID(id) {
		return nil
	}
	where := ""
	if source != "" {
		where = " (from " + source + ")"
	}
	return fmt.Errorf("store ID %q%s is not valid: it must be a ULID, like 01ARZ3NDEKTSV4RRFFQ69G5FAV", id, where)
}

func New(r config.Resolved, opts ...Option) (*openfga.Client, error) {
	if r.APIURL == "" {
		return nil, fmt.Errorf("no API URL configured: set one with --api-url, OPENFGA_API_URL, or `ofga profiles set`")
	}

	o := options{timeout: DefaultRequestTimeout}
	for _, fn := range opts {
		fn(&o)
	}

	// Parsed up front so the capture transport below knows which header values
	// to mask: they are gateway credentials, and a --debug trace or the TUI's
	// API log would otherwise print them verbatim.
	hdrs, err := ParseHeaders(r.Headers)
	if err != nil {
		return nil, err
	}

	base := baseTransport(o.timeout)
	if o.meter != nil {
		if u, err := url.Parse(r.APIURL); err == nil {
			base = &meterTransport{base: base, meter: o.meter, host: u.Host}
		}
	}
	if o.capture != nil {
		base = apilog.Transport(base, o.capture, r.APIURL, headerNames(hdrs))
	}
	// idempotentRetryTransport adds 5xx retries scoped to RPCs that are safe
	// to repeat (see its doc comment for the full rule and the CLI-76
	// rationale). It sits below the SDK's own retry/auth/header chain so its
	// retries are invisible to (and don't double up with) the SDK's 429
	// handling below.
	base = &idempotentRetryTransport{base: base}

	opts2 := []openfga.Option{
		openfga.WithUserAgent("ofga-cli"),
		openfga.WithDefaultConsistency(openfga.ConsistencyHigherConsistency),
		openfga.WithBaseTransport(base),
		// Deliberately NOT opting the SDK's own retry transport into 5xx via
		// RetryableStatus: that option applies to every request uniformly
		// (it can't distinguish POST /write from POST /check), so adding 5xx
		// there would retry non-idempotent writes. 429 stays covered by the
		// SDK's default RetryableStatus ({429}); 5xx retry for safe RPCs is
		// handled by idempotentRetryTransport above instead.
	}
	// Extra headers for gateways that authenticate OpenFGA themselves. The SDK
	// applies these only to API traffic — its OAuth token client is built on the
	// bare base transport — so a gateway credential is not also sent to the IdP.
	if len(hdrs) > 0 {
		opts2 = append(opts2, openfga.WithHeaders(hdrs))
	}

	// A malformed store ID is only a problem for commands that use the store.
	// Passing it here would fail client construction outright, so `ofga stores
	// list` — which takes no store — died on a stale OPENFGA_STORE_ID. Commands
	// that do need one call ValidateStoreID and report it properly.
	if ValidStoreID(r.StoreID) {
		opts2 = append(opts2, openfga.WithStoreID(r.StoreID))
	}
	if r.ModelID != "" {
		opts2 = append(opts2, openfga.WithAuthorizationModelID(r.ModelID))
	}
	if a := r.Auth; a.Method == config.AuthClientCredentials || a.Method == config.AuthPrivateKeyJWT {
		if err := checkAddress("token URL", a.TokenURL); err != nil {
			return nil, err
		}
	}
	authOpt, err := authOption(r.Auth)
	if err != nil {
		return nil, err
	}
	if authOpt != nil {
		opts2 = append(opts2, authOpt)
	}
	if err := checkAddress("API URL", r.APIURL); err != nil {
		return nil, err
	}
	if msg := plaintextCredentialWarning(r.APIURL, r.Auth); msg != "" {
		httpWarnOnce.Do(func() { fmt.Fprintln(os.Stderr, msg) })
	}

	c, err := openfga.NewClient(r.APIURL, opts2...)
	if err != nil {
		// The SDK's errors are already user-facing (e.g. `invalid store ID …`);
		// don't double-wrap them with an internal-sounding prefix.
		return nil, err
	}
	return c, nil
}

// checkAddress refuses an address that a request's error would quote with its
// secrets in it: one that doesn't start with http(s)://, by which such an error is
// known to hold an address, and one apilog.UnreadableUserinfo reports.
func checkAddress(what, raw string) error {
	// Not just any "://": the one in "idp/token?next=https://h" is in the query.
	scheme, _, ok := strings.Cut(raw, "://")
	if !ok || !strings.EqualFold(scheme, "https") && !strings.EqualFold(scheme, "http") {
		// The SDK's own words for it, "need an http(s) scheme and host", don't
		// say what to type.
		quoted := ""
		if !strings.Contains(raw, "@") {
			quoted = fmt.Sprintf(" %q", apilog.MaskURL(raw))
		}
		return fmt.Errorf("invalid %s%s. Start the address with https:// or http://", what, quoted)
	}
	if apilog.UnreadableUserinfo(raw) {
		return unreadableURL(what, raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		// Not left to the SDK: its error repeats the parser's reason whole.
		return fmt.Errorf("invalid %s: %s", what, apilog.ParseReason(err))
	}
	// The SDK's API errors have the address unquoted, where a space would end it.
	if strings.Contains(u.RawQuery, " ") {
		return fmt.Errorf("invalid %s: write a space in the query as %%20", what)
	}
	return nil
}

// unreadableURL is the error for an address apilog.UnreadableUserinfo reports.
// The address is not quoted. Where it can't be read even without the user and
// password, and no "@" follows the server, escaping them would not help, so the
// parser's reason is given, without what it quotes.
func unreadableURL(what, raw string) error {
	if scheme, rest, ok := strings.Cut(raw, "://"); ok {
		end := strings.IndexAny(rest, "/?#")
		if end < 0 {
			end = len(rest)
		}
		authority, tail := rest[:end], rest[end:]
		if !strings.Contains(tail, "@") {
			if _, err := url.Parse(scheme + "://" + authority[strings.LastIndex(authority, "@")+1:] + tail); err != nil {
				return fmt.Errorf("invalid %s: %s", what, apilog.ParseReason(err))
			}
		}
	}
	return errors.New("invalid " + what + ". " + escapeHint)
}

// escapeHint says how to write an address whose password got in the way of
// reading it.
const escapeHint = "Write /, ?, #, @ and spaces in a password as %2F, %3F, %23, %40 and %20"

// httpWarnOnce guards the plaintext-credentials warning so it prints at most
// once per process even if New is called repeatedly.
var httpWarnOnce sync.Once

// plaintextCredentialWarning returns a warning message when a credential would
// be sent over cleartext http to a non-loopback host, or "" when the connection
// is safe. It checks the API endpoint (which receives the bearer token) and, for
// OAuth methods, the token endpoint — which receives the far more sensitive,
// longer-lived client secret / signed assertion and is otherwise unchecked.
func plaintextCredentialWarning(apiURL string, a config.Auth) string {
	switch a.Method {
	case config.AuthAPIToken:
		// No credential is actually sent for an empty token, so don't warn.
		if a.Token == "" {
			return ""
		}
		if host := cleartextHost(apiURL); host != "" {
			return credentialWarning(host)
		}
	case config.AuthClientCredentials, config.AuthPrivateKeyJWT:
		hasCred := (a.Method == config.AuthClientCredentials && a.ClientSecret != "") ||
			(a.Method == config.AuthPrivateKeyJWT && (a.KeyFile != "" || a.PrivateKey != ""))
		if hasCred {
			if host := cleartextHost(a.TokenURL); host != "" {
				return credentialWarning(host + " (token endpoint)")
			}
		}
		if host := cleartextHost(apiURL); host != "" {
			return credentialWarning(host)
		}
	}
	return ""
}

// cleartextHost returns the host of rawurl when a credential sent to it would
// travel over plaintext http to a non-loopback address, or "" when the endpoint
// is safe (https, empty, or a loopback/localhost host).
func cleartextHost(rawurl string) string {
	u, err := url.Parse(rawurl)
	if err != nil || u.Scheme != "http" {
		return ""
	}
	host := u.Hostname()
	if host == "" || host == "localhost" {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return ""
	}
	return host
}

func credentialWarning(host string) string {
	return "warning: sending credentials over plaintext http to " + host + "; use https or a loopback address"
}

// authOption maps the profile's auth config to the matching client option, or
// nil when the profile is unauthenticated. It errors on an unknown method or an
// unreadable / unparsable signing key.
func authOption(a config.Auth) (openfga.Option, error) {
	if err := a.Validate(); err != nil {
		return nil, err
	}
	switch a.Method {
	case "", config.AuthNone:
		return nil, nil
	case config.AuthAPIToken:
		return openfga.WithAPIToken(a.Token), nil
	case config.AuthClientCredentials:
		return openfga.WithClientCredentials(openfga.ClientCredentialsConfig{
			TokenURL:     a.TokenURL,
			ClientID:     a.ClientID,
			ClientSecret: a.ClientSecret,
			Audience:     a.Audience,
			Scopes:       a.Scopes,
		}), nil
	case config.AuthPrivateKeyJWT:
		pem, err := signingKeyPEM(a)
		if err != nil {
			return nil, err
		}
		key, method, err := parseSigningKey(pem, a.SigningMethod)
		if err != nil {
			return nil, err
		}
		return openfga.WithPrivateKeyJWT(openfga.PrivateKeyJWTConfig{
			TokenURL:      a.TokenURL,
			ClientID:      a.ClientID,
			Audience:      a.Audience,
			APIAudience:   a.APIAudience,
			Scopes:        a.Scopes,
			SigningKey:    key,
			SigningMethod: method,
			KeyID:         a.KeyID,
		}), nil
	default:
		return nil, fmt.Errorf("unknown auth method %q (use none, api_token, client_credentials or private_key_jwt)", a.Method)
	}
}

// signingKeyPEM returns the PEM bytes for private_key_jwt: the inline key
// (resolved from the keyring by config) when present, otherwise key_file.
func signingKeyPEM(a config.Auth) ([]byte, error) {
	if a.PrivateKey != "" {
		return []byte(a.PrivateKey), nil
	}
	if a.KeyFile == "" {
		return nil, fmt.Errorf("private_key_jwt requires private_key or key_file")
	}
	pem, err := readlimit.File(a.KeyFile, readlimit.Secret, "private key")
	if err != nil {
		return nil, fmt.Errorf("read signing key %s: %w", a.KeyFile, err)
	}
	if warning := readlimit.SecretPermissionWarning(a.KeyFile, "signing key"); warning != "" {
		fmt.Fprintln(os.Stderr, warning)
	}
	return pem, nil
}

// parseSigningKey parses a PEM private key for the named JWT signing method
// (defaulting to RS256), returning the key and the resolved jwt.SigningMethod.
func parseSigningKey(pem []byte, methodName string) (crypto.PrivateKey, jwt.SigningMethod, error) {
	method := jwt.GetSigningMethod(methodName)
	if method == nil {
		if methodName != "" {
			return nil, nil, fmt.Errorf("unknown signing method %q (e.g. RS256, ES256, EdDSA)", methodName)
		}
		method = jwt.SigningMethodRS256
	}
	var key crypto.PrivateKey
	var err error
	switch method.(type) {
	case *jwt.SigningMethodRSA, *jwt.SigningMethodRSAPSS:
		key, err = jwt.ParseRSAPrivateKeyFromPEM(pem)
	case *jwt.SigningMethodECDSA:
		key, err = jwt.ParseECPrivateKeyFromPEM(pem)
	case *jwt.SigningMethodEd25519:
		key, err = jwt.ParseEdPrivateKeyFromPEM(pem)
	default:
		return nil, nil, fmt.Errorf("unsupported signing method %q", methodName)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("signing key does not match signing_method %q: %w; for a PEM RSA key use signing_method RS256 (or PS256), for EC use ES256, for Ed25519 use EdDSA", method.Alg(), err)
	}
	return key, method, nil
}
