package playground

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

// wbSeedDocuments points m at a single-file workspace whose stem is
// "documents", matching failingTestResults()'s "documents/..." test names —
// the Tests section now requires a workspace before it will render anything
// but its empty state.
func wbSeedDocuments(m *Model) {
	m.wb.workspace = &modeltest.Workspace{TestFiles: []*modeltest.TestFile{{Path: "documents.test.yaml"}}}
	m.wb.files = m.wb.workspace.TestFiles
}

// failingTestResults returns two results — a failed check (with an Explain
// tree + nearest-miss suggestion) and a passing one — for driving the Tests
// section.
func failingTestResults() []modeltest.TestResult {
	return []modeltest.TestResult{
		{
			Name:   "documents/anne-cannot-view",
			Passed: false,
			Assertions: []modeltest.AssertionResult{
				{
					Kind:     "check",
					Subject:  "user:anne viewer document:roadmap",
					Expected: true,
					Got:      false,
					Passed:   false,
					Explain: &modeltest.Explain{
						Verdict: false,
						Tree: &modeltest.ExplainNode{
							Label:  "document:roadmap#viewer",
							Result: false,
							Children: []*modeltest.ExplainNode{
								{Label: "owner", Result: false, Reason: "no matching tuple"},
							},
						},
						NearestMiss: "add user:anne owner document:roadmap",
					},
				},
			},
		},
		{Name: "documents/bob-can-view", Passed: true},
	}
}

func TestTestResultsBodyRendersFailure(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	wbSeedDocuments(&m)
	m.wb.results = failingTestResults()
	m.section = secTestResults
	m.wb.treeSel = m.wbNodeForTest("documents/anne-cannot-view")

	body := stripANSIView(m.sectionBody())
	if !strings.Contains(body, "anne-cannot-view") {
		t.Fatalf("body should list the failing test name; got:\n%s", body)
	}
}

func TestTestResultsEmptyState(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.section = secTestResults

	body := stripANSIView(m.sectionBody())
	if strings.TrimSpace(body) == "" {
		t.Fatal("empty test results should render a friendly empty state, not blank")
	}
}

func TestDigit8JumpsToTestResults(t *testing.T) {
	configtest.Isolate(t)
	mod := newTestModel().(Model)
	wbSeedDocuments(&mod)
	mod.wb.results = failingTestResults()
	mod.wb.treeSel = mod.wbNodeForTest("documents/anne-cannot-view")

	// From the sidebar (default focus), digit 8 must reach the 8th section.
	var tm tea.Model = mod
	tm, _ = tm.Update(key("8"))
	m := tm.(Model)
	if m.section != secTestResults {
		t.Fatalf("digit 8 should jump to Test Results (section %d); got section %d", secTestResults, m.section)
	}

	body := stripANSIView(m.sectionBody())
	if !strings.Contains(body, "anne-cannot-view") {
		t.Fatalf("after jumping the body should list the failing test; got:\n%s", body)
	}
}

func TestDigit8JumpsToTestResultsFromPanel(t *testing.T) {
	configtest.Isolate(t)
	mod := newTestModel().(Model)
	mod.wb.results = failingTestResults()
	mod.focus = shell.FocusPanel

	var tm tea.Model = mod
	tm, _ = tm.Update(key("8"))
	if got := tm.(Model).section; got != secTestResults {
		t.Fatalf("digit 8 with the panel focused should jump to Test Results (section %d); got %d", secTestResults, got)
	}
}

func TestFirstFailedTestIndex(t *testing.T) {
	results := []modeltest.TestResult{
		{Name: "a", Passed: true},
		{Name: "b", Passed: false},
		{Name: "c", Passed: false},
	}
	if got := firstFailedTest(results); got != 1 {
		t.Fatalf("firstFailedTest = %d, want 1 (first failure)", got)
	}
	allPass := []modeltest.TestResult{{Name: "a", Passed: true}, {Name: "b", Passed: true}}
	if got := firstFailedTest(allPass); got != 0 {
		t.Fatalf("firstFailedTest with no failures = %d, want 0", got)
	}
}

