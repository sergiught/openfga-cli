package playground

import (
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// toastHeld shows the warnings held while the program owns the terminal. An
// error toast, so that it stays long enough to be read.
func (m *Model) toastHeld(cmd tea.Cmd) tea.Cmd {
	for _, w := range client.TakeWarnings() {
		cmd = tea.Batch(cmd, m.toasts.Push(toast.Error, safeText(w)))
	}
	return cmd
}
