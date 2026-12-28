package playground

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"golang.org/x/oauth2"

	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// serverAnswer is how the server last answered, for the connection pill. A
// server that could not be reached is connLost instead.
type serverAnswer int

const (
	answerNone serverAnswer = iota
	answerOK
	answerRefused // 401 or 403
	answerFailed
)

// heard notes how a request ended. An error that never reached a server says
// nothing about it.
func (m *Model) heard(err error) {
	if m.quietFailure(err) {
		return
	}
	m.connLost = isConnErr(err)
	if m.connLost {
		m.rateLimitedUntil = time.Time{} // newer news than the 429 before it
	}
	switch {
	case outageErr(err):
		m.outage = true
	case err == nil && m.outage:
		m.healDue = true
	}
	if err == nil || reachedServer(err) {
		m.answered = true
	}
	switch {
	case err == nil, isCallersMistake(err):
		m.answer = answerOK
	case isPermissionErr(err):
		m.answer = answerRefused
	case reachedServer(err):
		m.answer = answerFailed
	}
}

// forgetFailures drops what went wrong with the store or profile being left.
func (m *Model) forgetFailures() {
	m.loadErr = [len(m.loadErr)]error{}
	m.rateLimitedUntil = time.Time{}
	m.outage, m.healDue, m.healing = false, false, [len(m.healing)]int{}
	if m.recorder != nil {
		_, m.apiSeen = m.recorder.Since(m.apiSeen) // the old answers are not read again
	}
	if m.connLost || m.answer != answerOK {
		m.connLost, m.answer = false, answerNone
	}
}

// connState is the connection pill's look and words.
func (m Model) connState() (shell.ConnState, string) {
	switch {
	case !m.rateLimitedUntil.IsZero():
		return shell.ConnOffline, "rate limited"
	case m.connLost && !m.answered:
		return shell.ConnLost, "not connected"
	case m.connLost:
		return shell.ConnLost, "connection lost"
	case m.answer == answerRefused:
		return shell.ConnOffline, "access refused"
	case m.answer == answerFailed:
		return shell.ConnOffline, "server error"
	case m.answer == answerNone:
		return shell.ConnPending, icons.ASCII("connecting…")
	case m.storeID == "" && !m.storesLoaded:
		return shell.ConnOffline, "disconnected"
	}
	return shell.ConnOnline, "connected"
}

// quietFailure reports the failure of a heal of a section that is not on screen.
// Losing the connection is news all the same.
func (m Model) quietFailure(err error) bool {
	return m.healQuiet && err != nil && !isConnErr(err)
}

// isCallersMistake reports an error the server explained as the request's
// fault, or one with advice to give, which the server answers as a 500: the
// connection that carried it works.
func isCallersMistake(err error) bool {
	var apiErr *openfga.ErrorResponse
	if !errors.As(err, &apiErr) || notJSON(err) || notAPI(err) || (apiErr.Code == "" && apiErr.Message == "") {
		return false
	}
	if queryAdvice(err) != "" {
		return true
	}
	s := apiErr.StatusCode()
	return s >= 400 && s < 500 && s != http.StatusUnauthorized && s != http.StatusForbidden &&
		s != http.StatusTooManyRequests
}

func reachedServer(err error) bool {
	var apiErr *openfga.ErrorResponse
	if _, _, ok := tokenAnswer(err); ok {
		return true
	}
	return errors.As(err, &apiErr) || notJSON(err) || cutShort(err)
}

// cutShort reports an answer whose connection closed in the middle of it.
func cutShort(err error) bool { return errors.Is(err, io.ErrUnexpectedEOF) }

// notAPI reports a 404 that says the address is wrong: OpenFGA always sends a
// code with one, and no OpenFGA API lacks the list of stores or calls one of
// its own endpoints undefined.
func notAPI(err error) bool {
	var apiErr *openfga.ErrorResponse
	if !errors.As(err, &apiErr) || apiErr.StatusCode() != http.StatusNotFound {
		return false
	}
	if apiErr.Code == "" || apiErr.Code == "undefined_endpoint" {
		return true
	}
	r := apiErr.Response
	return r != nil && r.Request != nil && strings.HasSuffix(r.Request.URL.Path, "/stores")
}

