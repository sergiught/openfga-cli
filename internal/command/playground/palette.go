package playground

import (
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// paletteCmd is one command-palette row: its title, the key (and section) that
// does the same thing outside the palette, shown right-aligned, and what
// running it does. Append rows to paletteCommands to add commands.
type paletteCmd struct {
	title, keyHint string
	run            func(m Model) (tea.Model, tea.Cmd)
}

// inSection jumps to sec with its panel focused (running the section's enter
// hook), then replays key there, the way pressing it in the panel would.
func inSection(m Model, sec section, key string) (tea.Model, tea.Cmd) {
	m.focus = shell.FocusPanel
	nm, cmd := m.gotoSection(sec)
	mm, ok := nm.(Model)
	if !ok {
		return nm, cmd
	}
	if key == "" {
		return mm, cmd
	}
	m2, cmd2 := mm.handleSectionKey(key, keyMsg(key))
	return m2, tea.Batch(cmd, cmd2)
}

// paletteCommands lists the palette rows for the current state: the actions
// that need a store are left out until one is selected.
func (m Model) paletteCommands() []paletteCmd {
	var cmds []paletteCmd
	act := func(title, hint string, sec section, key string) {
		cmds = append(cmds, paletteCmd{title, hint, func(m Model) (tea.Model, tea.Cmd) { return inSection(m, sec, key) }})
	}
	if m.storeID != "" {
		act("Add tuple", "a · Tuples", secTuples, "a")
		cmds = append(cmds, paletteCmd{"Run a check", "Tuple Queries", func(m Model) (tea.Model, tea.Cmd) {
			nm, cmd := inSection(m, secQuery, "")
			mm, ok := nm.(Model)
			if !ok {
				return nm, cmd
			}
			if mm.qmode != 0 {
				mm.qmode = 0
				mm.rebuildQueryForm()
				mm.hasResult = false
			}
			return mm, tea.Batch(cmd, mm.enterQueryEdit())
		}})
		act("Edit model DSL", "e · Model", secModel, "e")
		act("Switch model", "m · Model", secModel, "m")
		act("Add assertion", "a · Assertions", secAssertions, "a")
		act("Run all assertions", "t · Assertions", secAssertions, "t")
	}
	act("Run tests", "t · Tests", secTestResults, "t")
	act("New test file", "a · Tests", secTestResults, "a")
	switch m.section {
	case secStores:
		act("Reload", "r · Stores", secStores, "r")
	case secModel, secTuples, secChanges, secAssertions:
		if m.storeID != "" {
			act("Reload", "r · "+sectionNames[m.section], m.section, "r")
		}
	}
	act("Clear API logs", "x · API Logs", secAPILogs, "x")
	motionTitle := "Motion: turn off"
	if !motion.Enabled() {
		motionTitle = "Motion: turn on"
	}
	cmds = append(cmds,
		paletteCmd{motionTitle, "", func(m Model) (tea.Model, tea.Cmd) {
			cmd := m.toggleMotion()
			return m, cmd
		}},
		paletteCmd{"Glyphs: cycle", "ctrl+g", func(m Model) (tea.Model, tea.Cmd) {
			cmd := m.cycleIcons()
			return m, cmd
		}},
	)
	for _, name := range theme.Names() {
		if name == style.Active.Name {
			continue
		}
		cmds = append(cmds, paletteCmd{"Theme: " + name, "", func(m Model) (tea.Model, tea.Cmd) {
			cmd := m.setTheme(name)
			return m, cmd
		}})
	}
	cmds = append(cmds,
		paletteCmd{"Help", "?", func(m Model) (tea.Model, tea.Cmd) {
			m.helpOpen = true
			m.helpScroll = 0
			return m, nil
		}},
		paletteCmd{"Quit", "q", func(m Model) (tea.Model, tea.Cmd) { return m, tea.Quit }},
	)
	for i, name := range sectionNames {
		cmds = append(cmds, paletteCmd{"Go to " + name, "section " + itoa(i+1), func(m Model) (tea.Model, tea.Cmd) {
			return inSection(m, section(i), "")
		}})
	}
	for _, s := range m.stores {
		cmds = append(cmds, paletteCmd{"Switch store: " + s.Name, "enter · Stores", func(m Model) (tea.Model, tea.Cmd) {
			cmd := m.selectStore(s)
			nm, navCmd := inSection(m, secModel, "")
			return nm, tea.Batch(cmd, navCmd)
		}})
	}
	return cmds
}
