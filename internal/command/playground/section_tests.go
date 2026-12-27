package playground

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

func testsUI() sectionUI {
	return sectionUI{noun: "test", actions: testActions, body: func(m Model, _, _ int) string { return m.testResultsBody() }, panel: testsSidePanel, press: testsPress, wheel: testsWheel, keys: testsKeys}
}

// testActions are the Tests section's. None applies while a run or the name of a
// new file has the keys.
func testActions() []action {
	return []action{
		detailTab,
		{help: [2]string{"↑↓ j/k", "move"}, when: treeShown},
		{help: [2]string{"pgup/pgdn g/G home/end", "page / jump"}, when: treeListed},
		{help: [2]string{"ctrl+d/u", "half a page"}, when: treeListed},
		// The coverage has no cursor: the same keys scroll it.
		{help: [2]string{"↑↓ j/k", "scroll"}, when: coverageRunsOff},
		{help: [2]string{"pgup/pgdn g/G home/end", "scroll by page / to the ends"}, when: coverageRunsOff},
		{help: [2]string{"ctrl+d/u", "scroll by half a page"}, when: coverageRunsOff},
		{key: "enter", label: "expand", name: "Expand the test file", words: "unfold open", help: [2]string{"↵/space", "expand the file"}, when: enterDoes("expand")},
		{key: "enter", label: "collapse", name: "Collapse the test file", words: "fold close", help: [2]string{"↵/space", "collapse the file"}, when: enterDoes("collapse")},
		{key: "enter", label: "explain", name: "Explain the test", words: "show why", help: [2]string{"↵", "show test explanation"}, when: enterDoes("explain")},
		{key: "t", label: "run", title: "Run all", name: "Run tests", words: "all suite", help: [2]string{"t", "run all tests"}, at: inTitle, main: true, when: hasTestFiles, anywhere: hasTestFiles},
		{key: "T", label: "run file", title: "Run file", name: "Run the test file", help: [2]string{"T", "run selected file"}, on: onSelected, at: inPanel, main: true, when: treeShown},
		{key: "a", label: "add", title: "Add file", name: "New test file", words: "create add", help: [2]string{"a / n", "new test file"}, at: inTitle, main: true, when: func(m Model) bool { return testsIdle(m) && m.wb.workspace != nil && len(m.wb.files) == 0 }, anywhere: testsIdle},
		{key: "a", label: "add", title: "Add file", name: "New test file", words: "create add", help: [2]string{"a / n", "new test file"}, at: inTitle, when: func(m Model) bool { return hasTestFiles(m) && m.wb.workspace != nil }},
		{key: "e", label: "edit", name: "Edit the test file", words: "change", help: [2]string{"e", "edit test file"}, on: onSelected, at: inPanel, when: func(m Model) bool { return treeShown(m) && m.wb.workspace != nil }},
		{key: "d", label: "delete", name: "Delete the test file", words: "remove", help: [2]string{"d", "delete test file"}, on: onSelected, at: inPanel, danger: true, when: func(m Model) bool { return treeShown(m) && m.wb.workspace != nil }},
		{key: "v", label: "show details", name: "Show the details", words: "explain explanation verbose why", help: [2]string{"v", "hide or show the details"}, quiet: true, when: func(m Model) bool { return hasTestFiles(m) && (!m.wb.verbose || m.wb.showCoverage) }},
		{key: "v", label: "hide details", name: "Hide the details", words: "explain explanation verbose why", help: [2]string{"v", "hide or show the details"}, quiet: true, when: func(m Model) bool { return hasTestFiles(m) && m.wb.verbose && !m.wb.showCoverage }},
		{key: "c", label: "coverage", name: "Show coverage", words: "tested", help: [2]string{"c", "toggle coverage"}, quiet: true, at: inTitle, when: func(m Model) bool { return hasTestFiles(m) && !m.wb.showCoverage }},
		{key: "c", label: "hide cov", title: "Coverage", lit: true, name: "Hide coverage", words: "tree", help: [2]string{"c", "toggle coverage"}, quiet: true, at: inTitle, when: func(m Model) bool { return hasTestFiles(m) && m.wb.showCoverage }},
		{key: "enter", label: "open", title: "Open this folder's tests", name: "Open this folder's tests", words: "load workspace run", help: [2]string{"↵", "open this folder's tests"}, at: inTitle, main: true, when: folderTestsOffered, run: Model.openFolderTests},
		moveRows("esc", "back to sidebar"),
	}
}

func testsIdle(m Model) bool { return !m.wb.running && !m.wb.newPromptOpen }

func hasTestFiles(m Model) bool { return testsIdle(m) && len(m.wb.files) > 0 }

// treeShown is whether the tree is on screen, not covered by the coverage.
func treeShown(m Model) bool { return hasTestFiles(m) && !m.coverageShown() }