func TestTestResultsSelectionMovesDown(t *testing.T) {
	configtest.Isolate(t)
	mod := newTestModel().(Model)
	wbSeedDocuments(&mod)
	mod.wb.results = failingTestResults()
	mod.section = secTestResults
	mod.focus = shell.FocusPanel

	// Tree nodes (file expanded by default): [file, test anne, test bob].
	var tm tea.Model = mod
	tm, _ = tm.Update(key("down"))
	if got := tm.(Model).wb.treeSel; got != 1 {
		t.Fatalf("down should move the cursor to 1; got %d", got)
	}
	tm, _ = tm.Update(key("up"))
	if got := tm.(Model).wb.treeSel; got != 0 {
		t.Fatalf("up should move the cursor back to 0; got %d", got)
	}
	// The cursor must not run past the ends.
	tm, _ = tm.Update(key("up"))
	if got := tm.(Model).wb.treeSel; got != 0 {
		t.Fatalf("up at the top should stay at 0; got %d", got)
	}
}

func TestDigitEightIsTestsNineIsAPILogs(t *testing.T) {
	configtest.Isolate(t)
	var tm tea.Model = newTestModel().(Model)
	tm, _ = tm.Update(key("8"))
	if got := tm.(Model).section; got != secTestResults {
		t.Fatalf("digit 8: section = %d, want secTestResults", got)
	}
	tm, _ = tm.Update(key("9"))
	if got := tm.(Model).section; got != secAPILogs {
		t.Fatalf("digit 9: section = %d, want secAPILogs", got)
	}
	want := []string{"Profiles", "Stores", "Model", "Tuples", "Changes", "Tuple Queries", "Assertions", "Tests", "API Logs"}
	for i, it := range tm.(Model).sidebarNav() {
		if it.Label != want[i] {
			t.Fatalf("nav %d label = %q, want %q", i, it.Label, want[i])
		}
	}
}

// longSuite is the Tests section with one file of 60 tests, in a w by h window.
func longSuite(t *testing.T, w, h int) Model {
	t.Helper()
	m := playground(t, w, h)
	wbSeedDocuments(&m)
	m.wb.results = suiteResults()
	m.section, m.focus = secTestResults, shell.FocusPanel
	return m
}

func suiteResults() []modeltest.TestResult {
	out := make([]modeltest.TestResult, 60)
	for i := range out {
		out[i] = modeltest.TestResult{Name: fmt.Sprintf("documents/case-%02d", i), Passed: true}
	}
	return out
}

func TestTheWheelAndTheScrollbarMoveTheTreeNotTheSelection(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}} {
		m := longSuite(t, size[0], size[1])
		assert.Contains(t, seen(m), "case-00", size)

		m = wheelID(t, m, "list:tests", 2)
		assert.Zero(t, m.wb.treeSel, size)
		assert.NotContains(t, seen(m), "documents.test", "six rows up, the file is gone: %v", size)

		m = wheelID(t, m, "list:tests", 30)
		assert.Contains(t, seen(m), "case-59", size)
		assert.Zero(t, m.wb.treeSel, size)

		m = press(t, m, "down")
		assert.Equal(t, 1, m.wb.treeSel, size)
		assert.Contains(t, seen(m), "case-00", "the arrow brings the selection back: %v", size)

		x, y := regionAt(t, m, "scrollbar:tests")
		bar, _ := m.sh.Regions().Find("scrollbar:tests")
		m = feed(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		m = feed(t, m, tea.MouseMotionMsg{X: x, Y: bar.Y + 100, Button: tea.MouseLeft})
		m = feed(t, m, tea.MouseReleaseMsg{X: x, Y: bar.Y + 100, Button: tea.MouseLeft})
		assert.Contains(t, seen(m), "case-59", "dragged to the end: %v", size)
		assert.Equal(t, 1, m.wb.treeSel, size)
	}
}

