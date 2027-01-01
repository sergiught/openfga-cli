package playground

import (
	tea "charm.land/bubbletea/v2"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// This file offers the tuple that would allow a denied check: it opens the form
// on it, and asks the check again once it is written.

const writeAction = "Write the tuple that would allow it"

// writeHint and writeKeyHint are the status row's words for writing where the
// button does not fit, while the question is typed and outside the fields. They
// stand near the front: the row drops hints from its end.
const (
	writeHint    = "t write after esc"
	writeKeyHint = "t write tuple"
)

// writeUndrawn reports whether there is a tuple to write and no button for it on
// the screen last drawn.
func (m Model) writeUndrawn() bool {
	return m.answers != nil && (!m.answers.buttons || m.answers.noWrite) && m.offeredTuple() != nil
}

// offeredTuple is the tuple that would allow the denied check on screen, nil
// without proof of one.
func (m Model) offeredTuple() *openfga.TupleKey {
	if m.storeID == "" || !m.queryWhyReady() || m.result.ok || m.explaining() || m.tupleMutating {
		return nil
	}
	k := m.denial(m.result).missing
	// The words draw a name made safe, and the write would send it as it is.
	if k != nil && (safeText(k.User) != k.User || safeText(k.Relation) != k.Relation || safeText(k.Object) != k.Object) {
		return nil
	}
	return k
}

// deniedWords is what a denied check's card says: the reason, and the tuple
// that would allow it, "" without one.
func (m Model) deniedWords(msg queryResultMsg) (why, offer string) {
	why = m.denial(msg).text
	k := m.offeredTuple()
	if k == nil {
		return why, ""
	}
	return why, "This tuple would allow it: " + viz.Fg(style.TupleUser, safeText(k.User)) + " " +
		viz.Fg(style.TupleRelation, safeText(k.Relation)) + " " + viz.Fg(style.TupleObject, safeText(k.Object))
}

// writeOffered opens Write Tuple on the offered tuple. Nothing is sent until the
// form is.
func (m Model) writeOffered() (tea.Model, tea.Cmd) {
	k := m.offeredTuple()
	if k == nil {
		return m, nil
	}
	m.focus = shell.FocusPanel
	asked := m.result
	nm, cmd := m.enterWriteTuple(*k)
	mm, ok := nm.(Model)
	if ok && mm.formKind == formWriteTuple {
		mm.reask = &asked
		return mm, cmd
	}
	return nm, cmd
}

// askAgain asks the denied check once more after the write it offered, unless
// the user has gone on to something else.
func (m *Model) askAgain() tea.Cmd {
	q := m.reask
	m.reask = nil
	if q == nil || m.section != secQuery || m.qmode != 0 ||
		staleStore(q.storeID, m.storeID) || staleModel(q.modelID, m.modelID) || !m.fieldsAsk(*q) {
		return nil
	}
	qc := q.qctx
	// A cached answer would still be the one from before the write.
	qc.fresh = true
	send := m.sendQuery("check", q.vals, nil, qc)
	return func() tea.Msg {
		msg := send()
		if r, ok := msg.(queryResultMsg); ok {
			r.qctx.fresh = false // only this request needed it
			return r
		}
		return msg
	}
}
