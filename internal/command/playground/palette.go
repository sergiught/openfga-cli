package playground

// The palette is the menu over the command bar: what can be done here, the
// sections, the app's settings, the profiles, stores and tuples, searched as it
// is typed.

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
	"github.com/sergiught/openfga-cli/internal/ui/picker"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

const (
	palettePrompt = "type to search"
	paletteTitle  = "Go to or run"
)

// paletteCmd is one row of the palette.
type paletteCmd struct {
	group, title, keyHint string
	// words are more to find the row by.
	words string
	// id is set where the title may repeat.
	id string
	// stays leaves what is being typed as it is: the row changes the app only.
	stays bool
	// sidebar works the sidebar itself, so one lying over the section stays
	// for it.
	sidebar bool
	// why opens the resolution tree.
	why bool
	run func(m Model) (tea.Model, tea.Cmd)
}

// rowID is what the choice finds the row by.
func (c paletteCmd) rowID() string {
	if c.id != "" {
		return c.id
	}
	return c.group + "/" + c.title
}

// palette is the open menu.
type palette struct {
	input textinput.Model
	pick  *picker.Picker
	view  picker.View
	note  string
	// Whether the rows are the types and relations of the model alone.
	find bool
	// themeOrig is the theme active before a row previewed another.
	themeOrig string
}

func (m *Model) openPalette() {
	m.showMenu(&palette{}, palettePrompt)
}

// showMenu opens p over the command bar, with prompt where the typing goes.
func (m *Model) showMenu(p *palette, prompt string) {
	m.hover, m.drag = "", nil
	p.input = field.NewInput(prompt)
	p.input.Focus()
	m.pal = p
	m.searchPalette()
}

func (m *Model) closePalette() {
	m.restorePaletteTheme()
	m.pal = nil
}

// paletteQuery is the words typed.
func (m Model) paletteQuery() []string {
	return strings.Fields(strings.ToLower(m.pal.input.Value()))
}

// paletteRows are the rows the typed words find, the best first. Loaded tuples
// join them once there is a word, and so do the model's types and relations,
// which stand after the commands, right before the tuples.
func (m Model) paletteRows() []paletteCmd {
	words := m.paletteQuery()
	if m.pal.find {
		return matchRows(m.findCommands(), words)
	}
	cmds := m.paletteCommands()
	if len(words) == 0 {
		return cmds
	}
	rows := matchRows(append(cmds, m.tupleCommands()...), words)
	at := slices.IndexFunc(rows, func(c paletteCmd) bool { return c.group == tupleGroup })
	if at < 0 {
		at = len(rows)
	}
	return slices.Insert(rows, at, matchRows(m.findCommands(), words)...)
}

// tupleRowsShown bounds the tuples one search lists.
const tupleRowsShown = 50

// searchPalette starts the list again from the top for what is typed.
func (m *Model) searchPalette() {
	m.pal.view = picker.View{}
	m.fillPalette(0)
}

// fillPalette builds the rows and highlights row at.
func (m *Model) fillPalette(at int) {
	typed := len(m.paletteQuery()) > 0
	var items []picker.Item
	tuples, left, found, more := 0, 0, 0, 0
	for _, c := range m.paletteRows() {
		if c.group == tupleGroup {
			if tuples == tupleRowsShown {
				left++
				continue
			}
			tuples++
		}
		if c.group == findGroup {
			if m.pal.find {
				c.group = "" // the menu's title says it
			} else if found == findRowsShown {
				more++
				continue
			}
			found++
		}
		items = append(items, picker.Item{Group: c.group, Title: c.title, Key: icons.ASCII(c.keyHint), Value: c.rowID()})
	}
	var notes []string
	if more > 0 {
		notes = append(notes, itoa(more)+" more types and relations match: type more")
	}
	if left > 0 {
		notes = append(notes, itoa(left)+" more tuples match: type more")
	}
	switch {
	case m.pal.find:
		if len(items) == 0 {
			notes = append(notes, "No type or relation matches.")
		}
	case typed && m.tuplesCapped:
		notes = append(notes, "only the "+itoa(len(m.tuples))+" tuples loaded were searched")
	case typed && m.tupleFilters.applied.Active():
		notes = append(notes, "only the tuples the server filter matched were searched")
	case len(items) == 0:
		notes = append(notes, "No command matches.")
	}
	m.pal.note = strings.Join(notes, "\n")
	m.pal.pick = picker.New(items)
	m.pal.pick.SetName("palette")
	m.pal.pick.Find = m.paletteQuery()
	m.pal.pick.SetCursor(at)
}

