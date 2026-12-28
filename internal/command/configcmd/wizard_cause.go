package configcmd

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"syscall"

	openfga "github.com/sergiught/go-openfga/openfga"
	"golang.org/x/oauth2"

	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
)

// testResult is what the connection test found out, as far as it knows.
type testResult int

const (
	testNotRun testResult = iota // or still running
	testPassed
	testNoAnswer // nothing came back from the server
	testRefused  // the sign-in was turned down
	testNoSignIn // the server wants a sign-in and none was made
	testFailed   // anything else
)

func (m *wizardModel) testResult() testResult {
	switch {
	case !m.probed:
		return testNotRun
	case m.connErr == nil:
		return testPassed
	}
	head, sentence := causeOf(m.connErr, cmp.Or(m.envMethod, m.values.auth.Method))
	// A silent token endpoint says nothing about the server.
	token := clierr.ConnToTokenEndpoint(m.connErr)
	var network *net.OpError
	switch {
	case sentence == testSubtitle[testNoSignIn]:
		return testNoSignIn
	case head == "Sign-in refused":
		return testRefused
	case token || head == "Not an OpenFGA API":
		return testFailed
	case head == "Connection refused" || head == "Unknown address" || head == "No answer in time" ||
		errors.As(m.connErr, &network):
		return testNoAnswer
	}
	return testFailed
}

// causeOf names why the connection test failed, with a sentence for it where
// there is more to say. The raw reason is shown under both.
func causeOf(err error, method string) (head, sentence string) {
	// The sign-in asks a second server, which the person has to know about.
	answered := clierr.IsTokenExchangeRejection(err)
	rejected := answered
	token := !rejected && clierr.ConnToTokenEndpoint(err)

	if answered {
		switch code := tokenStatus(err); code {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
		case http.StatusNotFound:
			return "Sign-in failed", "The token endpoint answered 404 Not Found, so check the token URL."
		case 0:
			return "Sign-in failed", "The token endpoint answered with an error."
		default:
			return "Sign-in failed", fmt.Sprintf("The token endpoint answered with an error: %d %s.", code, http.StatusText(code))
		}
	}

	var refusal *openfga.ErrorResponse
	status := 0
	if !rejected && errors.As(err, &refusal) {
		status = refusal.StatusCode()
	}
	var dns *net.DNSError
	var timeout net.Error
	var syntax *json.SyntaxError
	var shape *json.UnmarshalTypeError
	var file *fs.PathError
	switch {
	case rejected:
		return "Sign-in refused", "The token endpoint did not accept your credentials."
	case (status == http.StatusUnauthorized || status == http.StatusForbidden) && (method == "" || method == config.AuthNone):
		return "Sign-in needed", "The server asks you to sign in."
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "Sign-in refused", "The server did not accept your credentials."
	case status == http.StatusNotFound || errors.As(err, &syntax) || errors.As(err, &shape) || errors.Is(err, client.ErrNotOpenFGA):
		return "Not an OpenFGA API", "Something answered, but not as an OpenFGA server does."
	case errors.As(err, &file):
		return "Can't read the key file", ""
	case errors.As(err, &timeout) && timeout.Timeout():
		if token {
			return "No answer in time", "The token endpoint did not answer."
		}
		return "No answer in time", "The server did not answer."
	case errors.As(err, &dns):
		if token {
			return "Unknown address", "The token endpoint's host name could not be found."
		}
		if !dns.IsNotFound {
			// The look-up failed: the name itself may well be right.
			return "Unknown address", "The host name could not be found."
		}
		return "Unknown address", noSuchHost(dns)
	case errors.Is(err, syscall.ECONNREFUSED):
		if token {
			return "Connection refused", "Nothing accepted the connection at the token endpoint."
		}
		return "Connection refused", "Nothing accepted the connection at the server's address."
	}
	return "Couldn't connect", ""
}

// noSuchHost names the server's host name that nobody knows.
func noSuchHost(dns *net.DNSError) string {
	return "No server is known as " + style.SanitizeTerminal(dns.Name) + ". Check the address."
}

// The SDK's own token exchange reports the status only in its message.
var tokenAnswer = regexp.MustCompile(`token endpoint returned (\d{3})`)

// tokenStatus is what the token endpoint answered, 0 when err does not say.
func tokenStatus(err error) int {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) && re.Response != nil {
		return re.Response.StatusCode
	}
	if found := tokenAnswer.FindStringSubmatch(err.Error()); found != nil {
		code, _ := strconv.Atoi(found[1])
		return code
	}
	return 0
}
