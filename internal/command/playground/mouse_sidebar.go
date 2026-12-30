package playground

import (
	tea "charm.land/bubbletea/v2"

	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

// savedSidebar is the sidebar mode chosen in the settings.
func (m Model) savedSidebar() shell.SidebarMode {
	switch m.cli.Config.SidebarMode() {
	case "open":
		return shell.SidebarOpen
	case "closed":
		return shell.SidebarClosed
	}
	return shell.SidebarAuto
}

// toggleSidebar switches between the sidebar and the rail and remembers the
// choice. In a narrow window the sidebar only comes up over the content.
func (m Model) toggleSidebar() (tea.Model, tea.Cmd) {
	if m.width < shell.OpenFrom {
		if m.sh.SidebarShown() == shell.SidebarOver {
			m.closeSidebarOver()
		} else {
			m.sh.SetSidebarMode(shell.SidebarOver)
			m.overFocus, m.focus = m.focus, shell.FocusSidebar
		}
		return m, nil
	}
	mode, word := shell.SidebarClosed, "closed"
	if m.sh.SidebarShown() == shell.SidebarClosed {
		mode, word = shell.SidebarOpen, "open"
	}
	m.sh.SetSidebarMode(mode)
	m.cli.Config.Sidebar = word
	m.resize()
	if err := m.saveConfig(); err != nil {
		return m, m.configSaveErrCmd(err)
	}
	return m, nil
}

// closeSidebarOver puts a sidebar lying over the content away. Put away with
// nothing chosen, it gives the focus back to where it was.
func (m *Model) closeSidebarOver() {
	if m.sh.SidebarShown() != shell.SidebarOver {
		return
	}
	m.sh.SetSidebarMode(m.savedSidebar())
	if m.focus == shell.FocusSidebar {
		m.focus = m.overFocus
	}
}
