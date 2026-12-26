package model

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/modeltest"
)

func TestResolveWatchRootUsesDiscoveredWorkspaceEvenWhenManifestIsMalformed(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ofga.yaml"), []byte("version: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(dir, "nested", "deeper")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	root, err := resolveWatchRoot(nested, modeltest.WorkspaceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if root != dir {
		t.Fatalf("watch root = %q, want discovered workspace %q", root, dir)
	}
}

// The watched directory, a workspace that does not load and a run that fails
// all put text from outside on the screen.
func TestWatchPrintsOutsideTextHarmlessly(t *testing.T) {
	dir := t.TempDir()
	model := "model\n  schema 1.1\ntype user\ntype document\n  relations\n    define viewer: [user]\n"
	test := "model: ./model.fga\ntests:\n  - name: t\n    check:\n      - user: user:anne\n        object: document:1\n        assertions:\n          viewer: false\n"
	for name, body := range map[string]string{"model.fga": model, "t.test.yaml": test} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		root, path, run string
	}{
		"header":     {root: hostile, path: filepath.Join(dir, "t.test.yaml")},
		"load error": {root: dir, path: filepath.Join(dir, hostile)},
		"run error":  {root: dir, path: filepath.Join(dir, "t.test.yaml"), run: hostile + "["},
	} {
		t.Run(name, func(t *testing.T) {
			var b bytes.Buffer
			cmd := &cobra.Command{}
			cmd.SetContext(context.Background())
			cmd.SetOut(&b)
			cmd.SetErr(&b)
			runOnceForWatch(cmd, &cli.CLI{}, tc.root, tc.path, modeltest.WorkspaceOptions{}, watchConfig{run: tc.run})
			assertHarmless(t, b.String())
			if tc.run != "" && !strings.Contains(b.String(), "invalid --run glob") {
				t.Errorf("the run itself should have failed:\n%q", b.String())
			}
		})
	}
}
