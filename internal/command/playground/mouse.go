package playground

import (
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/list"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

// This file holds the mouse-input handlers (wheel scroll and click hit-testing),
// split out of update.go's message dispatch to keep that file focused.
func (m Model) handleWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	horizontal := msg.Button == tea.MouseWheelLeft || msg.Button == tea.MouseWheelRight
	// The help overlay scrolls with the wheel.
	if m.helpOpen && !horizontal {
		if msg.Button == tea.MouseWheelUp {
			m.scrollHelp(-3)
		} else {
			m.scrollHelp(3)
		}
		return m, nil
	}
	// The write dialog owns the wheel: scroll its diff, never the view behind.
	if !horizontal && m.opt.dialog && !m.helpOpen && m.formErr == "" && m.confirm == nil {
		if msg.Button == tea.MouseWheelUp {
			m.scrollDialog(-1)
		} else {
			m.scrollDialog(1)
		}
		return m, nil
	}
	// Don't scroll under a modal/overlay or while editing text.
	if m.helpOpen || m.formErr != "" || m.confirm != nil || m.opt.dialog || m.paletteOpen || m.editorOpen || m.wb.newPromptOpen || m.editing || m.formKind != formNone {
		return m, nil
	}
	// A sideways touchpad swipe pans the diagram. Everywhere else it is
	// ignored rather than falling through below as a downward scroll.
	if horizontal {
		if m.section == secModel && m.opt.view == optNone && !m.modelPicking && !m.historyPicking {
			if msg.Button == tea.MouseWheelLeft {
				return m.panGraph(-graphColStep)
			}
			return m.panGraph(graphColStep)
		}
		return m, nil
	}
	up := msg.Button == tea.MouseWheelUp
	switch {
	case m.modelPicking:
		// The model-switcher dialog owns its own list; route the wheel there
		// instead of falling into the secModel case below and scrolling the
		// graph behind the dialog.
		dir := "down"
		if up {
			dir = "up"
		}
		return m, m.modelsList.Update(keyMsg(dir))
	case m.historyPicking:
		// Same reasoning as the model-switcher case above: route the wheel to
		// the picker's own list instead of falling into the secQuery cases
		// below and scrolling whatever's behind the dialog.
		dir := "down"
		if up {
			dir = "up"
		}
		return m, m.historyList.Update(keyMsg(dir))
	case m.section == secModel && m.opt.view != optNone:
		if up {
			m.moveOptCursor(-1)
		} else {
			m.moveOptCursor(1)
		}
		return m, nil
	case m.section == secModel:
		if up {
			return m.scrollGraph(-graphLineStep)
		}
		return m.scrollGraph(graphLineStep)
	case m.section == secQuery && m.showRes:
		var cmd tea.Cmd
		m.resVP, cmd = m.resVP.Update(msg)
		return m, cmd
	case m.section == secTestResults:
		if m.wb.running {
			return m, nil
		}
		// The coverage report isn't a cursor list, so the wheel scrolls its
		// capLines window (clamped) instead of moving a selection.
		if m.wb.showCoverage && m.wb.coverage != nil {
			w, h := m.contentSize()
			m.wb.covScroll = clampScroll(m.wb.covScroll, up, renderWorkbenchCoverage(m.wb.coverage, w), h)
			return m, nil
		}
		// With the verbose detail card open, the wheel scrolls it when it's over
		// the detail pane below the tree; over the tree it moves the selection.
		if m.wb.verbose {
			_, h := m.contentSize()
			treeH, detailH := m.wbLayout(h)
			if detailH > 0 {
				_, card := m.wbDetail()
				_, by := m.sh.MainBodyOrigin()
				if msg.Y-by >= treeH+1 {
					m.wb.detailScroll = clampScroll(m.wb.detailScroll, up, card, detailH)
					return m, nil
				}
			}
		}
		// Over the tree: move the selection (the render scrolls to keep it in
		// view), mirroring up/down keys. A selection change resets the detail
		// scroll since the card then shows a different node.
		if up {
			m.wb.treeSel--
		} else {
			m.wb.treeSel++
		}
		m.wb.detailScroll = 0
		m.clampWbTreeSel()
		return m, nil
	case m.section == secAPILogs:
		bx, _ := m.sh.MainBodyOrigin()
		w, _ := m.contentSize()
		if msg.X >= bx+m.apiLogListW(w) {
			// Over the detail pane: scroll the active section (req/resp body).
			if up {
				m.apiLogVP.ScrollUp(apiLogScrollStep)
			} else {
				m.apiLogVP.ScrollDown(apiLogScrollStep)
			}
			return m, nil
		}
		// Over the list: move the selection (reusing the key handler's logic).
		dir := "down"
		if up {
			dir = "up"
		}
		return m.handleSectionKey(dir, keyMsg(dir))
	}
	// List sections: move the selection, which pages the list at its boundaries.
	if lst, _ := m.sectionList(); lst != nil {
		if m.besideList(lst, msg.X) {
			return m, nil
		}
		dir := "down"
		if up {
			dir = "up"
		}
		return m, lst.Update(keyMsg(dir))
	}
	return m, nil
}

