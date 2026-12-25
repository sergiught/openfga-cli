package playground

import (
	tea "charm.land/bubbletea/v2"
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
	// What a section leaves alone is its list's.
	if l := m.activeList(); l != nil {
		return m, l.Update(msg)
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
