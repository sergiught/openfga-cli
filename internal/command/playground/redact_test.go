package playground

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestErrorTextMasksSecretsInURLs(t *testing.T) {
	got := errStr(errors.New(`Get "https://fga.example.com/stores?token=t0k3n": boom`))
	if strings.Contains(got, "t0k3n") {
		t.Fatalf("got %q", got)
	}
}

func TestProfileFormMasksURLsUnlessFocused(t *testing.T) {
	const raw = "https://u:pw123@h.io/?token=t0k3n"
	f := buildProfileForm(false, "", 100, false, nil)
	vals := f.Values()
	vals[0] = raw
	f.SetValues(vals)
	view := func() string { return ansi.Strip(f.View()) }
	f.FocusIndex(1)
	if v := view(); strings.Contains(v, "pw123") || strings.Contains(v, "t0k3n") || !strings.Contains(v, "//xxxxx@h.io") {
		t.Fatalf("unfocused field shows the secret:\n%s", v)
	}
	f.FocusIndex(0)
	if v := view(); !strings.Contains(v, raw) {
		t.Fatalf("focused field must show what is edited:\n%s", v)
	}
	if got := f.Values()[0]; got != raw {
		t.Fatalf("value = %q", got)
	}
}