// besideList reports whether screen column x is right of lst, over the detail
// drawn beside it.
func (m Model) besideList(lst *list.List, x int) bool {
	bx, _ := m.sh.MainBodyOrigin()
	return x >= bx+lst.Model.Width()
}

// handleClick routes a left mouse click: dismiss an info overlay, jump to a
// clicked nav item, invoke a clicked footer keycap, or focus a pane.
func (m Model) handleClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	// Nothing is drawn to click on in a window too small to show the panes.
	if msg.Button != tea.MouseLeft || m.ready && m.tooSmall() {
		return m, nil
	}
	// A dialog is open: clicking outside it acts exactly like esc. A click
	// inside is consumed since dialogs are driven by their own keys.
	if _, body := m.dialogContent(); body != "" {
		if !m.sh.InDialog(msg.X, msg.Y) {
			return m.handleKey(keyMsg("esc"))
		}
		return m, nil
	}
	// Click a query mode chip to switch modes (works even while the form is
	// focused, since the mode strip sits above it).
	if m.section == secQuery && !m.showRes && m.storeID != "" {
		bx, by := m.sh.MainBodyOrigin()
		if msg.Y == by {
			if m.queryStripNarrow() {
				// Only the active mode shows, between two cues.
				if msg.X <= bx {
					m.cycleQueryMode(-1)
					return m, nil
				}
				if w, _ := m.contentSize(); msg.X > bx+queryModeWidth(queryModes[m.qmode]) && msg.X < bx+w {
					m.cycleQueryMode(1)
					return m, nil
				}
				return m, nil
			}
			x := bx + len(queryModeIndent)
			for i, name := range queryModes {
				w := queryModeWidth(name)
				if msg.X >= x && msg.X < x+w {
					m.setQueryMode(i)
					return m, nil
				}
				x += w + len(queryModeGap)
			}
		}
	}
	// Click a label in the resolution header's "full tree"/"ACL path" toggle to
	// switch to it, mirroring the query mode-chip strip.
	if m.section == secQuery && m.showRes && m.resTree != nil {
		bx, by := m.sh.MainBodyOrigin()
		if msg.Y == by {
			_, z := m.resHeader(bx)
			in := func(r [2]int) bool { return msg.X >= r[0] && msg.X < r[1] }
			switch {
			case in(z.full):
				m.setResPathOnly(false)
				return m, nil
			case in(z.path):
				m.setResPathOnly(true)
				return m, nil
			}
		}
	}
	// Click an API Logs detail sub-section tab (Req/Resp headers/body) to switch
	// it, mirroring the Tab key.
	if m.section == secAPILogs {
		if i, ok := m.apiLogTabAt(msg.X, msg.Y); ok {
			m.apiLogTab = i
			m.refreshAPILogVP()
			m.focus = shell.FocusPanel
			return m, nil
		}
	}
	// A query field takes a click whether or not one is being typed in.
	if i := m.queryFieldAt(msg.X, msg.Y); i >= 0 {
		return m.clickQueryField(i)
	}
	// Inline query editing (not a dialog) ignores other stray clicks.
	if m.editing {
		return m, nil
	}
	// A breadcrumb segment jumps to its section like the digit key does.
	if seg := m.sh.BreadcrumbHit(msg.X, msg.Y); seg != "" {
		if m.editorOpen {
			return m, nil
		}
		to := map[string]section{"profile": secProfiles, "store": secStores, "model": secModel}[seg]
		m.focus = shell.FocusPanel
		return m.gotoSection(to)
	}
	if idx := m.sh.NavHit(msg.X, msg.Y); idx >= 0 {
		// The DSL editor owns the keyboard while it's open (handleKey routes on
		// editorOpen), so jumping sections out from under it would draw one
		// section while every keystroke still went to the hidden editor.
		// Consume the click rather than clearing the flag: unsaved edits are
		// only released through the discard confirm.
		if m.editorOpen {
			return m, nil
		}
		m.focus = shell.FocusPanel
		return m.gotoSection(section(idx))
	}
	// A footer keycap acts as a button: synthesize its key press.
	if hint := m.sh.KeyHit(msg.X, msg.Y); hint != "" {
		if tok := footerKeyToken(hint); tok != "" {
			// The advertised actions act on the panel, so a click from the sidebar
			// enters it first, as the same key press does there.
			if m.focus == shell.FocusSidebar && tok != "ctrl+k" && tok != "?" && tok != "esc" {
				switch {
				case tok == "q":
					return m, tea.Quit
				case tok == "enter":
					m.focus = shell.FocusPanel
					return m.descendSection()
				case len(tok) == 1 && !m.sidebarReplays(tok):
					return m, nil
				}
				return m.enterPanelAndReplay(tok)
			}
			return m.handleKey(keyMsg(tok))
		}
		return m, nil
	}
	// Click a model diagram card to select it; clicking the selected card
	// toggles its expansion.
	if m.section == secModel && m.graphView == 0 && m.opt.view == optNone && !m.modelPicking && !m.editorOpen {
		if typ, ok := m.graphCardAt(msg.X, msg.Y); ok {
			m.focus = shell.FocusPanel
			if typ == m.graphSel {
				m.toggleGraphCard()
			} else {
				m.graphSel = typ
				m.graphVP.SetContent(m.renderGraph())
				// The clicked card is on screen: stop any scroll still
				// heading for the card selected before.
				m.snapGraphTo(m.graphVP.YOffset())
			}
			return m, nil
		}
	}
	// Click a list row to select it (not while the full-width detail hides it).
	if lst, off := m.sectionList(); lst != nil && !m.detailShown() {
		bx, by := m.sh.MainBodyOrigin()
		_, h := m.contentSize()
		if msg.X >= bx && !m.besideList(lst, msg.X) && msg.Y >= by+off && msg.Y < by+h {
			if idx := lst.IndexAt(msg.Y - by - off); idx >= 0 {
				lst.SelectIndex(idx)
				m.focus = shell.FocusPanel
				return m, nil
			}
		}
	}
	// Click an API Logs row to select it. The log isn't a list.List either.
	if idx, ok := m.apiLogRowAt(msg.X, msg.Y); ok {
		m.focus = shell.FocusPanel
		m.selectAPILog(idx)
		return m, nil
	}
	// Click a Tests navigator row (file or nested test) to select it, the same
	// row a click-through would land on via up/k, down/j — the tree isn't a
	// list.List (sectionList doesn't cover it), and clicks are ignored while
	// coverage/spinner occupy the pane since neither renders selectable rows.
	if m.section == secTestResults && !m.wb.showCoverage && !m.wb.running {
		bx, by := m.sh.MainBodyOrigin()
		w, h := m.contentSize()
		if msg.X >= bx && msg.X < bx+w && msg.Y >= by && msg.Y < by+h {
			if idx, ok := m.wbNodeAt(msg.Y - by); ok {
				m.wb.treeSel = idx
				m.wb.detailScroll = 0
				m.clampWbTreeSel()
				m.focus = shell.FocusPanel
				return m, nil
			}
		}
	}
	if m.sh.InSidebar(msg.X) {
		m.focus = shell.FocusSidebar
	} else {
		m.focus = shell.FocusPanel
	}
	return m, nil
}

