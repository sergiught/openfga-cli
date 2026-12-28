package playground

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// Run and what can be done with a check's answer are buttons that tab reaches:
// m.qbtn is the one that is highlighted, with no caret drawn, and the fields
// keep the last one used.

// checkButtons is "Why", as far as it works now.
func (m Model) checkButtons() []widget.Button {
	if !m.queryWhyReady() {
		return nil
	}
	var out []widget.Button
	for _, a := range queryActions() {
		if a.name == whyAction && a.when(m) {
			b := a.button()
			if m.caretDrawn() {
				// Its letter goes to the field now, so it is not marked as a key.
				b.Key = ""
			}
			b.Focused = m.onButton(b.ID)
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
		return bar
	}
	m.answers.buttons = true
	return row
}

// queryStops are the buttons tab goes through, in order, as last drawn.
func (m Model) queryStops() []widget.Button {
	var out []widget.Button
	if _, h := m.sh.MainSize(); h >= buttonsMin {
		out = append(out, m.runButton())
	}
	if m.answers.buttons {
		out = append(out, m.checkButtons()...)
	}
	return out
}

// onButton is whether the button id has the keys.
func (m Model) onButton(id string) bool { return m.qbtn == id && m.focus == shell.FocusPanel }

// buttonsKey moves between the fields and the buttons, and presses the focused
// one. It reports false for a key the fields, or else the section, are to have.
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
			end = m.firstField()
		}
		if key != "tab" && key != "shift+tab" || m.qform.FocusedIndex() != end || d > 0 && m.qform.HasGhost() {
			return m, nil, false
		}
		next := nextButton(stops, -1, d)
		if next < 0 {
			return m, nil, false
		}
		m.editing, m.qbtn = false, stops[next].ID
		m.qform.Blur()
		return m, nil, true
	}
	if m.qbtn == modeRow {
		if nm, cmd, ok := m.modeRowKey(key); ok {
			return nm, cmd, true
		}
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
		field := m.firstField()
		if d < 0 {
			field = len(m.qform.Values()) - 1
		}
		cmd := m.enterQueryEdit()
		return m, tea.Batch(cmd, m.qform.FocusIndex(field)), true
	case "enter", "space":
		id := m.qbtn
		m.qbtn = ""
		if at < 0 || stops[at].Disabled {
			return m, nil, true
		}
		nm, cmd := m.pressOwn(strings.TrimPrefix(id, "do:"))
		return nm, cmd, true
	case "esc":
		m.qbtn = ""
		return m, nil, true
	case "ctrl+w":
		nm, cmd := m.pressOwn("action:" + whyAction)
		return nm, cmd, true
	}
	return m, nil, false
}

// leaveHiddenButton frees the keys when the screen, at its new size, no longer
// draws the focused button.
func (m *Model) leaveHiddenButton() {
	if m.qbtn == "" || m.qbtn == modeRow || m.section != secQuery {
		return
	}
	m.viewString() // the draw says which buttons there are
	if !slices.ContainsFunc(m.queryStops(), func(b widget.Button) bool { return b.ID == m.qbtn }) {
		m.qbtn = ""
	}
}
