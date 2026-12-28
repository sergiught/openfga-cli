package cli

import (
	"strings"
	"testing"
)

func TestRedactedURL(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"https://fga.example.com", "https://fga.example.com"},
		{"https://tok@fga.example.com", "https://xxxxx@fga.example.com"},
		{"admin:pw@host:8080", "<malformed URL hidden>"},
		// These parse with "u:12" as the server.
		{"https://u:12/PWaa@h", "<malformed URL hidden>"},
		{"https://u:12?PWaa@h", "<malformed URL hidden>"},
		{"https://svc:s3cr3t@fga.example.com", "https://svc:xxxxx@fga.example.com"},
		// url.Parse rejects this, but `profiles set api_url` stores it as-is.
		{"https://svc:s3cr3t@fga.example.com/%zz", "<malformed URL hidden>"},
		{"not a url %zz", "not a url %zz"},
		{"https://fga.example.com/?b=1&client_secret=s3cr3t&token=t0k3n", "https://fga.example.com/?b=1&client_secret=******&token=******"},
		{"https://svc:pw@fga.example.com/?token=t0k3n", "https://svc:xxxxx@fga.example.com/?token=******"},
	} {
		if got := RedactedURL(tc.in); got != tc.want {
			t.Errorf("RedactedURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRedactedURLHidesASecretThatHoldsASpace(t *testing.T) {
	got := RedactedURL("https://issuer/token?client_secret=PRE SEC")
	if want := "https://issuer/token?client_secret=******"; got != want {
		t.Fatalf("RedactedURL = %q, want %q", got, want)
	}
}

func TestRedactedURLHidesAnOpaqueAddressAndAUserWithAnEmptyPassword(t *testing.T) {
	for _, raw := range []string{"admin:SEC@h:8080/path?next=https://example.com", "https://SEC:@h/x"} {
		if got := RedactedURL(raw); strings.Contains(got, "SEC") {
			t.Errorf("RedactedURL(%q) = %q", raw, got)
		}
	}
}
