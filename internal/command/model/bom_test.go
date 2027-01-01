package model

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const bom = "\ufeff"

// A byte order mark is no part of the model: it is read past, and stays in a
// file that is saved again.
func TestAModelFileWithAByteOrderMark(t *testing.T) {
	data, err := os.ReadFile(optimizeReference)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"model.fga":  string(data),
		"model.json": `{"schema_version":"1.1","type_definitions":[{"type":"user"}]}`,
		"model":      `{"schema_version":"1.1","type_definitions":[{"type":"user"}]}`,
	} {
		js, err := modelInputToJSON([]byte(bom+body), name)
		if err != nil || strings.Contains(string(js), bom) || !strings.HasPrefix(strings.TrimSpace(string(js)), "{") {
			t.Errorf("%s: %v %.20q", name, err, js)
		}
	}

	p := filepath.Join(t.TempDir(), "model.fga")
	if err := os.WriteFile(p, []byte(bom+string(data)), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, err := runOptimize(t, "", false, p, "--write")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, bom) {
		t.Errorf("the mark is in the diff:\n%q", out)
	}
	written, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(written), bom+"model") || strings.Count(string(written), bom) != 1 {
		t.Errorf("want the mark kept once: %.20q", written)
	}
}
