package tui

// This file is the mouse: what a press, a drag and the wheel do on both
// screens. Where something is comes from the regions of the last draw. A press
// never does more than a key could, so whatever it opens, presses or closes
// goes through the key handlers, and their guards apply to it.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// ClickResult is what a press found in a component.
type ClickResult int

const (
	// ClickNothing is a press on nothing that can be chosen.
	ClickNothing ClickResult = iota
	// ClickMoved is a press the component has dealt with: it moved its
	// selection, or its focus, to what was pressed.
	ClickMoved
	// ClickAgain is a press that opens what is selected. The host sends enter.
	ClickAgain
)

// wheelLines is how far one notch of the wheel scrolls.
const wheelLines = 3

// rowsAbove is the rows head takes over what is drawn after it: head ends in
// the newline that starts that row.
func rowsAbove(head string) int { return lipgloss.Height(head) - 1 }

// pressComponent gives c the press on a region it drew.
func pressComponent(c component, h hit.Hit) (ClickResult, tea.Cmd) {
	_, menu := c.(menu)
	if p, ok := c.(pickerHost); ok {
		if picks, _ := p.shownPicker(); picks != nil {
			at := picks.Cursor()
			_, inForm := c.(formHost)
			switch {
			case !picks.Press(h):
				return ClickNothing, nil
			// A picker inside a form closes on its choice, like a menu.
			case menu || at == picks.Cursor() || inForm:
				return ClickAgain, nil
			}
			return ClickMoved, nil
		}
	}
	if l := listOf(c); l != nil {
		switch l.Press(h) {
		case uilist.PressMoved:
			if menu {
				return ClickAgain, nil
			}
			return ClickMoved, nil
		case uilist.PressAgain:
			return ClickAgain, nil
		}
		return ClickNothing, nil
	}
	if p, ok := c.(interface{ press(hit.Hit) }); ok {
		p.press(h)
		return ClickMoved, nil
	}
	if f := formOf(c); f != nil {
		if cmd, ok := f.Press(h); ok {
			// What a key to the form leads to, a press on it does too.
			if fc, ok := c.(formChanger); ok {
				cmd = tea.Batch(cmd, fc.formChanged())
			}
			return ClickMoved, cmd
		}
	}
	return ClickNothing, nil
}

// wheelComponent scrolls what c shows by rows. area is the region under the
// pointer.
func wheelComponent(c component, area string, rows int) {
	if t, ok := c.(*testEditor); ok && area == eventArea {
		t.evOff = max(t.evOff+rows, 0) // the draw clamps it to what there is
		return
	}
	if s, ok := c.(scroller); ok && !strings.HasPrefix(area, "list:") && !strings.HasPrefix(area, "scrollbar:") {
		s.scroll(rows)
		return
	}
	if p, ok := c.(pickerHost); ok {
		if picks, view := p.shownPicker(); picks != nil {
			view.Wheel(rows)
			return
		}
	}
	if l := listOf(c); l != nil {
		l.Wheel(rows)
		return
	}
	if f := formOf(c); f != nil {
		f.Wheel(rows)
	}
}

// regionKey is the key a "key:" or "type:" region stands for.
func regionKey(id string) (k tea.KeyPressMsg, ok bool) {
	kind, name, _ := strings.Cut(id, ":")
	if kind != "key" && kind != "type" {
		return k, false
	}
	for _, m := range []struct {
		prefix string
		mod    tea.KeyMod
	}{{"ctrl+", tea.ModCtrl}, {"alt+", tea.ModAlt}, {"shift+", tea.ModShift}} {
		if rest, found := strings.CutPrefix(name, m.prefix); found {
			name, k.Mod = rest, k.Mod|m.mod
		}
	}
	switch name {
	case "enter":
		k.Code = tea.KeyEnter
	case "esc":
		k.Code = tea.KeyEscape
	case "tab":
		k.Code = tea.KeyTab
	case "pgup":
		k.Code = tea.KeyPgUp
	case "pgdown":
		k.Code = tea.KeyPgDown
	case "space":
		k.Code, k.Text = tea.KeySpace, " "
	default:
		r := []rune(name)
		if len(r) != 1 {
			return k, false
		}
		k.Code = r[0]
		if k.Mod == 0 {
			k.Text = name
		}
	}
	return k, true
}

