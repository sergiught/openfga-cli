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

// saveDraft is a save that was sent and not answered with success: what `a`
// fills the form with again while the same answer is on screen.
type saveDraft struct {
	of       queryResultMsg
	vals     []string
	lossSaid string
	// openModel is the model open when it was sent, which the check's need not
	// be: a reply is late only when this one was left.
	openModel string
	gen       int
}

// sameAnswer reports whether a and b are one answer. Its verdict may have been
// filled in since.
func sameAnswer(a, b queryResultMsg) bool {
	return a.gen == b.gen && a.storeID == b.storeID && a.modelID == b.modelID &&
		a.mode == b.mode && a.vals == b.vals && sameContext(a.qctx, b.qctx)
}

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
	mm.assertEditing, mm.assertAsNew = nil, false
	hasContext := len(r.qctx.context) > 0 || len(r.qctx.contextual) > 0
	vals := []string{r.vals[0], r.vals[1], r.vals[2], strconv.FormatBool(r.ok), strconv.FormatBool(hasContext), formatContextJSON(r.qctx.context), formatContextualTuples(r.qctx.contextual)}
	lossSaid := ""
	kept := mm.saveSent
	if kept != nil && sameAnswer(kept.of, r) {
		vals, lossSaid = kept.vals, kept.lossSaid
	} else {
		mm.saveSent = nil // a new answer forgets it
	}
	focus := mm.fillSaveForm(r, vals, lossSaid)
	if mm.saveSent != nil {
		mm.form.MarkDirty()
	}
	return mm, tea.Batch(cmd, focus)
}

// fillSaveForm fills the open assertion form with vals, a check of r, and
// focuses Expect.
func (m *Model) fillSaveForm(r queryResultMsg, vals []string, lossSaid string) tea.Cmd {
	m.assertOf, m.lossSaid = &r, lossSaid
	m.form.SetValues(vals)
	syncAssertionContext(m.form)
	m.fitForm() // the line above the fields takes rows from them
	cmd := m.form.FocusIndex(expectField)
	m.refreshFormSuggestions()
	return cmd
}

// reopenSaveAssertion brings back the form of a refused save as it was sent,
// with the reason, unless the user has gone on to something else.
func (m *Model) reopenSaveAssertion(d saveDraft, err error) (tea.Cmd, bool) {
	if !m.canReopenForm(secQuery, d.vals) || m.focus != shell.FocusPanel || m.showRes || m.editing || m.historyPicking || m.modelPicking ||
		!m.answerShown() || !sameAnswer(d.of, m.result) {
		return nil, false
	}
	m.focus = shell.FocusPanel
	m.formKind = formWriteAssertion
	m.form = buildWriteAssertionForm(m.formWidth(formWriteAssertion), m.graph)
	m.assertEditing, m.assertAsNew = nil, false
	cmd := m.form.Init()
	focus := m.fillSaveForm(d.of, d.vals, d.lossSaid)
	m.form.MarkDirty()
	m.setFormErr(m.writeError(err, m.writeReason(err)))
	return tea.Batch(cmd, focus), true
}

// submitSaveAssertion sends a, the form's vals, to the model the check ran with.
// An assertion the check was asked from can have conditions the form's text
// leaves out.
func (m *Model) submitSaveAssertion(a openfga.Assertion, vals []string) (cmd tea.Cmd, refusal string) {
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
	m.saveSent = &saveDraft{of: *r, vals: vals, lossSaid: m.lossSaid, openModel: m.modelID, gen: m.assertionWriteGen}
	return saveAssertionCmd(m.ctx, m.client, m.mutationOrigin(m.storeID, r.modelID, m.assertionWriteGen), a), ""
}

// questionChanged reports whether the form no longer asks what was checked.
func (m Model) questionChanged() bool {
	r, vals := m.assertOf, m.form.Values()
	for i := range r.vals {
		if strings.TrimSpace(vals[i]) != r.vals[i] {
			return true
		}
	}
	ctxText, tuplesText := vals[5], vals[6]
	if vals[4] != "true" {
		ctxText, tuplesText = "", ""
	}
	ctx, err := parseContextJSON(ctxText)
	if err != nil {
		return true
	}
	tuples, err := parseContextualTuples(tuplesText)
	return err != nil || formatContextJSON(ctx) != formatContextJSON(r.qctx.context) ||
		formatContextualTuples(tuples) != formatContextualTuples(r.qctx.contextual)
}

// saveAssertionHead is what the form says above its fields, wrapped to the
// dialog, nil for the form of Assertions. It has as many rows for a changed
// question as for the asked one, so that the form does not move.
func (m Model) saveAssertionHead() []string {
	if m.formKind != formWriteAssertion || m.assertOf == nil {
		return nil
	}
	w, _ := m.sh.WideDialogSize()
	_, avail := m.formRoom(m.dialogFooter())
	answer, other := "denied", "allowed"
	if m.assertOf.ok {
		answer, other = other, answer
	}
	wrap := func(s string) []string { return strings.Split(ansi.Wrap(s, w, ""), "\n") }
	asked := wrap("The answer was " + answer + ". Change Expect if it should be " + other + ".")
	changed := wrap("You changed the question. Set Expect to the answer it should give.")
	room := max(avail-2, 1) // the form keeps two rows
	if max(len(asked), len(changed)) > room {
		asked = wrap("Answer: " + answer + ". Change Expect?")
		last := "Set Expect to the right answer."
		if ansi.StringWidth(last) == w+1 { // the smallest dialog
			last = strings.TrimSuffix(last, ".")
		}
		changed = wrap(last)
	}
	rows := min(max(len(asked), len(changed)), room)
	said := asked
	if m.questionChanged() {
		said = changed
	}
	said = said[:min(len(said), rows)]
	for len(said) < rows {
		said = append(said, "")
	}
	return said
}
