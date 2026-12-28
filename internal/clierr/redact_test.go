package clierr

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestFriendlyMasksSecretsInURLs(t *testing.T) {
	err := errors.New(`Post "https://svc:pw123@issuer/token?client_secret=s3cr3t": boom`)
	got := Friendly(err) + NewEnvelope(err).Error.Message
	if strings.Contains(got, "s3cr3t") || strings.Contains(got, "pw123") || !strings.Contains(got, "?******") {
		t.Fatalf("got %q", got)
	}
}

// The lines after the first are details of their own, so that an address split
// between two of them could no longer be told.
func TestEnvelopeMasksAnAddressQuotedAcrossLines(t *testing.T) {
	b, err := json.Marshal(NewEnvelope(errors.New("failed for \"https://h/?token=PRE\nSEC\"\nsecond line")))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); strings.Contains(got, "SEC") || !strings.Contains(got, `{"message":"second line"}`) {
		t.Fatalf("got %s", got)
	}
}

func TestMarshalledEnvelopeHidesSecretsEverywhere(t *testing.T) {
	cause := errors.New(`token endpoint returned 401: Post "https://issuer/token?client_secret=QSEC": refused`)
	err := WithDetails(fmt.Errorf("failed\nfor https://issuer/?token=LSEC: %w", cause),
		map[string]any{"problem": "https://u:PSEC@h", "nested": []string{"https://h/?token=NSEC"}})
	for _, e := range []error{cause, err} {
		b, merr := json.Marshal(NewEnvelope(e))
		if merr != nil {
			t.Fatal(merr)
		}
		for _, secret := range []string{"QSEC", "LSEC", "PSEC", "NSEC"} {
			if strings.Contains(string(b), secret) {
				t.Errorf("%s in %s", secret, b)
			}
		}
	}
}
