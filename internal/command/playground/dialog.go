package playground

// A dialog ends in a row of buttons. Tab and the arrows move between them, and
// enter presses the one with the focus. One that only asks starts on the way
// out; the others start in what they hold.

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// outsideGrace is how long after a dialog comes up a press beside it is
// ignored: it is the end of whatever opened it.
const outsideGrace = 300 * time.Millisecond

// dialogID tells one dialog from the next.
type dialogID struct {
	kind    string // "" with none
	confirm *confirmAction
}

// dialogState is what belongs to the open dialog and goes with it.
type dialogState struct {
	opened time.Time
	button int  // the focused one, -1 for none
	chosen bool // button was set; else the focus is where the dialog starts
}

// dialogID is the dialog on screen. The command palette is a menu and has no
// buttons, so it is none.
func (m Model) dialogID() dialogID {
	switch {
	case m.pal != nil: // whatever else is up waits for it
	case m.helpOpen:
		return dialogID{kind: "help"}
	case m.formErr != "":
		return dialogID{kind: "error"}
	case m.opt.dialog && m.confirm == nil:
		return dialogID{kind: "write"}
	case m.confirm != nil:
		return dialogID{kind: "confirm", confirm: m.confirm}
	case m.shownReview() != nil:
		return dialogID{kind: "review"}
	case m.wb.newPromptOpen:
		return dialogID{kind: "file"}
	case m.formDialogActive():
		return dialogID{kind: "form"}
	case m.section == secModel && m.modelPicking:
		return dialogID{kind: "models"}
	case m.section == secQuery && m.historyPicking:
		return dialogID{kind: "history"}
	}
	return dialogID{}
}

// asks reports whether the dialog holds nothing to type in or choose from.
func (m Model) asks() bool {
	switch m.dialogID().kind {
	case "help", "error", "write":
		return true
	case "confirm":
		return m.confirm.require == ""
	case "review":
		return !m.review.latest // an older version: Cancel has the focus
	}
	return false
}

// writeButtons are the write dialog's, before anything disables one. Their
// labels alone say how many rows they take.
func (m Model) writeButtons() []widget.Button {
	bs := []widget.Button{{ID: "type:y", Label: "Write", Main: true}}
	cancel := widget.Button{ID: "type:esc", Label: "Cancel"}
	if r := m.opt.carry; r != nil {
		if box := r.copyButtons(); len(box) > 0 {
			// Where the full label would cost the changes two rows of buttons,
			// a shorter one still says what the box is about.
			w, _ := m.sh.WideDialogSize()
			rows := func(bs ...widget.Button) int { return lipgloss.Height(widget.ButtonRow(bs, w, 2)) }
			if rows(bs[0], box[0], cancel)-rows(bs[0], cancel) > 1 {
				box[0].Label = strings.Replace(box[0].Label, "Copy "+plural(r.fit, "assertion"), "Assertions", 1)
			}
			bs = append(bs, box...)
		}
	}
	return append(bs, cancel)
}

// dialogButtons are the open dialog's buttons in tab order, the way out last.
// A button's region is the key it stands for.
func (m Model) dialogButtons() []widget.Button {
	button := func(label, key string) widget.Button {
		return widget.Button{ID: "type:" + key, Label: label}
	}
	cancel := button("Cancel", "esc")
	pair := func(label, key string) []widget.Button {
		b := button(label, key)
		b.Main = true
		return []widget.Button{b, cancel}
	}
	var bs []widget.Button
	switch m.dialogID().kind {
	case "help", "error":
		b := button("Close", "esc")
		b.Main = true
		bs = []widget.Button{b}
	case "write":
		bs = m.writeButtons()
		bs[0].Disabled = m.modelApplying || !m.opt.canWrite() || !m.writeDialogShows()
		for i := range bs[1:] {
			bs[1+i].Disabled = m.modelApplying
		}
	case "confirm":
		verb := m.confirm.verb()
		if m.confirm.require == "" {
			bs = pair(verb, "y")
		} else {
			bs = pair(verb, "enter")
			bs[0].Disabled = m.confirm.input != m.confirm.require
		}
		bs[0].Danger = true
	case "review":
		bs = m.review.buttons()
	case "file":
		bs = pair("Create", "enter")
	case "form":
		label := "Save"
		switch m.formKind {
		case formCreateStore:
			label = "Create"
		case formWriteTuple:
			label = "Write"
		case formTupleFilter:
			label = "Apply"
		}
		bs = pair(label, "ctrl+s")
	case "models":
		bs = pair("Load", "enter")
		bs[1].ID = "type:" + closeKey
		if m.pickedOpenVersion() {
			b := button("Close", "enter")
			b.Main = true
			bs = []widget.Button{b}
		}
	case "history":
		bs = pair("Rerun", "enter")
		bs[1].ID = "type:" + closeKey
	default:
		return nil
	}
	if at := m.buttonAt(bs); at >= 0 {
		bs[at].Focused = true
	}
	return bs
}

// buttonAt is the focused one of bs, -1 when the focus is in what the dialog
// holds.
func (m Model) buttonAt(bs []widget.Button) int {
	switch {
	case m.dlg.chosen:
		return min(m.dlg.button, len(bs)-1)
	case m.asks():
		return len(bs) - 1
	}
	return -1
}

// nextButton is the first button from at, going by d, that can be pressed, and
// -1 past either end. From -1 it starts at the end d walks away from.
func nextButton(bs []widget.Button, at, d int) int {
	if at < 0 && d < 0 {
		at = len(bs)
	}
	for i := at + d; i >= 0 && i < len(bs); i += d {
		if !bs[i].Disabled {
			return i
		}
	}
	return -1
}

