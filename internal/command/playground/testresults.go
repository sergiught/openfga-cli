package playground

import (
	"bytes"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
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
		return m.emptyState(m.testsEmptyIcon(), "No test workspace loaded", "Run `ofga model test --playground` to run a workspace's tests")
	}
	if m.wb.running {
		return m.spinner.View() + " running tests…"
	}
	if m.wb.showCoverage && m.wb.coverage != nil {
		w, h := m.contentSize()
		return capLinesAt(renderWorkbenchCoverage(m.wb.coverage, w), m.wb.covScroll, h)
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

// coverageUnbuttoned is whether the heading has no room for the coverage
// button, so that the status row has to name its key.
func (m Model) coverageUnbuttoned() bool {
	if m.section != secTestResults || m.sh == nil || m.detailShown() ||
		!slices.ContainsFunc(m.actions(), func(a action) bool { return a.key == "c" }) {
		return false
	}
	// The heading is the title, its count, two cells and the buttons.
	need := lipgloss.Width(m.mainTitle()) + 1
	if count := m.headingCount(); count != "" {
		need += 2 + lipgloss.Width(count)
	}
	for _, b := range m.titleButtons() {
		need += lipgloss.Width(b.View()) + 1
	}
	w, _ := m.contentSize()
	return need > w
}

// coverageFirst puts an unbuttoned coverage key where a narrow status row keeps
// it: first, or after the way into the panel.
func (m Model) coverageFirst(hints []string) []string {
	i := slices.IndexFunc(hints, func(h string) bool { return strings.HasPrefix(h, "c ") })
	if i < 0 || !m.coverageUnbuttoned() {
		return hints
	}
	// Short, so that it fits beside that in the narrowest window.
	h := "c cov"
	if m.wb.showCoverage {
		h = "c tree"
	}
	hints = slices.Delete(hints, i, i+1)
	return slices.Insert(hints, slices.Index(hints, detailTab.hint())+1, h)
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
		lines = append(lines, style.Faint.Render("  ⋯ more — enlarge the window to see it"))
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
		win[h-1] = style.Faint.Render("  ⋯ more — scroll or enlarge the window")
	}
	return strings.Join(win, "\n")
}

// clampScroll adjusts a pane's wheel-scroll offset by one step (up decrements,
// toward the top), clamped so it can never scroll past body's first or last
// line given a visible window of h rows. Shared by the coverage report and the
// verbose detail card in the Tests section (see handleWheel).
func clampScroll(off int, up bool, body string, h int) int {
	if up {
		off--
	} else {
		off++
	}
	max := strings.Count(body, "\n") + 1 - h
	if max < 0 {
		max = 0
	}
	if off > max {
		off = max
	}
	if off < 0 {
		off = 0
	}
	return off
}

// testResultDetail renders a single test result's detail pane: for a failed
// test, each failed assertion's subject plus its RenderExplain narrative; for
// a passing test, a short confirmation.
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