// tokenAnswer is what a token server that was reached said instead of giving a
// token: its status, and its error code and description if it sent any. The
// rest of its reply is never shown, as it may hold secrets.
func tokenAnswer(err error) (status int, said string, ok bool) {
	var code, desc string
	var re *oauth2.RetrieveError
	switch {
	case errors.As(err, &re):
		if re.Response != nil {
			status = re.Response.StatusCode
		}
		code, desc = re.ErrorCode, re.ErrorDescription
	case err != nil && !errors.As(err, new(*openfga.ErrorResponse)):
		// The private key JWT sign-in only has a message:
		// "openfga: token endpoint returned 401: <reply>".
		_, rest, found := strings.Cut(err.Error(), "token endpoint returned ")
		if !found {
			return 0, "", false
		}
		num, reply, _ := strings.Cut(rest, ": ")
		n, numErr := strconv.Atoi(num)
		if numErr != nil {
			return 0, "", false
		}
		status = n
		var body struct {
			Code string `json:"error"`
			Desc string `json:"error_description"`
		}
		if json.Unmarshal([]byte(reply), &body) == nil {
			code, desc = body.Code, body.Desc
		}
	default:
		return 0, "", false
	}
	said = code
	if desc != "" {
		said = strings.TrimPrefix(code+": "+desc, ": ")
	}
	return status, safeText(said), true
}

// tokenRefused reports a sign-in the token server turned down. Its own
// failures, and its asking to slow down, say nothing about the credentials.
func tokenRefused(err error) bool {
	status, _, ok := tokenAnswer(err)
	return ok && status < 500 && status != http.StatusTooManyRequests
}

// tokenReason is the failure of a token request, or "" for any other error.
func tokenReason(err error) string {
	status, said, ok := tokenAnswer(err)
	if !ok {
		return ""
	}
	if said == "" {
		said = fmt.Sprintf("%d %s", status, http.StatusText(status))
	}
	if tokenRefused(err) {
		return "The token server refused the sign-in: " + said
	}
	return "The token server answered " + said
}

// notJSON reports a reply that was not the API's, as a wrong API URL gets: a
// body that would not decode, or an error page that says it is something else.
func notJSON(err error) bool {
	if errors.Is(err, client.ErrNotOpenFGA) {
		return true
	}
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		return true
	}
	var apiErr *openfga.ErrorResponse
	if !errors.As(err, &apiErr) || apiErr.Response == nil {
		return false
	}
	kind, _, _ := mime.ParseMediaType(apiErr.Response.Header.Get("Content-Type"))
	return kind != "" && !strings.HasSuffix(kind, "/json") && !strings.HasSuffix(kind, "+json")
}

// fromProxy reports a plain-text refusal that a proxy in front of the right
// server sends: it says nothing about the URL.
func fromProxy(err error) bool {
	var apiErr *openfga.ErrorResponse
	if !errors.As(err, &apiErr) || apiErr.Response == nil {
		return false
	}
	kind, _, _ := mime.ParseMediaType(apiErr.Response.Header.Get("Content-Type"))
	switch apiErr.StatusCode() {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable:
		return kind == "text/plain"
	}
	return false
}

// tokenServer reports that the request which never got through was the one for
// a token, and that server's host when the error names it. The sign-in posts
// for its token from inside the API request, so its error is nested in that one.
func tokenServer(err error) (host string, ok bool) {
	var outer *url.Error
	if !errors.As(err, &outer) {
		return "", false
	}
	var inner *url.Error
	if errors.As(outer.Err, &inner) && strings.EqualFold(inner.Op, "Post") {
		if u, parseErr := url.Parse(inner.URL); parseErr == nil {
			host = u.Host
		}
		return host, true
	}
	return "", strings.Contains(outer.Err.Error(), "cannot fetch token")
}

