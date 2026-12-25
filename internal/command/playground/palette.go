package playground

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// paletteCmd is one command-palette row: its title, the key (and section) that
// does the same thing outside the palette, shown right-aligned, and what
// running it does. Append rows to paletteCommands to add commands.
type paletteCmd struct {
	title, keyHint string
	run            func(m Model) (tea.Model, tea.Cmd)
	// id is the row's unique identity when its title may repeat (store rows
	// carry the store ID); empty means the title is the identity.
	id string
	// words are more to find the row by.
	words string
}

// rowID is what the palette list and enter use to find the row.
func (c paletteCmd) rowID() string {
	if c.id != "" {
		return c.id
	}
	return c.title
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

// sectionCommands are the rows for what the sections can do: all that applies
// in this one, then what the others offer from anywhere.
func (m Model) sectionCommands() []paletteCmd {
	var cmds []paletteCmd
	row := func(a action, sec section, run func(Model) (tea.Model, tea.Cmd)) {
		key := a.shown
		if key == "" {
			key = a.key
		}
		cmds = append(cmds, paletteCmd{title: a.name, keyHint: m.sectionHint(key, sec), run: run, words: a.words})
	}
	for _, sec := range paletteOrder {
		if sec == m.section {
			for _, a := range m.actions() {
				if a.name != "" {
					row(a, sec, func(m Model) (tea.Model, tea.Cmd) { return m.runAction(a) })
				}
			}
			continue
		}
		there := m
		there.section = sec
		for _, a := range actionsOf(sec) {
			if a.anywhere == nil || !a.anywhere(there) {
				continue
			}
			run := a.run
			if run == nil {
				run = func(m Model) (tea.Model, tea.Cmd) { return inSection(m, sec, a.key) }
			}
			row(a, sec, run)
		}
	}
	return cmds
}

// paletteOrder is the order of the sections' rows: the ones most used first.
var paletteOrder = []section{
	secTuples, secQuery, secModel, secAssertions, secProfiles,
	secStores, secTestResults, secChanges, secAPILogs,
}

// appCommands are what the app itself does, apart from its themes and quitting.
func appCommands() []paletteCmd {
	motionTitle := "Motion: turn off"
	if !motion.Enabled() {
		motionTitle = "Motion: turn on"
	}
	return []paletteCmd{
		{title: motionTitle, words: "animation", run: func(m Model) (tea.Model, tea.Cmd) {
			cmd := m.toggleMotion()
			return m, cmd
		}},
		{title: "Glyphs: cycle", keyHint: "ctrl+g", words: "icons nerdfont unicode", run: func(m Model) (tea.Model, tea.Cmd) {
			cmd := m.cycleIcons()
			return m, cmd
		}},
	}
}

// quitCommands close the list of the app's own.
func quitCommands() []paletteCmd {
	return []paletteCmd{
		{title: "Help", keyHint: "?", words: "keys shortcuts", run: func(m Model) (tea.Model, tea.Cmd) {
			m.helpOpen = true
			m.helpScroll = 0
			return m, nil
		}},
		{title: "Quit", keyHint: "ctrl+c", words: "exit close", run: func(m Model) (tea.Model, tea.Cmd) { return m, tea.Quit }},
	}
}

// paletteCommands lists the palette rows for the current state: the actions
// that need a store are left out until one is selected.
func (m Model) paletteCommands() []paletteCmd {
	var cmds []paletteCmd
	cmds = m.sectionCommands()
	for _, name := range m.cli.Config.ProfileNames() {
		cmds = append(cmds, paletteCmd{"Switch profile: " + name, m.sectionHint("enter", secProfiles), func(m Model) (tea.Model, tea.Cmd) {
			cmd := m.switchProfile(name)
			nm, navCmd := inSection(m, secProfiles, "")
			return nm, tea.Batch(cmd, navCmd)
		}, "", ""})
	}
	cmds = append(cmds, appCommands()...)
	current := m.currentThemeName()
	for _, name := range theme.Names() {
		if name != "mono" && m.colourOff() {
			continue
		}
		if name == current {
			cmds = append(cmds, paletteCmd{title: "Theme: " + name + currentMark(), run: func(m Model) (tea.Model, tea.Cmd) {
				return m, nil
			}})
			continue
		}
		cmds = append(cmds, paletteCmd{"Theme: " + name, "", func(m Model) (tea.Model, tea.Cmd) {
			cmd := m.setTheme(name)
			return m, cmd
		}, "", ""})
	}
	cmds = append(cmds, quitCommands()...)
	for i, name := range sectionNames {
		cmds = append(cmds, paletteCmd{"Go to " + name, "section " + itoa(i+1), func(m Model) (tea.Model, tea.Cmd) {
			return inSection(m, section(i), "")
		}, "", ""})
	}
	names := map[string]int{}
	for _, s := range m.stores {
		names[s.Name]++
	}
	for _, s := range m.stores {
		title := "Switch store: " + s.Name
		if names[s.Name] > 1 {
			title += " (" + shortStoreID(s.ID) + ")"
		}
		cmds = append(cmds, paletteCmd{title, m.sectionHint("enter", secModel), func(m Model) (tea.Model, tea.Cmd) {
			cmd := m.selectStore(s)
			nm, navCmd := inSection(m, secModel, "")
			return nm, tea.Batch(cmd, navCmd)
		}, "store:" + s.ID, ""})
	}
	return cmds
}

// shortStoreID is the last few characters of a store ID, enough to tell two
// stores with the same name apart.
func shortStoreID(id string) string {
	r := []rune(id)
	return string(r[max(len(r)-6, 0):])
}

// sectionHint is the right-hand label of a palette row that acts in sec: the
// key alone when that section is already open, otherwise the key and where the
// row will take you, since selecting it switches section first.
func (m Model) sectionHint(hint string, sec section) string {
	key, _, _ := strings.Cut(hint, " · ")
	if sec == m.section {
		if key == "" {
			return sectionNames[sec]
		}
		return key + " · " + sectionNames[sec]
	}
	goes := "(goes to " + sectionNames[sec] + ")"
	if key == "" {
		return goes
	}
	return key + " " + goes
}

// currentThemeName is the theme the palette marks "current": the one active
// before any live preview began.
func (m Model) currentThemeName() string {
	if m.paletteThemeOrig != "" {
		return m.paletteThemeOrig
	}
	return style.Active.Name
}

// previewPaletteTheme applies the theme under the palette cursor without
// saving it; moving onto any other row puts the original back.
func (m *Model) previewPaletteTheme() {
	it, ok := m.paletteList.Selected()
	if ok && strings.HasPrefix(it.ID, "Theme: ") {
		name, _, _ := strings.Cut(strings.TrimPrefix(it.ID, "Theme: "), " ")
		if name != m.currentThemeName() && slices.Contains(theme.Names(), name) {
			if m.paletteThemeOrig == "" {
				m.paletteThemeOrig = style.Active.Name
			}
			m.applyTheme(name)
			return
		}
	}
	m.restorePaletteTheme()
}

// restorePaletteTheme undoes a live theme preview, if one is in effect.
func (m *Model) restorePaletteTheme() {
	if m.paletteThemeOrig == "" {
		return
	}
	orig := m.paletteThemeOrig
	m.paletteThemeOrig = ""
	m.applyTheme(orig)
}

// currentMark flags the active theme's row; the check glyph gives way to
// plain text when glyphs are off.
func currentMark() string {
	if icons.Current() == icons.ModeOff {
		return " (current)"
	}
	return " " + style.IconCheck + " current"
}

// colourOff reports whether colour is disabled for this session: the flags, or
// the environment (NO_COLOR, TERM=dumb, FORCE_COLOR) as the command layer reads it.
func (m Model) colourOff() bool {
	return m.cli.NoColor || m.cli.Plain || cli.ColorDisabledByEnv()
}

// matchesWords is whether query is part of one of a row's other words.
func matchesWords(words, query string) bool {
	return query != "" && strings.Contains(words, strings.ToLower(query))
}
