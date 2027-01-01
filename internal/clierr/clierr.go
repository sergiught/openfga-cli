// Package clierr centralizes how command errors map to user-facing messages
// and process exit codes, so main can stay a thin shell and every command
// surfaces failures consistently.
package clierr

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"syscall"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/spf13/pflag"
	"golang.org/x/oauth2"
)

// Process exit codes. Scripts and CI can branch on these instead of parsing
// stderr text.
const (
	CodeError      = 1   // generic runtime failure (load/parse errors, I/O, etc.)
	CodeUsage      = 2   // bad invocation (unknown flag, wrong arg count)
	CodeTestFailed = 3   // tests ran and some failed: `model test` (or coverage below --coverage-min), `assertions test`, `mappings backfill` or `mappings drift` found a difference it did not fix, or `model diff` found a breaking change (or, with --fail-on-cost, a cost increase)
	CodeNetwork    = 4   // could not reach the OpenFGA server
	CodeCanceled   = 130 // interrupted (Ctrl-C); 128 + SIGINT
)

// Coded wraps an error with an explicit process exit code.
type Coded struct {
	C   int
	Err error
}

func (e *Coded) Error() string { return e.Err.Error() }
func (e *Coded) Unwrap() error { return e.Err }

// WithCode tags err with a specific exit code. Returns nil for a nil error.
func WithCode(code int, err error) error {
	if err == nil {
		return nil
	}
	return &Coded{C: code, Err: err}
}

// silentError is carried by Silent errors. Its message is never shown to the
// user (main exits early on IsSilent), so Error only surfaces in debug logs;
// summary is the one-line human summary the command already printed. cause,
// when set, is the error behind it, kept so the envelope still finds its API
// status and code.
type silentError struct {
	summary string
	cause   error
}

func (e *silentError) Error() string { return "(handled)" }
func (e *silentError) Unwrap() error { return e.cause }

// Silent tags an exit code for a failure the command has already reported to
// the user (e.g. a model-test "N/Total test(s) failed" summary line). main
// honors the exit code but prints nothing further, so the summary is not
// duplicated. summary is that one-line human summary; it feeds the machine
// error envelope. Use WithCode instead when the error carries a message the
// user still needs to see.
func Silent(code int, summary string) error {
	return &Coded{C: code, Err: &silentError{summary: summary}}
}

// SilentCause is Silent for a failure caused by cause, which stays in the
// chain so the machine error envelope can report its status and API code.
func SilentCause(code int, summary string, cause error) error {
	return &Coded{C: code, Err: &silentError{summary: summary, cause: cause}}
}

// IsSilent reports whether err is a Silent error whose message was already
// surfaced to the user and should not be printed again.
func IsSilent(err error) bool {
	var s *silentError
	return errors.As(err, &s)
}

// SilentSummary returns the summary a Silent error carries, or "" if err is
// not Silent.
func SilentSummary(err error) string {
	var s *silentError
	if errors.As(err, &s) {
		return s.summary
	}
	return ""
}

// PartialResult marks an error from an interrupted bulk operation (e.g. a
// tuple write that stopped partway through a batch) whose message already
// carries "N of M committed" detail. A Ctrl-C/SIGTERM cancellation handler
// can errors.As for this to still report what landed, instead of only
// "canceled".
type PartialResult struct {
	Err error
}

func (e *PartialResult) Error() string { return e.Err.Error() }
func (e *PartialResult) Unwrap() error { return e.Err }

// WithPartialResult tags err as carrying partial-commit detail. Returns nil
// for a nil error.
func WithPartialResult(err error) error {
	if err == nil {
		return nil
	}
	return &PartialResult{Err: err}
}

