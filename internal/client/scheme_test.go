package client

import (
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
