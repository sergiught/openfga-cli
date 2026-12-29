package modeltest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// A workspace of one test file picks up its fixtures anew too.
func TestReloadOfOneFileFindsNewFixtures(t *testing.T) {
	for name, opts := range map[string]WorkspaceOptions{"manifest": {}, "flags": {Model: "model.fga"}} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, body string) {
				t.Helper()
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
			}
			write("model.fga", "model\n  schema 1.1\ntype user\ntype document\n  relations\n    define viewer: [user]\n")
			write("ofga.yaml", "version: 1\nmodel: model.fga\nfixtures: [\"*.tuples.yaml\"]\ntests: [\"*.test.yaml\"]\n")
			write("a.tuples.yaml", "- user:anne viewer document:1\n")
			write("a.test.yaml", "tests:\n  - name: t\n    fixtures: [a]\n    check:\n      - user: user:anne\n        object: document:1\n        assertions:\n          viewer: true\n")

			ws, err := LoadWorkspaceWith(filepath.Join(dir, "a.test.yaml"), opts)
			require.NoError(t, err)
			require.Len(t, ws.Fixtures, 1)

			write("b.tuples.yaml", "- user:bob viewer document:1\n")
			ws, err = Reload(ws)
			require.NoError(t, err)
			require.Len(t, ws.Fixtures, 2)
			require.Len(t, ws.TestFiles, 1)
		})
	}
}

// What a flag did not give still comes from the manifest, also after an edit.
func TestReloadReadsTheManifestUnderTheFlags(t *testing.T) {
	const model = "model\n  schema 1.1\ntype user\n"
	const test = "tests:\n  - name: t\n    check:\n      - user: user:anne\n        object: document:1\n        assertions:\n          viewer: true\n"
	workspace := func(t *testing.T, manifest string) (dir string, write func(name, body string)) {
		t.Helper()
		dir = t.TempDir()
		write = func(name, body string) {
			t.Helper()
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
		}
		for _, name := range []string{"old", "new", "flag"} {
			write(name+".fga", model)
			write(name+".tuples.yaml", "- user:anne viewer document:1\n")
			write(name+".test.yaml", test)
		}
		if manifest != "" {
			write("ofga.yaml", manifest)
		}
		return dir, write
	}
	manifest := func(name string) string {
		return "version: 1\nmodel: " + name + ".fga\nfixtures: [" + name + ".tuples.yaml]\ntests: [" + name + ".test.yaml]\n"
	}
	// used names the model, the fixture and the test file ws has.
	used := func(ws *Workspace) []string {
		got := []string{ws.Manifest.Model}
		for _, path := range ws.Fixtures {
			got = append(got, filepath.Base(path))
		}
		for _, tf := range ws.TestFiles {
			got = append(got, filepath.Base(tf.Path))
		}
		return got
	}

	for name, tc := range map[string]struct {
		opts WorkspaceOptions
		want []string
	}{
		"no flags": {WorkspaceOptions{}, []string{"new.fga", "new.tuples.yaml", "new.test.yaml"}},
		"model":    {WorkspaceOptions{Model: "flag.fga"}, []string{"flag.fga", "new.tuples.yaml", "new.test.yaml"}},
		"fixtures": {WorkspaceOptions{Fixtures: []string{"flag.tuples.yaml"}}, []string{"new.fga", "flag.tuples.yaml", "new.test.yaml"}},
		"tests":    {WorkspaceOptions{Tests: []string{"flag.test.yaml"}}, []string{"new.fga", "new.tuples.yaml", "flag.test.yaml"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir, write := workspace(t, manifest("old"))
			ws, err := LoadWorkspaceWith(dir, tc.opts)
			require.NoError(t, err)
			write("ofga.yaml", manifest("new"))
			for range 2 {
				ws, err = Reload(ws)
				require.NoError(t, err)
				require.Equal(t, tc.want, used(ws))
			}
		})
	}

	t.Run("no manifest", func(t *testing.T) {
		dir, write := workspace(t, "")
		ws, err := LoadWorkspaceWith(dir, WorkspaceOptions{Model: "flag.fga", Tests: []string{"flag.test.yaml"}})
		require.NoError(t, err)
		ws, err = Reload(ws)
		require.NoError(t, err)
		require.Equal(t, []string{"flag.fga", "flag.test.yaml"}, used(ws))

		write("ofga.yaml", manifest("new"))
		ws, err = Reload(ws)
		require.NoError(t, err)
		require.Equal(t, []string{"flag.fga", "new.tuples.yaml", "flag.test.yaml"}, used(ws))
	})

	t.Run("manifest gone", func(t *testing.T) {
		dir, _ := workspace(t, manifest("old"))
		ws, err := LoadWorkspaceWith(dir, WorkspaceOptions{Model: "flag.fga"})
		require.NoError(t, err)
		require.NoError(t, os.Remove(filepath.Join(dir, "ofga.yaml")))
		_, err = Reload(ws)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}
