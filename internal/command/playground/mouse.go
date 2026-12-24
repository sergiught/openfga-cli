package playground

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/list"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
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
		strconv.Itoa(int(m.sh.SidebarShown())),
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
	if !ok {
		return m.pressArea(msg.X, msg.Y)
	}
	if h.ID != "do:dialog-outside" {
		m.formNote = false
	}
	return m.press(h)
}

// press runs what the pressed region stands for.
func (m Model) press(h hit.Hit) (tea.Model, tea.Cmd) {
	kind, arg, _ := strings.Cut(h.ID, ":")
	switch kind {
	case "key":
		return m.pressAction(arg)
	case "type":
		return m.sendKey(arg)
	case "nav":
		i, _ := strconv.Atoi(arg)
		return m.pressSection(section(i))
	case "crumb":
		return m.pressSection(map[string]section{"profile": secProfiles, "store": secStores, "model": secModel}[arg])
	case "sidebar":
		m, left := m.leaveTyping()
		nm, cmd := m.toggleSidebar()
		return nm, tea.Batch(left, cmd)
	case "bar":
		return m.sendKey("ctrl+k")
	case "row":
		name, _, _ := strings.Cut(arg, ":")
		return m.pressRow(name, h)
	case "field", "fill":
		if name, _, _ := strings.Cut(arg, ":"); name == "query" {
			return m.pressQueryForm(h)
		}
		return m.pressForm(h)
	case "do":
		return m.pressOwn(arg)
	}
	return m, nil
}

// pressOwn runs the regions that only this screen draws.
func (m Model) pressOwn(do string) (tea.Model, tea.Cmd) {
	name, arg, _ := strings.Cut(do, ":")
	n, _ := strconv.Atoi(arg)
	switch name {
	case "dialog-outside":
		return m.pressOutside()
	case "sidebar-outside":
		m.closeSidebarOver()
	case "mode":
		switch arg {
		case "prev":
			m.cycleQueryMode(-1)
		case "next":
			m.cycleQueryMode(1)
		default:
			m.setQueryMode(n)
		}
	case "path":
		m.setResPathOnly(arg == "acl")
	case "tab":
		m.apiLogTab, m.focus = n, shell.FocusPanel
		m.refreshAPILogVP()
	case "log":
		return m.pressLogRow(n)
	case "node":
		m.focus = shell.FocusPanel
		if n == m.wb.treeSel {
			return m.sendKey("enter")
		}
		m.wb.treeSel, m.wb.detailScroll = n, 0
		m.clampWbTreeSel()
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
	m, left := m.leaveTyping()
	var nm tea.Model = m
	var cmd tea.Cmd
	switch {
	case m.focus != shell.FocusSidebar || slices.Contains([]string{"ctrl+k", "?", "esc"}, tok):
		nm, cmd = m.sendKey(tok)
	// The actions act on the panel, so a press from the sidebar enters it
	// first, as the same key does there.
	case tok == "q":
		cmd = tea.Quit
	case tok == "enter":
		m.focus = shell.FocusPanel
		nm, cmd = m.descendSection()
	case len(tok) > 1 || m.sidebarReplays(tok):
		nm, cmd = m.enterPanelAndReplay(tok)
	}
	return nm, tea.Batch(left, cmd)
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
		m.confirm = &confirmAction{action: "Discard", subject: "unsaved model edits", run: func(m *Model) tea.Cmd {
			m.editorOpen, m.editorErr = false, ""
			nm, cmd := m.pressSection(to)
			*m = nm.(Model)
			return cmd
		}}
		return m, nil
	}
	m.editorOpen = false
	m, left := m.leaveTyping()
	m.closeSidebarOver()
	m.focus = shell.FocusPanel
	nm, cmd := m.gotoSection(to)
	return nm, tea.Batch(left, cmd)
}

