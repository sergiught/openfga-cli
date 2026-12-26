package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

// openBeside opens a mapping as the program does, with the named files beside
// it.
func openBeside(t *testing.T, files map[string]string, opts Options) *wsHarness {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		writeFile(t, filepath.Join(dir, name), src)
	}
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name: "r", When: "true",
		Tuples: []mapping.Tuple{{User: "user:a", Relation: "member", Object: "organization:b"}},
	}}}
	h := newWsHarness(t, opened{path: filepath.Join(dir, "mapping.yaml"), doc: d}, opts)
	h.cmds = append(h.cmds, h.w.Init())
	h.run()
	return h
}

func TestAModelFGABesideTheFileIsUsedWithoutAsking(t *testing.T) {
	h := openBeside(t, map[string]string{"model.fga": twoTypeModel}, Options{})
	if h.w.overlay != nil {
		t.Fatalf("still asked:\n%s", h.view())
	}
	if h.w.model.label != "model ./model.fga (2 types)" {
		t.Fatalf("model in use: %q", h.w.model.label)
	}
	view := plain(h.view())
	for _, want := range []string{"model.fga", "Using ./model.fga, found beside the file. m changes it."} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q:\n%s", want, view)
		}
	}
	h.press("m")
	if h.w.overlay == nil || !strings.Contains(h.view(), "Check against a model") {
		t.Fatalf("m did not offer the models:\n%s", h.view())
	}
}

func TestABrokenModelFGAIsSaidAndTheQuestionAsked(t *testing.T) {
	h := openBeside(t, map[string]string{"model.fga": "type user\n  relations\n   nonsense [[["}, Options{})
	if h.w.overlay == nil || h.w.model.label != noModel {
		t.Fatalf("no question, model %q:\n%s", h.w.model.label, h.view())
	}
	if view := plain(h.view()); !strings.Contains(view, "Could not read the model") {
		t.Errorf("does not say what is wrong:\n%s", view)
	}
}

func TestAModelJSONAloneStillAsks(t *testing.T) {
	h := openBeside(t, map[string]string{"model.json": `{"schema_version":"1.1","type_definitions":[{"type":"user"}]}`}, Options{})
	if h.w.overlay == nil || h.w.model.label != noModel {
		t.Fatalf("no question, model %q", h.w.model.label)
	}
}

func TestAModelNamedByFlagGoesBeforeTheFileBeside(t *testing.T) {
	opts := storeOpts(func(context.Context) (*openfga.AuthorizationModel, error) { return testModel(), nil })
	opts.ModelByFlag = true
	h := openBeside(t, map[string]string{"model.fga": twoTypeModel}, opts)
	if h.w.overlay != nil || !strings.HasPrefix(h.w.model.label, "store model") {
		t.Fatalf("model in use: %q\n%s", h.w.model.label, h.view())
	}
}
