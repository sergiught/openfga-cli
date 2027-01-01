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
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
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
// auth chain. It clones the standard transport (keeping proxy, dial, and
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
	noModel bool
}

// WithoutModel sends no authorization model ID, whatever is configured: a
// model belongs to one store, and the caller is talking to another.
func WithoutModel() Option { return func(o *options) { o.noModel = true } }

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

// The attempts and waits are the SDK's own retry defaults.
const (
	retryMaxAttempts = 3
	retryMinWait     = time.Second
	retryMaxWait     = 30 * time.Second
	// retryPeekLimit is how much of a 500 is read to see what it says.
	retryPeekLimit = 64 << 10
)

// idempotentRetryStatus is the 5xx statuses after which a read is sent again.
var idempotentRetryStatus = map[int]bool{
	http.StatusInternalServerError: true,
	http.StatusBadGateway:          true,
	http.StatusServiceUnavailable:  true,
	http.StatusGatewayTimeout:      true,
}

// retryTransport is the only retry layer: the SDK's is off, since it repeats a
// request after any network error, a write that may have committed included.
//
//   - 429: every API request, after Retry-After or a backoff.
//   - a failed dial: every API request, since nothing was sent.
//   - 5xx and other network errors: only what isIdempotentRPC names.
//
// It is around the SDK's auth layer, so each attempt gets a token that is still
// good. A token request that fails is a failed attempt at the API request.
type retryTransport struct {
	base http.RoundTripper
	// wait is injectable for tests; nil uses the real timer/select wait.
	wait func(ctx context.Context, d time.Duration) error
	// jitter randomizes a backoff duration; nil uses defaultJitter. Injectable
	// for tests so wiring can be asserted without relying on real randomness.
	jitter func(d time.Duration) time.Duration
}

// RoundTrip sends an API request up to retryMaxAttempts times in all, whatever
// the mix of failures.
func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	getBody, err := replayableBody(req)
	if err != nil {
		return nil, err
	}

	waitFn := t.wait
	if waitFn == nil {
		waitFn = defaultWait
	}
	jitterFn := t.jitter
	if jitterFn == nil {
		jitterFn = defaultJitter
	}

	var resp *http.Response
	for attempt := range retryMaxAttempts {
		r2 := req.Clone(apilog.WithAttempt(req.Context(), attempt+1))
		if getBody != nil {
			body, berr := getBody()
			if berr != nil {
				return nil, berr
			}
			r2.Body = body
		}
		resp, err = t.base.RoundTrip(r2)
		if attempt == retryMaxAttempts-1 {
			break
		}
		var d time.Duration
		switch {
		case err != nil:
			if !mayResend(req, err) {
				return resp, err
			}
			d = jitterFn(retryBackoff(attempt))
		case resp.StatusCode == http.StatusTooManyRequests:
			// The server refused the request, so a write is safe to repeat.
			if d = min(retryAfter(resp), retryMaxWait); d <= 0 {
				d = jitterFn(retryBackoff(attempt))
			}
		case idempotentRetryStatus[resp.StatusCode] && isIdempotentRPC(req) && !answerCannotChange(resp):
			d = jitterFn(retryBackoff(attempt))
		default:
			return resp, nil
		}
		if err == nil {
			// Drain and close the discarded response before retrying.
			_, derr := io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if outOfTime(derr) {
				return nil, derr
			}
		}
		if werr := waitFn(req.Context(), d); werr != nil {
			return nil, werr
		}
	}
	return resp, err
}

// mayResend reports whether a request that got no answer may be sent again. A
// dial that failed sent nothing. Anything later may have reached the server, so
// only a read goes out again.
func mayResend(req *http.Request, err error) bool {
	if outOfTime(err) {
		return false
	}
	// A token request's error is in one of these, which is a net.Error whatever
	// it holds, a certificate that is not trusted included.
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return true
	}
	var netErr net.Error
	return isIdempotentRPC(req) && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) || errors.As(err, &netErr))
}

