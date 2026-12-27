package playground

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// folderRun is the Tests section of a folder whose second test fails, run once,
// with that test selected.
func folderRun(t *testing.T, w, h int) (Model, string) {
	t.Helper()
	dir := testFolder(t, goodManifest)
	t.Chdir(dir)
	return opened(t, onTests(t, w, h), "enter"), dir
}

// rerun presses k and waits for the run it starts.
func rerun(t *testing.T, m Model, k string) Model {
	t.Helper()
	tm, cmd := m.Update(key(k))
	return drive(t, tm, nil, cmd, "the run", func(m Model) bool { return !m.wb.running }).(Model)
}

func TestRunningATestAgainSaysHowItWent(t *testing.T) {
	m, dir := folderRun(t, 141, 38)
	assert.NotContains(t, plainView(m), "Ran ", "the first run is not a second one")

	m = rerun(t, m, "t")
	assert.Regexp(t, `Ran bob-reads: still fails, \d+ms`, plainView(m))

	file := filepath.Join(dir, "docs.test.yaml")
	failing, err := os.ReadFile(file)
	require.NoError(t, err)
	passing := []byte("tests:\n  - name: anne-reads\n    check:\n      - user: user:anne\n        object: doc:a\n        assertions: {viewer: false}\n" +
		"  - name: bob-reads\n    check:\n      - user: user:bob\n        object: doc:a\n        assertions: {viewer: false}\n")

	require.NoError(t, os.WriteFile(file, passing, 0o600))
	m = rerun(t, m, "T")
	assert.Regexp(t, `Ran bob-reads: passes now, \d+ms`, plainView(m))
	m = rerun(t, m, "t")
	assert.Regexp(t, `Ran bob-reads: still passes, \d+ms`, plainView(m))

	require.NoError(t, os.WriteFile(file, failing, 0o600))
	m = rerun(t, m, "t")
	assert.Regexp(t, `Ran bob-reads: fails now, \d+ms`, plainView(m))
}

// A file's row is not one test, so it says how many passed.
func TestRunningAFileAgainSaysTheTally(t *testing.T) {
	m, _ := folderRun(t, 141, 38)
	m.wb.treeSel = 0
	m = rerun(t, m, "T")
	assert.Regexp(t, `Ran 2 tests: 1 passed, 1 failed, \d+ms`, plainView(m))
}

func TestCoverageWritesARelationWithAHash(t *testing.T) {
	m, _ := folderRun(t, 141, 38)
	view := plainView(press(t, m, "c"))
	assert.Contains(t, view, "doc#viewer")
	assert.NotContains(t, view, "doc.viewer")
}

// coverageFilled says whether the Coverage button is drawn filled.
func coverageFilled(t *testing.T, m Model) bool {
	t.Helper()
	filled := lipgloss.NewStyle().Foreground(style.OnAccent).Background(style.Primary).Bold(true).Render("  ")
	for _, b := range m.titleButtons() {
		if b.Label == "Coverage" {
			return strings.Contains(b.View(), filled)
		}
	}
	t.Fatalf("no Coverage button:\n%s", seen(m))
	return false
}

// The button is filled, as the query mode in use is, and keeps its name.
func TestCoverageButtonIsFilledWhileShown(t *testing.T) {
	m, _ := folderRun(t, 141, 38)
	assert.False(t, coverageFilled(t, m), "off")

	m = press(t, m, "c")
	assert.True(t, coverageFilled(t, m), "on")
	assert.NotContains(t, plainView(m), "* Coverage")
}

func TestTheNoteNamesTheModelOfTheFiles(t *testing.T) {
	m, _ := folderRun(t, 141, 38)
	m.ephemeralProfile = m.profile
	assert.Contains(t, plainView(m), "Model: the one each test file names")
	m.wb.results = nil
	assert.Contains(t, plainView(m), "Model: the one each test file names")
}

func TestNewTestFileAsksForAFile(t *testing.T) {
	m, _ := folderRun(t, 80, 24)
	m = press(t, m, "a")
	view := plainView(m)
	assert.Contains(t, view, "File")
	assert.Contains(t, view, "documents.test.yaml")
	assert.NotContains(t, view, "> ")

	for _, k := range []string{"d", "o", "c"} {
		m = press(t, m, k)
	}
	view = plainView(m)
	assert.Contains(t, view, "doc")
	assert.NotContains(t, view, "documents.test.yaml")
	assert.Contains(t, view, "doc.test.yaml", "the path it becomes")
}

// The explanation of a failed test colours a tuple's parts as the answer of a
// denied check does.
func TestTheExplanationColoursTheTuple(t *testing.T) {
	m, _ := folderRun(t, 141, 38)
	m.focus = shell.FocusPanel
	m = press(t, m, "v")
	view := m.View().Content
	for name, want := range map[string]string{
		"the cross":  style.Failure.Render(testFailMark()),
		"a user":     viz.Fg(style.TupleUser, "user:bob"),
		"a relation": viz.Fg(style.TupleRelation, "viewer"),
		"an object":  viz.Fg(style.TupleObject, "doc:a"),
	} {
		assert.Contains(t, view, want, "%s:\n%s", name, ansi.Strip(view))
	}
}

func TestListFailuresColourTheirValues(t *testing.T) {
	out := whyFailed(modeltest.AssertionResult{
		Kind: "list_objects", Subject: "list_objects user:bob viewer doc", Expected: []string{"doc:a"}, Got: []string{},
		Explain: &modeltest.Explain{SetDiff: &modeltest.SetDiff{Missing: []string{"doc:a"}}},
	})
	assert.Contains(t, out, viz.Fg(style.TupleObject, "doc:a"))
	out = whyFailed(modeltest.AssertionResult{
		Kind: "list_users", Subject: "list_users doc:a viewer", Expected: []string{}, Got: []string{"user:bob"},
		Explain: &modeltest.Explain{SetDiff: &modeltest.SetDiff{Unexpected: []string{"user:bob"}}},
	})
	assert.Contains(t, out, viz.Fg(style.TupleUser, "user:bob"))
}

// A value from a test file cannot conceal or recolour the line that says what
// was expected and got.
func TestTheExpectedLineStripsEscapesFromValues(t *testing.T) {
	out := whyFailed(modeltest.AssertionResult{
		Kind: "list_objects", Expected: []string{"doc:a\x1b[8m"}, Got: []string{"doc:b\x1b[31m"},
	})
	assert.NotContains(t, out, "\x1b[8m")
	assert.NotContains(t, out, "\x1b[31m")
	assert.Contains(t, ansi.Strip(out), "expected doc:a, got doc:b")
}