func TestAPressOnTheFoldSignFolds(t *testing.T) {
	m := longSuite(t, 100, 30)
	m.wb.treeSel = 5 // case-04
	row := func() (int, int) {
		seen(m)
		r, ok := m.sh.Regions().Find("do:fold:0")
		require.True(t, ok)
		assert.Equal(t, 2, r.W, "the sign and the cell beside it")
		return r.X, r.Y
	}
	for _, dx := range []int{0, 1} {
		x, y := row()
		m.guard = hit.Repeat{}
		m = pressAt(t, m, x+dx, y)
		assert.NotContains(t, seen(m), "case-04")
		assert.Zero(t, m.wb.treeSel, "a folded test leaves its file selected")

		x, y = row()
		m.guard = hit.Repeat{}
		m = pressAt(t, m, x+dx, y)
		assert.Contains(t, seen(m), "case-04")
		assert.Zero(t, m.wb.treeSel)
	}

	// Folding leaves a view that was wheeled away where it was.
	m = clickID(t, m, "do:node:2")
	assert.Equal(t, 2, m.wb.treeSel)
	assert.False(t, m.wb.verbose)
	m = clickID(t, m, "do:node:2")
	assert.True(t, m.wb.verbose, "a second press does what enter does")
}

func TestARunKeepsTheSelectedTestAndTheScroll(t *testing.T) {
	m := longSuite(t, 100, 30)
	m.wb.treeSel = 3 // case-02
	m = wheelID(t, m, "list:tests", 4)
	before := seen(m)

	later := suiteResults()
	later[0], later[2] = later[2], later[0]
	m = feed(t, m, testsRanMsg{gen: m.wb.runGen, results: &modeltest.Results{Tests: later}})

	_, name := m.selectedTest()
	assert.Equal(t, "documents/case-02", name)
	assert.Contains(t, before, "case-20")
	assert.Contains(t, seen(m), "case-20")
	assert.NotContains(t, seen(m), "documents.test")
}

func TestATestThatCouldNotRunSaysSoWithoutColour(t *testing.T) {
	m := longSuite(t, 150, 42)
	m.wb.results = []modeltest.TestResult{{Name: "documents/broken", Error: "store setup failed"}}
	m.wb.treeSel, m.wb.verbose = 1, true

	view := seen(m)
	assert.Contains(t, view, "! broken")
	assert.Contains(t, view, "! could not run")
	assert.Contains(t, view, "store setup failed")
}

func TestCoverageShowsAsSwitchedOn(t *testing.T) {
	m := longSuite(t, 150, 42)
	for _, size := range [][2]int{{150, 42}, {100, 30}, {80, 24}} {
		m = sized(t, m, size[0], size[1])
		m.wb.coverage, m.wb.showCoverage = &modeltest.Coverage{}, false
		assert.NotContains(t, seen(m), "* Coverage", size)

		m = clickID(t, m, "key:c")

		assert.True(t, m.wb.showCoverage, size)
		assert.Contains(t, seen(m), "* Coverage", size)
	}
}

func TestTheDeleteDialogSaysTheWholeFileGoes(t *testing.T) {
	m := longSuite(t, 100, 30)
	m.wb.treeSel = 3

	m = press(t, m, "d")

	view := seen(m)
	require.NotNil(t, m.confirm)
	assert.True(t, strings.HasSuffix(m.confirm.title, "?"), "the dialog asks no question: %q\n%s", m.confirm.title, view)
	assert.Contains(t, view, "documents.test.yaml")
	assert.Contains(t, view, "whole file")
}

// Every run and fold finds the selected test again, so it has to take one walk
// of the tree: the limit is far over that and far under a walk for every row.
func TestKeepingTheSelectedTestOfALargeSuiteIsFast(t *testing.T) {
	m := longSuite(t, 100, 30)
	m.wb.results = make([]modeltest.TestResult, 5000)
	for i := range m.wb.results {
		m.wb.results[i] = modeltest.TestResult{Name: fmt.Sprintf("documents/case-%04d", i), Passed: true}
	}
	m.wb.treeSel = 4000
	_, name := m.selectedTest()

	start := time.Now()
	m.keepTestSelected(func() { slices.Reverse(m.wb.results) })

	assert.Less(t, time.Since(start), 3*time.Second)
	_, after := m.selectedTest()
	assert.Equal(t, name, after)
}