// failReason is why a load failed, without the request line or Go's decoder
// wording where they say nothing the user can act on.
func (m Model) failReason(err error) string {
	var apiErr *openfga.ErrorResponse
	var syntax *json.SyntaxError
	switch {
	case errors.Is(err, errStopped):
		return "You stopped waiting"
	case cutShort(err):
		return "The connection closed before the answer was complete"
	case notAPI(err):
		return "This address does not look like an OpenFGA API"
	case isConnErr(err):
		if host, token := tokenServer(err); token {
			if host == "" {
				return "Can't reach the token server"
			}
			return "Can't reach the token server at " + safeText(host)
		}
		return "Can't reach " + safeURL(m.activeAPIURL())
	case errors.As(err, &apiErr) && apiErr.Message == "" && apiErr.Code == "" && apiErr.Response != nil:
		return fmt.Sprintf("The server answered %d %s", apiErr.StatusCode(), http.StatusText(apiErr.StatusCode()))
	case errors.As(err, &syntax):
		return "The reply is not JSON"
	}
	return errStr(err)
}

// loadReason is failReason for a section's load, which r repeats.
func (m Model) loadReason(err error) string {
	var apiErr *openfga.ErrorResponse
	if errors.As(err, &apiErr) && apiErr.StatusCode() == http.StatusInternalServerError && !isCallersMistake(err) {
		return "The server failed. r tries again; details in 9 API Logs."
	}
	return m.failReason(err)
}

// writeReason is why a question or a write failed: the server's own words,
// except where it gave none.
func (m Model) writeReason(err error) string {
	if isConnErr(err) || cutShort(err) {
		return m.failReason(err)
	}
	return errStr(err)
}

// changeAddress is where the profile's address is changed.
const changeAddress = "1, then e changes the address"

// failAdvice is what to do about it, or "". The playground's own server has no
// profile to edit.
func (m Model) failAdvice(sec section, err error) string {
	switch {
	case m.ephemeralProfile != "" && m.profile == m.ephemeralProfile:
		return ""
	case sec == secStores && isForbiddenErr(err):
		return "This profile may not list stores. It can still use its own: 1, then e names it"
	case isPermissionErr(err):
		return "1, then e edits this profile's sign-in"
	case isConnErr(err):
		if _, token := tokenServer(err); !token && !m.answered {
			around := "run ofga playground"
			if m.ephemeralProfile != "" {
				around = "open " + m.ephemeralProfile + " on 1 Profiles"
			}
			return "Is the server running? " + changeAddress + ". To look around without a server, " + around + "."
		}
		return changeAddress
	case notAPI(err) || notJSON(err) && !fromProxy(err):
		return "Is the API URL right? 1, then e changes it"
	}
	return ""
}

// loadFailed is the body of a section whose last load failed; what names the
// section in its heading. Where the pane is short of rows the reason gives them
// up first and then the advice, so that the way to retry stays.
func (m Model) loadFailed(sec section, what string) (string, bool) {
	err := m.loadErr[sec]
	if err == nil {
		return "", false
	}
	return m.failedBody(sec, what, m.loadReason(err), m.failAdvice(sec, err)), true
}

// unreachedBody is the body of a section with no store to read because the
// server did not answer. It says so as a failed load does.
func (m Model) unreachedBody(sec section, what string) string {
	// The connection may have been lost by something other than the store list.
	why, advice := "Can't reach "+safeURL(m.activeAPIURL()), changeAddress
	if err := m.loadErr[secStores]; isConnErr(err) {
		why, advice = m.loadReason(err), m.failAdvice(secStores, err)
	}
	return m.failedBody(sec, what, why, advice)
}

