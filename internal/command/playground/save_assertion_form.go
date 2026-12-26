package playground

import (
	"encoding/json"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// This file saves the check on screen as an assertion, through the Add
// Assertion form filled with it: the answer to expect is often the opposite of
// the one given.

const expectField = 3

// openSaveAssertion opens the form on the answered check. Nothing is sent until
// the form is.
func (m Model) openSaveAssertion() (tea.Model, tea.Cmd) {
	r := m.result
	m.focus = shell.FocusPanel
	nm, cmd := m.enterForm(formWriteAssertion)
	mm, ok := nm.(Model)
	if !ok || mm.formKind != formWriteAssertion {
		return nm, cmd
	}
	mm.assertOf = &r
	mm.assertEditing, mm.assertAsNew, mm.lossSaid = nil, false, ""
	hasContext := len(r.qctx.context) > 0 || len(r.qctx.contextual) > 0
	mm.form.SetValues([]string{r.vals[0], r.vals[1], r.vals[2], strconv.FormatBool(r.ok), strconv.FormatBool(hasContext), formatContextJSON(r.qctx.context), formatContextualTuples(r.qctx.contextual)})
	syncAssertionContext(mm.form)
	mm.fitForm() // the line above the fields takes rows from them
	mm.refreshFormSuggestions()
	return mm, tea.Batch(cmd, mm.form.FocusIndex(expectField))
}

// submitSaveAssertion sends a to the model the check ran with. An assertion the
// check was asked from can have conditions the form's text leaves out.
func (m *Model) submitSaveAssertion(a openfga.Assertion) (cmd tea.Cmd, refusal string) {
	r := m.assertOf
	if lost := keepConditions(a.ContextualTuples, r.qctx.contextual); len(lost) > 0 {
		// The set itself: two losses can read the same.
		set, err := json.Marshal(lost)
		if err != nil {
			return nil, err.Error()
		}
		if string(set) != m.lossSaid {
			m.lossSaid = string(set)
			return nil, conditionsLost(lost)
		}
	}
	m.beginLoad()
	m.assertionsWriting = true
	m.assertionWriteGen++
	m.mutationStatus = "saving assertion…"
	m.status = m.mutationStatus
	return saveAssertionCmd(m.ctx, m.client, m.mutationOrigin(m.storeID, r.modelID, m.assertionWriteGen), a), ""
}

// saveAssertionHead is what the form says above its fields, wrapped to the
// dialog, nil for the form of Assertions.
func (m Model) saveAssertionHead() []string {
	if m.formKind != formWriteAssertion || m.assertOf == nil {
		return nil
	}
	said := "The answer was denied. Change Expect if it should be allowed."
	if m.assertOf.ok {
		said = "The answer was allowed. Change Expect if it should be denied."
	}
	w, _ := m.sh.WideDialogSize()
	return strings.Split(ansi.Wrap(said, w, ""), "\n")
}
