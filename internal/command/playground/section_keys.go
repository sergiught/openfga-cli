package playground

import (
	tea "charm.land/bubbletea/v2"
)

// handleSectionKey handles a keypress when the right-hand panel has focus,
// dispatching per section (stores, model, tuples, changes, query, assertions,
// profiles). Split out of update.go to keep that file focused on the message
// dispatch loop.
func (m Model) handleSectionKey(key string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	nm, cmd, ok := m.panelKey(key)
	if ok {
		return nm, cmd
	}
	m = nm.(Model)
	if keys := m.ui().keys; keys != nil {
		if nm, cmd, ok := keys(m, msg); ok {
			return nm, cmd
		}
	}
	// What a section leaves alone is its list's.
	if l := m.activeList(); l != nil {
		return m, l.Update(msg)
	}
	return m, nil
}

// toggleCompact hides or shows the side panel: one setting for the sections
// with a list, whose rows are dense while it is hidden.
func (m Model) toggleCompact() (tea.Model, tea.Cmd) {
	m.compact = !m.compact
	m.populateTuples()
	m.populateChanges()
	m.populateAssertions()
	m.resize()
	m.panelFocus, m.detailFull = false, false
	if m.compact {
		m.status = "side panel hidden"
	} else {
		m.status = "side panel shown"
	}
	return m, nil
}

// listJump is where a cursor on row sel of n rows lands for a paging or jump
// key where page rows show at once; keys that are not one of those leave it alone.
func listJump(key string, sel, n, page int) int {
	page = max(page, 1)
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
