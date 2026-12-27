package playground

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// A letter in Tuple Queries is text only while a caret is drawn in a field. In
// every other state, on a button or on none, it is a command as elsewhere.

// openSection is gotoSection for a jump the user makes into a section's panel:
// an empty Tuple Queries opens typing.
func (m Model) openSection(to section) (tea.Model, tea.Cmd) {
	if to != secModel && m.unwritten() > 0 { // or the question would end in gotoSection
		return m.leaving(func(m Model) (tea.Model, tea.Cmd) { return m.openSection(to) })
	}
	nm, cmd := m.gotoSection(to)
	mm, ok := nm.(Model)
	if !ok || to != secQuery || mm.focus != shell.FocusPanel || mm.storeID == "" || mm.showRes {
		return nm, cmd
	}
	edit := mm.startTyping()
	return mm, tea.Batch(cmd, edit)
}

// startTyping puts the caret in the first field of a question nobody has begun.
// One that is there, or its answer, is left as it was.
func (m *Model) startTyping() tea.Cmd {
	if m.storeID != "" {
		if !m.freshQuestion() {
			return nil
		}
		m.qform.FocusIndex(m.firstField())
	}
	return m.enterQueryEdit()
}

// freshQuestion is whether nothing is written, asked or answered.
func (m Model) freshQuestion() bool {
	return m.emptyQuestion() && !m.hasResult && m.queryPendingGen == 0
}

// emptyQuestion is whether no field holds anything. The context switch is not
// one of them.
func (m Model) emptyQuestion() bool {
	if m.qform == nil { // no section has been drawn yet
		return true
	}
	for i, v := range m.qform.Values() {
		if i != queryFieldCount(queryModes[m.qmode]) && strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

// untouched is a caret in a part of the question with nothing typed or answered
// yet. No question starts with a digit, "?" or a bracket, so those still act.
func (m Model) untouched() bool {
	return m.typingInQuery() && m.qform.FocusedIndex() < queryFieldCount(queryModes[m.qmode]) &&
		m.emptyQuestion() && !m.answerShown() && m.queryPendingGen == 0
}

// actsUntouched is whether key is a command although a field has the caret. A
// type of the model whose name starts with it is typed.
func (m Model) actsUntouched(key string) bool {
	return len(key) == 1 && strings.Contains("123456789?[]", key) && m.untouched() &&
		!slices.ContainsFunc(m.graph.Types, func(t fga.TypeNode) bool { return strings.HasPrefix(t.Name, key) })
}

// leaveFields takes the caret, or the focused button, away.
func (m *Model) leaveFields() {
	m.editing, m.qbtn = false, ""
	m.qform.Blur()
}

// caretDrawn is whether a caret is drawn in a query field, so that a letter is
// text. The context switch is among the fields and draws none.
func (m Model) caretDrawn() bool {
	return m.typingInQuery() && m.qform.FocusedIndex() != queryFieldCount(queryModes[m.qmode])
}

// typingInQuery is whether a query field has the letters.
func (m Model) typingInQuery() bool { return m.section == secQuery && m.editing }

// keepTyping gives the letters back to the fields after something that was
// pressed while they had them, unless it opened something that takes the keys.
// A tree asked for that way opens over them once it lands, and closing it
// gives them back (see resTyped).
func keepTyping(before Model, nm tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	m, ok := nm.(Model)
	// Running a query frees the keys, whatever sent it.
	if !ok || !before.typingInQuery() || m.editing || m.section != secQuery || m.focus != shell.FocusPanel || m.queryGen != before.queryGen {
		return nm, cmd
	}
	// Help takes no typing and gives the keys back when closed.
	if m.showRes || m.historyPicking || m.dialogOpen() && !m.helpOpen || m.pal != nil {
		return m, cmd
	}
	edit := m.enterQueryEdit()
	// A run starts no tree, so none is pending with one.
	m.resTyped = m.resGen != before.resGen && m.queryPendingGen == 0
	return m, tea.Batch(cmd, edit)
}

// typeInField sends a letter that is no command, or backspace, back into the
// field it came from.
func (m Model) typeInField(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// The context toggle takes no letters: the last text field does.
	if n := queryFieldCount(queryModes[m.qmode]); m.qform.FocusedIndex() == n {
		last := len(m.qform.Values()) - 1
		if last == n { // the context is off
			last = n - 1
		}
		_ = m.qform.FocusIndex(last) // entering focuses it again, with its command
	}
	if typedLetter(msg) {
		m.startNextQuestion()
	}
	edit := m.enterQueryEdit()
	if !m.editing {
		return m, edit
	}
	nm, cmd := m.handleQueryForm(msg)
	if mm, ok := nm.(Model); ok {
		mm.refreshQuerySuggestions()
		nm = mm
	}
	return nm, tea.Batch(edit, cmd)
}

// startNextQuestion empties the first field and goes there, unless the question
// in the fields is unfinished: what is typed or pasted now starts the next one,
// and is not glued to the last field.
func (m *Model) startNextQuestion() {
	if m.caretDrawn() || m.emptyQuestion() || m.unasked&m.modeParts(queryModes[m.qmode]) != 0 {
		return
	}
	vals := m.qform.Values()
	vals[0] = ""
	m.qform.SetValues(vals)
	m.qform.FocusIndex(0)
}

// typedLetter is whether msg writes something, as opposed to moving or acting.
func typedLetter(msg tea.KeyPressMsg) bool { return strings.TrimSpace(msg.Text) != "" }

// wantsID reports whether a completed value is only the start of one: a type
// still without its id, or an object still without its relation.
func wantsID(v string) bool { return strings.HasSuffix(v, ":") || strings.HasSuffix(v, "#") }

// takeQueryCompletion is tab over a shown completion: it takes it and goes on
// to the next field, unless what it took still has to be finished.
func (m Model) takeQueryCompletion(tab tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	nm, took := m.advanceQueryForm(tea.KeyPressMsg{Code: tea.KeyRight})
	mm, ok := nm.(Model)
	if !ok || wantsID(mm.qform.Values()[mm.qform.FocusedIndex()]) {
		return nm, took
	}
	nm, moved := mm.advanceQueryForm(tab)
	return nm, tea.Batch(took, moved)
}

// takeFormCompletion is takeQueryCompletion for a form in a dialog, where the
// last field's tab goes to the buttons.
func (m Model) takeFormCompletion(tab tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	nm, took := m.advanceTakeoverForm(tea.KeyPressMsg{Code: tea.KeyRight})
	mm, ok := nm.(Model)
	if !ok {
		return nm, took
	}
	mm.refreshFormSuggestions()
	if wantsID(mm.form.Values()[mm.form.FocusedIndex()]) {
		return mm, took
	}
	msg, moved, used := mm.buttonKey(tab)
	if !used {
		nm, moved = mm.advanceTakeoverForm(msg)
		if after, ok := nm.(Model); ok {
			after.refreshFormSuggestions()
			nm = after
		}
		return nm, tea.Batch(took, moved)
	}
	return mm, tea.Batch(took, moved)
}
