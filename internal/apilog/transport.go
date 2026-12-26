package apilog

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// maxBodyBytes caps the size of each stored request/response body copy.
const maxBodyBytes = 64 << 10

// sensitiveBodyFields lists field/parameter names whose values must never be
// stored in a captured body, even for requests to the configured API host.
// This is defense-in-depth on top of the host check in RoundTrip: the primary
// control is that OAuth token-fetch traffic (a different host, normally the
// IdP) is never captured at all, but these names are redacted unconditionally
// in case a deployment ever fronts both the API and the token endpoint behind
// the same host (e.g. a gateway), or a future field carries a secret.
var sensitiveBodyFields = []string{
	"client_secret", "access_token", "refresh_token", "id_token",
	"client_assertion", "assertion", "private_key",
}

// redactJSONBody masks the value of any sensitive field in body when body
// looks like `"field": "value"` JSON (quoted string values only — the fields
// above are never numbers/booleans/objects in practice).
var redactJSONBody = func() func([]byte) []byte {
	field := strings.Join(sensitiveBodyFields, "|")
	complete := regexp.MustCompile(`(?i)"(` + field + `)"\s*:\s*"(?:\\.|[^"\\])*"`)
	truncated := regexp.MustCompile(`(?i)"(` + field + `)"\s*:\s*"(?:\\.|[^"\\])*$`)
	return func(b []byte) []byte {
		b = complete.ReplaceAll(b, []byte(`"$1":"******"`))
		return truncated.ReplaceAll(b, []byte(`"$1":"******"`))
	}
}()

// redactFormBody masks the value of any sensitive field in body when body
// looks like `application/x-www-form-urlencoded` (field=value&field=value),
// the encoding OAuth token requests commonly use.
var redactFormBody = func() func([]byte) []byte {
	pattern := `(?i)(^|&)(` + strings.Join(sensitiveBodyFields, "|") + `)=[^&]*`
	re := regexp.MustCompile(pattern)
	return func(b []byte) []byte {
		return re.ReplaceAll(b, []byte(`$1$2=******`))
	}
}()

// redactBody masks sensitive field values in a captured request/response body,
// trying both the JSON and form-encoded shapes since either can appear
// regardless of Content-Type.
func redactBody(b []byte) []byte {
	return redactFormBody(redactJSONBody(b))
}

// Transport returns an http.RoundTripper that records each attempt into rec.
// It sits beneath the SDK's auth/retry chain (installed via WithBaseTransport),
// so it sees the fully-decorated request and the raw response, and re-wraps both
// body streams so the SDK's own reads are never disturbed.
//
// apiURL is the resolved OpenFGA API endpoint. The SDK also routes out-of-band
// OAuth token fetches (client_credentials / private_key_jwt) through this same
// base transport, and those requests carry secrets (client_secret in the
// request body, access_token in the response body) that must never be
// captured. Only requests whose host matches apiURL's host are recorded;
// everything else passes straight through unrecorded. As defense-in-depth for
// deployments where the token endpoint shares a host with the API (e.g. behind
// a gateway), captured bodies also go through redactBody, which masks known
// secret field names regardless of host.
//
// configuredHeaders names the extra headers the caller sends on API requests
// (--header / a profile's headers list). Those carry gateway credentials, so
// their values are masked in captures too.
func Transport(base http.RoundTripper, rec Sink, apiURL string, configuredHeaders []string) http.RoundTripper {
	var apiHost string
	if apiURL != "" {
		if u, err := url.Parse(apiURL); err == nil {
			apiHost = u.Host
		}
	}
	return &roundTripper{base: base, rec: rec, apiHost: apiHost, configuredHeaders: configuredHeaders}
}

// starter is a Sink that also lists a request before it is answered.
type starter interface{ Start(Entry) uint64 }

type roundTripper struct {
	base              http.RoundTripper
	rec               Sink
	apiHost           string
	configuredHeaders []string

	mu         sync.Mutex
	lastCall   string
	lastFailed bool
	attempt    int
}

func (rt *roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if rt.apiHost == "" || req.URL.Host != rt.apiHost {
		return rt.base.RoundTrip(req) // not an OpenFGA API call — never capture (avoids leaking OAuth token-fetch bodies)
	}

	e := Entry{
		Time:       time.Now(),
		Method:     req.Method,
		URL:        redactURL(req.URL),
		ReqHeaders: redactHeaders(req.Header, rt.configuredHeaders),
	}
	e.Tag, _ = req.Context().Value(tagKey{}).(int)
	// A copy of the body is read before sending, so that a request which is
	// waiting, or never gets through, still shows what it asked.
	var reqCapture *bodyCapture
	if c := copyBody(req); c != nil {
		e.ReqBody, e.ReqCut = c.body(), c.total > maxBodyBytes
	} else if req.Body != nil {
		reqCapture = newBodyCapture()
		req.Body = &capturingReadCloser{ReadCloser: req.Body, capture: reqCapture}
	}

	if s, ok := rt.rec.(starter); ok {
		e.ID = s.Start(e)
	}

	start := time.Now()
	resp, err := rt.base.RoundTrip(req)
	e.Elapsed = time.Since(start)
	if reqCapture != nil {
		e.ReqBody, e.ReqCut = reqCapture.body(), reqCapture.total > maxBodyBytes
	}
	e.Attempt = rt.nextAttempt(e.Method+" "+e.URL+"\x00"+string(e.ReqBody), retryable(req, resp, err))

	if err != nil {
		e.Err = err.Error()
		e.Stopped = errors.Is(req.Context().Err(), context.Canceled)
		rt.rec.Add(e)
		return resp, err
	}

	e.Status = resp.StatusCode
	e.StatusText = resp.Status
	e.RespHeaders = redactHeaders(resp.Header, rt.configuredHeaders)
	e.RequestID = resp.Header.Get("Fga-Request-Id")
	e.ServerQueryDuration = resp.Header.Get("Fga-Query-Duration-Ms")

	switch {
	case strings.HasSuffix(req.URL.Path, "/streamed-list-objects"):
		e.RespBody = []byte("[streamed response not captured]")
		rt.rec.Add(e)
	case resp.Body == nil:
		rt.rec.Add(e)
	default:
		capture := newBodyCapture()
		resp.Body = &recordingBody{
			ReadCloser: resp.Body,
			capture:    capture,
			finish: func() {
				e.RespBody = capture.body()
				rt.rec.Add(e)
			},
		}
	}

	return resp, err
}

