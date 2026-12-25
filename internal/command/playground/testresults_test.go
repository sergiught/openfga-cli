package playground

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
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
	assert.Contains(t, view, "Delete test file documents.test.yaml?")
	assert.Contains(t, view, "whole file")
}