// wheelRows is how far a wheel message scrolls; a sideways one scrolls nothing.
func wheelRows(b tea.MouseButton) int {
	switch b {
	case tea.MouseWheelUp:
		return -wheelLines
	case tea.MouseWheelDown:
		return wheelLines
	}
	return 0
}

// scrollBar moves the list whose scrollbar is named id to row y of it.
func scrollBar(c component, id string, y int) {
	if l := listOf(c); l != nil && strings.HasPrefix(id, "scrollbar:") {
		l.ScrollTo(y)
	}
}

// setHover tints the region the pointer is on, "" for none.
func (w *workspace) setHover(id string) {
	w.hover = id
	w.sh.SetHover(id)
}

func (h *startScreen) setHover(id string) {
	h.hover = id
	h.sh.SetHover(id)
}

func (w *workspace) tooSmall() bool { return w.width < minWidth || w.height < minHeight }

// onScreen names what is up, so that the rest of a double click is told from a
// second press on the same thing.
func (w *workspace) onScreen() string {
	var over component
	if w.overlay != nil {
		over = w.overlay.top()
	}
	return fmt.Sprintf("%t %t %t %d %p %p %d ", w.help, w.pal != nil, w.previewShown(), w.active, w.stacks[w.active].top(), over, w.sh.SidebarShown())
}

// shown is the stack that takes presses: a dialog's, else the active pane's.
func (w *workspace) shown() (pane, *Stack) {
	if p, st := w.dialog(); st != nil {
		return p, st
	}
	return w.active, w.stacks[w.active]
}

func (w *workspace) press(m tea.MouseClickMsg) tea.Cmd {
	if m.Button != tea.MouseLeft || w.tooSmall() {
		return nil
	}
	h, _ := w.sh.Regions().Press(m.X, m.Y)
	if w.guard.Stray(m.X, m.Y, w.onScreen()+h.ID, time.Now()) {
		return nil
	}
	if w.pal != nil {
		return w.pressPalette(h)
	}
	w.kept = false // a press ends the note, as a key does
	_, st := w.shown()
	typing := st.FilterTyping()
	// The filter field starts the typing wherever the keys are, and does no
	// more when it is already being typed in.
	if h.ID == "key:/" {
		if typing {
			return nil
		}
		if _, st := w.dialog(); st == nil {
			w.focus = shell.FocusPanel
		}
	}
	if strings.HasPrefix(h.ID, "nav:") && w.over {
		w.closeOver()
	}
	// A button of the heading leaves the typing alone as its key's own does.
	if !typing || !leavesFilter(strings.Replace(h.ID, titleRegion, "key:", 1)) {
		return w.act(m, h)
	}
	kept := w.key(tea.KeyPressMsg{Code: tea.KeyEnter})
	return tea.Batch(kept, w.act(m, h))
}

// leavesFilter is whether a press on id first keeps what is typed in the
// filter. A row keeps it once it is selected, and the typing's own keys and
// the sidebar's button leave the typing alone.
func leavesFilter(id string) bool {
	switch id {
	case "sidebar", "do:sidebar-outside", "do:dialog-outside", "key:enter", "key:esc", "key:tab":
		return false
	}
	return !strings.HasPrefix(id, "type:") && !strings.HasPrefix(id, "row:")
}

