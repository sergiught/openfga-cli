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
// A tree that was asked for is still on its way, so the fields wait for it to
// close (see resTyped).
func keepTyping(before Model, nm tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	m, ok := nm.(Model)
	if !ok || !before.typingInQuery() || m.editing || m.section != secQuery || m.focus != shell.FocusPanel {
		return nm, cmd
	}
	if m.resGen != before.resGen {
		m.resTyped = true
		return m, cmd
	}
	if m.showRes || m.historyPicking || m.dialogOpen() || m.pal != nil || m.helpOpen {
		return m, cmd
	}
	edit := m.enterQueryEdit()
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
