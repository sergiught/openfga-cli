package clierr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/apilog"
)

// Kind is a stable, machine-readable error category. Agents branch on it
// instead of parsing messages.
type Kind string

// Error kinds carried in the JSON error envelope's "code" field.
const (
	KindUsage                Kind = "usage"
	KindConfirmationRequired Kind = "confirmation_required"
	KindValidation           Kind = "validation"
	KindAlreadyExists        Kind = "already_exists"
	KindUnauthenticated      Kind = "unauthenticated"
	KindForbidden            Kind = "forbidden"
	KindNotFound             Kind = "not_found"
	KindRateLimited          Kind = "rate_limited"
	KindServer               Kind = "server"
	KindNetwork              Kind = "network"
	KindTestFailed           Kind = "test_failed"
	KindPartialFailure       Kind = "partial_failure"
	KindCanceled             Kind = "canceled"
	KindError                Kind = "error"
)

// Kinds lists every Kind, in the order the error schema publishes them.
func Kinds() []Kind {
	return []Kind{
		KindUsage, KindConfirmationRequired, KindValidation, KindAlreadyExists,
		KindUnauthenticated, KindForbidden, KindNotFound, KindRateLimited,
		KindServer, KindNetwork, KindTestFailed, KindPartialFailure,
		KindCanceled, KindError,
	}
}

type kindError struct {
	kind Kind
	err  error
}

func (e *kindError) Error() string { return e.err.Error() }
func (e *kindError) Unwrap() error { return e.err }

type hintError struct {
	hint string
	err  error
}

func (e *hintError) Error() string { return e.err.Error() }
func (e *hintError) Unwrap() error { return e.err }

type detailsError struct {
	details []map[string]any
	err     error
}

func (e *detailsError) Error() string { return e.err.Error() }
func (e *detailsError) Unwrap() error { return e.err }

// WithKind tags err with an explicit Kind. Returns nil for a nil error; the
// outermost WithKind wins.
func WithKind(k Kind, err error) error {
	if err == nil {
		return nil
	}
	return &kindError{kind: k, err: err}
}

// HasKind reports whether err carries an explicit Kind set with WithKind.
func HasKind(err error) bool {
	var ke *kindError
	return errors.As(err, &ke)
}

// WithHint attaches a remediation hint to err. Returns nil for a nil error;
// the outermost WithHint wins.
func WithHint(hint string, err error) error {
	if err == nil {
		return nil
	}
	return &hintError{hint: hint, err: err}
}

// AddHint is WithHint for an error that may already carry a hint: the new hint
// follows the old one instead of replacing it.
func AddHint(hint string, err error) error {
	var he *hintError
	if errors.As(err, &he) && he.hint != "" {
		hint = he.hint + "; " + hint
	}
	return WithHint(hint, err)
}

// WithDetails appends structured detail objects to err. Returns nil for a nil
// error.
func WithDetails(err error, details ...map[string]any) error {
	if err == nil {
		return nil
	}
	return &detailsError{details: details, err: err}
}

// Classify maps err to its stable Kind.
func Classify(err error) Kind {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) {
		return KindCanceled
	}
	var ke *kindError
	if errors.As(err, &ke) {
		return ke.kind
	}
	var coded *Coded
	if errors.As(err, &coded) {
		switch coded.C {
		case CodeUsage:
			return KindUsage
		case CodeTestFailed:
			return KindTestFailed
		case CodeCanceled:
			return KindCanceled
		case CodeNetwork:
			return KindNetwork
		}
	}
	if IsUsageErr(err) {
		return KindUsage
	}
	if isTokenExchangeRejection(err) {
		return KindUnauthenticated
	}
	if IsConnErr(err) {
		return KindNetwork
	}
	var resp *openfga.ErrorResponse
	if !errors.As(err, &resp) || resp == nil {
		var a *openfga.AuthenticationError
		if errors.As(err, &a) {
			return KindUnauthenticated
		}
		return KindError
	}
	// The SDK reports both 401 and 403 as AuthenticationError, so the status
	// must be checked before the type.
	var authErr *openfga.AuthenticationError
	if errors.As(err, &authErr) && resp.StatusCode() != 403 {
		return KindUnauthenticated
	}
	var (
		notFound *openfga.NotFoundError
		rate     *openfga.RateLimitError
		internal *openfga.InternalError
		valid    *openfga.ValidationError
	)
	status := resp.StatusCode()
	switch {
	case status == 401:
		return KindUnauthenticated
	case status == 403:
		return KindForbidden
	case errors.As(err, &notFound) || status == 404:
		return KindNotFound
	case errors.As(err, &rate) || status == 429:
		return KindRateLimited
	case errors.As(err, &internal) || status >= 500:
		return KindServer
	case errors.As(err, &valid) || status == 400:
		// OpenFGA gives a duplicate write no code of its own: it answers with
		// the generic write_failed_due_to_invalid_input and only the message
		// says "already exists". This string check is unavoidable.
		if resp.Code == "write_failed_due_to_invalid_input" && strings.Contains(resp.Message, "already exists") {
			return KindAlreadyExists
		}
		return KindValidation
	}
	return KindError
}