// Code resolves the exit code for err: an explicit Coded wins, then an
// interruption maps to CodeCanceled, a bad invocation to CodeUsage, a network
// failure to CodeNetwork, and anything else to CodeError.
func Code(err error) int {
	if err == nil {
		return 0
	}
	var c *Coded
	if errors.As(err, &c) {
		return c.C
	}
	// Ctrl-C cancels the request context; surface the conventional 130 rather
	// than misreporting the resulting "context canceled" as a network failure.
	if errors.Is(err, context.Canceled) {
		return CodeCanceled
	}
	if IsUsageErr(err) {
		return CodeUsage
	}
	if IsConnErr(err) {
		return CodeNetwork
	}
	return CodeError
}

// IsBrokenPipe reports that the downstream stdout consumer closed its end of
// a pipe. This is normal shell control flow (for example `ofga ... | head`),
// not an OpenFGA network failure.
func IsBrokenPipe(err error) bool {
	return errors.Is(err, syscall.EPIPE)
}

// IsIgnorableBrokenPipe reports a plain stdout EPIPE that may be treated as a
// successful short read by a downstream consumer. Explicitly coded failures
// still win even if an output write also encountered EPIPE.
func IsIgnorableBrokenPipe(err error) bool {
	if !IsBrokenPipe(err) {
		return false
	}
	var coded *Coded
	return !errors.As(err, &coded)
}

// IsUsageErr reports whether err is one of cobra's or pflag's flag/argument
// validation failures (missing required flag, unknown flag/command, wrong
// arg count). These are bad invocations, not runtime failures, so they map
// to CodeUsage and a "--help" hint.
//
// pflag returns a distinct type for each flag-parsing failure, so those are
// matched structurally with errors.As. Cobra's own arg-count/required-flag/
// unknown-command errors have no dedicated type — they're plain strings in a
// fixed format (args.go, command.go) — so matching is anchored to that exact
// prefix with strings.HasPrefix. An unanchored substring match would also
// catch unrelated errors that merely mention the same words, e.g. an OS
// EINVAL surfacing as "open <path>: invalid argument", or a wrapped server
// message containing "requires"/"accepts" mid-sentence.
func IsUsageErr(err error) bool {
	if err == nil {
		return false
	}
	var notExist *pflag.NotExistError
	var valueRequired *pflag.ValueRequiredError
	var invalidValue *pflag.InvalidValueError
	var invalidSyntax *pflag.InvalidSyntaxError
	if errors.As(err, &notExist) || errors.As(err, &valueRequired) ||
		errors.As(err, &invalidValue) || errors.As(err, &invalidSyntax) {
		return true
	}
	msg := err.Error()
	for _, prefix := range []string{
		"unknown command ",
		`required flag(s) "`,
		"accepts ",  // "accepts N arg(s), received M"
		"requires ", // "requires at least N arg(s)"
	} {
		if strings.HasPrefix(msg, prefix) {
			return true
		}
	}
	return false
}

// Friendly renders err for a human: connection failures get an actionable
// hint (with the original error kept for detail); everything else is returned
// as-is.
func Friendly(err error) string {
	if err == nil {
		return ""
	}
	headline, hint, cause := friendlyParts(err)
	out := headline
	if hint != "" {
		out += "\n  " + hint
	}
	if cause != "" {
		out += "\n  " + cause
	}
	return apilog.RedactText(out)
}

