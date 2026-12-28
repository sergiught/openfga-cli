package playground

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// firstFailedTest returns the index of the first failed test result, or 0 when
// none failed — so the Test Results panel opens on the first failure when there
// is one, and on the first result otherwise.
func firstFailedTest(results []modeltest.TestResult) int {
	for i, r := range results {
		if !r.Passed {
			return i
		}
	}
	return 0
}

// testResultsBody renders the Tests section as a file-navigator tree: the
// workspace's test files with their tests nested under them (wbTreeBody).
func (m Model) testResultsBody() string {
	if m.wb.workspace == nil || len(m.wb.files) == 0 {
		return m.noTestsBody()
	}
	if m.wb.running {
		return m.spinner.View() + " running tests…"
	}
	if m.wb.showCoverage && m.wb.coverage != nil {
		w, h := m.contentSize()
		return capLinesAt(renderCoverageOf(m.wb.coverage, m.wb.covOf, w), m.wb.covScroll, h)
	}
	w, h := m.contentSize()
	return m.wbTreeBody(w, h)
}

// treeView is which lines of the tests tree are on screen. It moves with the
// selection, until the wheel or the scrollbar takes it somewhere else.
type treeView struct {
	top, sel, height int
	free             bool
	indexed          int // times the results index was built
}

func (m Model) treeView() *treeView {
	if m.testsTree == nil {
		return &treeView{}
	}
	return m.testsTree
}

// show is the first of n lines to draw in h rows, with the selected node on the
// lines first to last.
func (v *treeView) show(sel, first, last, n, h int) int {
	if !v.free || sel != v.sel || h != v.height {
		v.top = min(max(v.top, last-h+1), first)
		// The first node brings the heading over it back.
		if sel == 0 && last < h {
			v.top = 0
		}
		v.free = false
	}
	v.top = max(min(v.top, n-h), 0)
	v.sel, v.height = sel, h
	return v.top
}

// scrollTree moves the view to start at line top of n, and leaves the selection.
func (m *Model) scrollTree(top, n, h int) {
	v := m.treeView()
	v.top = max(min(top, n-h), 0)
	v.sel, v.height, v.free = m.wb.treeSel, h, true
}

// dragTree puts the tree's scrollbar thumb at row y of it.
func (m *Model) dragTree(y int) {
	lines, _, _ := m.wbTreeRowNodes()
	_, h := m.contentSize()
	m.scrollTree(widget.ScrollAt(y, h, len(lines)), len(lines), h)
}

// keepView makes a change and leaves the view of the tree where it is, so that
// a second press lands on the same row.
func (m *Model) keepView(change func()) {
	lines, _, _ := m.wbTreeRowNodes()
	_, h := m.contentSize()
	change()
	m.scrollTree(m.treeView().top, len(lines), h)
}

// keepTestSelected makes a change to the tree's rows and leaves the same test
// or file selected. A test that is folded away gives its file, a test or file
// that is gone its nearest neighbour.
func (m *Model) keepTestSelected(change func()) {
	path, name := m.selectedTest()
	was, old := m.wb.treeSel, m.wb.files
	change()
	m.wb.treeSel = m.nodeNear(path, name, was, old)
	m.treeView().sel = m.wb.treeSel
}