// outOfTime reports a request that was canceled or used up its timeout, also in
// the middle of the answer. It never goes out again: the timeout is how long the
// user agreed to wait.
func outOfTime(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// retryAfter is the server's Retry-After, in seconds or as a date; 0 if it has
// none that is still ahead.
func retryAfter(resp *http.Response) time.Duration {
	v := resp.Header.Get("Retry-After")
	if secs, err := strconv.Atoi(v); err == nil {
		// Capped before the multiplication, which a huge value would overflow.
		return time.Duration(max(0, min(secs, int(retryMaxWait/time.Second)))) * time.Second
	}
	if at, err := http.ParseTime(v); err == nil {
		return max(0, time.Until(at))
	}
	return 0
}

// finalAnswers are what a 500 says when asking again gets the same answer: a
// condition was not given a value it needs, or the store has no model.
var finalAnswers = [][]byte{
	[]byte("missing context parameters"),
	[]byte("No authorization models found"),
}

// answerCannotChange reports a 500 that is not worth repeating. What is read to
// find out is put back for the caller, an error included.
func answerCannotChange(resp *http.Response) bool {
	if resp.StatusCode != http.StatusInternalServerError {
		return false
	}
	head, err := io.ReadAll(io.LimitReader(resp.Body, retryPeekLimit))
	rest := io.Reader(resp.Body)
	if err != nil {
		rest = failedReader{err}
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), rest), resp.Body}
	return slices.ContainsFunc(finalAnswers, func(said []byte) bool { return bytes.Contains(head, said) })
}

// failedReader repeats the error of a read, which a body need not do itself.
type failedReader struct{ err error }

func (r failedReader) Read([]byte) (int, error) { return 0, r.err }

// isIdempotentRPC reports whether req may be sent again when it may have
// reached the server: a GET or HEAD, or a POST that only reads.
func isIdempotentRPC(req *http.Request) bool {
	switch req.Method {
	case http.MethodGet, http.MethodHead:
		return true
	case http.MethodPost:
		for _, suffix := range []string{"/check", "/expand", "/list-objects", "/list-users", "/batch-check", "/read"} {
			if strings.HasSuffix(req.URL.Path, suffix) {
				return true
			}
		}
	}
	return false
}

// retryBackoff returns exponential backoff for the given attempt
// (0-indexed), capped at retryMaxWait.
func retryBackoff(attempt int) time.Duration {
	d := retryMinWait << attempt
	if d > retryMaxWait {
		d = retryMaxWait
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

	opts2 := []openfga.Option{
		openfga.WithUserAgent("ofga-cli"),
		openfga.WithDefaultConsistency(openfga.ConsistencyHigherConsistency),
		openfga.WithBaseTransport(base),
		// retryTransport does all the retrying.
		openfga.WithoutRetry(),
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
	if r.ModelID != "" && !o.noModel {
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
	// A full-screen program hears it for every client it builds, so switching to
	// such a profile says it again.
	if msg := plaintextCredentialWarning(r.APIURL, r.Auth); msg != "" && !hold(msg) {
		httpWarnOnce.Do(func() { _, _ = fmt.Fprintln(warnOut, msg) })
	}

	c, err := openfga.NewClient(r.APIURL, opts2...)
	if err != nil {
		// The SDK's errors are already user-facing (e.g. `invalid store ID …`);
		// don't double-wrap them with an internal-sounding prefix.
		return nil, err
	}
	// The same client again, with the retries around the transport it built.
	return openfga.NewClient(r.APIURL, append(opts2,
		openfga.WithHTTPClient(&http.Client{Transport: &retryTransport{base: c.Transport()}}))...)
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
	if host == "" || LocalHost(host) {
		return ""
	}
	return host
}

// LocalHost reports whether host, without a port or brackets, is this machine:
// localhost or a loopback address.
func LocalHost(host string) bool {
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback()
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
		Warn(warning)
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