func TestAPressAfterTheWheelLeavesTheRowWhereItIs(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}} {
		m := longSuite(t, size[0], size[1])
		m.wb.treeSel = 5
		m = wheelID(t, m, "list:tests", 1) // the file's row is now the top one
		x, y := regionAt(t, m, "do:node:0")
		x += 6
		top := m.treeView().top

		m.guard = hit.Repeat{}
		m = pressAt(t, m, x, y)
		require.Zero(t, m.wb.treeSel, size)
		seen(m)
		require.Equal(t, top, m.treeView().top, size)
		m.guard = hit.Repeat{}
		m = pressAt(t, m, x, y)

		assert.True(t, m.wb.collapsed[m.wb.files[0].Path], size)
	}
}

func TestAPanelOpenedWithTabStaysWhenTheWindowWidens(t *testing.T) {
	m := longSuite(t, 80, 24)
	m.wb.treeSel = 3
	m = press(t, m, "tab")
	require.True(t, m.panelShown())

	m = sized(t, m, 150, 42)
	assert.True(t, m.panelShown())
	m = sized(t, m, 80, 24)
	assert.True(t, m.panelShown())
}

// twoCaseFiles writes test files of the tests one and two, and returns the
// playground on their folder with each test run.
func twoCaseFiles(t *testing.T, names ...string) (Model, func(string), string) {
	t.Helper()
	root := t.TempDir()
	write := func(name, body string) {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0o600))
	}
	body := "tests:\n" +
		"  - name: one\n    check:\n      - {user: \"user:a\", object: \"user:b\", assertions: {x: true}}\n" +
		"  - name: two\n    check:\n      - {user: \"user:a\", object: \"user:b\", assertions: {x: true}}\n"
	write("ofga.yaml", "version: 1\nmodel: ./m.fga\ntests:\n  - \"*.test.yaml\"\n")
	write("m.fga", "model\n  schema 1.1\ntype user\n")
	var results []modeltest.TestResult
	for _, name := range names {
		write(name+".test.yaml", body)
		results = append(results,
			modeltest.TestResult{Name: name + "/one", Passed: true},
			modeltest.TestResult{Name: name + "/two", Passed: true})
	}
	ws, err := modeltest.LoadWorkspace(root)
	require.NoError(t, err)
	m := playground(t, 100, 30)
	m.wb.workspace, m.wb.files, m.wb.results = ws, ws.TestFiles, results
	m.section, m.focus = secTestResults, shell.FocusPanel
	return m, func(name string) { write(name, body) }, root
}

func selectedRow(m Model) string {
	path, name := m.selectedTest()
	return filepath.Base(path) + " " + name
}

func TestAReloadKeepsTheSelectedTest(t *testing.T) {
	m, add, root := twoCaseFiles(t, "b", "c")
	m.wb.treeSel = 5
	require.Equal(t, "c.test.yaml c/two", selectedRow(m))
	add("a.test.yaml")

	m = ran(t, m, testFileEditedMsg{path: filepath.Join(root, "b.test.yaml")})

	assert.Equal(t, "c.test.yaml c/two", selectedRow(m))
}

func TestARemovedFileOrTestSelectsItsNeighbour(t *testing.T) {
	for _, c := range []struct {
		sel        int
		gone, want string
	}{
		{sel: 4, gone: "b", want: "c.test.yaml "},
		{sel: 7, gone: "c", want: "b.test.yaml "},
	} {
		m, _, root := twoCaseFiles(t, "a", "b", "c")
		m.wb.treeSel = c.sel
		require.NoError(t, os.Remove(filepath.Join(root, c.gone+".test.yaml")))

		m = ran(t, m, testFileEditedMsg{path: filepath.Join(root, "a.test.yaml")})

		assert.Equal(t, c.want, selectedRow(m), c.gone)
	}

	m, _, _ := twoCaseFiles(t, "a", "b")
	m.wb.treeSel = 4 // b/one
	m.keepTestSelected(func() { m.wb.results = slices.Delete(slices.Clone(m.wb.results), 2, 3) })
	assert.Equal(t, "b.test.yaml b/two", selectedRow(m))
}