func (m Model) coverageShown() bool { return m.wb.showCoverage && m.wb.coverage != nil }

// treeListed is whether the tree is in front, not a detail that pages by itself.
func treeListed(m Model) bool { return treeShown(m) && !m.detailShown() }

func coverageRunsOff(m Model) bool {
	if m.sh == nil || !testsIdle(m) || !m.coverageShown() {
		return false
	}
	w, h := m.contentSize()
	return strings.Count(renderCoverageOf(m.wb.coverage, m.wb.covOf, w), "\n")+1 > h
}

func enterDoes(label string) func(Model) bool {
	return func(m Model) bool {
		// Behind a detail, folding the tree shows nothing.
		return treeShown(m) && m.wbEnterLabel() == label && (label == "explain" || !m.detailShown())
	}
}

func testsSidePanel(m Model, w, _ int) *shell.Panel {
	title, card := m.wbDetail()
	return textPanel(title, hangTree(card, w), w)
}

func testsPress(m Model, h hit.Hit) (tea.Model, tea.Cmd, bool) {
	kind, arg, _ := strings.Cut(strings.TrimPrefix(h.ID, "do:"), ":")
	if kind == "try" {
		return handled(m.tryTest(arg))
	}
	if kind != "node" && kind != "fold" {
		return m, nil, false
	}
	n, _ := strconv.Atoi(arg)
	m.focus, m.panelFocus = shell.FocusPanel, false
	switch {
	case kind == "fold":
		if nodes := m.wbVisibleNodes(); n < len(nodes) {
			// The view stays where it is, not where the selection is.
			m.keepView(func() {
				m.keepTestSelected(func() { m.wbToggleCollapse(m.wb.files[nodes[n].fileIdx].Path) })
			})
		}
	case n == m.wb.treeSel:
		// On a test enter puts the panel away again, and a press only shows. A
		// file has no details: enter opens and closes its tests.
		if node, ok := m.wbSelectedNode(); ok && node.kind == wbNodeTest && !m.splitNarrow() && !m.coverageShown() && m.panelShown() {
			break
		}
		return handled(m.sendKey("enter"))
	default:
		m.keepView(func() {
			m.wb.treeSel = n
			m.clampWbTreeSel()
		})
	}
	return handled(m, nil)
}

func testsWheel(m Model, h hit.Hit, rows int) (tea.Model, tea.Cmd, bool) {
	switch kind, _, _ := strings.Cut(h.ID, ":"); {
	case h.ID == "list:tests" || h.ID == "scrollbar:tests":
		m.wheelTree(rows)
	case kind == "list" || kind == "scrollbar":
		return m, nil, false
	default:
		m.wheelResults(rows)
	}
	return handled(m, nil)
}

func (m *Model) wheelResults(rows int) {
	switch {
	case m.wb.running:
	// The coverage report has no cursor: the wheel scrolls its window of lines.
	case m.wb.showCoverage && m.wb.coverage != nil:
		m.scrollCoverage(rows)
	default:
		m.wheelTree(rows)
	}
}

func (m *Model) wheelTree(rows int) {
	lines, _, _ := m.wbTreeRowNodes()
	_, h := m.contentSize()
	m.scrollTree(m.treeView().top+rows, len(lines), h)
}

func testsKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	return handled(m.handleTestResultsKey(msg.String()))
}

