package client

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/config"
)

func TestAddressWithoutSchemeSaysWhatToAdd(t *testing.T) {
	for _, u := range []string{"api.example.com", "localhost:8080", "127.0.0.1:8080"} {
		_, err := New(config.Resolved{APIURL: u})
		if err == nil || !strings.Contains(err.Error(), "Start the address with https:// or http://") ||
			!strings.Contains(err.Error(), u) {
			t.Errorf("New(%q) = %v", u, err)
		}
	}
}

// Without "://" nothing says where a password in the address ends.
func TestAddressWithoutSchemeAndWithAnAtIsLeftOut(t *testing.T) {
	for _, u := range []string{"admin:pw@host:8080", "admin@host", "//admin:pw@host"} {
		_, err := New(config.Resolved{APIURL: u})
		if err == nil || !strings.Contains(err.Error(), "Start the address with https:// or http://") ||
			strings.Contains(err.Error(), "@") || strings.Contains(err.Error(), "admin") {
			t.Errorf("New(%q) = %v", u, err)
		}
	}
}

// A password written as it is in the address can stop it from parsing, and the
// parse error quotes all of it.
func TestAddressThatDoesNotParseAndHasAnAtIsLeftOut(t *testing.T) {
	for _, u := range []string{
		"https://u:PWaa/SLASH@h",
		"https://u:PWaa#HASH@h",
		"https://u:PWaa?QUERY@h",
		"https://u:PWaa SPACE@h",
	} {
		_, err := New(config.Resolved{APIURL: u})
		if err == nil {
			t.Fatalf("New(%q) = nil error", u)
		}
		for e := err; e != nil; e = errors.Unwrap(e) {
			if all := fmt.Sprintf("%s %+v", e, e); strings.Contains(all, "PWaa") {
				t.Errorf("New(%q) tells the password: %s", u, all)
			}
		}
		if got := err.Error(); !strings.Contains(got, "API URL") || !strings.Contains(got, "%2F") || !strings.Contains(got, "%20") {
			t.Errorf("New(%q) = %q, want what to do", u, got)
		}
	}
}

// "https://u:12/x@h" parses, with u:12 as the server and the rest of the
// password in the path.
func TestAddressWithAnAtAfterTheServerIsMalformed(t *testing.T) {
	for _, u := range []string{"https://u:12/PWaa@h", "https://u:12?PWaa@h", "https://u:12#PWaa@h"} {
		_, err := New(config.Resolved{APIURL: u})
		if err == nil || strings.Contains(err.Error(), "PWaa") || !strings.Contains(err.Error(), "API URL") {
			t.Errorf("New(%q) error = %v, want the address refused and left out", u, err)
		}
	}
}