// palettePaste carries what a ctrl+v in the palette fetched, so that it reaches
// the palette or nothing: the input's own message would go to whatever is open
// when it arrives.
type palettePaste struct{ msg tea.Msg }

// pastePalette takes what is typed or pasted into the command bar.
func (m Model) pastePalette(msg tea.Msg) (tea.Model, tea.Cmd) {
	was := m.pal.input.Value()
	input, cmd := m.pal.input.Update(msg)
	m.pal.input = input
	if input.Value() != was {
		m.searchPalette()
		m.previewPaletteTheme()
	}
	// Any other command is the cursor's blink, which the palette goes without.
	if k, ok := msg.(tea.KeyPressMsg); ok && k.String() == "ctrl+v" && cmd != nil {
		return m, func() tea.Msg { return palettePaste{cmd()} }
	}
	return m, nil
}

// handlePaletteKey is a key while the palette is open.
func (m Model) handlePaletteKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc", "ctrl+k":
		m.closePalette()
		return m, nil
	case "enter":
		return m.choosePaletteRow()
	case "up", "ctrl+p", "shift+tab":
		m.pal.pick.Move(-1)
	case "down", "ctrl+n", "tab":
		m.pal.pick.Move(1)
	case "pgup":
		m.pal.pick.Page(-1)
	case "pgdown":
		m.pal.pick.Page(1)
	default:
		return m.pastePalette(k)
	}
	m.previewPaletteTheme()
	return m, nil
}

// pressPalette is a press while the palette is open: a row chooses at once, and
// a press beside the menu closes it.
func (m Model) pressPalette(h hit.Hit) (tea.Model, tea.Cmd) {
	switch {
	case m.pal.pick.Press(h), h.ID == "key:enter", h.ID == "type:enter":
		return m.choosePaletteRow()
	case h.ID == "do:menu-outside", h.ID == "bar", h.ID == "key:esc", h.ID == "type:esc":
		m.closePalette()
	}
	return m, nil
}

// choosePaletteRow does what the highlighted row says.
func (m Model) choosePaletteRow() (tea.Model, tea.Cmd) {
	id := m.pal.pick.Selected().Value
	if id == "" {
		return m, nil
	}
	m.restorePaletteTheme()
	// Built now: rows come and go while the palette is open.
	cmds := m.paletteRows()
	m.pal = nil
	// A question that came up meanwhile is answered first: a row's key would
	// answer it unread.
	if m.dialogOpen() {
		return m, nil
	}
	for _, c := range cmds {
		if c.rowID() != id {
			continue
		}
		if c.stays {
			return c.run(m)
		}
		if !c.sidebar {
			m.closeSidebarOver()
		}
		// A tree that waits for the query form to be left was not asked for, so
		// it must not open under a row picked over the form.
		var parked *fga.ResNode
		if m.section == secQuery && m.editing && !c.why {
			parked, m.modeKept[0].tree = m.modeKept[0].tree, nil
		}
		store := m.storeID
		before := m
		m, left := m.leaveTyping()
		// Leaving the form opened it, and the row's own key would close it.
		if c.why && m.showRes {
			return m, left
		}
		nm, cmd := c.run(m)
		if mm, ok := nm.(Model); ok && parked != nil && !mm.showRes && mm.modeKept[0].tree == nil && mm.storeID == store {
			mm.modeKept[0].tree = parked
			nm = mm
		}
		return keepTyping(before, nm, tea.Batch(left, cmd))
	}
	return m, nil
}

// drawPalette sets the command bar, and the menu over it while it is open.
func (m Model) drawPalette() {
	m.sh.SetMenu("")
	if m.pal == nil {
		m.sh.SetCommandBar(shell.CommandBar{Prompt: paletteTitle, Key: "ctrl+k", Dim: m.editorOpen || m.sidebarCoversTyping()})
		return
	}
	w, h := m.sh.MenuSize()
	field.StyleInput(&m.pal.input) // a theme row previews its theme
	m.pal.input.SetWidth(m.sh.InputWidth())
	m.sh.SetCommandBar(shell.CommandBar{Typing: true, Input: m.pal.input.View()})
	title := paletteTitle
	if m.pal.find {
		title = findTitle
	}
	m.sh.SetMenu(picker.Menu(&m.pal.view, m.pal.pick, title, m.pal.note, w, m.height/2, h))
}

