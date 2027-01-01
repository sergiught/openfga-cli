package playground

import (
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// sectionUI is what one section draws and how it takes input. A nil hook
// leaves that to the shared code.
type sectionUI struct {
	noun    string // what one of its rows is
	actions func() []action
	body    func(m Model, w, h int) string
	panel   func(m Model, w, h int) *shell.Panel // nil, or a nil result: no panel
	press   func(m Model, h hit.Hit) (tea.Model, tea.Cmd, bool)
	wheel   func(m Model, h hit.Hit, rows int) (tea.Model, tea.Cmd, bool)
	keys    func(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool)
}

// uiOf is the section's own drawing and input.
func uiOf(s section) sectionUI {
	switch s {
	case secProfiles:
		return profilesUI()
	case secStores:
		return storesUI()
	case secModel:
		return modelUI()
	case secTuples:
		return tuplesUI()
	case secChanges:
		return changesUI()
	case secQuery:
		return queriesUI()
	case secAssertions:
		return assertionsUI()
	case secTestResults:
		return testsUI()
	case secAPILogs:
		return apiLogsUI()
	}
	return sectionUI{}
}

// ui is the current section's.
func (m Model) ui() sectionUI { return uiOf(m.section) }

// handled is what a section's hook answers when the input was its own.
func handled(m tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd, bool) { return m, cmd, true }