// queryFieldAt is the query field drawn at screen (x, y), or -1.
func (m Model) queryFieldAt(x, y int) int {
	if m.section != secQuery {
		return -1
	}
	bx, by := m.sh.MainBodyOrigin()
	_, h := m.contentSize()
	if x < bx || x >= bx+m.queryFormWidth() || y < by || y >= by+h {
		return -1
	}
	// Drawing the body again leaves the form as it stands on screen.
	_, top := m.queryLayout()
	if top < 0 {
		return -1
	}
	return m.qform.FieldAt(y - by - top)
}

// clickQueryField moves to field i and types there, as enter would. The
// context switch also flips.
func (m Model) clickQueryField(i int) (tea.Model, tea.Cmd) {
	m.focus = shell.FocusPanel
	var cmd tea.Cmd
	if !m.editing {
		cmd = m.enterQueryEdit()
	}
	if i != m.qform.FocusedIndex() {
		cmd = m.qform.FocusIndex(i)
		m.refreshQuerySuggestions()
	}
	if i == queryFieldCount(queryModes[m.qmode]) {
		return m.advanceQueryForm(keyMsg(" "))
	}
	return m, cmd
}

// apiLogRowAt is the entry, counted from the newest as apiLogSel is, whose row
// was drawn at screen (x, y). Requests arrive between a draw and a click, so it
// is found from what was drawn rather than from the log as it now stands.
func (m Model) apiLogRowAt(x, y int) (int, bool) {
	d := m.apiLogDrawn
	if m.section != secAPILogs || m.recorder == nil || d == nil {
		return 0, false
	}
	bx, by := m.sh.MainBodyOrigin()
	w, _ := m.contentSize()
	row := y - by - d.top
	if x < bx || x >= bx+m.apiLogListW(w) || row < 0 || row >= d.rows {
		return 0, false
	}
	entries, total := m.recorder.Since(0)
	idx := d.first + row + total - d.total
	return idx, idx < len(entries)
}

