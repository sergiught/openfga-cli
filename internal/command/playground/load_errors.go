package playground

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/style"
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
	m.connLost = isConnErr(err)
	switch {
	case err == nil:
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
	if m.connLost || m.answer != answerOK {
		m.connLost, m.answer = false, answerNone
	}
}

// connState is the connection pill's look and words.
func (m Model) connState() (shell.ConnState, string) {
	switch {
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

func reachedServer(err error) bool {
	var apiErr *openfga.ErrorResponse
	return errors.As(err, &apiErr) || notJSON(err)
}

// notJSON reports a reply that was not the API's, as a wrong API URL gets.
func notJSON(err error) bool {
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		return true
	}
	var apiErr *openfga.ErrorResponse
	return errors.As(err, &apiErr) && apiErr.Response != nil &&
		strings.HasPrefix(apiErr.Response.Header.Get("Content-Type"), "text/html")
}

// failReason is why a load failed, without the request line or Go's decoder
// wording where they say nothing the user can act on.
func (m Model) failReason(err error) string {
	var apiErr *openfga.ErrorResponse
	var syntax *json.SyntaxError
	switch {
	case isConnErr(err):
		return "Can't reach " + safeText(m.activeAPIURL())
	case errors.As(err, &apiErr) && apiErr.Message == "" && apiErr.Code == "" && apiErr.Response != nil:
		return fmt.Sprintf("The server answered %d %s", apiErr.StatusCode(), http.StatusText(apiErr.StatusCode()))
	case errors.As(err, &syntax):
		return "The reply is not JSON"
	}
	return errStr(err)
}

// failAdvice is what to do about it, or "". The playground's own server has no
// profile to edit.
func (m Model) failAdvice(err error) string {
	switch {
	case m.ephemeralProfile != "" && m.profile == m.ephemeralProfile:
		return ""
	case isPermissionErr(err):
		return "Check this profile's sign-in: press 1, then e"
	case notJSON(err):
		return "Is the API URL right? Press 1, then e"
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
	w, h := m.contentSize()
	wrap := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(ansi.Wrap(s, max(w, 1), ""), "\n")
	}
	title := "The " + what + " could not be read"
	head, reason, advice := wrap(title), wrap(m.failReason(err)), wrap(m.failAdvice(err))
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
	advice = advice[:min(len(advice), max(rows-len(reason), 0))]
	lines := append(append(reason, advice...), "[r] try again")
	if centred {
		icon := sectionIcon(sec)
		if len(lines)+3 > h {
			icon = ""
		}
		return shell.EmptyState(icon, title, strings.Join(lines, "\n"), w, h), true
	}
	lines = append(head, lines...)
	// Too short even so: the heading gives way, not the way to retry.
	lines = lines[max(len(lines)-h, 0):]
	for i := range lines {
		lines[i] = ansi.Truncate(style.Faint.Render(lines[i]), max(w, 0), icons.ASCII("…"))
	}
	return strings.Join(lines, "\n"), true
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
	}
	return ic.Assert
}