// pressOutside is a press beside a dialog: esc, unless that would throw away
// something typed.
func (m Model) pressOutside() (tea.Model, tea.Cmd) {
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
		"changes": m.changesList, "assertions": m.assertionsList, "palette": m.paletteList, "history": m.historyList,
	}[name]
}

// pressRow selects a list row; a press on the selected one opens it. A menu
// that closes on a choice takes the first press as the choice.
func (m Model) pressRow(name string, h hit.Hit) (tea.Model, tea.Cmd) {
	l := m.listNamed(name)
	if l == nil {
		return m, nil
	}
	menu := name == "palette" || name == "models" || name == "history"
	if menu && l.SettingFilter() {
		l.Update(keyMsg("enter"))
	}
	pressed := l.Press(h)
	if pressed == list.PressNone {
		return m, nil
	}
	if !menu {
		m.focus = shell.FocusPanel
		if pressed == list.PressMoved {
			return m, nil
		}
	}
	return m.sendKey("enter")
}

// pressLogRow selects the API Logs entry drawn on row n of the list. Requests
// arrive between a draw and a press, so it is found from what was drawn rather
// than from the log as it now stands.
func (m Model) pressLogRow(n int) (tea.Model, tea.Cmd) {
	d := m.apiLogDrawn
	if m.recorder == nil || d == nil {
		return m, nil
	}
	entries, total := m.recorder.Since(0)
	idx := d.first + n + total - d.total
	if idx >= len(entries) {
		return m, nil
	}
	m.focus = shell.FocusPanel
	if idx == m.apiLogSel && total == m.apiLogTotal {
		return m.sendKey("enter")
	}
	m.selectAPILog(idx)
	return m, nil
}

// selectAPILog selects the entry idx places from the newest.
func (m *Model) selectAPILog(idx int) {
	_, m.apiLogTotal = m.recorder.Since(0)
	moved := idx != m.apiLogSel
	m.apiLogSel = idx
	if moved {
		m.apiLogHScroll = 0
	}
	m.refreshAPILogVP()
	if moved {
		m.apiLogVP.GotoTop()
	}
}

// pressQueryForm presses a query field, which starts typing as enter would.
func (m Model) pressQueryForm(h hit.Hit) (tea.Model, tea.Cmd) {
	m.focus = shell.FocusPanel
	var enter tea.Cmd
	if !m.editing {
		enter = m.enterQueryEdit()
	}
	at, before := m.fieldErrorAt()
	cmd, ok := m.qform.Press(h)
	if !ok {
		return m, enter
	}
	follow, _ := m.syncQueryForm(at, before)
	m.refreshQuerySuggestions()
	return m, tea.Batch(enter, cmd, follow)
}

func (m Model) pressForm(h hit.Hit) (tea.Model, tea.Cmd) {
	if m.form == nil {
		return m, nil
	}
	cmd, ok := m.form.Press(h)
	if !ok {
		return m, nil
	}
	follow := m.syncTakeoverForm()
	m.refreshFormSuggestions()
	return m, tea.Batch(cmd, follow)
}

// dragState is what the held button is dragging: a list's scrollbar, or else
// the model diagram.
type dragState struct {
	list                     *list.List
	section                  section
	x, y, cx, cy, panX, panY int
	moved                    bool
}

// pressArea is a press on a pane rather than on anything in it: it starts a
// drag where there is something to drag, and otherwise gives the pane focus.
func (m Model) pressArea(x, y int) (tea.Model, tea.Cmd) {
	h, ok := m.sh.Regions().Area(x, y)
	switch {
	case strings.HasPrefix(h.ID, "scrollbar:"):
		if l := m.listNamed(strings.TrimPrefix(h.ID, "scrollbar:")); l != nil {
			l.ScrollTo(h.Y)
			m.drag = &dragState{list: l, section: m.section, y: y - h.Y}
		}
	case h.ID == "scroll:graph":
		m.focus = shell.FocusPanel
		m.drag = &dragState{
			section: m.section, x: x, y: y, cx: h.X, cy: h.Y,
			panX: m.graphVP.XOffset(), panY: m.graphVP.YOffset(),
		}
	case h.ID == "scroll:editor":
		m.focus = shell.FocusPanel
		m.pressEditor(h)
	case !ok && m.dialogOpen(), m.editing:
	case !ok && m.sh.InSidebar(x):
		m.focus = shell.FocusSidebar
	default:
		m.focus = shell.FocusPanel
	}
	return m, nil
}

