package clierr

import (
	"errors"
	"strings"
	"testing"
)

func TestFriendlyMasksSecretsInURLs(t *testing.T) {
	err := errors.New(`Post "https://svc:pw123@issuer/token?client_secret=s3cr3t": boom`)
	got := Friendly(err) + NewEnvelope(err).Error.Message
	if strings.Contains(got, "s3cr3t") || strings.Contains(got, "pw123") || !strings.Contains(got, "client_secret=******") {
		t.Fatalf("got %q", got)
	}
}
