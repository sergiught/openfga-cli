package playground

// The side panel is the detail of what the section has selected: beside the
// list in a wide window, over it in a narrow one.

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// hasDetail reports whether the section has something to put in the panel.
func (m Model) hasDetail() bool {
	switch m.section {
	case secProfiles:
		return true
	case secStores:
		return len(m.stores) > 0
	case secModel:
		return m.opt.view == optReview || m.relationOpen()
	case secTuples:
		return len(m.tuples) > 0 && m.tuplesList != nil && len(m.tuplesList.Model.VisibleItems()) > 0
	case secChanges:
		return len(m.changes) > 0
	case secAssertions:
		return m.storeID != "" && len(m.assertions) > 0
	case secTestResults:
		return len(m.wb.files) > 0 && !m.wb.showCoverage
	case secAPILogs:
		return len(m.apiLogEntries()) > 0
	}
	return false
}

// panelShut is whether the panel was closed for a wide window. Tests keeps its
// own setting, and in API Logs and the optimizer's review the panel is the
// point of the section.
func (m Model) panelShut() bool {
	switch m.section {
	case secTestResults:
		return !m.wb.verbose
	case secAPILogs:
		return m.apiLogShut
	case secModel:
		return false
	}
	return m.compact
}

// panelShown is whether the panel is on screen.
func (m Model) panelShown() bool {
	if m.sh == nil || !m.hasDetail() {
		return false
	}
	if m.sh.SideBySide() {
		return !m.panelShut()
	}
	// An open relation covers a narrow window without being asked to.
	return m.detailFull || m.relationOpen()
}

// splitNarrow reports whether a panel would cover the list.
func (m Model) splitNarrow() bool { return m.sh != nil && !m.sh.SideBySide() }

// narrowList is whether the section shows a bare list with its detail one tab
// away.
func (m Model) narrowList() bool { return m.splitNarrow() && m.hasDetail() && !m.panelShown() }

// detailShown is whether the panel has replaced the list.
func (m Model) detailShown() bool { return m.splitNarrow() && m.panelShown() }

// panelFocused is whether the keys are in a panel beside its list.
func (m Model) panelFocused() bool {
	return m.panelFocus && m.focus == shell.FocusPanel && !m.splitNarrow() && m.panelShown()
}

// contentSize is the room the section's own body has: the main pane, less the
// panel beside it.
func (m *Model) contentSize() (int, int) {
	var p *shell.Panel
	if m.panelShown() {
		p = &shell.Panel{}
	}
	m.sh.SetPanel(p)
	return m.sh.ListSize()
}

// panelSize is the room the panel's content has.
func (m Model) panelSize() (int, int) {
	m.sh.SetPanel(&shell.Panel{})
	return m.sh.PanelSize()
}

// sidePanel is the panel to draw, scrolled to where it was left; nil with none.
func (m Model) sidePanel() *shell.Panel {
	if m.drawn != nil {
		return m.drawn
	}
	build := m.ui().panel
	if build == nil || !m.panelShown() {
		return nil
	}
	w, h := m.panelSize()
	p := build(m, w, h)
	if p == nil {
		return nil
	}
	// In a wide window the review panel stays.
	p.Closable = m.splitNarrow() || m.section != secModel || m.relationOpen()
	p.Focused = m.focus == shell.FocusPanel && (m.splitNarrow() || m.panelFocus)
	if m.relationOpen() {
		p.Focused = m.rel.inside // the keys walk the card until then
	}
	if !m.relationOpen() { // whose buttons are at its foot
		p.Buttons = append(p.Buttons, m.panelButtons()...)
	}
	p.Scroll = min(m.panelOff, m.sh.PanelMaxScroll(p))
	return p
}

// panelButtons are what can be pressed in the panel.
func (m Model) panelButtons() []widget.Button {
	var out []widget.Button
	for _, a := range m.actionsAt(inPanel) {
		out = append(out, a.button())
	}
	return out
}

