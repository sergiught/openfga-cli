package configcmd

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"syscall"

	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/config"
)

// causeOf names why the connection test failed, with a sentence for it where
// there is more to say. The raw reason is shown under both.
func causeOf(err error, method string) (head, sentence string) {
	// The sign-in asks a second server, which the person has to know about.
	rejected := clierr.IsTokenExchangeRejection(err)
	token := !rejected && clierr.ConnToTokenEndpoint(err)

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
	case status == http.StatusUnauthorized && (method == "" || method == config.AuthNone):
		return "Sign-in refused", "The server asks you to sign in."
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "Sign-in refused", "The server did not accept your credentials."
	case status == http.StatusNotFound || errors.As(err, &syntax) || errors.As(err, &shape):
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
		return "Unknown address", "The host name could not be found."
	case errors.Is(err, syscall.ECONNREFUSED):
		if token {
			return "Connection refused", "Nothing accepted the connection at the token endpoint."
		}
		return "Connection refused", "Nothing accepted the connection at the server's address."
	}
	return "Couldn't connect", ""
}
