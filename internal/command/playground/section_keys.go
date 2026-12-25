package playground

import (
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// handleSectionKey handles a keypress when the right-hand panel has focus,
// dispatching per section (stores, model, tuples, changes, query, assertions,
// profiles). Split out of update.go to keep that file focused on the message
// dispatch loop.
func (m Model) handleSectionKey(key string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Narrow windows hide the detail pane: tab shows it full-width (enter too
	// where it is otherwise unbound), tab again or esc returns to the list.
	// API Logs keeps tab for its detail sections once the detail is open.
	if m.splitNarrow() && m.hasDetail() {
		open := key == "tab" || (key == "enter" && (m.section == secTuples || m.section == secChanges || m.section == secAPILogs))
		switch {
		case open && !m.detailFull:
			m.detailFull = true
			m.refreshAPILogVP()
			return m, nil
		case key == "tab" && m.detailFull && m.section != secAPILogs:
			m.detailFull = false
			return m, nil
		case key == "/" && m.detailFull:
			// Bring the list back so the filter prompt is visible, then let
			// the section start the filter.
			m.detailFull = false
			m.resize()
		}
	}
	if keys := m.ui().keys; keys != nil {
		if nm, cmd, ok := keys(m, msg); ok {
			return nm, cmd
		}
	}
	switch m.section {
	case secAPILogs:
		if m.recorder == nil {
			return m, nil
		}
		entries := m.recorder.Snapshot()
		switch key {
		case "up", "k":
			if m.apiLogSel > 0 {
				m.apiLogSel--
				m.apiLogHScroll = 0
				m.refreshAPILogVP()
				m.apiLogVP.GotoTop()
			}
			return m, nil
		case "down", "j":
			if m.apiLogSel < len(entries)-1 {
				m.apiLogSel++
				m.apiLogHScroll = 0
				m.refreshAPILogVP()
				m.apiLogVP.GotoTop()
			}
			return m, nil
		case "J":
			// Scroll the detail section down (j/k and the arrows drive the list,
			// so the body gets its own keys).
			m.apiLogVP.ScrollDown(apiLogScrollStep)
			return m, nil
		case "K":
			m.apiLogVP.ScrollUp(apiLogScrollStep)
			return m, nil
		case "tab":
			// Cycle the detail sub-section (Req/Resp headers/body); the section
			// keeps across entry changes so you can compare the same part.
			m.apiLogTab = (m.apiLogTab + 1) % len(apiLogTabs)
			m.refreshAPILogVP()
			m.apiLogVP.GotoTop()
			return m, nil
		case "shift+tab":
			m.apiLogTab = (m.apiLogTab + len(apiLogTabs) - 1) % len(apiLogTabs)
			m.refreshAPILogVP()
			m.apiLogVP.GotoTop()
			return m, nil
		case "left":
			// Scroll the selected row's URL left so the start comes back.
			m.apiLogHScroll -= apiLogHStep
			if m.apiLogHScroll < 0 {
				m.apiLogHScroll = 0
			}
			return m, nil
		case "right":
			// Scroll the selected row's URL right to read a long path in full.
			if pathLen := m.selectedAPILogPathLen(entries); m.apiLogHScroll+apiLogHStep <= pathLen {
				m.apiLogHScroll += apiLogHStep
			}
			return m, nil
		case "pgdown", "pgup", "home", "g", "end", "G":
			// The request list pages and jumps like every other list; f/b/space
			// still page the detail below it.
			_, h := m.contentSize()
			if sel := listJump(key, m.apiLogSel, len(entries), h); sel != m.apiLogSel {
				m.apiLogSel = sel
				m.apiLogHScroll = 0
				m.refreshAPILogVP()
				m.apiLogVP.GotoTop()
			}
			return m, nil
		case "f", "space":
			m.apiLogVP.PageDown()
			return m, nil
		case "b":
			m.apiLogVP.PageUp()
			return m, nil
		case "ctrl+d":
			m.apiLogVP.HalfPageDown()
			return m, nil
		case "ctrl+u":
			m.apiLogVP.HalfPageUp()
			return m, nil
		case "v":
			m.apiLogPretty = !m.apiLogPretty
			m.refreshAPILogVP()
			m.apiLogVP.GotoTop()
			if m.apiLogPretty {
				m.status = "pretty bodies"
			} else {
				m.status = "raw bodies"
			}
			return m, nil
		case "x":
			m.recorder.Clear()
			m.apiLogSel = 0
			m.apiLogHScroll = 0
			m.refreshAPILogVP()
			m.apiLogVP.GotoTop()
			m.status = "cleared API logs"
			return m, nil
		}
		return m, nil

	case secTestResults:
		return m.handleTestResultsKey(key)
	}
	// What a section leaves alone is its list's.
	if l := m.activeList(); l != nil {
		return m, l.Update(msg)
	}
	return m, nil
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

// toggleCompact switches between a list beside its detail and the list alone,
// full-width, in the sections that have both.
func (m Model) toggleCompact() (tea.Model, tea.Cmd) {
	m.compact = !m.compact
	m.populateTuples()
	m.populateChanges()
	m.populateAssertions()
	m.resize()
	if m.compact {
		m.status = "compact view"
	} else {
		m.status = "detail view"
	}
	return m, nil
}

// listJump is where a cursor on row sel of n rows lands for a paging or jump
// key in a pane h rows tall; keys that are not one of those leave it alone.
func listJump(key string, sel, n, h int) int {
	page := max(h-2, 1)
	switch key {
	case "pgdown":
		sel += page
	case "pgup":
		sel -= page
	case "home", "g":
		sel = 0
	case "end", "G":
		sel = n - 1
	}
	return max(min(sel, n-1), 0)
}