// panelHints are the status row's words for the keys that scroll the panel.
func (m Model) panelHints() []string {
	covering := m.detailShown() || m.relationOpen()
	if m.section == secAPILogs || !covering && !m.panelFocused() {
		return nil
	}
	p := m.sidePanel()
	if p == nil || m.sh.PanelMaxScroll(p) == 0 {
		return nil
	}
	if covering {
		return []string{"pgup/pgdn scroll"} // the arrows step through the list
	}
	return []string{"↑↓ scroll"}
}

// textPanel is a panel holding card under title, wrapped to w columns.
func textPanel(title, card string, w int) *shell.Panel {
	return &shell.Panel{Title: title, Body: style.WrapID(card, w)}
}

// followPanelItem puts a panel that is about something else now at its top.
func (m *Model) followPanelItem() {
	item := m.panelItem()
	if item == m.panelFor {
		return
	}
	was := m.panelFor
	m.panelFor = item
	if !m.relationOpen() || !m.cli.Config.DefinitionShown() {
		m.panelOff = 0
		return
	}
	// The definition of a type stays where it is while its relations are walked.
	if !strings.HasPrefix(was, m.definitionItem()) {
		m.panelOff = 0
	}
	m.revealDefinition()
}

// panelItem names what the panel is about, so another item starts at its top
// and a refresh of the same one stays put.
func (m Model) panelItem() string {
	item := ""
	switch m.section {
	case secProfiles:
		if m.profilesList != nil {
			it, _ := m.profilesList.Selected()
			item = it.ID
		}
	case secStores:
		if m.storesList != nil {
			it, _ := m.storesList.Selected()
			item = it.ID
		}
	case secModel:
		item = strconv.Itoa(m.opt.cursor)
		if m.relationOpen() {
			item = m.graphSel + "#" + m.rel.rel
			if m.cli.Config.DefinitionShown() {
				w, h := m.panelSize()
				item = fmt.Sprintf("%s%s %dx%d", m.definitionItem(), m.rel.rel, w, h)
			}
		}
	case secTuples:
		if k, ok := m.selectedTuple(); ok {
			item = fga.FormatTuple(k)
		}
	case secChanges:
		if m.changesList != nil {
			if it, ok := m.changesList.Selected(); ok && it.Index < len(m.changes) {
				c := m.changes[it.Index]
				item = c.Operation + " " + c.Timestamp.String() + " " + fga.FormatTuple(c.TupleKey)
			}
		}
	case secAssertions:
		if m.assertionsList != nil {
			if it, ok := m.assertionsList.Selected(); ok && it.Index < len(m.assertions) {
				k := m.assertions[it.Index].TupleKey
				item = strconv.Itoa(it.Index) + " " + k.User + " " + k.Relation + " " + k.Object
			}
		}
	case secTestResults:
		item = strconv.Itoa(m.wb.treeSel)
	case secAPILogs:
		// Counted from the first request, so it stays as newer ones arrive.
		e, _ := m.selectedAPILogEntry()
		item = strconv.FormatUint(e.ID, 10)
	}
	return strconv.Itoa(int(m.section)) + " " + item
}

// scrollPanel moves the panel's content by rows, keeping it in range.
func (m *Model) scrollPanel(rows int) {
	if p := m.sidePanel(); p != nil {
		m.panelOff = max(min(p.Scroll+rows, m.sh.PanelMaxScroll(p)), 0)
	}
}

// dragPanel puts the panel's scrollbar thumb at row y of it.
func (m *Model) dragPanel(y int) {
	if p := m.sidePanel(); p != nil {
		h := m.sh.PanelRows(p)
		m.panelOff = widget.ScrollAt(y, h, m.sh.PanelMaxScroll(p)+h)
	}
}

// openPanel puts the panel over the list of a narrow window.
func (m *Model) openPanel() {
	m.detailFull, m.panelOff, m.apiLogGone = true, 0, false
}

