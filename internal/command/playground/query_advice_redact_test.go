package playground

import (
	"errors"
	"strings"
	"testing"
)

func TestOtherFailuresHideSecrets(t *testing.T) {
	got := otherFailures(errors.New(`Post "https://i/t?client_secret=QSEC": refused`))
	if strings.Contains(got, "QSEC") {
		t.Fatalf("lines = %q", got)
	}
}
