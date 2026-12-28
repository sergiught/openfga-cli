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