// keepFocus makes change and leaves the focus on the button it was on: one
// that comes or goes beside it moves the others along.
func (m *Model) keepFocus(change func()) {
	on := ""
	if bs := m.dialogButtons(); m.dlg.chosen && m.dlg.button >= 0 && len(bs) > 0 {
		on = bs[m.buttonAt(bs)].ID
	}
	change()
	if on != "" {
		m.dlg.button = slices.IndexFunc(m.dialogButtons(), func(b widget.Button) bool { return b.ID == on })
	}
}

// toContent takes the focus off the buttons.
func (m *Model) toContent() tea.Cmd {
	left := m.dlg.chosen && m.dlg.button >= 0
	m.dlg.button, m.dlg.chosen = -1, true
	if left && m.formDialogActive() {
		return m.form.FocusIndex(m.form.FocusedIndex())
	}
	return nil
}

// buttonKey moves between the open dialog's buttons. It reports true for a key
// it has used up, and otherwise the key the dialog is to handle: a button's own
// when it is pressed from the keyboard.
func (m *Model) buttonKey(msg tea.KeyPressMsg) (tea.KeyPressMsg, tea.Cmd, bool) {
	bs := m.dialogButtons()
	if len(bs) == 0 {
		return msg, nil, false
	}
	at, kind := m.buttonAt(bs), m.dialogID().kind
	switch k := msg.String(); k {
	case "tab", "shift+tab":
		d := 1
		if k == "shift+tab" {
			d = -1
		}
		if at < 0 && kind == "form" {
			// Inside the form the keys are its own, a shown completion included.
			pos, n := m.form.Position()
			if d > 0 && (pos < n || m.form.HasCompletion()) || d < 0 && pos > 1 {
				return msg, nil, false
			}
			m.form.Blur()
		}
		next := nextButton(bs, at, d)
		if next < 0 && m.asks() {
			next = nextButton(bs, -1, d)
		}
		var cmd tea.Cmd
		if next < 0 && kind == "form" {
			field := 0
			for i := range 32 {
				if d < 0 && m.form.Visible(i) {
					field = i
				}
			}
			cmd = m.form.FocusIndex(field)
		}
		m.dlg.button, m.dlg.chosen = next, true
		return msg, cmd, true
	case "left", "right":
		if at < 0 {
			break
		}
		d := 1
		if k == "left" {
			d = -1
		}
		next := nextButton(bs, at, d)
		if next < 0 {
			next = nextButton(bs, -1, d)
		}
		m.dlg.button, m.dlg.chosen = next, true
		return msg, nil, true
	case "enter", "space":
		if at < 0 {
			break
		}
		if bs[at].Disabled {
			return msg, nil, true
		}
		key := strings.TrimPrefix(bs[at].ID, "type:")
		if key == copyKey {
			return keyMsg(key), nil, false
		}
		if key == closeKey {
			m.dropPickerFilter()
			key = "esc"
		}
		return keyMsg(key), m.toContent(), false
	case "esc", "ctrl+s":
		if !m.asks() {
			return msg, m.toContent(), false
		}
	default:
		// On a button nothing is typed and no field is walked. A picker's list
		// still answers, a long question still scrolls, and the box still ticks.
		picker := kind == "models" || kind == "history"
		if picker && msg.Text != "" { // typing is for the list and its filter
			return msg, m.toContent(), false
		}
		answers := kind == "confirm" && slices.Contains(scrollKeys, k) ||
			kind == "review" && (slices.Contains(scrollKeys, k) || k == "ctrl+d" || k == "ctrl+u" || k == copyKey)
		if at >= 0 && !m.asks() && !answers && !picker {
			return msg, nil, true
		}
	}
	return msg, nil, false
}

var scrollKeys = []string{"up", "down", "pgup", "pgdown", "home", "end"}

// copyKey ticks the box that copies the assertions.
const copyKey = "c"

// closeKey is a picker's Cancel: an esc that closes at once, filter or not. The
// key and its hint in the footer clear the filter first.
const closeKey = "close"

// pressButton is a press on a dialog's button or hint: its key, whatever has
// the focus.
func (m Model) pressButton(key string) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	// Scrolling and ticking answer nothing, so they leave the focus.
	if !slices.Contains(scrollKeys, key) && key != copyKey {
		cmd = m.toContent()
	}
	if key == closeKey {
		m.dropPickerFilter()
		key = "esc"
	}
	nm, sent := m.sendKey(key)
	return nm, tea.Batch(cmd, sent)
}

// dropPickerFilter takes the filter off an open picker, so that the next esc
// closes it.
func (m *Model) dropPickerFilter() {
	switch m.dialogID().kind {
	case "models":
		m.modelsList.ResetFilter()
	case "history":
		m.historyList.ResetFilter()
	}
}

// sideBySide reports whether a form stands fields beside each other, which
// takes the wide dialog.
func sideBySide(kind formKind) bool {
	return kind == formWriteTuple || kind == formTupleFilter || kind == formWriteAssertion
}

// formWidth is the width inside the dialog of a form of this kind.
func (m Model) formWidth(kind formKind) int {
	size := m.sh.DialogSize
	if sideBySide(kind) {
		size = m.sh.WideDialogSize
	}
	w, _ := size()
	return w
}

// formRoom is the width of the open form's dialog and the body rows it has over
// this footer.
func (m Model) formRoom(footer string) (int, int) {
	return m.sh.DialogRoom(m.dialogButtons(), footer, sideBySide(m.formKind))
}
