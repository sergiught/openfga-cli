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

// The token request fails with the token URL quoted in its error, on the first
// call.
func TestTokenURLThatMayHoldAPasswordIsLeftOut(t *testing.T) {
	for _, method := range []string{config.AuthClientCredentials, config.AuthPrivateKeyJWT} {
		for _, u := range []string{"https://u:PWaa/SLASH@idp", "https://u:PWaa SPACE@idp", "https://u:12/PWaa@idp", "u:PWaa@idp"} {
			_, err := New(config.Resolved{APIURL: "https://h", Auth: config.Auth{
				Method: method, ClientID: "id", ClientSecret: "s", PrivateKey: "-", Audience: "a", TokenURL: u,
			}})
			if err == nil || strings.Contains(err.Error(), "PWaa") || !strings.Contains(err.Error(), "token URL") {
				t.Errorf("New(%s, token URL %q) error = %v, want the address refused and left out", method, u, err)
			}
		}
	}
}

// The request would fail with "unsupported protocol scheme", all of it quoted.
// A "://" further on is not the scheme.
func TestAnAddressStartsWithItsScheme(t *testing.T) {
	for raw, quoted := range map[string]string{
		"idp/token?client_secret=PRE SEC":                          ` "idp/token?******"`,
		"idp/token?client_secret=PRE SEC&next=https://example.com": ` "idp/token?******&******"`,
		"idp/token?client_secret=PRE SEC&next=https://u@h":         "",
		"ftp://idp/token?client_secret=PRE SEC":                    ` "ftp://idp/token?******"`,
	} {
		want := "invalid %s" + quoted + ". Start the address with https:// or http://"
		_, err := New(config.Resolved{APIURL: raw})
		if err == nil || err.Error() != fmt.Sprintf(want, "API URL") {
			t.Errorf("New(API URL %q) error = %v, want %s", raw, err, want)
		}
		_, err = New(config.Resolved{APIURL: "https://h", Auth: config.Auth{
			Method: config.AuthClientCredentials, ClientID: "id", ClientSecret: "s", TokenURL: raw,
		}})
		if err == nil || err.Error() != fmt.Sprintf(want, "token URL") {
			t.Errorf("New(token URL %q) error = %v, want %s", raw, err, want)
		}
	}
	if _, err := New(config.Resolved{APIURL: "HTTPS://h"}); err != nil {
		t.Errorf("a scheme in capitals is refused: %v", err)
	}
}

func TestTokenURLWithAnAtInItsQueryIsAccepted(t *testing.T) {
	_, err := New(config.Resolved{APIURL: "https://h", Auth: config.Auth{
		Method: config.AuthClientCredentials, ClientID: "id", ClientSecret: "s", Audience: "a",
		TokenURL: "https://issuer/token?login_hint=anne@example.com",
	}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAddressWithoutSchemeIsQuotedWithoutItsSecret(t *testing.T) {
	_, err := New(config.Resolved{APIURL: "h:8080?token=PRE SEC"})
	if err == nil || strings.Contains(err.Error(), "SEC") {
		t.Fatalf("New() error = %v", err)
	}
}

// The SDK's API errors have the address unquoted, where a space would end it.
// A request for "/" takes the query of the API URL.
func TestAnAddressHasNoRawSpaceInItsQuery(t *testing.T) {
	const raw = "https://h/?token=PRE SEC"
	if _, err := New(config.Resolved{APIURL: raw}); err == nil || err.Error() != "invalid API URL: write a space in the query as %20" {
		t.Errorf("New(API URL) error = %v", err)
	}
	_, err := New(config.Resolved{APIURL: "https://h", Auth: config.Auth{
		Method: config.AuthClientCredentials, ClientID: "id", ClientSecret: "s", TokenURL: raw,
	}})
	if err == nil || err.Error() != "invalid token URL: write a space in the query as %20" {
		t.Errorf("New(token URL) error = %v", err)
	}
	if _, err := New(config.Resolved{APIURL: "https://h/my path"}); err != nil {
		t.Errorf("a space in the path is refused: %v", err)
	}
}

// The parser's reason quotes a piece of the address, and the SDK's error repeats it.
func TestAnAddressThatCannotBeParsedIsRefusedWithoutItsPieces(t *testing.T) {
	for raw, want := range map[string]string{
		"https://h/#access_token=%PW":      "invalid URL escape",
		"https://u:pw@h/#access_token=%PW": "invalid URL escape",
		"https://h/%PW":                    "invalid URL escape",
		"https://h:PWaa/x":                 "invalid port",
		"https://h h/x":                    "invalid character",
	} {
		if _, err := New(config.Resolved{APIURL: raw}); err == nil || err.Error() != "invalid API URL: "+want {
			t.Errorf("New(API URL %q) = %v, want %s", raw, err, want)
		}
		_, err := New(config.Resolved{APIURL: "https://h", Auth: config.Auth{
			Method: config.AuthClientCredentials, ClientID: "id", ClientSecret: "s", TokenURL: raw,
		}})
		if err == nil || err.Error() != "invalid token URL: "+want {
			t.Errorf("New(token URL %q) = %v, want %s", raw, err, want)
		}
	}
}
