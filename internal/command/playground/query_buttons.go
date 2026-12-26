package playground

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// While a query is typed, Run and what can be done with a check's answer are
// buttons that tab reaches: m.qbtn is the one that has the keys, and the fields
// keep the last one used.

// saveHint is the status row's word for saving where the button does not fit.
// Its key types while the fields have it, so the hint says to leave them.
const saveHint = "a save assertion after esc"

// checkButtons are "Why", "Write tuple" and "Save assertion", as far as they
// work now.
func (m Model) checkButtons() []widget.Button {
	if !m.queryWhyReady() {
		return nil
	}
	var out []widget.Button
	for _, a := range queryActions() {
		if (a.name == whyAction || a.name == writeAction || a.name == saveAction) && a.when(m) {
			b := a.button()
			if m.typingInQuery() {
				// Its letter goes to the field now, so it is not marked as a key.
				b.Key, b.Focused = "", m.qbtn == b.ID
			}
			out = append(out, b)
		}
	}
	return out
}

// answerBar is the row of buttons that ends a check's answer, or bar, the row
// that holds Run alone or nothing, where they do not fit.
func (m Model) answerBar(bar string, w, rows int, onForm bool) string {
	bs := m.checkButtons()
	if _, h := m.sh.MainSize(); h < buttonsMin || len(bs) == 0 || onForm {
		return bar
	}
	switch {
	case bar != "": // Run has a row under the fields; they share it
		bs = append([]widget.Button{m.runButton()}, bs...)
	case len(m.answerBody(w, rows, onForm)) > rows-2: // the answer stays whole
		return bar
	}
	row := widget.ButtonRow(bs, w, 1)
	if lipgloss.Height(row) > 1 {
		// The write leaves the row first, for one of its own while the answer
		// stays whole above both; else the footer says it.
		at := slices.IndexFunc(bs, isWriteButton)
		var write widget.Button
		if at >= 0 {
			write = bs[at] // before Delete shifts the rest down
			bs = slices.Delete(bs, at, at+1)
		}
		if row = widget.ButtonRow(bs, w, 1); lipgloss.Height(row) > 1 {
			return bar
		}
		if at >= 0 {
			// Under roomyCard rows the card is measured without its spare gaps.
			if len(m.answerBody(w, roomyCard-1, onForm)) <= rows-2 {
				row += "\n" + widget.ButtonRow([]widget.Button{write}, w, 1)
				m.answers.ownRow = true
			} else {
				m.answers.noWrite = true
			}
		}
	}
	m.answers.buttons = true
	return row
}

// writeWraps reports whether the write needs a row beside the one the other
// buttons share.
func (m Model) writeWraps(w int) bool {
	bs := m.checkButtons()
	if _, h := m.sh.MainSize(); h < buttonsMin || !slices.ContainsFunc(bs, isWriteButton) {
		return false
	}
	return lipgloss.Height(widget.ButtonRow(append([]widget.Button{m.runButton()}, bs...), w, 1)) > 1
}

func isWriteButton(b widget.Button) bool { return b.ID == "do:action:"+writeAction }

// queryStops are the buttons tab goes through, in order, as last drawn.
func (m Model) queryStops() []widget.Button {
	var out []widget.Button
	if _, h := m.sh.MainSize(); h >= buttonsMin {
		out = append(out, m.runButton())
	}
	if m.answers.buttons {
		out = append(out, m.checkButtons()...)
		at := slices.IndexFunc(out, isWriteButton)
		switch {
		case at < 0:
		case m.answers.noWrite:
			out = slices.Delete(out, at, at+1)
		case m.answers.ownRow: // drawn last
			write := out[at]
			out = slices.Delete(out, at, at+1)
			out = append(out, write)
		}
	}
	return out
}

// buttonsKey moves between the fields and the buttons while typing, and presses
// the focused one. It reports false for a key the fields are to have.
func (m Model) buttonsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	stops := m.queryStops()
	at := slices.IndexFunc(stops, func(b widget.Button) bool { return b.ID == m.qbtn })
	key := msg.String()
	d := 1
	if key == "shift+tab" {
		d = -1
	}
	if m.qbtn == "" {
		// Past the last field, or back from the first.
		end := len(m.qform.Values()) - 1
		if d < 0 {
			end = 0
		}
		if key != "tab" && key != "shift+tab" || m.qform.FocusedIndex() != end || d > 0 && m.qform.HasGhost() {
			return m, nil, false
		}
		next := nextButton(stops, -1, d)
		if next < 0 {
			return m, nil, false
		}
		m.qbtn = stops[next].ID
		m.qform.Blur()
		return m, nil, true
	}
	switch key {
	case "tab", "shift+tab", "left", "right":
		if key == "left" {
			d = -1
		}
		if next := nextButton(stops, at, d); at >= 0 && next >= 0 {
			m.qbtn = stops[next].ID
			return m, nil, true
		}
		field := 0
		if d < 0 {
			field = len(m.qform.Values()) - 1
		}
		m.qbtn = ""
		return m, m.qform.FocusIndex(field), true
	case "enter", "space":
		id := m.qbtn
		cmd := m.toFields()
		if at < 0 || stops[at].Disabled {
			return m, cmd, true
		}
		var nm tea.Model
		var sent tea.Cmd
		switch id {
		case "do:action:" + runAction:
			nm, sent = m.handleQueryForm(keyMsg("ctrl+s"))
		case "do:action:" + whyAction:
			nm, sent = m.handleQueryForm(keyMsg("ctrl+w"))
		case "do:action:" + writeAction:
			nm, sent = m.writeOffered()
		default:
			nm, sent = m.pressOwn("action:" + saveAction)
		}
		return nm, tea.Batch(cmd, sent), true
	case "pgup", "pgdown":
		return m, nil, false
	case "esc", "ctrl+s", "ctrl+w":
		cmd := m.toFields()
		nm, sent := m.handleQueryForm(msg)
		return nm, tea.Batch(cmd, sent), true
	}
	if typedLetter(msg) {
		// The context toggle takes no letters: the last text field does.
		if n := queryFieldCount(queryModes[m.qmode]); m.qform.FocusedIndex() == n {
			last := len(m.qform.Values()) - 1
			if last == n { // the context is off
				last = n - 1
			}
			_ = m.qform.FocusIndex(last) // typing focuses it again, with its command
		}
		nm, cmd := m.typeInField(msg)
		return nm, cmd, true
	}
	return m, nil, true
}

// leaveHiddenButton gives the keys back to the fields when the screen, at its
// new size, no longer draws the focused button.
func (m *Model) leaveHiddenButton() tea.Cmd {
	if m.qbtn == "" || m.section != secQuery || !m.editing {
		return nil
	}
	m.viewString() // the draw says which buttons there are
	if slices.ContainsFunc(m.queryStops(), func(b widget.Button) bool { return b.ID == m.qbtn }) {
		return nil
	}
	return m.toFields()
}

// toFields takes the keys back from a button to the field last used.
func (m *Model) toFields() tea.Cmd {
	m.qbtn = ""
	return m.qform.FocusIndex(m.qform.FocusedIndex())
}