// selectAPILog selects the entry idx places from the newest.
func (m *Model) selectAPILog(idx int) {
	_, m.apiLogTotal = m.recorder.Since(0)
	moved := idx != m.apiLogSel
	m.apiLogSel = idx
	if moved {
		m.apiLogHScroll = 0
	}
	m.refreshAPILogVP()
	if moved {
		m.apiLogVP.GotoTop()
	}
}

// graphCardAt hit-tests screen (x, y) against the diagram cards, translating
// through the pane origin and the viewport scroll offsets.
func (m *Model) graphCardAt(x, y int) (string, bool) {
	bx, by := m.sh.MainBodyOrigin()
	if w, h := m.contentSize(); x < bx || x >= bx+w || y < by || y >= by+h {
		return "", false
	}
	top := by + m.graphHeaderHeight() // below the pinned legend
	// Under the viewport is the selected type's definition, not the canvas.
	if y < top || y >= top+m.graphVP.Height() {
		return "", false
	}
	dx := x - bx + m.graphVP.XOffset()
	dy := y - top + m.graphVP.YOffset()
	for _, b := range m.graphBounds {
		if b.X <= dx && dx < b.X+b.W && b.Y <= dy && dy < b.Y+b.H {
			return b.Type, true
		}
	}
	return "", false
}
