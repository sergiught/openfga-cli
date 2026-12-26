package playground

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// Who owns the letters in Tuple Queries changes only when the user says so:
// opening the section gives them to the fields, esc takes them back, and
// running a query or pressing a button leaves them where they were.

// openSection is gotoSection for a jump the user makes into a section's panel:
// Tuple Queries opens typing.
func (m Model) openSection(to section) (tea.Model, tea.Cmd) {
	if to != secModel && m.unwritten() > 0 { // or the question would end in gotoSection
		return m.leaving(func(m Model) (tea.Model, tea.Cmd) { return m.openSection(to) })
	}
	nm, cmd := m.gotoSection(to)
	mm, ok := nm.(Model)
	if !ok || to != secQuery || mm.focus != shell.FocusPanel || mm.storeID == "" || mm.showRes {
		return nm, cmd
	}
	edit := mm.enterQueryEdit()
	return mm, tea.Batch(cmd, edit)
}

// typingInQuery is whether a query field has the letters.
func (m Model) typingInQuery() bool { return m.section == secQuery && m.editing }

// keepTyping gives the letters back to the fields after something that was
// pressed while they had them, unless it opened something that takes the keys.
// A tree asked for that way opens over them once it lands, and closing it
// gives them back (see resTyped).
func keepTyping(before Model, nm tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	m, ok := nm.(Model)
	if !ok || !before.typingInQuery() || m.editing || m.section != secQuery || m.focus != shell.FocusPanel {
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

// letGoOnceSent takes the letters from the fields again after a run started
// from outside them: since is queryGen from before. A run that was refused
// stays in the field at fault.
func (m *Model) letGoOnceSent(since int) {
	if m.queryPendingGen == 0 || m.queryGen == since {
		return
	}
	m.editing = false
	m.qform.Blur()
}

// typeInField sends a letter that is no command back into the field it came
// from.
func (m Model) typeInField(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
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