// shownFailure is the failed load that the body on screen explains, or nil.
func (m Model) shownFailure() error {
	var empty bool
	switch m.section {
	case secStores:
		empty = len(m.stores) == 0
	case secModel:
		empty = (m.storeID == "" || len(m.graph.Types) == 0) && !m.editorOpen
	case secTuples:
		empty = len(m.tuples) == 0
	case secChanges:
		empty = len(m.changes) == 0
	case secAssertions:
		// Rows from before a failure that reached the server are dropped.
		empty = m.storeID == "" || len(m.assertions) == 0 || !m.connLost
	case secQuery:
		empty = m.storeID == "" // with a store, the form stays
	default:
		return nil
	}
	switch {
	case !empty:
		return nil
	case m.section == secStores || m.storeID != "":
		return m.loadErr[m.section]
	case m.connLost:
		return m.loadErr[secStores]
	}
	return nil
}

// explained reports that the screen already says why a load failed, so that a
// toast would only say it again.
func (m Model) explained(err error) bool {
	if m.section == secProfiles {
		it, ok := m.profilesList.Selected()
		return ok && it.ID == m.profile && m.connLost && m.panelShown()
	}
	shown := m.shownFailure()
	return shown != nil && m.loadReason(shown) == m.loadReason(err)
}

// noAnswer is what the panel of the profile in use says of a server that did
// not answer.
func (m Model) noAnswer() string {
	said := "The server did not answer"
	// A token server that is out is not the server of this profile's address.
	if _, token := tokenServer(m.loadErr[secStores]); token {
		said = m.failReason(m.loadErr[secStores])
	}
	w, _ := m.panelSize()
	return style.Failure.Render(ansi.Wordwrap(said+".", max(w, 1), "")) + "\n" +
		hit.Mark("key:r", style.Faint.Render("r tries again"))
}

// failedBody draws a failed load: what could not be read, why, what to do about
// it, and the key that reads again.
func (m Model) failedBody(sec section, what, why, todo string) string {
	w, h := m.contentSize()
	wrap := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(ansi.Wrap(s, max(w, 1), ""), "\n")
	}
	title := "The " + what + " could not be read"
	head, reason, advice := wrap(title), wrap(why), wrap(todo)
	// shell.EmptyState shows nothing but the title in a smaller pane than this.
	centred := h >= 5 && w >= max(24, lipgloss.Width(title))
	rows := h - 1 // the retry line
	if centred {
		rows-- // the title, on one row
	} else {
		rows -= len(head)
	}
	if keep := max(rows-len(advice), 1); len(reason) > keep {
		reason = reason[:keep]
		reason[keep-1] = ansi.Truncate(reason[keep-1], max(w-1, 0), "") + icons.ASCII("…")
	}
	if keep := max(rows-len(reason), 0); len(advice) > keep {
		advice = advice[:keep]
		if keep > 0 {
			advice[keep-1] = ansi.Truncate(advice[keep-1], max(w-1, 0), "") + icons.ASCII("…")
		}
	}
	lines := append(reason, advice...)
	if centred {
		icon := sectionIcon(sec)
		if len(lines)+4 > h {
			icon = ""
		}
		// The keycap makes the line a button too.
		lines = append(lines, "[r] tries again")
		return shell.EmptyState(icon, title, strings.Join(lines, "\n"), w, h)
	}
	lines = append(append(head, lines...), "r tries again")
	// Too short even so: the heading gives way, not the way to retry.
	lines = lines[max(len(lines)-h, 0):]
	for i := range lines {
		lines[i] = ansi.Truncate(style.Faint.Render(lines[i]), max(w, 0), icons.ASCII("…"))
	}
	return strings.Join(lines, "\n")
}

func sectionIcon(sec section) string {
	ic := icons.I()
	switch sec {
	case secStores:
		return ic.Store
	case secModel:
		return ic.Model
	case secTuples:
		return ic.Tuple
	case secChanges:
		return ic.Change
	case secQuery:
		return ic.Query
	}
	return ic.Assert
}
