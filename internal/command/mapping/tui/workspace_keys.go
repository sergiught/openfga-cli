package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

// globalKeys are the workspace's own keys, as the help lists them. Every other
// key belongs to whatever has focus.
var globalKeys = [][2]string{
	{"1 2 3 4", "show Rules, Check, Tests or Apply"},
	{"tab / shift+tab", "next / previous pane"},
	{"esc", "back; at the top of a pane, the sidebar"},
	{"v", "hide or show the preview (Rules)"},
	{"ctrl+t", "the preview: file or event; opens a closed one"},
	{"pgup / pgdown", "page the preview"},
	{"ctrl+d / ctrl+u", "half a page in a list"},
	{"ctrl+k or :", "the palette: actions, panes and rules"},
	{"ctrl+s", "save"},
	{"ctrl+b", "open or close the sidebar"},
	{"?", "this help"},
	{"q", "back, like esc; at the sidebar, quit"},
	{"ctrl+c", "quit; asks first when there are unsaved edits, and stops an apply first"},
}

// liveGlobalKeys are those of globalKeys that do something where the keys are.
func (w *workspace) liveGlobalKeys() [][2]string {
	_, dialog := w.dialog()
	preview := w.active == paneRules && !w.over && w.loadErr == nil
	rows := slices.Clone(globalKeys)
	// The preview's row says what the switch says, which in an iterator is the
	// item's name.
	if preview {
		for i := range rows {
			if rows[i][0] == "ctrl+t" {
				rows[i][1] = "the preview: file or " + w.preview.word + "; opens a closed one"
			}
		}
	}
	return slices.DeleteFunc(rows, func(row [2]string) bool {
		if dialog != nil { // a dialog is modal
			return !slices.Contains([]string{"ctrl+s", "?", "q", "ctrl+c"}, row[0])
		}
		switch row[0] {
		case "v", "ctrl+t":
			return !preview
		case "pgup / pgdown":
			return !preview || !w.previewShown()
		case "ctrl+d / ctrl+u":
			return w.focus != shell.FocusPanel || w.covered() || w.paneHidden()
		}
		return false
	})
}

// key handles a key press. ctrl+c and ctrl+s work anywhere, and the preview's
// keys wherever the preview shows. The single keys (1-4, tab, ?, q) are the
// workspace's only while nothing is taking text: otherwise they are
// characters, and go to the field.
func (w *workspace) key(k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	w.setHover("")
	w.kept = false
	switch s {
	case "ctrl+b":
		// Typed into a field, it moves the caret.
		if _, st := w.dialog(); !w.help && st == nil && !w.typing() {
			w.pal = nil
			return w.toggleSidebar()
		}
	case "ctrl+c":
		w.help = false
		w.pal = nil
		return w.quit()
	case "ctrl+s":
		// On a filled expected tuple it adds the tuple first: a save would
		// leave out what is on screen.
		if w.formTakesCtrlS() {
			return w.route(w.active, k)
		}
		return w.saveKey()
	}
	if w.help {
		w.helpKey(s)
		return nil
	}
	if w.pal != nil {
		return w.paletteKey(k)
	}
	if w.canOpenPalette() && (s == "ctrl+k" || s == ":" && !w.typing()) {
		return w.openPalette()
	}
	// The preview is not on the stack, so its keys reach it whatever editor is
	// on top, a form included: none of them is text.
	_, dialog := w.dialog()
	if dialog == nil && w.active == paneRules && !w.over && s == "v" && !w.typing() {
		if w.previewShown() {
			w.closePreview()
		} else {
			w.openPreview()
		}
		return nil
	}
	// ctrl+t and paging are on the preview alone, so they work with the keys in
	// the sidebar too.
	if dialog == nil && w.active == paneRules && !w.over {
		switch shown := w.previewShown(); {
		case s == "ctrl+t" && !shown:
			w.openPreview()
			return nil
		case shown && s == "ctrl+t":
			w.preview.Update(k)
			return nil
		case shown && (s == "pgup" || s == "pgdown"):
			w.pagePanel(k)
			return nil
		}
	}
	if dialog == nil && w.covered() {
		return w.coveredKey(s)
	}
	if w.over {
		switch s {
		case "esc", "enter", "right", "l", "tab", "shift+tab", "1", "2", "3", "4":
			// Choosing a section, or giving up, puts the sidebar away.
			if s == "esc" {
				w.closeOver()
				return nil
			}
			w.over = false
			w.showSidebar()
		}
	}
	typing := w.typing()
	if !typing {
		switch s {
		case "q":
			// At a panel q backs out one layer, as esc does; from the sidebar,
			// or while an apply runs, it quits.
			if _, st := w.dialog(); (st != nil || w.focus == shell.FocusPanel) && !w.applying {
				k, s = tea.KeyPressMsg{Code: tea.KeyEscape}, "esc"
			} else {
				return w.quit()
			}
		case "?":
			w.openHelp()
			return nil
		}
	}
	// A dialog is modal: the panes under it keep still.
	if p, st := w.dialog(); st != nil {
		k, send := w.askKey(st, k)
		if !send {
			return nil
		}
		return w.route(p, k)
	}
	// Ahead of the panes, where u is also a list's page up.
	if s == "u" && w.undoable() {
		return w.undo()
	}
	// In load-error mode the panes hold only a message, so e belongs to the
	// workspace on every one of them, the Tests list's jump included.
	if !typing && s == "e" && w.loadErr != nil {
		return w.openInEditor()
	}
	if !typing {
		switch s {
		case "1", "2", "3", "4":
			return w.show(pane(s[0] - '1'))
		case "tab":
			return w.show((w.active + 1) % paneCount)
		case "shift+tab":
			return w.show((w.active + paneCount - 1) % paneCount)
		}
	}
	if w.focus == shell.FocusSidebar {
		return w.sidebarKey(s)
	}
	if !typing && s == "esc" && w.planningShown() {
		w.cancelPlanning()
		return nil
	}
	if !typing && s == "esc" && w.stacks[w.active].Depth() == 1 && !w.stacks[w.active].FilterApplied() {
		w.focus = shell.FocusSidebar
		return nil
	}
	if !typing && s == "s" && w.active == paneApply && w.stacks[paneApply].Depth() == 1 && w.canChooseStore() {
		return w.chooseStore()
	}
	if w.paneHidden() {
		return nil
	}
	return w.route(w.active, k)
}

