package playground

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/list"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

// This file turns mouse input into actions. The map of what was drawn says what
// is under the pointer; nothing here works out where things are on the screen.

// HoverAt implements hit.Hoverer.
func (m Model) HoverAt(x, y int) string {
	h, _ := m.sh.Regions().Press(x, y)
	return h.ID
}

// Hovered implements hit.Hoverer.
func (m Model) Hovered() string { return m.hover }

// screenID names what is on screen, but not what is selected or focused on it:
// a second press on a row must count, one on what has just come up must not.
func (m Model) screenID() string {
	title, _ := m.dialogContent()
	return strings.Join([]string{
		sectionNames[m.section], title,
		strconv.Itoa(int(m.formKind)), strconv.Itoa(int(m.opt.view)),
		strconv.FormatBool(m.editorOpen), strconv.FormatBool(m.editing),
		strconv.FormatBool(m.showRes), strconv.FormatBool(m.filterTyping()),
		strconv.Itoa(int(m.sh.SidebarShown())), strconv.FormatBool(m.pal != nil),
	}, "|") + "|"
}

func (m Model) handleClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	// Nothing is drawn to press on in a window too small to show the panes.
	if msg.Button != tea.MouseLeft || m.ready && m.tooSmall() {
		return m, nil
	}
	h, ok := m.sh.Regions().Press(msg.X, msg.Y)
	// Asked for presses on nothing too: the rest of a double click must not
	// act on what the first press brought up in its place.
	if m.guard.Stray(msg.X, msg.Y, m.screenID()+h.ID, time.Now()) {
		return m, nil
	}
	if h.ID != "do:dialog-outside" {
		m.formNote = false
	}
	// The menu takes every press, and leaves what is being typed as it was.
	if m.pal != nil {
		return m.pressPalette(h)
	}
	// A press elsewhere leaves a list filter, applying it. The filter field, the
	// hints of the typing itself and the moving of the sidebar do not.
	var left tea.Cmd
	stays := h.ID == "key:/" || h.ID == "bar" || h.ID == "key:ctrl+k" || h.ID == "sidebar" || h.ID == "do:sidebar-outside" || strings.HasPrefix(h.ID, "type:")
	// A filter with nothing typed draws no selection, so a press on a row must
	// only select it: List.Press does that while the filter is still open.
	blankRow := strings.HasPrefix(h.ID, "row:") && m.filterTyping() && m.activeList() != nil && m.activeList().Model.FilterValue() == ""
	if m.filterTyping() && !stays && !blankRow {
		m, left = m.leaveTyping()
	}
	var nm tea.Model
	var cmd tea.Cmd
	// A card acts on release, so that a drag from it can pan.
	if ok && !strings.HasPrefix(h.ID, cardID) {
		nm, cmd = m.press(h)
	} else {
		nm, cmd = m.pressArea(msg.X, msg.Y)
	}
	return nm, tea.Batch(left, cmd)
}

// press runs what the pressed region stands for.
func (m Model) press(h hit.Hit) (tea.Model, tea.Cmd) {
	if press := m.ui().press; press != nil {
		if nm, cmd, ok := press(m, h); ok {
			return nm, cmd
		}
	}
	kind, arg, _ := strings.Cut(h.ID, ":")
	switch kind {
	case "key":
		return m.pressAction(arg)
	case "type":
		if m.dialogOpen() {
			return m.pressButton(arg)
		}
		return m.sendKey(arg)
	case "nav":
		i, _ := strconv.Atoi(arg)
		return m.pressSection(section(i))
	case "crumb":
		return m.pressSection(map[string]section{"profile": secProfiles, "store": secStores, "model": secModel}[arg])
	case "sidebar":
		return m.toggleSidebar()
	case "bar":
		return m.sendKey("ctrl+k")
	case "row":
		name, _, _ := strings.Cut(arg, ":")
		return m.pressRow(name, h)
	case "field", "fill":
		return m.pressForm(h)
	case "do":
		return m.pressOwn(arg)
	}
	return m, nil
}

// pressOwn runs the regions that only this screen draws.
func (m Model) pressOwn(do string) (tea.Model, tea.Cmd) {
	switch do {
	case "dialog-outside":
		return m.pressOutside()
	case "sidebar-outside":
		m.closeSidebarOver()
	case "close-panel":
		m.focus = shell.FocusPanel
		return m.closePanel()
	case "undo-tuple":
		return m.undoDelete()
	case "write-another":
		return m.writeAnother()
	}
	if at, ok := strings.CutPrefix(do, "tuple:"); ok {
		return m.pressTuple(at)
	}
	if strings.HasPrefix(do, "opt-") {
		return m.pressOpt(do)
	}
	// A button whose action no key does.
	if name, ok := strings.CutPrefix(do, "action:"); ok {
		for _, a := range m.actions() {
			if a.name != name {
				continue
			}
			if a.run != nil {
				return a.run(m)
			}
			m.focus = shell.FocusPanel
			return m.pressAction(a.key)
		}
	}
	return m, nil
}

