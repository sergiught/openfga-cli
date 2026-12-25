package tui

// A dialog is drawn in a box over its pane, takes every key and ends in a row
// of buttons.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// asker is a dialog that only asks. Tab and the arrows move between its
// buttons, and enter presses the one with the focus, which starts on the way
// out.
type asker interface{ asks() }

func (c *confirm) asks()       {}
func (c *confirmDelete) asks() {}
func (c *quitPrompt) asks()    {}
func (c *saveConflict) asks()  {}

// dialog is the stack whose top is in a box: the overlay, else the active
// pane's when what is on top of it is a dialog. It is nil with none.
func (w *workspace) dialog() (pane, *Stack) {
	if w.overlay != nil {
		return overlayPane, w.overlay
	}
	if st := w.stacks[w.active]; st != nil && !w.paneHidden() && st.Dialog() {
		return w.active, st
	}
	return 0, nil
}

// behind is what pane p shows: its stack, or what a dialog on it stands over.
func (w *workspace) behind(p pane) *Stack {
	st := w.stacks[p]
	if st.Depth() < 2 || !st.Dialog() {
		return st
	}
	return &Stack{s: st.s, items: slices.Clip(st.items[:st.Depth()-1])}
}

// dialogButtons are the buttons for a dialog's hints, and the hints that are
// no button. The first that does not lead out is filled.
func dialogButtons(keys []string) (bs []widget.Button, rest []string) {
	main := false
	for _, hint := range keys {
		a, ok := hintAction(hint)
		if !ok || a.key == "?" {
			rest = append(rest, hint)
			continue
		}
		b := a.button()
		if a.key != "esc" && !main {
			// A second way to lose something is not the one to fill.
			b.Main, main = true, true
		}
		bs = append(bs, b)
	}
	return bs, rest
}

// buttonFocus is the button of the asking dialog c that has the focus.
func (w *workspace) buttonFocus(c component, bs []widget.Button) int {
	if w.asking != c {
		w.asking = c
		w.button = max(slices.IndexFunc(bs, func(b widget.Button) bool { return b.Key == "esc" }), 0)
	}
	return min(w.button, len(bs)-1)
}

// askKey is k for a dialog that only asks: a move between its buttons, after
// which it reports false, or the key to hand the dialog.
func (w *workspace) askKey(st *Stack, k tea.KeyPressMsg) (tea.KeyPressMsg, bool) {
	if _, ok := st.top().(asker); !ok {
		return k, true
	}
	bs, _ := dialogButtons(st.Keys())
	at := w.buttonFocus(st.top(), bs)
	switch k.String() {
	case "tab", "right", "down":
		w.button = (at + 1) % len(bs)
	case "shift+tab", "left", "up":
		w.button = (at + len(bs) - 1) % len(bs)
	case "enter", "space":
		return regionKey("key:" + bs[at].Key)
	default:
		return k, true
	}
	return k, false
}

// setStackDialog draws st's top component in a box, with its buttons.
func (w *workspace) setStackDialog(st *Stack) {
	title, sub := st.Heading()
	bs, rest := dialogButtons(st.Keys())
	if _, ok := st.top().(asker); ok {
		bs[w.buttonFocus(st.top(), bs)].Focused = true
	}
	footer := strings.Join(rest, " · ")
	if w.kept {
		footer = "esc discards what you typed"
	}
	dw, dh := w.sh.DialogRoom(bs, footer, false)
	var head string
	if sub != "" {
		head = style.Subtitle.Width(dw).Render(sub) + "\n\n"
	}
	body := head + st.View(dw, max(dh-rowsAbove(head), 1))
	switch st.top().(type) {
	case *quitPrompt, *confirm, *confirmDelete:
		w.sh.SetDialog(title, body, style.Red)
	default:
		w.sh.SetDialog(title, body)
	}
	w.sh.SetDialogButtons(bs)
	if footer != "" {
		w.sh.SetDialogFooter(style.Faint.Render(footer))
	}
}