// act is what a press on h does.
func (w *workspace) act(m tea.MouseClickMsg, h hit.Hit) tea.Cmd {
	// A button of the heading is for the pane, wherever the keys were. It has
	// a name of its own: the sidebar has an ↵ of its own too.
	if key, ok := strings.CutPrefix(h.ID, titleRegion); ok {
		w.focus, h.ID = shell.FocusPanel, "key:"+key
	}
	if k, ok := regionKey(h.ID); ok {
		// Typed into a field, ? would be a letter of it.
		if h.ID == "key:?" && !w.help {
			w.openHelp()
			return nil
		}
		return w.key(k)
	}
	if nav, ok := strings.CutPrefix(h.ID, "nav:"); ok {
		i, err := strconv.Atoi(nav)
		if err != nil || i < 0 || i >= int(paneCount) {
			return nil
		}
		// A press on the section already open goes back to its list.
		if p := pane(i); p == w.active && !w.paneHidden() {
			// The preview over the list would still cover where this goes.
			w.focus, w.previewUp = shell.FocusPanel, false
			return w.toRoot(p)
		}
		return w.show(pane(i))
	}
	switch h.ID {
	case "sidebar":
		return w.toggleSidebar()
	case "do:sidebar-outside":
		w.closeOver()
		return nil
	case "do:dialog-outside":
		return w.pressOutside()
	case "bar":
		if w.canOpenPalette() {
			return w.openPalette()
		}
		return nil
	case "do:close-panel":
		w.closePreview()
		return nil
	case "crumb:model":
		if _, st := w.dialog(); w.help || st != nil {
			return nil
		}
		return w.openModelDialog()
	}
	if w.help {
		return nil
	}
	p, st := w.shown()
	_, dialog := w.dialog()
	if strings.HasPrefix(h.ID, "row:") || strings.HasPrefix(h.ID, "field:") || strings.HasPrefix(h.ID, "fill:") {
		if dialog == nil {
			w.focus = shell.FocusPanel
		}
		return w.pressStack(p, h)
	}
	area, _ := w.sh.Regions().Area(m.X, m.Y)
	switch {
	case strings.HasPrefix(area.ID, "scrollbar:"):
		w.drag = area.ID
		w.dragTo(st, area.Y)
	case dialog != nil || w.typing():
	case w.sh.InSidebar(m.X, m.Y):
		w.focus = shell.FocusSidebar
	case area.ID == "editor" || area.ID == eventArea || strings.HasPrefix(area.ID, "list:"):
		w.focus = shell.FocusPanel
	}
	return nil
}

// pressStack gives p's top component the press.
func (w *workspace) pressStack(p pane, h hit.Hit) tea.Cmd {
	st := w.stackOf(p)
	// A filter being typed is kept once the row is selected: enter would
	// otherwise only accept it.
	accept := st.FilterTyping()
	res, cmd, out := st.Press(h)
	done := w.finish(p, cmd, out)
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	if accept && st.FilterTyping() { // the press may have closed a blank filter
		done = tea.Batch(done, w.key(enter))
	}
	if res != ClickAgain {
		return done
	}
	return tea.Batch(done, w.key(enter))
}

// pressOutside is a press beside the dialog: esc, unless that would lose what
// was typed into it.
func (w *workspace) pressOutside() tea.Cmd {
	if _, st := w.dialog(); !w.help && st != nil && st.Typed() {
		w.kept = true
		return nil
	}
	return w.key(tea.KeyPressMsg{Code: tea.KeyEscape})
}

// motion is the pointer moving: a drag of a scrollbar, else the hover tint.
func (w *workspace) motion(m tea.MouseMotionMsg) {
	if w.drag != "" && m.Button == tea.MouseLeft {
		if r, ok := w.sh.Regions().Find(w.drag); ok {
			_, st := w.shown()
			w.dragTo(st, m.Y-r.Y)
		}
		return
	}
	w.setHover(w.hoverAt(m.X, m.Y))
}

func (w *workspace) hoverAt(x, y int) string {
	h, _ := w.sh.Regions().Press(x, y)
	return h.ID
}