// sendKey does what the key a token names does.
func (m Model) sendKey(token string) (tea.Model, tea.Cmd) {
	return m.dispatch(keyMsg(token))
}

// pressAction runs one of the screen's actions from its key hint. It leaves the
// field being typed in first, so that the key is not typed into it.
func (m Model) pressAction(tok string) (tea.Model, tea.Cmd) {
	// The filter field: a press starts typing from either side, and does no more
	// once it is being typed in.
	if tok == "/" && (m.activeList() != nil || m.section == secAPILogs) {
		if m.filterTyping() {
			return m, nil
		}
		m.focus = shell.FocusPanel
	}
	before := m
	m, left := m.leaveTyping()
	var nm tea.Model = m
	var cmd tea.Cmd
	switch {
	case m.focus != shell.FocusSidebar || slices.Contains([]string{"ctrl+k", "?", "esc"}, tok):
		nm, cmd = m.sendKey(tok)
	// The actions act on the panel, so a press from the sidebar enters it
	// first, as the same key does there.
	case tok == "q":
		nm, cmd = m.quit()
	case tok == "enter":
		m.focus = shell.FocusPanel
		nm, cmd = m.descendSection()
	case len(tok) > 1 || m.sidebarReplays(tok) ||
		slices.ContainsFunc(m.actionsAt(inPanel), func(a action) bool { return a.key == tok }):
		nm, cmd = m.enterPanelAndReplay(tok)
	}
	return keepTyping(before, nm, tea.Batch(left, cmd))
}

// leaveTyping leaves a query field or a list filter, keeping what was typed. A
// dialog or the DSL editor is left only by its own keys.
func (m Model) leaveTyping() (Model, tea.Cmd) {
	if m.dialogOpen() || m.editorOpen {
		return m, nil
	}
	if m.section == secQuery && m.editing {
		m.editing = false
		m.qform.Blur()
		m.showParkedTree()
	}
	if m.filterTyping() {
		nm, cmd := m.sendKey("enter")
		return nm.(Model), cmd
	}
	return m, nil
}

// pressSection goes to a section, from wherever the pointer named it. Unsaved
// edits in the DSL editor are asked about first.
func (m Model) pressSection(to section) (tea.Model, tea.Cmd) {
	if m.editorOpen && m.modelEdited() {
		m.confirm = &confirmAction{title: "Discard the edits?", action: "Discard", detail: "The changes to the model are not applied yet.", run: func(m *Model) tea.Cmd {
			m.editorOpen, m.editorErr = false, ""
			nm, cmd := m.pressSection(to)
			*m = nm.(Model)
			return cmd
		}}
		return m, nil
	}
	if to != secModel && m.unwritten() > 0 { // ask before the focus moves: Cancel leaves it
		return m.leaving(func(m Model) (tea.Model, tea.Cmd) { return m.pressSection(to) })
	}
	m.editorOpen = false
	m, left := m.leaveTyping()
	m.closeSidebarOver()
	m.focus = shell.FocusPanel
	nm, cmd := m.openSection(to)
	return nm, tea.Batch(left, cmd)
}

// pressOutside is a press beside a dialog: esc, unless that would throw away
// something typed.
func (m Model) pressOutside() (tea.Model, tea.Cmd) {
	if m.clock.Now().Sub(m.dlg.opened) < outsideGrace {
		return m, nil
	}
	typed := m.formDialogActive() && m.form.Dirty() || m.wb.newPromptOpen && m.wb.newPromptInput != ""
	if typed && m.confirm == nil {
		m.formNote = true
		return m, nil
	}
	return m.sendKey("esc")
}

func (m Model) listNamed(name string) *list.List {
	return map[string]*list.List{
		"profiles": m.profilesList, "stores": m.storesList, "tuples": m.tuplesList, "models": m.modelsList,
		"changes": m.changesList, "assertions": m.assertionsList, "history": m.historyList,
	}[name]
}

// pressRow selects a list row; a press on the selected one opens it. A menu
// that closes on a choice takes the first press as the choice.
func (m Model) pressRow(name string, h hit.Hit) (tea.Model, tea.Cmd) {
	l := m.listNamed(name)
	if l == nil {
		return m, nil
	}
	menu := name == "models" || name == "history"
	if menu && l.SettingFilter() {
		l.Update(keyMsg("enter"))
	}
	pressed := l.Press(h)
	if pressed == list.PressNone {
		return m, nil
	}
	if !menu {
		m.focus, m.panelFocus = shell.FocusPanel, false
		if pressed == list.PressMoved {
			return m, nil
		}
		// There enter puts the panel away again, and a press only shows.
		if (m.section == secTuples || m.section == secChanges) && !m.splitNarrow() && m.panelShown() {
			return m, nil
		}
	}
	return m.sendKey("enter")
}

