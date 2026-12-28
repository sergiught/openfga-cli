package client

import (
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/config"
)

// The advice about escaping is for a password that stops the address being read.
func TestABadPortIsNotBlamedOnThePassword(t *testing.T) {
	for _, u := range []string{"http://admin:secret@localhost:80x", "http://admin@localhost:80x/path"} {
		_, err := New(config.Resolved{APIURL: u})
		if err == nil || !strings.Contains(err.Error(), "invalid port") ||
			strings.Contains(err.Error(), "%40") || strings.Contains(err.Error(), "secret") {
			t.Errorf("New(%q) = %v", u, err)
		}
	}
	for _, u := range []string{"http://admin:se/cret@localhost:8080", "http://admin:se cret@localhost:8080"} {
		_, err := New(config.Resolved{APIURL: u})
		if err == nil || !strings.Contains(err.Error(), "%40") || strings.Contains(err.Error(), "cret@") {
			t.Errorf("New(%q) = %v", u, err)
		}
	}
}
