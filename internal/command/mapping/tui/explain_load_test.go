package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

const unknownField = `version: "1"
rules:
  - name: a
    when: input.type == "x"
    owner: me
`

func TestAFileThatDoesNotLoadShowsWhereAndWhy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mapping.yaml")
	writeFile(t, path, unknownField)
	o, err := openPath(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	h := newWsHarness(t, o, Options{})
	h.resize(150, 42)
	for _, key := range []string{"1", "2"} {
		h.press(key)
		v := spaced(h.view())
		if !strings.Contains(v, "line 5:5") || !strings.Contains(v, `unknown field "owner"`) {
			t.Errorf("pane %s does not say where the file fails:\n%s", key, h.view())
		}
		// The panel would show an empty mapping, which is not this file.
		for _, bad := range []string{"rules: []", "show preview", "tuples appear here"} {
			if strings.Contains(v, bad) {
				t.Errorf("pane %s shows %q for a file it could not read:\n%s", key, bad, h.view())
			}
		}
	}
}