func (w *workspace) openHelp() {
	w.help, w.helpOff = true, 0
	w.setHover("")
}

// paneHidden is whether the active pane shows only a message: in load-error
// mode every pane but Check, and Apply while it cannot list events. Its stack
// stays built but gets no keys, or a filter could open on it unseen and
// swallow the workspace's own.
func (w *workspace) paneHidden() bool {
	return w.loadErr != nil && w.active != paneCheck || w.active == paneApply && w.applyBlocked() != ""
}

// planningShown is whether the Apply pane is on top and planning, where esc
// cancels the planning rather than leaving for the sidebar.
func (w *workspace) planningShown() bool {
	return w.active == paneApply && w.pending != nil && w.stacks[paneApply].Depth() == 1
}

// typing reports whether what has the keys takes text. A hidden pane has
// none of them, whatever its stack still holds.
func (w *workspace) typing() bool {
	if _, st := w.dialog(); st != nil {
		return st.Typing()
	}
	switch {
	case w.covered():
		return false
	case w.focus == shell.FocusPanel:
		return !w.paneHidden() && w.stacks[w.active].Typing()
	}
	return false
}

// sidebarKey moves through the panes, showing each as it goes, and hands the
// keys to the one chosen.
func (w *workspace) sidebarKey(s string) tea.Cmd {
	switch s {
	case "up", "k":
		return w.switchTo((w.active + paneCount - 1) % paneCount)
	case "down", "j":
		return w.switchTo((w.active + 1) % paneCount)
	case "enter", "right", "l":
		w.focus = shell.FocusPanel
	}
	return nil
}

// helpKey scrolls the help and closes it.
func (w *workspace) helpKey(s string) {
	_, dh := w.helpSize()
	w.help, w.helpOff = helpScroll(s, w.helpOff, helpPage(dh))
}

// helpScroll is what a key does to the open help: whether it stays open and how
// far it is scrolled, which the view clamps to what there is. Every other key
// does nothing, so a key pressed to scroll on a short help does not close it.
func helpScroll(s string, off, page int) (bool, int) {
	switch s {
	case "?", "esc", "q", "enter":
		return false, off
	case "up", "k":
		off = max(off-1, 0)
	case "down", "j":
		off++
	case "pgup", "b":
		off = max(off-page, 0)
	case "pgdown", "f", "space":
		off += page
	case "home", "g":
		off = 0
	case "end", "G":
		off = 1 << 20
	}
	return true, off
}

// helpPage is how far pgup/pgdn move the help: the rows that show text. The
// first and last visible rows can be "more" markers (see scrolled), so a page
// that moved further would skip the lines under them.
func helpPage(rows int) int { return max(rows-3, 1) }

// formTakesCtrlS is whether ctrl+s is the key of the form that has the keys,
// not the save.
func (w *workspace) formTakesCtrlS() bool {
	_, st := w.dialog()
	return st == nil && !w.help && w.pal == nil && w.formAdds()
}

// formAdds is whether the pane being typed in is a filled expected tuple.
func (w *workspace) formAdds() bool {
	if !w.typing() {
		return false
	}
	c, ok := w.stacks[w.active].top().(*expectForm)
	return ok && c.ready()
}

// saveKey is ctrl+s: a save, unless the file cannot take one.
func (w *workspace) saveKey() tea.Cmd {
	switch {
	case w.loadErr != nil:
		return w.toast("fix the file in your editor first (press e)", true)
	case w.file != nil && !w.file.Editable:
		return w.toast("this file is read-only: "+w.file.Reason, true)
	}
	_, cmd := w.save()
	return cmd
}