// nodeNear is the node to select for the test name of the file path, which was
// node was of a tree of the files old.
func (m Model) nodeNear(path, name string, was int, old []*modeltest.TestFile) int {
	byStem := m.wbResultsByStem()
	fileAt := make(map[string]int, len(m.wb.files))
	var tests []modeltest.TestResult
	last := -1 // the file's last row
	for i, n := range m.wbVisibleNodesIdx(byStem) {
		tf := m.wb.files[n.fileIdx]
		if n.kind == wbNodeFile {
			fileAt[tf.Path] = i
		}
		if tf.Path != path {
			continue
		}
		last = i
		if n.kind == wbNodeFile {
			if name == "" {
				return i
			}
			tests = wbFileTestsIdx(byStem, m.wb.workspace, tf)
		} else if tests[n.testIdx].Name == name {
			return i
		}
	}
	if first, ok := fileAt[path]; ok {
		if m.wb.collapsed[path] || last == first {
			return first
		}
		return min(max(was, first+1), last)
	}
	// The file is gone: the next one that is left, or else the one before.
	gone := slices.IndexFunc(old, func(tf *modeltest.TestFile) bool { return tf.Path == path })
	if gone < 0 {
		return 0
	}
	for _, tf := range old[gone+1:] {
		if at, ok := fileAt[tf.Path]; ok {
			return at
		}
	}
	for i := gone - 1; i >= 0; i-- {
		if at, ok := fileAt[old[i].Path]; ok {
			return at
		}
	}
	return 0
}

// selectedTest is the selected node's file and, on a test, its name.
func (m Model) selectedTest() (path, name string) {
	node, ok := m.wbSelectedNode()
	if !ok {
		return "", ""
	}
	tf := m.wb.files[node.fileIdx]
	if tests := m.wbFileTests(tf); node.kind == wbNodeTest && node.testIdx < len(tests) {
		name = tests[node.testIdx].Name
	}
	return tf.Path, name
}

// capLines trims body to at most h rows, replacing the last row with a hint
// when content was cut, so a coverage report taller than the pane doesn't push
// the status bar off-screen or silently drop its bottom rows.
func capLines(body string, h int) string {
	lines := strings.Split(body, "\n")
	if len(lines) <= h {
		return body
	}
	if h > 1 {
		lines = lines[:h-1]
		lines = append(lines, style.Faint.Render("  ⋯ more, enlarge the window to see it"))
	} else {
		lines = lines[:h]
	}
	return strings.Join(lines, "\n")
}

// capLinesAt renders at most h rows of body starting at scroll offset off
// (clamped into range), marking a hidden top and/or bottom edge with a faint
// hint so a pane taller than h can be wheel-scrolled without clipping content
// out of reach. It backs the coverage report; off == 0 with content below
// reproduces capLines' bottom "⋯ more" hint.
func capLinesAt(body string, off, h int) string {
	lines := strings.Split(body, "\n")
	if h <= 0 || len(lines) <= h {
		return body
	}
	if h == 1 {
		// A single-row pane still scrolls: honor the offset instead of pinning
		// to the first line.
		if off > len(lines)-1 {
			off = len(lines) - 1
		}
		if off < 0 {
			off = 0
		}
		return lines[off]
	}
	max := len(lines) - h
	if off > max {
		off = max
	}
	if off < 0 {
		off = 0
	}
	win := append([]string(nil), lines[off:off+h]...)
	if off > 0 {
		win[0] = style.Faint.Render("  ⋯ more above")
	}
	if off < max {
		win[h-1] = style.Faint.Render("  ⋯ more, scroll or enlarge the window")
	}
	return strings.Join(win, "\n")
}

// scrollCoverage scrolls the coverage report by rows, within its first and last
// line.
func (m *Model) scrollCoverage(rows int) {
	w, h := m.contentSize()
	last := strings.Count(renderCoverageOf(m.wb.coverage, m.wb.covOf, w), "\n") + 1 - h
	m.wb.covScroll = max(min(m.wb.covScroll+rows, last), 0)
}

// testResultDetail renders a single test result's detail pane: for a failed
// test, each failed assertion's subject and why-explanation; for a passed test,
// a success line.
func (m Model) testResultDetail(r modeltest.TestResult) (string, string) {
	if r.Passed {
		return safeText(r.Name), style.Success.Render(testPassMark() + " passed")
	}

	var b strings.Builder
	if r.Error != "" {
		b.WriteString(style.Failure.Render(testErrorMark+" could not run") + "\n" + safeMultiline(r.Error) + "\n\n")
	}
	for _, a := range r.Assertions {
		if a.Passed {
			continue
		}
		b.WriteString(style.Failure.Render(testFailMark()+" "+safeText(a.Subject)) + "\n")
		var buf bytes.Buffer
		modeltest.RenderExplain(&buf, a)
		b.WriteString(safeMultiline(strings.TrimRight(buf.String(), "\n")) + "\n\n")
	}
	if b.Len() == 0 {
		// A failed test with no per-assertion detail (shouldn't normally happen).
		return safeText(r.Name), style.Failure.Render(testFailMark() + " failed")
	}
	return safeText(r.Name), strings.TrimRight(b.String(), "\n")
}

