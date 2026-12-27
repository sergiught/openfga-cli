package playground

import (
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// sayNoStore says why a key that needs a store did nothing.
func (m *Model) sayNoStore() tea.Cmd {
	text := "Select a store first: 2 opens Stores"
	if m.storeGone {
		text = m.noStoreReason()
	}
	return m.wbStatus(toast.Info, text)
}
