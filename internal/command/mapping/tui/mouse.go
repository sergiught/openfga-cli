package tui

// This file is the mouse: what a left click and the wheel do on both screens.
// A click never does more than a key could, so whatever it opens, presses or
// closes goes through the key handlers, and their guards apply to it.

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// ClickResult is what a click found in a component.
type ClickResult int

const (
	// ClickNothing is a click on nothing that can be chosen.
	ClickNothing ClickResult = iota
	// ClickMoved is a click the component has dealt with: it moved its
	// selection, or its focus, to what was clicked.
	ClickMoved
	// ClickAgain is a click on what was already selected. The host sends enter.
	ClickAgain
)

// wheelLines is how far one notch of the wheel scrolls text.
const wheelLines = 3

// rowsAbove is the rows head takes over what is drawn after it: head ends in
// the newline that starts that row.
func rowsAbove(head string) int { return lipgloss.Height(head) - 1 }

// clickList selects the row of l drawn at row y of the list's own view.
func clickList(l *uilist.List, y int) ClickResult {
	i := -1
	if y >= 0 { // a title bar's height under the top must not round to row 0
		i = l.IndexAt(y)
	}
	switch {
	case i < 0:
		return ClickNothing
	case i != l.Model.Index():
		l.SelectIndex(i)
		return ClickMoved
	case l.SettingFilter():
		return ClickMoved // enter would accept the filter, not open the row
	}
	return ClickAgain
}

