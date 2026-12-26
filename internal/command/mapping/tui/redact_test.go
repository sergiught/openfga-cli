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