// Envelope is the JSON document written to stderr for a failed command under
// machine output.
type Envelope struct {
	Error EnvelopeBody `json:"error"`
}

// EnvelopeBody is the payload of an Envelope.
type EnvelopeBody struct {
	Code    Kind             `json:"code"`
	Message string           `json:"message"`
	Status  int              `json:"status,omitempty"`
	APICode string           `json:"api_code,omitempty"`
	Hint    string           `json:"hint,omitempty"`
	Details []map[string]any `json:"details"`
}

// NewEnvelope builds the machine-readable form of err.
func NewEnvelope(err error) Envelope {
	body := EnvelopeBody{Code: Classify(err), Details: []map[string]any{}}
	headline, friendlyHint, cause := friendlyParts(err)
	// Before it is split into lines: an address may be quoted across two of them.
	headline = apilog.RedactText(headline)
	if s := SilentSummary(err); s != "" {
		body.Message = s
	} else {
		var rest string
		body.Message, rest, _ = strings.Cut(headline, "\n")
		// cobra's suggestions are reported as "suggestion" details below.
		rest, _, _ = strings.Cut(rest, "Did you mean this?")
		body.Details = append(body.Details, headlineDetails(rest)...)
	}

	var resp *openfga.ErrorResponse
	if errors.As(err, &resp) && resp != nil {
		body.Status = resp.StatusCode()
		body.APICode = resp.Code
	}

	body.Hint = friendlyHint
	var he *hintError
	if errors.As(err, &he) {
		body.Hint = he.hint
	}

	// Walk the chain so every WithDetails layer contributes, outermost first.
	for e := err; e != nil; e = errors.Unwrap(e) {
		if de, ok := e.(*detailsError); ok {
			body.Details = append(body.Details, de.details...)
		}
	}
	if cause != "" {
		body.Details = append(body.Details, map[string]any{"cause": cause})
	}
	if body.Code == KindUsage {
		for _, s := range cobraSuggestions(apilog.RedactText(err.Error())) {
			body.Details = append(body.Details, map[string]any{"suggestion": s})
		}
	}
	// Every other text in the envelope can quote a request too, so all of it is
	// redacted here, whoever put it there.
	body.Message = apilog.RedactText(body.Message)
	body.Hint = apilog.RedactText(body.Hint)
	for i, d := range body.Details {
		body.Details[i] = redactValue(d).(map[string]any)
	}
	return Envelope{Error: body}
}

// redactValue returns v with the secrets in its texts hidden, leaving v itself
// untouched.
func redactValue(v any) any {
	switch v := v.(type) {
	case string:
		return apilog.RedactText(v)
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[k] = redactValue(e)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = redactValue(e)
		}
		return out
	case nil, bool, int, int64, float64:
		return v
	}
	// Any other shape is read as the JSON it will be written as.
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var generic any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&generic); err != nil {
		return v
	}
	switch generic.(type) {
	case map[string]any, []any, string:
		return redactValue(generic)
	}
	return v
}

// lineColumnRE matches the "line=N, column=M" position the DSL parser reports.
var lineColumnRE = regexp.MustCompile(`line=(\d+), column=(\d+)`)

// headlineDetails turns the lines after the first of a multi-line error (such
// as a multierror's "\t* ..." entries) into details, adding line and column
// when the line carries a parser position.
func headlineDetails(rest string) []map[string]any {
	var out []map[string]any
	for _, line := range strings.Split(rest, "\n") {
		line = strings.TrimPrefix(strings.TrimSpace(line), "* ")
		if line == "" {
			continue
		}
		d := map[string]any{"message": line}
		if m := lineColumnRE.FindStringSubmatch(line); m != nil {
			d["line"], _ = strconv.Atoi(m[1])
			d["column"], _ = strconv.Atoi(m[2])
		}
		out = append(out, d)
	}
	return out
}

// cobraSuggestions extracts the entries under cobra's "Did you mean this?"
// block of an unknown-command message.
func cobraSuggestions(msg string) []string {
	_, rest, ok := strings.Cut(msg, "Did you mean this?")
	if !ok {
		return nil
	}
	var out []string
	for _, line := range strings.Split(rest, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// WriteLine writes the envelope as one compact JSON line.
func (e Envelope) WriteLine(w io.Writer) error {
	if e.Error.Details == nil {
		e.Error.Details = []map[string]any{}
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}