// hintKey is the key a footer hint stands for, when it stands for one. A hint
// for a range of keys ("1-4", "↑↓", "pgup / pgdown") says nothing about which.
func hintKey(hint string) (tea.KeyPressMsg, bool) {
	name, _ := splitHint(hint)
	// Of several keys for one thing the first will do. "/" alone is a key.
	if first, _, ok := strings.Cut(name, "/"); ok && first != "" {
		name = strings.TrimSpace(first)
	}
	var k tea.KeyPressMsg
	for {
		if rest, ok := strings.CutPrefix(name, "ctrl+"); ok {
			name, k.Mod = rest, k.Mod|tea.ModCtrl
		} else if rest, ok := strings.CutPrefix(name, "alt+"); ok {
			name, k.Mod = rest, k.Mod|tea.ModAlt
		} else {
			break
		}
	}
	switch name {
	case "↵":
		k.Code = tea.KeyEnter
	case "esc":
		k.Code = tea.KeyEscape
	case "tab":
		k.Code = tea.KeyTab
	case "space":
		k.Code, k.Text = tea.KeySpace, " "
	case "pgup", "pgdown", "↑", "↓":
		return k, false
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

func wheelKey(b tea.MouseButton) (tea.KeyPressMsg, bool) {
	switch b {
	case tea.MouseWheelUp:
		return tea.KeyPressMsg{Code: tea.KeyUp}, true
	case tea.MouseWheelDown:
		return tea.KeyPressMsg{Code: tea.KeyDown}, true
	}
	return tea.KeyPressMsg{}, false // sideways swipes scroll nothing
}

func (w *workspace) tooSmall() bool { return w.width < minWidth || w.height < minHeight }

func (w *workspace) click(m tea.MouseClickMsg) tea.Cmd {
	if m.Button != tea.MouseLeft || w.tooSmall() {
		return nil
	}
	esc := tea.KeyPressMsg{Code: tea.KeyEscape}
	// Under a dialog nothing reacts: outside it is esc.
	if w.help || w.overlay != nil {
		if !w.sh.InDialog(m.X, m.Y) {
			return w.key(esc)
		}
		if w.help {
			return nil
		}
		return w.clickOverlay(m.X, m.Y)
	}
	if hint := w.sh.KeyHit(m.X, m.Y); hint != "" {
		if k, ok := hintKey(hint); ok {
			return w.key(k)
		}
		return nil
	}
	if !w.sh.InBody(m.Y) {
		return nil // the top bar and the status line are no pane
	}
	if i := w.sh.NavHit(m.X, m.Y); i >= 0 {
		if w.typing() {
			return nil // the digit would be typed
		}
		digit := strconv.Itoa(i + 1)
		return w.key(tea.KeyPressMsg{Code: []rune(digit)[0], Text: digit})
	}
	if w.sh.InSidebar(m.X) {
		if !w.typing() {
			w.focus = shell.FocusSidebar
		}
		return nil
	}

	bx, by := w.sh.MainBodyOrigin()
	width, height := w.mainSize()
	if w.active == paneRules && w.previewShown() {
		width = editorWidth(width)
		if m.X >= bx+width {
			return nil // the gutter and the preview have nothing to click
		}
	}
	if !w.typing() {
		w.focus = shell.FocusPanel
	}
	x, y := m.X-bx, m.Y-by
	if x < 0 || y < 0 || y >= height || w.paneHidden() {
		return nil
	}
	y -= rowsAbove(w.paneHead(w.active, width))
	if y < 0 {
		return nil
	}
	return w.clickStack(w.active, x, y)
}

// clickOverlay is a click inside the overlay's dialog.
func (w *workspace) clickOverlay(x, y int) tea.Cmd {
	dx, dy := w.sh.DialogBodyOrigin()
	dw, dh := w.sh.DialogSize()
	head, _, rows := w.overlayLayout(dw, dh)
	x, y = x-dx, y-dy-rowsAbove(head)
	if x < 0 || y < 0 || y >= rows {
		return nil
	}
	return w.clickStack(overlayPane, x, y)
}

// clickStack gives p's top component a click at x, y of its view.
func (w *workspace) clickStack(p pane, x, y int) tea.Cmd {
	res, cmd, out := w.stackOf(p).Click(x, y)
	done := w.finish(p, cmd, out)
	if res != ClickAgain {
		return done
	}
	return tea.Batch(done, w.key(tea.KeyPressMsg{Code: tea.KeyEnter}))
}

// wheel scrolls what is under the pointer, by the keys that would.
func (w *workspace) wheel(m tea.MouseWheelMsg) tea.Cmd {
	k, ok := wheelKey(m.Button)
	if !ok || w.tooSmall() {
		return nil
	}
	switch {
	case w.help:
		for range wheelLines {
			w.helpKey(k.String())
		}
		return nil
	case w.overlay != nil:
		if w.overlay.Typing() {
			return nil
		}
		return w.route(overlayPane, k)
	case w.sh.InSidebar(m.X):
		return nil
	}
	if w.active == paneRules && w.previewShown() {
		bx, _ := w.sh.MainBodyOrigin()
		mw, _ := w.mainSize()
		if x := m.X - bx - editorWidth(mw); x >= 0 {
			if x >= previewGutter {
				n := wheelLines
				if k.Code == tea.KeyUp {
					n = -n
				}
				w.preview.scroll(n)
			}
			return nil
		}
	}
	// In a form up and down would move the field or the caret.
	if w.paneHidden() || w.stacks[w.active].Typing() {
		return nil
	}
	return w.route(w.active, k)
}

func (h *startScreen) tooSmall() bool { return h.width < minWidth || h.height < minHeight }

func (h *startScreen) click(m tea.MouseClickMsg) tea.Cmd {
	if m.Button != tea.MouseLeft || h.tooSmall() {
		return nil
	}
	if hint := h.sh.KeyHit(m.X, m.Y); hint != "" {
		if k, ok := hintKey(hint); ok {
			return h.Update(k)
		}
		return nil
	}
	bx, by := h.sh.MainBodyOrigin()
	mw, mh := h.sh.MainSize()
	x, y := m.X-bx, m.Y-by
	if x < 0 || y < 0 || y >= mh {
		return nil
	}
	y -= rowsAbove(h.head(mw))
	if y < 0 {
		return nil
	}
	res, cmd, out := h.st.Click(x, y)
	done := h.finish(cmd, out)
	if res != ClickAgain {
		return done
	}
	return tea.Batch(done, h.Update(tea.KeyPressMsg{Code: tea.KeyEnter}))
}

func (h *startScreen) wheel(m tea.MouseWheelMsg) tea.Cmd {
	k, ok := wheelKey(m.Button)
	if !ok || h.tooSmall() || h.st.Typing() {
		return nil
	}
	return h.Update(k)
}
