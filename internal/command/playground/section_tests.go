package playground

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

func testsUI() sectionUI {
	return sectionUI{noun: "test", body: func(m Model, _, _ int) string { return m.testResultsBody() }, press: testsPress, wheel: testsWheel, keys: testsKeys}
}

func testsPress(m Model, h hit.Hit) (tea.Model, tea.Cmd, bool) {
	arg, ok := strings.CutPrefix(h.ID, "do:node:")
	if !ok {
		return m, nil, false
	}
	n, _ := strconv.Atoi(arg)
	m.focus = shell.FocusPanel
	if n == m.wb.treeSel {
		return handled(m.sendKey("enter"))
	}
	m.wb.treeSel, m.wb.detailScroll = n, 0
	m.clampWbTreeSel()
	return handled(m, nil)
}

func testsWheel(m Model, h hit.Hit, rows int) (tea.Model, tea.Cmd, bool) {
	switch kind, _, _ := strings.Cut(h.ID, ":"); {
	case h.ID == "list:tests":
		m.wheelTree(rows)
	case kind == "list" || kind == "scrollbar":
		return m, nil, false
	case h.ID == "scroll:detail":
		_, h := m.contentSize()
		_, detailH := m.wbLayout(h)
		_, card := m.wbDetail()
		for range wheelRows {
			m.wb.detailScroll = clampScroll(m.wb.detailScroll, rows < 0, card, detailH)
		}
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
		w, h := m.contentSize()
		for range wheelRows {
			m.wb.covScroll = clampScroll(m.wb.covScroll, rows < 0, renderWorkbenchCoverage(m.wb.coverage, w), h)
		}
	default:
		m.wheelTree(rows)
	}
}

// wheelTree moves through the tests tree, which scrolls only with its selection.
func (m *Model) wheelTree(rows int) {
	m.wb.treeSel += rows / wheelRows
	m.wb.detailScroll = 0
	m.clampWbTreeSel()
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
		case "a", "n", "e", "t", "T", "c", "v", "up", "k", "down", "j", "enter", "space", "d":
			return m, m.wbStatus(toast.Info, "tests running…")
		}
	}
	switch key {
	case "a", "n":
		return m.openWorkbenchNewPrompt()
	case "e":
		return m.openWorkbenchEditor()
	case "t":
		return m.runSuite("")
	case "T":
		tf, _, ok := m.wbSelectedFile()
		if !ok {
			return m, nil
		}
		return m.runSuite(wbFileStem(m.wb.workspace, tf) + "/*")
	case "c":
		if m.wb.coverage == nil {
			m.wb.showCoverage = false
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
			return m, m.wbToggle("coverage — c to hide")
		}
		return m, m.wbToggle("coverage hidden")
	case "v":
		return m, m.toggleVerbose()
	case "pgdown", "pgup", "home", "g", "end", "G":
		if m.wb.showCoverage && m.wb.coverage != nil {
			return m, nil
		}
		_, h := m.contentSize()
		m.wb.treeSel = listJump(key, m.wb.treeSel, len(m.wbVisibleNodes()), h)
		m.wb.detailScroll = 0
		m.clampWbTreeSel()
	case "up", "k":
		// The coverage report isn't a cursor list — while it's shown, up/k
		// scroll it (mirroring the wheel; see handleWheel) instead of moving
		// the tree's selection, which would be invisible behind the coverage
		// pane and desync the tree from what the arrow keys just did.
		if m.wb.showCoverage && m.wb.coverage != nil {
			w, h := m.contentSize()
			m.wb.covScroll = clampScroll(m.wb.covScroll, true, renderWorkbenchCoverage(m.wb.coverage, w), h)
			return m, nil
		}
		m.wb.treeSel--
		m.wb.detailScroll = 0
		m.clampWbTreeSel()
	case "down", "j":
		if m.wb.showCoverage && m.wb.coverage != nil {
			w, h := m.contentSize()
			m.wb.covScroll = clampScroll(m.wb.covScroll, false, renderWorkbenchCoverage(m.wb.coverage, w), h)
			return m, nil
		}
		m.wb.treeSel++
		m.wb.detailScroll = 0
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
			action:  "Delete test file",
			subject: filepath.Base(tf.Path),
			detail:  tf.Path,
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
				// Reload the workspace so the parsed test files reflect the
				// deletion. A reload failure (e.g. a bare test-file workspace whose
				// only file was just deleted, leaving no manifest to re-resolve)
				// must not crash — fall back to an empty file list.
				if ws, err := modeltest.LoadWorkspace(m.wb.workspace.Root); err == nil {
					m.wb.workspace = ws
					m.wb.files = ws.TestFiles
					m.rememberSandboxWorkspace()
				} else {
					m.wb.files = nil
				}
				m.clampWbTreeSel()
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
