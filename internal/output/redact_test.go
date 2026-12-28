package output

import (
	"bytes"
	"strings"
	"testing"
)

func TestDiagnosticLinesHideSecrets(t *testing.T) {
	var b bytes.Buffer
	const msg = `Post "https://i/t?client_secret=QSEC": refused`
	Errorf(&b, "%s", msg)
	Warnf(&b, "%s", msg)
	Hintf(&b, "%s", msg)
	if strings.Contains(b.String(), "QSEC") {
		t.Fatalf("printed:\n%s", b.String())
	}
}