// handleTestResultsKey handles a keypress in the Tests section: file/test
// navigation and the run/edit/new/delete/coverage/explain actions. Split out of
// handleSectionKey (and merged from what were two sequential switches) so the
// whole Tests behavior lives in one place, with one switch. Dead-end feedback
// rides on toasts, since the Tests footer renders no status text (see wbStatus).
func (m Model) handleTestResultsKey(key string) (tea.Model, tea.Cmd) {
	if m.wb.running {
		switch key {
		case "a", "n", "e", "t", "T", "c", "v", "up", "k", "down", "j", "ctrl+d", "ctrl+u", "enter", "space", "d":
			return m, m.wbStatus(toast.Info, "tests running…")
		}
	}
	if m.coverageShown() {
		// The coverage has no cursor: these scroll it, as the wheel does.
		_, h := m.contentSize()
		if rows, ok := scrollKey(key, h); ok {
			m.scrollCoverage(rows)
			return m, nil
		}
		switch key {
		case "ctrl+d":
			m.scrollCoverage(max(h/2, 1))
			return m, nil
		case "ctrl+u":
			m.scrollCoverage(-max(h/2, 1))
			return m, nil
		}
		// These act on the selected row, which it hides.
		switch key {
		case "enter", "space", "T", "e", "d":
			return m, nil
		}
	}
	switch key {
	case "up", "k", "down", "j", "pgdown", "pgup", "home", "g", "end", "G", "ctrl+d", "ctrl+u", "enter", "space":
		m.treeView().free = false
	}
	if m.wb.editorOpening && (key == "a" || key == "n" || key == "e" || key == "d") {
		return m, nil
	}
	if key == "enter" && folderTestsOffered(m) {
		return m.openFolderTests()
	}
	switch key {
	case "a", "n":
		return m.openWorkbenchNewPrompt()
	case "e":
		return m.openWorkbenchEditor()
	case "t":
		return m.runAgain("")
	case "T":
		tf, _, ok := m.wbSelectedFile()
		if !ok {
			return m, nil
		}
		return m.runAgain(wbFileStem(m.wb.workspace, tf) + "/**") // a test's name can have a "/" in it
	case "c":
		if m.wb.coverage == nil {
			m.wb.showCoverage = false
			// Results can be on screen with no coverage: the ones "model test"
			// handed over. Run them again for it.
			if m.wb.coverageErr == "" && len(m.wb.results) > 0 {
				nm, cmd := m.runSuite("")
				ran := nm.(Model)
				ran.wb.coverageGen = ran.wb.runGen
				return ran, cmd
			}
			// Distinguish "ran, but coverage couldn't be built" (e.g. a
			// multi-model workspace) from "not run yet" so the hint is
			// actionable rather than a misleading "run first".
			if m.wb.coverageErr != "" {
				return m, m.wbStatus(toast.Info, "coverage unavailable: "+m.wb.coverageErr)
			}
			return m, m.wbStatus(toast.Info, "run tests first (t) to see coverage")
		}
		m.wb.showCoverage = !m.wb.showCoverage
		if m.wb.showCoverage {
			m.wb.verbose = false
			m.wb.covScroll = 0
			return m, m.wbToggle("coverage shown, c to hide")
		}
		return m, m.wbToggle("coverage hidden")
	case "v":
		return m, m.toggleVerbose()
	case "pgdown", "pgup", "home", "g", "end", "G":
		_, h := m.contentSize()
		m.wb.treeSel = listJump(key, m.wb.treeSel, len(m.wbVisibleNodes()), h-2)
		m.clampWbTreeSel()
	case "ctrl+d", "ctrl+u":
		_, h := m.contentSize()
		half := max((h-2)/2, 1)
		if key == "ctrl+u" {
			half = -half
		}
		m.wb.treeSel += half
		m.clampWbTreeSel()
	case "up", "k":
		m.wb.treeSel--
		m.clampWbTreeSel()
	case "down", "j":
		m.wb.treeSel++
		m.clampWbTreeSel()
	case "enter", "space":
		// On a file node, toggle whether its tests are shown; on a test
		// node, drill in by toggling its explanation (same as "v").
		if node, ok := m.wbSelectedNode(); ok {
			switch node.kind {
			case wbNodeFile:
				m.wbToggleCollapse(m.wb.files[node.fileIdx].Path)
				m.clampWbTreeSel()
			case wbNodeTest:
				return m, m.toggleVerbose()
			}
		}
	case "d":
		tf, _, ok := m.wbSelectedFile()
		if m.wb.workspace == nil || !ok {
			return m, m.wbStatus(toast.Info, "no test file to delete")
		}
		m.confirm = &confirmAction{
			title:   "Delete this test file?",
			action:  "Delete",
			subject: filepath.Base(tf.Path),
			detail:  "Deletes the whole file and every test in it, not only the selected one.\n" + tf.Path,
			run: func(m *Model) tea.Cmd {
				// Path-safety: never remove a file outside the workspace root, even
				// if tf.Path were somehow tampered with (it always comes from the
				// loaded workspace, so this is defense-in-depth, mirroring the same
				// guard on the editor's write path).
				if m.wb.workspace == nil || !withinRoot(m.wb.workspace.Root, tf.Path) {
					return m.wbStatus(toast.Error, "refused: path outside workspace")
				}
				if err := os.Remove(tf.Path); err != nil { //nolint:gosec // G703: withinRoot above confines tf.Path to the workspace
					return m.wbStatus(toast.Error, "delete failed: "+err.Error())
				}
				// Drop the file here; the re-run reads the others again.
				m.keepTestSelected(func() {
					ws := *m.wb.workspace
					ws.TestFiles = slices.DeleteFunc(slices.Clone(m.wb.files), func(f *modeltest.TestFile) bool { return f.Path == tf.Path })
					m.wb.workspace, m.wb.files = &ws, ws.TestFiles
				})
				m.rememberSandboxWorkspace()
				// Confirm the deletion with a visible toast — the Tests footer shows
				// no status text, so a status-only line would leave no feedback.
				done := m.wbStatus(toast.Success, "deleted "+filepath.Base(tf.Path)+m.sandboxTestEditNote())
				if len(m.wb.files) == 0 {
					return done
				}
				// Re-run the suite so results/coverage no longer reflect the
				// deleted file.
				return tea.Batch(done, m.rerunSuite())
			},
		}
		return m, nil
	}
	return m, nil
}