// closePanel is ×: beside the list it stays closed until asked for, over it it
// is only put away.
func (m Model) closePanel() (tea.Model, tea.Cmd) {
	m.panelFocus = false
	switch {
	case m.relationOpen():
		cmd := m.closeRelation()
		return m, cmd
	case m.splitNarrow():
		m.detailFull = false
	case m.section == secTestResults:
		cmd := m.toggleVerbose()
		return m, cmd
	case m.section == secAPILogs:
		m.apiLogShut = true
	case m.section != secModel:
		return m.toggleCompact()
	}
	return m, nil
}

// panelScrollKey is how far a movement key scrolls the panel.
func (m Model) panelScrollKey(key string) (int, bool) {
	_, h := m.panelSize()
	return scrollKey(key, h)
}

// scrollKey is how many rows a movement key scrolls something with no cursor of
// which h rows show.
func scrollKey(key string, h int) (int, bool) {
	switch key {
	case "up", "k":
		return -1, true
	case "down", "j":
		return 1, true
	case "pgup":
		return -h, true
	case "pgdown":
		return h, true
	case "home", "g":
		return -1 << 30, true
	case "end", "G":
		return 1 << 30, true
	}
	return 0, false
}

// panelKey is a key that opens, closes or moves in the panel. What it does not
// claim goes on to the section and its list.
func (m Model) panelKey(key string) (tea.Model, tea.Cmd, bool) {
	// The list of a narrow window is full width already.
	if key == "v" && m.splitNarrow() && (m.section == secProfiles || m.section == secStores) {
		return handled(m, nil)
	}
	// The keys of an open relation are the graph's.
	if !m.hasDetail() || m.relationOpen() {
		return m, nil, false
	}
	logs, tests := m.section == secAPILogs, m.section == secTestResults
	node, ok := m.wbSelectedNode()
	testNode := tests && ok && node.kind == wbNodeTest
	explain := key == "v" && tests || key == "enter" && testNode
	switch {
	case m.splitNarrow() && !m.detailFull:
		if key == "tab" || key == "enter" && (m.section == secTuples || m.section == secChanges || logs) || explain {
			// Tests keeps its own setting, so the panel stays when the window
			// gets wide.
			var cmd tea.Cmd
			if (explain || tests) && !m.wb.verbose {
				cmd = m.toggleVerbose()
			}
			m.openPanel()
			return handled(m, cmd)
		}
		return m, nil, false
	case m.splitNarrow():
		switch {
		case key == "tab" && !logs, key == "enter" && (m.section == secTuples || m.section == secChanges):
			return handled(m.closePanel())
		case explain:
			var cmd tea.Cmd
			if m.wb.verbose {
				cmd = m.toggleVerbose()
			}
			m.detailFull = false
			return handled(m, cmd)
		case key == "v" && !logs && m.section != secModel:
			m.detailFull = false
			return handled(m.toggleCompact())
		case key == "/":
			// Bring the list back so the filter prompt is visible, then let
			// the section start the filter.
			m.detailFull = false
			m.resize()
			return m, nil, false
		case key == "up", key == "k", key == "down", key == "j":
			// These step through the list under the panel.
			return m, nil, false
		}
		// API Logs keeps its own movement keys over the panel.
		if logs {
			return m, nil, false
		}
	case key == "tab" && !logs && m.panelShown():
		m.panelFocus = !m.panelFocused()
		return handled(m, nil)
	case key == "enter" && (m.section == secTuples || m.section == secChanges):
		return handled(m.toggleCompact())
	case key == "enter" && logs:
		m.apiLogShut = !m.apiLogShut
		return handled(m, nil)
	case !m.panelFocused():
		return m, nil, false
	}
	if rows, ok := m.panelScrollKey(key); ok {
		// With all of the panel in view, the keys that move step through the
		// list, as in a narrow window. The review has no list beside its panel.
		if m.section != secModel {
			if p := m.sidePanel(); p != nil && m.sh.PanelMaxScroll(p) == 0 {
				return m, nil, false
			}
		}
		m.scrollPanel(rows)
		return handled(m, nil)
	}
	// A filter is typed into the list, so the keys go back to it first.
	if key == "/" {
		m.panelFocus = false
	}
	return m, nil, false
}
