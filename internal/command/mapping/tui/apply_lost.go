package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// lostServer is a failed request that is no refusal: the server was not
// reached, or did not say what it did with the request.
type lostServer struct {
	server string // "The server" or "The sign-in server"
	did    string // how it failed, before any event was applied
	later  string // how it failed, after some were
	cause  string
	unsent bool // nothing was sent, so the request is certainly not applied
}

// serverFailure is err as a lost server; ok is false for a refusal and for a
// stop, which have reports of their own.
func serverFailure(err error) (f lostServer, ok bool) {
	f.server = "The server"
	var answer *openfga.ErrorResponse
	if errors.As(err, &answer) {
		// An error of its own leaves open whether it wrote before failing.
		f.did, f.later = "had an error", "had an error"
		f.cause = "it answered: " + answer.Message
		// The SDK reads only JSON, so a load balancer's error page leaves none.
		if answer.Message == "" {
			f.cause = "it answered with an error and no reason"
		}
		return f, answer.StatusCode() >= http.StatusInternalServerError
	}
	if errors.Is(err, context.Canceled) || clierr.IsTokenExchangeRejection(err) {
		return f, false
	}
	f.did, f.later = "did not answer", "stopped answering"
	// A sign-in asks its own server first, inside the request: the address and
	// the reason are the innermost ones.
	where, why := "the server", err
	for e := err; e != nil; e = errors.Unwrap(e) {
		if ue, isURL := e.(*url.Error); isURL {
			why = ue.Err
			if u, perr := url.Parse(ue.URL); perr == nil && u.Host != "" {
				where = u.Host
			}
		}
	}
	if !lostOnTheWay(why) {
		return f, false
	}
	signIn := clierr.ConnToTokenEndpoint(err)
	if signIn {
		f.server = "The sign-in server"
	}
	var op *net.OpError
	f.unsent = signIn || errors.As(err, &op) && op.Op == "dial"
	var name *net.DNSError
	var slow net.Error
	switch {
	case errors.As(err, &name):
		f.cause = "there is no server named " + name.Name
	case errors.Is(err, syscall.ECONNREFUSED):
		f.cause = where + " refused the connection"
	case errors.As(err, &slow) && slow.Timeout():
		f.cause = where + " took too long to answer"
	case f.unsent:
		f.cause = "could not connect to " + where
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET),
		errors.Is(err, syscall.EPIPE), cutByProtocol(why):
		f.cause = "the connection to " + where + " was cut"
	default:
		f.cause = why.Error()
	}
	return f, true
}

// lostOnTheWay is whether why, the error inside the client's url.Error, is the
// network failing. That wrapper is a net.Error whatever it holds, so a bad
// certificate or a refused redirect would count if it were asked.
func lostOnTheWay(why error) bool {
	var op *net.OpError
	if errors.As(why, &op) {
		// A TLS alert is one too, with an Op of its own.
		return op.Op == "dial" || op.Op == "read" || op.Op == "write"
	}
	var name *net.DNSError
	var slow net.Error
	return errors.As(why, &name) || errors.As(why, &slow) && slow.Timeout() ||
		errors.Is(why, io.EOF) || errors.Is(why, io.ErrUnexpectedEOF) || errors.Is(why, syscall.ECONNRESET) || cutByProtocol(why)
}

// cutByProtocol is whether HTTP gave up on a request it had sent. net/http does
// not export these types, so only their text tells, at any depth of err.
func cutByProtocol(err error) bool {
	for ; err != nil; err = errors.Unwrap(err) {
		text := err.Error()
		if strings.HasPrefix(text, "stream error:") || strings.HasPrefix(text, "connection error:") ||
			strings.HasPrefix(text, "http2:") || strings.HasPrefix(text, "malformed HTTP ") ||
			text == "http: server closed idle connection" {
			return true
		}
	}
	return false
}

// mayBeApplied is the doubt about an event whose request was not heard of.
func mayBeApplied(event int) string {
	return fmt.Sprintf("Event %d may or may not have been applied.", event)
}

// setPlanLost reports that making p lost the server. A plan writes nothing, so
// there is no doubt to raise.
func (c *applyView) setPlanLost(f lostServer, p *applyPlan) {
	// With a resume on offer for another event, r stays the resume's.
	key := "r"
	// A resume asks to apply what it planned, and r resumes again.
	if c.resumeAt > 0 && !p.confirm {
		key = "p"
	} else {
		c.lost = p
	}
	c.planErr = []string{icons.I().Cross + " " + f.server + " " + f.did + ".", key + " tries again."}
	c.lostCause, c.off = sanitizedLines(f.cause)[0], 0
}

// setLost reports an apply of p that lost the server at p.Events[applied]:
// what is applied for certain, what is not known, and what r does.
func (c *applyView) setLost(f lostServer, p *mapping.Plan, applied int) {
	ep := p.Events[applied]
	failed, last := ep.Index, p.Events[len(p.Events)-1].Index
	// Events before this one are applied, by this run or the one r resumed.
	said := f.server + " " + f.did + "."
	switch {
	case failed > 1:
		done := fmt.Sprintf("Events 1 to %d are applied.", failed-1)
		switch failed {
		case 2:
			done = "Event 1 is applied."
		case 3:
			done = "Events 1 and 2 are applied."
		}
		said = fmt.Sprintf("%s %s at event %d of %d. %s", f.server, f.later, failed, last, done)
	case f.unsent && ep.Atomic && c.unsure == 0:
		said += " No events applied."
	}
	report := []string{icons.I().Cross + " " + said}
	// An event of several requests may have had some of them through.
	var doubt string
	switch {
	case !ep.Atomic:
		doubt = fmt.Sprintf("Event %d may be partly applied.", failed)
	case !f.unsent || c.unsure == failed:
		doubt = mayBeApplied(failed)
	}
	if !f.unsent {
		c.unsure = failed
	}
	next := "r resumes."
	switch {
	case doubt != "":
		report = append(report, doubt)
		// The writes skip what is there already, and the deletes what is not.
		next = "r sends it again, which is safe."
	case failed > 1:
		next = fmt.Sprintf("r resumes with event %d.", failed)
	}
	c.setReport(sanitizedLines(report...), failed, nil)
	c.next = next
	c.cause = sanitizedLines(f.cause)[0]
}
