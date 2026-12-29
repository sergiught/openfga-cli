package tui

import (
	"context"
	"os"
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
	if got := h.toastText(); !strings.Contains(flat(got), flat("model.fga, found beside the file. m changes it.")) {
		t.Errorf("toast = %q\n%s", got, h.view())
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

// The toast names the file that was loaded, which is not one in the folder the
// program was started from.
func TestTheToastNamesTheModelBesideAFileInAnotherFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "sub", "model.fga"), twoTypeModel)
	t.Chdir(dir)
	h := newWsHarness(t, opened{path: filepath.Join("sub", "mapping.yaml"), doc: &mapping.Document{}}, Options{Dir: dir})
	h.resize(130, 40)
	h.cmds = append(h.cmds, h.w.Init())
	h.run()
	if got := h.toastText(); !strings.Contains(flat(got), flat("Using sub/model.fga, found beside the file.")) {
		t.Fatalf("toast = %q", got)
	}
}

// A model.fga that starts with "module" is one part of a modular model, not the
// model, so the question is asked.
func TestAModulePartBesideTheFileIsNotTakenAsTheModel(t *testing.T) {
	h := openBeside(t, map[string]string{"model.fga": "# the organizations\n\nmodule core\n\ntype user\n"}, Options{})
	if h.w.overlay == nil || h.w.model.path != "" || h.w.sess.Index != nil {
		t.Fatalf("model = %q\n%s", h.w.model.label, h.view())
	}
}