func TestAnotherStoresTreeStartsAtTheTop(t *testing.T) {
	m := longSuite(t, 100, 30)
	m = wheelID(t, m, "list:tests", 2)
	require.Positive(t, m.treeView().top)
	long := m.wb.workspace
	other := *long
	m.sandboxWorkspaces = map[string]*modeltest.Workspace{"other": &other}
	m.profile, m.storeName = m.ephemeralProfile, "other"

	m.applySandboxWorkspace()
	seen(m)

	assert.Zero(t, m.treeView().top)
}

// Where the heading has no room for the coverage button, its key still works
// and ? and the palette name it.
func TestCoverageIsReachableWhereItsButtonIsNot(t *testing.T) {
	m := longSuite(t, 60, 16)
	assert.Contains(t, seen(m), "tab detail")
	assert.NotContains(t, regionIDs(m), "key:c")
	assert.Contains(t, ansi.Strip(m.helpBody()), "toggle coverage")
	assert.Contains(t, titles(press(t, m, "ctrl+k").paletteRows(), ""), "Show coverage")
	m.wb.coverage = &modeltest.Coverage{}
	on := press(t, m, "c")
	assert.True(t, on.wb.showCoverage)
	assert.False(t, press(t, on, "c").wb.showCoverage)
	for _, size := range [][2]int{{150, 42}, {100, 30}, {80, 24}} {
		m = sized(t, m, size[0], size[1])
		require.Contains(t, seen(m), "Coverage", size)
		assert.Contains(t, regionIDs(m), "key:c", size)
	}
}

func TestRunningAndNotRunSaySoWithoutColour(t *testing.T) {
	found := icons.Current()
	t.Cleanup(func() { icons.Apply(found) })
	for _, mode := range []icons.Mode{icons.ModeNerdFont, icons.ModeOff} {
		icons.Apply(mode)
		for _, size := range [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}} {
			m := longSuite(t, size[0], size[1])
			m.wb.results = nil
			view := ansi.Strip(seen(m))
			assert.Contains(t, view, "No results yet", size)
			assert.NotContains(t, view, "running", size)

			m.wb.running = true
			view = ansi.Strip(seen(m))
			assert.Contains(t, view, "running tests", size)
			assert.NotContains(t, view, "No results yet", size)
		}
	}
}

// Each build of the index copies every result, so a frame, which a mouse move
// draws too, builds it once for all its parts.
func TestAFrameBuildsTheResultsIndexOnce(t *testing.T) {
	m := longSuite(t, 150, 42)
	m.wb.results = make([]modeltest.TestResult, 5000)
	for i := range m.wb.results {
		m.wb.results[i] = modeltest.TestResult{Name: fmt.Sprintf("documents/case-%04d", i), Passed: true}
	}
	m.wb.verbose, m.wb.treeSel = true, 1

	for _, size := range [][2]int{{150, 42}, {80, 24}, {60, 16}} {
		m = sized(t, m, size[0], size[1])
		before := m.testsTree.indexed
		seen(m)
		assert.Equal(t, 1, m.testsTree.indexed-before, size)
	}
}

// Where neither the heading nor the status row has room for it, ? names the
// coverage key.
func TestCoverageIsInTheHelpOfANarrowWindow(t *testing.T) {
	for _, size := range [][2]int{{40, 10}, {45, 24}, {55, 16}} {
		for _, on := range []bool{false, true} {
			m := longSuite(t, size[0], size[1])
			m.wb.coverage, m.wb.showCoverage = &modeltest.Coverage{}, on
			m = press(t, m, "?")
			require.True(t, m.helpOpen)

			assert.Regexp(t, `c +toggle coverage`, ansi.Strip(m.helpBody()), "%v %v", size, on)
		}
	}
}

func TestTheCoverageToastIsWrittenAsItsNeighbour(t *testing.T) {
	m := longSuite(t, 120, 30)
	m.wb.coverage = &modeltest.Coverage{}
	m = press(t, m, "c")
	require.True(t, m.wb.showCoverage)
	assert.Contains(t, seen(m), "Coverage shown, c to hide")
}