// wheel scrolls what is under the pointer. It moves the view, never the
// selection.
func (w *workspace) wheel(m tea.MouseWheelMsg) tea.Cmd {
	rows := wheelRows(m.Button)
	if rows == 0 || w.tooSmall() {
		return nil
	}
	if w.help {
		w.helpOff = max(w.helpOff+rows, 0) // the view clamps it to what there is
		return nil
	}
	area, _ := w.sh.Regions().Area(m.X, m.Y)
	_, dialog := w.dialog()
	switch {
	case w.pal != nil:
		w.pal.shown.Wheel(rows)
	case dialog != nil:
		if w.sh.InDialog(m.X, m.Y) {
			wheelComponent(dialog.top(), area.ID, rows)
		}
	case area.ID == "panel" || area.ID == "scrollbar:preview" || area.ID == "scrollbar:panel":
		w.scrollPanel(rows)
	case area.ID == "editor" || area.ID == eventArea || strings.HasPrefix(area.ID, "list:") || strings.HasPrefix(area.ID, "scrollbar:"):
		if !w.paneHidden() {
			wheelComponent(w.stacks[w.active].top(), area.ID, rows)
		}
	}
	return nil
}

func (h *startScreen) tooSmall() bool { return h.width < minWidth || h.height < minHeight }

func (h *startScreen) onScreen() string {
	return fmt.Sprintf("start %t %p ", h.help, h.st.top())
}

func (h *startScreen) press(m tea.MouseClickMsg) tea.Cmd {
	if m.Button != tea.MouseLeft || h.tooSmall() {
		return nil
	}
	at, _ := h.sh.Regions().Press(m.X, m.Y)
	if h.guard.Stray(m.X, m.Y, h.onScreen()+at.ID, time.Now()) {
		return nil
	}
	if at.ID == "key:/" && h.st.FilterTyping() {
		return nil // it is being typed in already
	}
	if k, ok := regionKey(at.ID); ok {
		if at.ID == "key:?" && !h.help {
			h.help, h.helpOff = true, 0
			return nil
		}
		return h.Update(k)
	}
	switch {
	case at.ID == "do:dialog-outside":
		h.help = false
	case h.help:
	case strings.HasPrefix(at.ID, "row:") || strings.HasPrefix(at.ID, "field:") || strings.HasPrefix(at.ID, "fill:"):
		accept := h.st.FilterTyping() // kept by the press, as in pressStack
		res, cmd, out := h.st.Press(at)
		done := h.finish(cmd, out)
		enter := tea.KeyPressMsg{Code: tea.KeyEnter}
		if accept && h.st.FilterTyping() {
			done = tea.Batch(done, h.Update(enter))
		}
		if res != ClickAgain {
			return done
		}
		return tea.Batch(done, h.Update(enter))
	default:
		if area, ok := h.sh.Regions().Area(m.X, m.Y); ok {
			h.drag = area.ID
			scrollBar(h.st.top(), area.ID, area.Y)
		}
	}
	return nil
}

func (h *startScreen) motion(m tea.MouseMotionMsg) {
	if h.drag != "" && m.Button == tea.MouseLeft {
		if r, ok := h.sh.Regions().Find(h.drag); ok {
			scrollBar(h.st.top(), h.drag, m.Y-r.Y)
		}
		return
	}
	h.setHover(h.hoverAt(m.X, m.Y))
}

func (h *startScreen) hoverAt(x, y int) string {
	at, _ := h.sh.Regions().Press(x, y)
	return at.ID
}

func (h *startScreen) wheel(m tea.MouseWheelMsg) {
	rows := wheelRows(m.Button)
	if rows == 0 || h.tooSmall() {
		return
	}
	if h.help {
		h.helpOff = max(h.helpOff+rows, 0) // the view clamps it to what there is
		return
	}
	if area, ok := h.sh.Regions().Area(m.X, m.Y); ok {
		wheelComponent(h.st.top(), area.ID, rows)
	}
}