func (m Model) pressForm(h hit.Hit) (tea.Model, tea.Cmd) {
	if m.form == nil {
		return m, nil
	}
	back := m.toContent()
	cmd, ok := m.form.Press(h)
	if !ok {
		return m, back
	}
	follow := m.syncTakeoverForm()
	m.refreshFormSuggestions()
	return m, tea.Batch(back, cmd, follow)
}

// dragState is what the held button is dragging: a list's scrollbar, or else
// the model diagram.
type dragState struct {
	list             *list.List
	panel            bool   // the side panel's scrollbar
	apiLog           bool   // the request list's scrollbar
	tree             bool   // the tests tree's scrollbar
	definition       bool   // the scrollbar under the diagram
	editor           bool   // the DSL editor's scrollbar
	opt              bool   // an optimizer view's scrollbar
	card             string // the diagram card pressed, "" for none
	section          section
	x, y, panX, panY int
	moved            bool
}

// Dragging tells the mouse filter whether a move with the button held has
// anything to move.
func (m Model) Dragging() bool { return m.drag != nil }

// pressArea is a press on a pane rather than on anything in it: it starts a
// drag where there is something to drag, and otherwise gives the pane focus.
func (m Model) pressArea(x, y int) (tea.Model, tea.Cmd) {
	h, ok := m.sh.Regions().Area(x, y)
	switch {
	case h.ID == "scrollbar:panel":
		m.dragPanel(h.Y)
		m.drag = &dragState{panel: true, section: m.section, y: y - h.Y}
	case h.ID == "scrollbar:apilog":
		m.dragAPILog(h.Y)
		m.drag = &dragState{apiLog: true, section: m.section, y: y - h.Y}
	case h.ID == "scrollbar:tests":
		m.dragTree(h.Y)
		m.drag = &dragState{tree: true, section: m.section, y: y - h.Y}
	case h.ID == "scrollbar:definition":
		m.dragDefinition(h.Y)
		m.drag = &dragState{definition: true, section: m.section, y: y - h.Y}
	case h.ID == "scrollbar:editor":
		m.dragEditor(h.Y)
		m.drag = &dragState{editor: true, section: m.section, y: y - h.Y}
	case h.ID == "scrollbar:opt":
		m.dragOpt(h.Y)
		m.drag = &dragState{opt: true, section: m.section, y: y - h.Y}
	case strings.HasPrefix(h.ID, "scrollbar:"):
		if l := m.listNamed(strings.TrimPrefix(h.ID, "scrollbar:")); l != nil {
			l.ScrollTo(h.Y)
			m.drag = &dragState{list: l, section: m.section, y: y - h.Y}
		}
	// A press that opens nothing leaves the caret where it was.
	case m.typingInQuery() && !m.dialogOpen() && !m.sh.InSidebar(x, y):
		m.focus = shell.FocusPanel
	case h.ID == "panel":
		m, left := m.leaveTyping()
		m.focus, m.panelFocus = shell.FocusPanel, m.section != secAPILogs
		m.apiLogHeld = m.section == secAPILogs
		return m, left
	case h.ID == "scroll:graph":
		m.focus = shell.FocusPanel
		card, _ := m.sh.Regions().Press(x, y)
		m.drag = &dragState{
			section: m.section, x: x, y: y, card: card.ID,
			panX: m.graphVP.XOffset(), panY: m.graphVP.YOffset(),
		}
	case h.ID == "scroll:editor":
		m.focus = shell.FocusPanel
		m.pressEditor(h)
	case !ok && m.dialogOpen():
	default:
		m, left := m.leaveTyping()
		m.focus, m.panelFocus = shell.FocusPanel, false
		if !ok && m.sh.InSidebar(x, y) {
			m.focus = shell.FocusSidebar
		}
		return m, left
	}
	return m, nil
}

func (m Model) handleMotion(msg tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	d := m.drag
	if d == nil || msg.Button != tea.MouseLeft {
		m.drag, m.hover = nil, m.HoverAt(msg.X, msg.Y)
		return m, nil
	}
	if d.panel {
		m.dragPanel(msg.Y - d.y)
		return m, nil
	}
	if d.apiLog {
		m.dragAPILog(msg.Y - d.y)
		return m, nil
	}
	if d.tree {
		m.dragTree(msg.Y - d.y)
		return m, nil
	}
	if d.definition {
		m.dragDefinition(msg.Y - d.y)
		return m, nil
	}
	if d.editor {
		if m.editorOpen {
			m.dragEditor(msg.Y - d.y)
		}
		return m, nil
	}
	if d.opt {
		m.dragOpt(msg.Y - d.y)
		return m, nil
	}
	if d.list != nil {
		d.list.ScrollTo(msg.Y - d.y)
		return m, nil
	}
	d.moved = d.moved || msg.X != d.x || msg.Y != d.y
	if d.moved {
		m.graphVP.SetXOffset(d.panX + d.x - msg.X)
		m.snapGraphTo(d.panY + d.y - msg.Y)
	}
	return m, nil
}