// testsEmptyIcon is the Tests empty state's glyph: the check mark, or nothing
// with glyphs off, where it would be the lone symbol on the screen.
func (m Model) testsEmptyIcon() string {
	if icons.Current() == icons.ModeOff {
		return ""
	}
	return icons.I().Check
}

// noTestsBody says what a test file is and how to get one. A test needs nothing
// from the store, so a store without a model changes nothing here.
func (m Model) noTestsBody() string {
	// An open folder needs no commands, only its first file.
	if m.wb.workspace != nil {
		return m.emptyState(m.testsEmptyIcon(), "This folder has no test files yet.", "a adds one.")
	}
	w, _ := m.contentSize()
	rows := [][2]string{{"ofga model test init", "makes a starter folder"}, {"ofga model test --playground", "opens it here"}}
	var cmdW, wordW int
	for _, r := range rows {
		cmdW, wordW = max(cmdW, len(r[0])), max(wordW, len(r[1]))
	}
	lines := []string{"A test file holds its own tuples and the answers you expect."}
	for _, r := range rows {
		// Padded alike, the centred lines make two columns.
		if cmdW+2+wordW <= w {
			r[0], r[1] = fmt.Sprintf("%-*s", cmdW, r[0]), fmt.Sprintf("%-*s", wordW, r[1])
		}
		lines = append(lines, style.Key.Render(r[0])+"  "+style.Faint.Render(r[1]))
	}
	for i, l := range lines {
		lines[i] = ansi.Wordwrap(l, max(w, 1), "")
	}
	return m.emptyState(m.testsEmptyIcon(), "No tests here yet", strings.Join(lines, "\n"))
}

// folderTestsOffered is whether there are tests to open where the program was
// started. The sandbox has its own, one set for each store.
func folderTestsOffered(m Model) bool {
	return m.wb.folderTests && m.wb.workspace == nil && m.sandboxWorkspaces == nil
}

// openFolderTests loads the tests of the folder the program was started in and
// runs them.
func (m Model) openFolderTests() (tea.Model, tea.Cmd) {
	ws, err := modeltest.LoadWorkspace(".")
	if err != nil {
		return m, m.wbStatus(toast.Error, "Could not open this folder's tests: "+errStr(err))
	}
	m.wb.workspace, m.wb.files = ws, ws.TestFiles
	m.wb.selectFailed = true
	return m.runSuite("")
}

// selectFirstFailed selects the first failed test, so the tree opens on what
// needs a look. A suite that passed stays on its first row.
func (m *Model) selectFirstFailed() {
	m.wb.treeSel = 0
	if i := firstFailedTest(m.wb.results); len(m.wb.results) > 0 && !m.wb.results[i].Passed {
		m.wb.treeSel = m.wbNodeForTest(m.wb.results[i].Name)
	}
	m.clampWbTreeSel()
}

// testErrorMark marks a test that could not run.
const testErrorMark = "!"

// testPassMark and testFailMark are the Tests section's pass/fail markers;
// with glyphs off they are plain ASCII.
func testPassMark() string {
	if icons.Current() == icons.ModeOff {
		return "+"
	}
	return style.IconCheck
}

func testFailMark() string {
	if icons.Current() == icons.ModeOff {
		return "x"
	}
	return style.IconCross
}