// friendlyParts splits Friendly's output into its headline, an optional
// remediation hint line, and the underlying cause (empty when the error is
// returned as-is).
func friendlyParts(err error) (headline, hint, cause string) {
	var authErr *openfga.AuthenticationError
	if errors.As(err, &authErr) {
		return "authentication failed — check your token or credentials with `ofga profiles show`.",
			"the token may be expired, or the profile's sign-in may be wrong.", err.Error()
	}
	// A token-endpoint credential rejection reaches us wrapped inside the API
	// request's url.Error (which implements net.Error), so it would otherwise be
	// misreported as an unreachable API server. The endpoint was reached — the
	// credentials were refused — so point the fix at token_url/client_secret.
	if IsTokenExchangeRejection(err) {
		return "authentication failed at the OAuth token endpoint — check client_secret, token_url, and audience.",
			"", err.Error()
	}
	// An error that already explains itself (a failure reaching something other
	// than the OpenFGA server, e.g. openfga.dev) must not get the server hint.
	var own interface{ FriendlyAsIs() }
	if errors.As(err, &own) {
		return err.Error(), "", ""
	}
	if IsConnErr(err) {
		if ConnToTokenEndpoint(err) {
			return "could not reach the OAuth token endpoint. Is it running, and is token_url correct?",
				"set it with OPENFGA_TOKEN_URL or `ofga profiles set token_url <url>`", err.Error()
		}
		return "could not reach the OpenFGA server. Is it running, and is the API URL correct?",
			"set the URL with OPENFGA_API_URL or `ofga profiles set api_url <url>`", err.Error()
	}
	// A WithHint remediation the message does not already spell out is shown
	// to the human too, so it is not visible only in the machine envelope.
	var he *hintError
	if errors.As(err, &he) && !strings.Contains(err.Error(), he.hint) {
		return tidyHeadline(err.Error()), he.hint, ""
	}
	return tidyHeadline(err.Error()), "", ""
}

// multierrorPreamble is the "1 error occurred:" line go-multierror puts
// before its "\t* ..." entries; the entries carry the information.
var multierrorPreamble = regexp.MustCompile(`(?m):? ?\d+ errors? occurred:$`)

// tidyHeadline drops the multierror preamble (and the colon before it) and
// the blank lines multierror leaves after its last entry.
func tidyHeadline(s string) string {
	return strings.TrimRight(multierrorPreamble.ReplaceAllString(s, ""), "\n")
}

// IsTokenExchangeRejection reports whether the OAuth token exchange itself was
// rejected by a reachable token endpoint (bad client_secret/audience/token_url),
// as opposed to the endpoint being unreachable. The SDK surfaces this as an
// x/oauth2 *RetrieveError (client_credentials) or an "openfga: token endpoint
// returned N" error, wrapped inside the API request's url.Error.
func IsTokenExchangeRejection(err error) bool {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		return true
	}
	return strings.Contains(err.Error(), "token endpoint returned")
}

// ConnToTokenEndpoint reports whether a connection failure was to an OAuth token
// endpoint rather than the API server. While serving an API call the SDK makes
// one secondary request — the token POST to token_url — so a POST url.Error
// nested below the outermost (API request) url.Error, targeting a different host,
// points the fix at token_url rather than api_url.
func ConnToTokenEndpoint(err error) bool {
	apiHost := ""
	seenAPI := false
	for e := err; e != nil; e = errors.Unwrap(e) {
		ue, ok := e.(*url.Error)
		if !ok {
			continue
		}
		if !seenAPI {
			apiHost = urlHost(ue.URL) // the outermost url.Error is the API request
			seenAPI = true
			continue
		}
		if strings.EqualFold(ue.Op, "Post") {
			if h := urlHost(ue.URL); h != "" && h != apiHost {
				return true
			}
		}
	}
	return false
}

// urlHost returns the host:port of a raw URL, or "" if it can't be parsed.
func urlHost(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Host
	}
	return ""
}

// IsConnErr reports whether err looks like a network-level failure (refused
// connection, DNS lookup failure, timeout) rather than a normal API error. It
// checks the idiomatic net.Error interface first, then falls back to matching
// well-known substrings for errors that don't implement it.
func IsConnErr(err error) bool {
	if err == nil {
		return false
	}
	if IsBrokenPipe(err) {
		return false
	}
	// Local filesystem failures can implement net.Error through their wrapped
	// syscall on some platforms; they are runtime failures, not API transport
	// failures.
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return false
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return false
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{
		"connection refused", "no such host", "network is unreachable",
		"i/o timeout", "connection reset",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}
