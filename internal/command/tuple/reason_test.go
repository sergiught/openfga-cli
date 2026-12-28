package tuple

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestFailureReasonHidesSecrets(t *testing.T) {
	err := &url.Error{Op: "Post", URL: "https://i/t?client_secret=QSEC", Err: errors.New("refused")}
	if got := failureReason(err); strings.Contains(got, "QSEC") {
		t.Fatalf("reason = %q", got)
	}
}
