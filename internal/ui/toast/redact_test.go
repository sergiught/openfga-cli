package toast

import (
	"strings"
	"testing"
)

func TestToastHidesSecrets(t *testing.T) {
	m := New()
	m.SetWidth(120)
	m.Push(Error, `could not read the store model: Get "https://h/a?token=TSEC": refused`)
	m.PushAction("k", Info, `https://u:PSEC@h`, "open")
	for _, out := range []string{m.View(), m.Line()} {
		if strings.Contains(out, "TSEC") || strings.Contains(out, "PSEC") {
			t.Errorf("secret drawn:\n%s", out)
		}
	}
}
