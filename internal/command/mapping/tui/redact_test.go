package tui

import (
	"strings"
	"testing"
)

func TestPanelLinesHideSecrets(t *testing.T) {
	out := strings.Join(sanitizedLines(`Get "https://h/a?token=TSEC": refused`), "\n")
	if strings.Contains(out, "TSEC") {
		t.Fatalf("lines = %q", out)
	}
}

// A quoted address can run over a newline, and its second line alone is no
// address to be known by.
func TestPanelLinesHideASecretOverTwoLines(t *testing.T) {
	out := strings.Join(sanitizedLines("Get \"https://h/a?token=ONESEC\nTWOSEC\": refused"), "\n")
	if strings.Contains(out, "ONESEC") || strings.Contains(out, "TWOSEC") {
		t.Fatalf("lines = %q", out)
	}
}
