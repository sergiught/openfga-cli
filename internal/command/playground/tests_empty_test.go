package playground

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

const folderButton = "Open this folder's tests"

// testFolder makes a folder with the manifest and one test file, whose second
// test fails.
func testFolder(t *testing.T, manifest string) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
	}
	write("ofga.yaml", manifest)
	write("model.fga", "model\n  schema 1.1\ntype user\ntype doc\n  relations\n    define viewer: [user]\n")
	write("docs.test.yaml", `tests:
  - name: anne-reads
    tuples:
      - user: user:anne
        relation: viewer
        object: doc:a
    check:
      - user: user:anne
        object: doc:a
        assertions:
          viewer: true
  - name: bob-reads
    check:
      - user: user:bob
        object: doc:a
        assertions:
          viewer: true
`)
	return dir
}

const goodManifest = "version: 1\nmodel: model.fga\ntests:\n  - docs.test.yaml\n"

// onTests is the Tests section of a playground started where the test is.
func onTests(t *testing.T, w, h int) Model {
	t.Helper()
	configtest.Isolate(t)
	cl, _ := openfga.NewClient("http://127.0.0.1:1")
	var tm tea.Model = newModel(context.Background(), cli.New(log.New(io.Discard), config.New(), "test"), cl, "", "")
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return press(t, tm.(Model), "8")
}

// opened presses k and waits for the folder's tests to have run.
func opened(t *testing.T, m Model, k string) Model {
	t.Helper()
	tm, cmd := m.Update(key(k))
	return drive(t, tm, nil, cmd, "the folder's tests", func(m Model) bool { return len(m.wb.results) > 0 && !m.wb.running }).(Model)
}

func TestNoTestsSaysHowToGetSome(t *testing.T) {
	for _, size := range [][2]int{{141, 38}, {80, 24}} {
		t.Chdir(t.TempDir())
		view := plainView(onTests(t, size[0], size[1]))
		for _, want := range []string{
			"No tests here yet",
			"A test file holds its own tuples and the answers you expect.",
			"ofga model test init", "makes a starter folder",
			"ofga model test --playground", "opens it here",
		} {
			assert.Contains(t, view, want, "%dx%d", size[0], size[1])
		}
		assert.NotContains(t, view, folderButton)
	}
}

func TestFolderTestsOpenWithEnter(t *testing.T) {
	dir := testFolder(t, goodManifest)
	sub := filepath.Join(dir, "sub")
	require.NoError(t, os.Mkdir(sub, 0o700))
	for name, start := range map[string]string{"in the folder": dir, "below it": sub} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(start)
			m := onTests(t, 80, 24)
			require.Contains(t, plainView(m), folderButton)
			require.Contains(t, plainView(m), "↵ open")

			m = opened(t, m, "enter")
			view := plainView(m)
			assert.Contains(t, view, "anne-reads")
			assert.NotContains(t, view, folderButton)
			// As "model test --playground" does, it lands on the failure.
			path, test := m.selectedTest()
			assert.Equal(t, "docs/bob-reads", test, path)
		})
	}
}

func TestFolderTestsOpenWithEnterFromTheSidebar(t *testing.T) {
	t.Chdir(testFolder(t, goodManifest))
	m := onTests(t, 141, 38)
	m.focus = shell.FocusSidebar
	m = opened(t, m, "enter")
	assert.Contains(t, plainView(m), "anne-reads")
	assert.Equal(t, shell.FocusPanel, m.focus)
}

// The footer's "↵ open" is the key too, from the sidebar as well.
func TestFolderTestsOpenWithTheFooterHintFromTheSidebar(t *testing.T) {
	t.Chdir(testFolder(t, goodManifest))
	m := onTests(t, 141, 38)
	m.focus = shell.FocusSidebar
	tm, cmd := clickFooter(t, m, "↵ open")
	m = drive(t, tm, nil, cmd, "the folder's tests", func(m Model) bool { return len(m.wb.results) > 0 && !m.wb.running }).(Model)
	assert.Contains(t, plainView(m), "anne-reads")
}

func TestFolderTestsOpenWithAPress(t *testing.T) {
	t.Chdir(testFolder(t, goodManifest))
	m := onTests(t, 141, 38)
	x, y := cellOf(t, m, folderButton)
	m.guard = hit.Repeat{}
	tm, cmd := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
	tm, release := tm.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: x, Y: y})
	cmd = tea.Batch(cmd, release)
	m = drive(t, tm, nil, cmd, "the folder's tests", func(m Model) bool { return len(m.wb.results) > 0 && !m.wb.running }).(Model)
	assert.Contains(t, plainView(m), "anne-reads")
}

func TestFolderTestsThatCannotBeReadAreSaid(t *testing.T) {
	t.Chdir(testFolder(t, "version: 1\nmodel: gone.fga\ntests:\n  - docs.test.yaml\n"))
	m := onTests(t, 141, 38)
	m = press(t, m, "enter")
	view := plainView(m)
	assert.Contains(t, view, "Could not open this folder's tests")
	assert.Contains(t, view, folderButton, "it can be tried again")
}

// The sandbox runs tests against the open store's model and swaps them with the
// store, so a folder's tests have no place there.
func TestSandboxDoesNotOfferTheFolderTests(t *testing.T) {
	t.Chdir(testFolder(t, goodManifest))
	m, _, _ := newTestSandbox(t)
	var tm tea.Model = m
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 141, Height: 38})
	assert.NotContains(t, plainView(press(t, tm.(Model), "8")), folderButton)
}

func TestSeededPlaygroundStartsInTheTests(t *testing.T) {
	configtest.Isolate(t)
	ws, err := modeltest.LoadWorkspace(testFolder(t, goodManifest))
	require.NoError(t, err)
	cl, _ := openfga.NewClient("http://127.0.0.1:1")
	var tm tea.Model = newSeededModel(context.Background(), cli.New(log.New(io.Discard), config.New(), "test"), SeedOptions{
		Client: cl, StoreID: "s", ModelID: "mdl", Endpoint: "http://127.0.0.1:1", Workspace: ws,
		Results: []modeltest.TestResult{{Name: "docs/anne-reads", Passed: true}, {Name: "docs/bob-reads", Passed: true}},
	})
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 141, Height: 38})
	m := tm.(Model)
	before := m.wb.treeSel
	m = press(t, m, "down")
	assert.Equal(t, secTestResults, m.section, "the arrow stays in the section")
	assert.Equal(t, before+1, m.wb.treeSel)
	assert.NotEmpty(t, strings.TrimSpace(plainView(m)))
}