// inSection jumps to sec with its panel focused (running the section's enter
// hook), then replays key there, the way pressing it in the panel would.
func inSection(m Model, sec section, key string) (tea.Model, tea.Cmd) {
	// Asked here, so that the key below is not typed at the question.
	if sec != secModel && m.unwritten() > 0 {
		return m.leaving(func(m Model) (tea.Model, tea.Cmd) { return inSection(m, sec, key) })
	}
	m.focus = shell.FocusPanel
	jump := m.gotoSection
	if key == "" {
		jump = m.openSection
	}
	nm, cmd := jump(sec)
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

// selectedNames head the rows for what is selected.
var selectedNames = map[section]string{
	secProfiles: "This profile", secStores: "This store", secModel: "This model",
	secTuples: "This tuple", secChanges: "This change", secQuery: "This answer",
	secAssertions: "This assertion", secTestResults: "This test", secAPILogs: "This request",
}

const tupleGroup = "Tuples"

// sectionCommands are the rows for what the sections can do: what acts on the
// selection here, the sections, then everything else that applies here and what
// the other sections offer from anywhere.
func (m Model) sectionCommands() []paletteCmd {
	var selected, rest []paletteCmd
	var mine []action
	for _, sec := range paletteOrder {
		if sec == m.section {
			for _, a := range m.actions() {
				if a.name == "" {
					continue
				}
				if a.on == onSelected || a.at == inPanel {
					mine = append(mine, a)
					continue
				}
				rest = append(rest, actionRow(sec, a, "Do"))
			}
			slices.SortStableFunc(mine, byUse)
			for _, a := range mine {
				selected = append(selected, actionRow(sec, a, selectedNames[sec]))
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
			// Its key does nothing here, so the row says where it goes.
			rest = append(rest, paletteCmd{group: "Do", title: a.name, keyHint: sectionNames[sec], words: a.words, run: run})
		}
	}
	for i, name := range sectionNames {
		selected = append(selected, paletteCmd{
			group: "Go to", title: name, keyHint: itoa(i + 1), words: "go to section",
			run: func(m Model) (tea.Model, tea.Cmd) { return inSection(m, section(i), "") },
		})
	}
	return append(selected, rest...)
}

// actionRow is the row of an action of the section on screen.
func actionRow(sec section, a action, group string) paletteCmd {
	// a.shown can name two keys at once, and a row of the palette does one thing.
	return paletteCmd{
		group: group, title: a.name, keyHint: a.key, words: a.words,
		why: sec == secQuery && a.key == "w",
		run: func(m Model) (tea.Model, tea.Cmd) { return m.runAction(a) },
	}
}

// paletteOrder is the order of the sections' rows: the ones most used first.
var paletteOrder = []section{
	secTuples, secQuery, secModel, secAssertions, secProfiles,
	secStores, secTestResults, secChanges, secAPILogs,
}

// appCommands are what the app itself does.
func (m Model) appCommands() []paletteCmd {
	motionTitle := "Motion: turn off"
	if !motion.Enabled() {
		motionTitle = "Motion: turn on"
	}
	cmds := []paletteCmd{
		{title: "Open or close the sidebar", keyHint: "ctrl+b", words: "rail navigation menu", sidebar: true, run: Model.toggleSidebar},
		{title: motionTitle, words: "animation", stays: true, run: func(m Model) (tea.Model, tea.Cmd) {
			cmd := m.toggleMotion()
			return m, cmd
		}},
		{title: "Icons: next style", keyHint: "ctrl+g", words: "glyphs symbols nerdfont unicode", stays: true, run: func(m Model) (tea.Model, tea.Cmd) {
			cmd := m.cycleIcons()
			return m, cmd
		}},
	}
	current := m.currentThemeName()
	for _, name := range theme.Names() {
		if name != "mono" && m.colourOff() {
			continue
		}
		c := paletteCmd{title: "Theme: " + name, words: "colour color", stays: true, run: func(m Model) (tea.Model, tea.Cmd) {
			if name == m.currentThemeName() {
				return m, nil
			}
			cmd := m.setTheme(name)
			return m, cmd
		}}
		if name == current {
			c.id = "Do/" + c.title
			c.title += currentMark()
		}
		cmds = append(cmds, c)
	}
	cmds = append(cmds,
		paletteCmd{title: "Help", keyHint: "?", words: "keys shortcuts", run: func(m Model) (tea.Model, tea.Cmd) {
			m.helpOpen = true
			m.helpScroll = 0
			return m, nil
		}},
		paletteCmd{title: "Quit", keyHint: "ctrl+c", words: "exit close", run: Model.quit},
	)
	for i := range cmds {
		cmds[i].group = "Do"
	}
	return cmds
}

// paletteCommands lists the rows for the current state, without the tuples.
func (m Model) paletteCommands() []paletteCmd {
	cmds := append(m.sectionCommands(), m.appCommands()...)
	const group = "Switch to"
	for _, name := range m.cli.Config.ProfileNames() {
		cmds = append(cmds, paletteCmd{group: group, title: "Profile: " + name, words: "switch use", run: func(m Model) (tea.Model, tea.Cmd) {
			return m.leaving(func(m Model) (tea.Model, tea.Cmd) {
				cmd := m.switchProfile(name)
				nm, navCmd := inSection(m, secProfiles, "")
				return nm, tea.Batch(cmd, navCmd)
			})
		}})
	}
	names := map[string]int{}
	for _, s := range m.stores {
		names[s.Name]++
	}
	for _, s := range m.stores {
		title := "Store: " + safeText(s.Name)
		if names[s.Name] > 1 {
			title += " (" + shortStoreID(s.ID) + ")"
		}
		if s.ID == m.storeID {
			title += currentMark()
		}
		cmds = append(cmds, paletteCmd{group: group, title: title, words: "switch open", id: "store:" + s.ID, run: func(m Model) (tea.Model, tea.Cmd) {
			return m.leaving(func(m Model) (tea.Model, tea.Cmd) {
				cmd := m.selectStore(s)
				// The section stays, to compare two stores. Profiles shows nothing
				// of a store's, so it gives way to the model.
				to := m.section
				if to == secProfiles {
					to = secModel
				}
				nm, navCmd := inSection(m, to, "")
				return nm, tea.Batch(cmd, navCmd)
			})
		}})
	}
	return cmds
}

// tupleCommands are the loaded tuples; choosing one selects it in Tuples.
func (m Model) tupleCommands() []paletteCmd {
	cmds := make([]paletteCmd, 0, len(m.tuples))
	for _, t := range m.tuples {
		key := fga.FormatTuple(t.Key)
		cmds = append(cmds, paletteCmd{
			group: tupleGroup,
			title: safeText(t.Key.User) + " " + safeText(t.Key.Relation) + " " + safeText(t.Key.Object),
			words: safeText(key), id: "tuple:" + key,
			run: showTuple(key),
		})
	}
	return cmds
}

// showTuple selects the tuple key in Tuples.
func showTuple(key string) func(Model) (tea.Model, tea.Cmd) {
	return func(m Model) (tea.Model, tea.Cmd) {
		if m.unwritten() > 0 { // ask before the list's filter is touched
			return m.leaving(showTuple(key))
		}
		nm, cmd := inSection(m, secTuples, "")
		if mm, ok := nm.(Model); ok {
			mm.tuplesList.ResetFilter()
			mm.tuplesList.SelectID(key)
		}
		return nm, cmd
	}
}

// shortStoreID is the last few characters of a store ID, enough to tell two
// stores with the same name apart.
func shortStoreID(id string) string {
	r := []rune(id)
	return string(r[max(len(r)-6, 0):])
}

// currentThemeName is the theme the palette marks "current": the one active
// before any live preview began.
func (m Model) currentThemeName() string {
	if m.pal != nil && m.pal.themeOrig != "" {
		return m.pal.themeOrig
	}
	return style.Active.Name
}

// previewPaletteTheme applies the theme the keys are on without saving it;
// moving onto any other row puts the original back.
func (m *Model) previewPaletteTheme() {
	at := m.pal.pick.Cursor()
	name, ok := strings.CutPrefix(m.pal.pick.Selected().Value, "Do/Theme: ")
	if !ok || name == m.currentThemeName() {
		m.restorePaletteTheme()
		return
	}
	if m.pal.themeOrig == "" {
		m.pal.themeOrig = style.Active.Name
	}
	m.applyTheme(name)
	m.fillPalette(at) // the keys beside the names take the theme's colour
}

// restorePaletteTheme undoes a live theme preview, if one is in effect.
func (m *Model) restorePaletteTheme() {
	if m.pal == nil || m.pal.themeOrig == "" {
		return
	}
	orig := m.pal.themeOrig
	m.pal.themeOrig = ""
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
