package playground

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

const storeGoneSaid = "This store is gone from the server"

const storeDeletedToast = "store-deleted"

// storeNotFound is whether the server said it has no such store.
func storeNotFound(err error) bool {
	return err != nil && strings.Contains(err.Error(), "store_id_not_found")
}

// noStoreReason is why a write has no store to go to.
func (m Model) noStoreReason() string {
	if m.storeGone {
		return storeGoneSaid + "."
	}
	return "no store is open"
}

// loseStore leaves the open store, which somebody else has deleted. Stores
// opens so another can be picked, unless something typed is open: that stays,
// and has no store to be written to. No other store is opened unasked, and the
// profile keeps its store ID, so the next run says it again.
func (m *Model) loseStore() tea.Cmd {
	if m.ephemeralStoreID == m.storeID {
		m.ephemeralStoreID, m.ephemeralModelID = "", ""
	}
	typing := m.formKind != formNone || m.editorOpen || m.editing
	// A question about what went with the store goes too; any other stays.
	if m.confirm != nil && m.confirm.ofStore == m.storeID {
		m.confirm = nil
	}
	m.renewReqCtx()
	m.clearResourcePending()
	m.dropObjectTuples()
	dropped := m.closeStore()
	m.storeGone = true
	m.resize() // Stores gives a row to saying so
	m.refreshStoreRows()
	m.refreshProfileRows()
	m.heard(nil)
	said := m.wbStatus(toast.Error, storeGoneSaid)
	if typing || m.confirm != nil || m.storeInUse() {
		return tea.Batch(dropped, said)
	}
	nm, nav := m.gotoSection(secStores)
	*m = nm.(Model)
	m.focus = shell.FocusPanel
	return tea.Batch(dropped, said, nav)
}

// openStoreName is the open store as a question names it. A very long name
// loses its middle, so that the words around it stay in a small window.
func (m Model) openStoreName() string {
	if n := m.currentStoreName(); n != "" {
		return elideMiddle(safeText(n), 24)
	}
	return midElide(safeText(m.storeID))
}

// onProfile ends a question about deleting with the profile it goes to.
func (m Model) onProfile() string {
	if m.profile == "" {
		return "?"
	}
	return " on " + safeText(m.profile) + "?"
}

// closeStore forgets the open store and all that was read from it, and says
// when rewrites accepted in a review went with it.
func (m *Model) closeStore() tea.Cmd {
	var said tea.Cmd
	if m.unwritten() > 0 {
		said = m.wbStatus(toast.Warn, "The accepted rewrites were dropped: the store was deleted.")
	}
	m.stopOptimizer()
	m.dropResultToasts()
	m.setAssertions(nil) // a run of them is called off
	m.forgetDelete()
	m.cancelPath()
	m.cancelWhy()
	m.replaceStoreState("", "", "")
	m.forgetFailures()
	return said
}
