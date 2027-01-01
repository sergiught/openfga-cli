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

// A quoted address can run over a newline.
func TestOtherFailuresHideASecretThatRunsOverALine(t *testing.T) {
	for _, address := range []string{
		"https://i/t?client_secret=QSEC\nTAIL",
		"https://ann:QSEC\nTAIL@i/t",
	} {
		got := otherFailures(errors.New("Post \"" + address + "\": refused"))
		if strings.Contains(got, "QSEC") || strings.Contains(got, "TAIL") {
			t.Errorf("lines = %q", got)
		}
	}
}