// copyBody captures what req is going to send without using its body up, or
// returns nil where req can't give a second copy.
func copyBody(req *http.Request) *bodyCapture {
	if req.Body == nil || req.GetBody == nil {
		return nil
	}
	r, err := req.GetBody()
	if err != nil {
		return nil
	}
	defer func() { _ = r.Close() }()
	c := newBodyCapture()
	if _, err := io.Copy(io.Discard, &capturingReadCloser{ReadCloser: r, capture: c}); err != nil {
		return nil
	}
	return c
}

// bodyCapture has a lock because net/http may still be reading a request's body
// when the answer is in.
type bodyCapture struct {
	mu    sync.Mutex
	data  []byte
	total int64
}

func newBodyCapture() *bodyCapture {
	return &bodyCapture{data: make([]byte, 0, maxBodyBytes)}
}

func (c *bodyCapture) add(p []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.total += int64(len(p))
	remaining := maxBodyBytes - len(c.data)
	if remaining > 0 {
		c.data = append(c.data, p[:min(remaining, len(p))]...)
	}
}

func (c *bodyCapture) body() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := redactBody(append([]byte(nil), c.data...))
	if c.total > maxBodyBytes {
		out = append(out, []byte(fmt.Sprintf("\n… [truncated, %d bytes total]", c.total))...)
	}
	return out
}

type capturingReadCloser struct {
	io.ReadCloser
	capture *bodyCapture
}

func (r *capturingReadCloser) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.capture.add(p[:n])
	return n, err
}

type recordingBody struct {
	io.ReadCloser
	capture *bodyCapture
	finish  func()
	once    sync.Once
}

func (r *recordingBody) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.capture.add(p[:n])
	if err != nil {
		r.once.Do(r.finish)
	}
	return n, err
}

func (r *recordingBody) Close() error {
	err := r.ReadCloser.Close()
	r.once.Do(r.finish)
	return err
}

// nextAttempt returns 1 for a new request and counts up while consecutive
// RoundTrips of one call (method, URL and body) follow a failed call, so back-to-back SDK retries roll
// up as attempts. failed says whether this call is one worth retrying.
func (rt *roundTripper) nextAttempt(call string, failed bool) int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if call == rt.lastCall && rt.lastFailed {
		rt.attempt++
	} else {
		rt.lastCall = call
		rt.attempt = 1
	}
	rt.lastFailed = failed
	return rt.attempt
}

// retryable reports whether a call failed in a way that may be retried: no
// answer, a rate limit or a server error. Not every such call is (a write is not
// repeated on a 5xx), so the same call made again by hand counts as an attempt
// too. A call its caller cancelled did not fail.
func retryable(req *http.Request, resp *http.Response, err error) bool {
	if err != nil {
		return !errors.Is(req.Context().Err(), context.Canceled)
	}
	return resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError
}

// redactHeaders clones h and masks credentials and session material commonly
// carried in request or response headers, plus the headers the user configured
// themselves (--header / a profile's headers list). Those exist to authenticate
// against a gateway in front of OpenFGA, so their values are credentials by
// definition and a fixed allowlist would miss them — a name like
// CF-Access-Client-Secret is not something this package can enumerate.
func redactHeaders(h http.Header, configured []string) http.Header {
	c := h.Clone()
	if c == nil {
		return http.Header{}
	}

	if _, ok := c["Authorization"]; ok {
		c.Set("Authorization", "Bearer ***redacted***")
	}
	names := []string{
		"Proxy-Authorization",
		"Cookie",
		"Set-Cookie",
		"X-API-Key",
		"X-Auth-Token",
	}
	for _, name := range append(names, configured...) {
		if c.Values(name) != nil {
			c.Set(name, "******")
		}
	}
	return c
}

func redactURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	copy := *u
	// url.URL.String() writes userinfo out in full, so an API URL configured
	// with basic-auth credentials (http://user:pass@host) would otherwise print
	// its password on every traced line.
	// A user with no password is often a token, so it is masked whole.
	if copy.User != nil {
		if _, hasPassword := copy.User.Password(); hasPassword {
			copy.User = url.UserPassword(copy.User.Username(), "******")
		} else {
			copy.User = url.User("******")
		}
	}
	query := copy.Query()
	for _, key := range sensitiveBodyFields {
		if query.Has(key) {
			query.Set(key, "******")
		}
	}
	// Names masked in the query only: a body uses some of them for ordinary
	// data, such as the "code" of an error response.
	for _, key := range []string{"token", "api_key", "apikey", "key", "secret", "password", "signature", "sig", "code"} {
		if query.Has(key) {
			query.Set(key, "******")
		}
	}
	copy.RawQuery = query.Encode()
	return copy.String()
}
