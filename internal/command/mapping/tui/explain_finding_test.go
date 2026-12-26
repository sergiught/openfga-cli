package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestALoadErrorNamesTheFieldItIsAbout(t *testing.T) {
	for src, want := range map[string]string{
		"foo: bar\n":  "version: is required",
		"rules: []\n": "version: is required",
	} {
		path := filepath.Join(t.TempDir(), "mapping.yaml")
		writeFile(t, path, src)
		o, err := openPath(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		h := newWsHarness(t, o, Options{})
		h.resize(150, 42)
		for _, key := range []string{"1", "2", "3"} {
			h.press(key)
			want := want
			if key == "2" { // Check words a row its own way
				want = strings.Replace(want, ": ", " — ", 1)
			}
			if v := spaced(h.view()); !strings.Contains(v, want) {
				t.Errorf("%q pane %s lacks %q:\n%s", src, key, want, h.view())
			}
		}
	}
}