// pressEditor puts the DSL editor's cursor on the pressed letter.
func (m *Model) pressEditor(h hit.Hit) {
	row := m.editorTop + h.Y
	if row >= m.editor.LineCount() {
		return
	}
	// A line is its number, two spaces and then the text, which scrolls
	// sideways to keep the cursor in sight.
	gutter := len(strconv.Itoa(m.editor.LineCount())) + 2
	w, _ := m.contentSize()
	from := max(0, m.editor.Cursor().Col-max(1, w-gutter)+1)
	col := vimedit.ColAt(m.editor.Line(row), from, max(h.X-gutter, 0))
	m.editor.SetCursor(vimedit.Pos{Row: row, Col: col})
}

func (m Model) handleMotion(msg tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	d := m.drag
	if d == nil || msg.Button != tea.MouseLeft {
		m.drag, m.hover = nil, m.HoverAt(msg.X, msg.Y)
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

// handleRelease ends a drag. A press on the diagram that never moved is a press
// on the card under it: it selects the card, and again expands it.
func (m Model) handleRelease() (tea.Model, tea.Cmd) {
	d := m.drag
	m.drag = nil
	if d == nil || d.list != nil || d.moved {
		return m, nil
	}
	x, y := d.cx+m.graphVP.XOffset(), d.cy+m.graphVP.YOffset()
	for _, b := range m.graphBounds {
		if b.X > x || x >= b.X+b.W || b.Y > y || y >= b.Y+b.H {
			continue
		}
		if b.Type == m.graphSel {
			m.toggleGraphCard()
			return m, nil
		}
		m.graphSel = b.Type
		m.graphVP.SetContent(m.renderGraph())
		// The pressed card is on screen: stop any scroll still heading for the
		// card selected before.
		m.snapGraphTo(m.graphVP.YOffset())
		return m, nil
	}
	return m, nil
}

// wheelRows is how far one notch of the wheel moves a view.
const wheelRows = 3

func (m Model) handleWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if m.ready && m.tooSmall() {
		return m, nil
	}
	rows, sideways := wheelRows, 0
	switch msg.Button {
	case tea.MouseWheelUp:
		rows = -wheelRows
	case tea.MouseWheelLeft:
		sideways = -graphColStep
	case tea.MouseWheelRight:
		sideways = graphColStep
	}
	switch {
	case m.dialogOpen():
		if sideways == 0 {
			m.wheelDialog(rows)
		}
	case m.sh.InSidebar(msg.X):
	// A sideways swipe pans the diagram; elsewhere it is ignored rather than
	// taken for a downward scroll.
	case sideways != 0:
		if m.section == secModel && m.opt.view == optNone && !m.editorOpen {
			return m.panGraph(sideways)
		}
	default:
		h, _ := m.sh.Regions().Area(msg.X, msg.Y)
		return m.wheelArea(h.ID, rows)
	}
	return m, nil
}

// wheelArea moves the view of the pane under the pointer, not its selection,
// where the pane keeps the two apart.
func (m Model) wheelArea(id string, rows int) (tea.Model, tea.Cmd) {
	if m.editorOpen {
		m.wheelEditor(rows)
		return m, nil
	}
	dir := "down"
	if rows < 0 {
		dir = "up"
	}
	kind, name, _ := strings.Cut(id, ":")
	switch {
	case id == "list:apilog":
		return m.handleSectionKey(dir, keyMsg(dir))
	case id == "list:tests":
		m.wheelTree(rows)
	case kind == "list" || kind == "scrollbar":
		if l := m.listNamed(name); l != nil {
			l.Wheel(rows)
		}
	case id == "scroll:apilog" && rows < 0:
		m.apiLogVP.ScrollUp(wheelRows)
	case id == "scroll:apilog":
		m.apiLogVP.ScrollDown(wheelRows)
	case id == "scroll:detail":
		_, h := m.contentSize()
		_, detailH := m.wbLayout(h)
		_, card := m.wbDetail()
		for range wheelRows {
			m.wb.detailScroll = clampScroll(m.wb.detailScroll, rows < 0, card, detailH)
		}
	case m.section == secTestResults:
		m.wheelResults(rows)
	case m.section == secModel && m.opt.view != optNone:
		m.moveOptCursor(rows / wheelRows)
	case m.section == secModel:
		return m.scrollGraph(rows)
	case m.section == secQuery && m.showRes:
		m.resVP.SetYOffset(m.resVP.YOffset() + rows)
	case m.section == secQuery:
		m.qform.Wheel(rows)
	}
	return m, nil
}

func (m *Model) wheelResults(rows int) {
	switch {
	case m.wb.running:
	// The coverage report has no cursor: the wheel scrolls its window of lines.
	case m.wb.showCoverage && m.wb.coverage != nil:
		w, h := m.contentSize()
		for range wheelRows {
			m.wb.covScroll = clampScroll(m.wb.covScroll, rows < 0, renderWorkbenchCoverage(m.wb.coverage, w), h)
		}
	default:
		m.wheelTree(rows)
	}
}

// wheelTree moves through the tests tree, which scrolls only with its selection.
func (m *Model) wheelTree(rows int) {
	m.wb.treeSel += rows / wheelRows
	m.wb.detailScroll = 0
	m.clampWbTreeSel()
}

// wheelEditor scrolls the DSL editor. Scrolling moves the cursor, so it waits
// while a command or an operator is half typed and would change its target.
func (m *Model) wheelEditor(rows int) {
	if m.editor.Mode() == vimedit.Command || m.editor.Pending() != "" {
		return
	}
	m.editor.SetViewportHeight(m.editorViewportRows())
	m.editor.SetTop(m.editorTop)
	m.editor.Scroll(rows)
	m.editorTop = m.editor.Top()
}

func (m *Model) wheelDialog(rows int) {
	dir := "down"
	if rows < 0 {
		dir = "up"
	}
	switch {
	case m.helpOpen:
		m.scrollHelp(rows)
	case m.formErr != "" || m.confirm != nil:
		for range wheelRows {
			m.scrollMessageDialog(dir)
		}
	case m.opt.dialog:
		m.scrollDialog(rows)
	case m.paletteOpen:
		m.paletteList.Wheel(rows)
	case m.wb.newPromptOpen:
	case m.formKind != formNone:
		m.form.Wheel(rows)
	case m.modelPicking:
		m.modelsList.Wheel(rows)
	case m.historyPicking:
		m.historyList.Wheel(rows)
	}
}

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
			m.focus = shell.FocusSidebar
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

func (m *Model) closeSidebarOver() {
	if m.sh.SidebarShown() == shell.SidebarOver {
		m.sh.SetSidebarMode(m.savedSidebar())
	}
}

// hintToken is the key a hint names, "" for one that names none.
func hintToken(hint string) string {
	if rest, ok := strings.CutPrefix(hint, "enter "); ok {
		hint = "↵ " + rest
	}
	return shell.KeyToken(hint)
}

// pressable marks each hint of a dialog footer that names one key.
func pressable(hints string) string {
	parts := strings.Split(hints, " · ")
	for i, p := range parts {
		if tok := hintToken(ansi.Strip(p)); tok != "" {
			parts[i] = hit.Mark("type:"+tok, p)
		}
	}
	return strings.Join(parts, " · ")
}