// tryTest runs the file of the test that was pressed before it had a result,
// named as "file.test" by their places, so that it is selected and explained
// when the results land.
func (m Model) tryTest(arg string) (tea.Model, tea.Cmd) {
	f, t, _ := strings.Cut(arg, ".")
	file, _ := strconv.Atoi(f)
	test, _ := strconv.Atoi(t)
	if m.wb.running || file >= len(m.wb.files) || test >= len(m.wb.files[file].Tests) {
		return m, nil
	}
	m.focus, m.panelFocus = shell.FocusPanel, false
	path, name := m.wb.files[file].Path, m.wb.files[file].Tests[test].Name
	nm, cmd := m.runSuite(wbFileStem(m.wb.workspace, m.wb.files[file]) + "/**")
	ran := nm.(Model)
	ran.wb.selectPath, ran.wb.selectName, ran.wb.explainSelected = path, name, true
	return ran, cmd
}

// runAgain is runSuite for a press of t or T. Over results already there, the
// outcome is said when the run lands: with nothing changed, the tree looks the
// same as before.
func (m Model) runAgain(filter string) (tea.Model, tea.Cmd) {
	had := len(m.wb.results) > 0
	nm, cmd := m.runSuite(filter)
	ran := nm.(Model)
	if had {
		ran.wb.againGen = ran.wb.runGen
	}
	return ran, cmd
}

// ranAgain is what to say of a run of res over the results still on screen: how
// the selected test went, or on a file's row how many passed. It is "" for a
// test that had no result.
func (m Model) ranAgain(res *modeltest.Results) string {
	node, ok := m.wbSelectedNode()
	if !ok {
		return ""
	}
	if node.kind == wbNodeFile {
		s := res.Summary
		line := "Ran " + plural(s.Total, "test") + ": " + itoa(s.Passed) + " passed"
		if s.Total > s.Passed {
			line += ", " + itoa(s.Total-s.Passed) + " failed"
		}
		return line + ", " + itoa(int(res.Summary.DurationMs)) + "ms"
	}
	tf := m.wb.files[node.fileIdx]
	tests := m.wbFileTests(tf)
	if node.testIdx >= len(tests) {
		return ""
	}
	was := tests[node.testIdx]
	i := slices.IndexFunc(res.Tests, func(r modeltest.TestResult) bool { return wbResultKey(r) == wbResultKey(was) })
	if i < 0 {
		return ""
	}
	now := res.Tests[i]
	var how string
	switch {
	case now.Error != "":
		how = "could not run"
	case now.Passed && was.Passed:
		how = "still passes"
	case now.Passed:
		how = "passes now"
	case was.Passed:
		how = "fails now"
	default:
		how = "still fails"
	}
	name := safeText(wbTestLabel(now.Name, wbFileStem(m.wb.workspace, tf)))
	return "Ran " + name + ": " + how + ", " + itoa(int(now.DurationMs)) + "ms"
}

// forgetSelect drops the test that was to be selected once it had run.
func (m *Model) forgetSelect() {
	m.wb.selectPath, m.wb.selectName, m.wb.explainSelected = "", "", false
}

// selectNewTest moves the selection to the test that was asked for: the first of
// a file that was just made, or the one that was pressed.
func (m *Model) selectNewTest() {
	path, name, explain := m.wb.selectPath, m.wb.selectName, m.wb.explainSelected
	m.forgetSelect()
	if path == "" {
		return
	}
	delete(m.wb.collapsed, path)
	nodes := m.wbVisibleNodesIdx(m.wbResultsByStem())
	for i, n := range nodes {
		tf := m.wb.files[n.fileIdx]
		if n.kind != wbNodeTest || tf.Path != path {
			continue
		}
		if name == "" || m.wbFileTests(tf)[n.testIdx].Name == wbFileStem(m.wb.workspace, tf)+"/"+name {
			m.wb.treeSel, m.treeView().sel = i, i
			if explain {
				m.wb.showCoverage, m.wb.verbose = false, true
				if m.splitNarrow() {
					m.openPanel()
				}
			}
			return
		}
	}
}
