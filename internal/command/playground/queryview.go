package playground

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// queryGutter is the blank cells between Tuple Queries' two columns.
const queryGutter = 4

// wideQuery reports whether Tuple Queries has room for two columns: the fields
// on the left and the question they ask on the right.
func (m Model) wideQuery() bool {
	w, h := m.contentSize()
	return !narrowPane(w) && h >= 11
}

// queryLeftWidth is the fields' column in a pane w cells wide.
func queryLeftWidth(w int) int { return min(max(w*2/5, 32), 44) }

// queryFormWidth is the width the query form is built for. It leaves a small
// margin for the fields' own focus accent so they don't touch the edge of
// their column or get clipped.
func (m Model) queryFormWidth() int {
	w, _ := m.contentSize()
	if m.wideQuery() {
		w = queryLeftWidth(w)
	}
	return max(w-2, 1)
}

// queryColumns is the two columns under the mode strip, at most rows high.
func (m Model) queryColumns(rows int) string {
	w, _ := m.contentSize()
	lw := queryLeftWidth(w)
	rw := w - lw - queryGutter
	left := m.queryFields(lw, rows)
	drawn := m.questionView(rw)
	right := append(strings.Split(drawn, "\n"), "")
	right = append(right, strings.Split(m.answerView(rw, rows-len(right), m.fieldErrorOn(strings.Join(left, "\n"))), "\n")...)

	out := make([]string, min(max(len(left), len(right)), rows))
	for i := range out {
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		if r != "" {
			l += strings.Repeat(" ", lw-lipgloss.Width(l)+queryGutter) + r
		}
		out[i] = l
	}
	return strings.Join(out, "\n")
}

// queryFields is the left column: the form, then the recent questions in the
// rows it leaves.
func (m Model) queryFields(w, rows int) []string {
	m.qform.SetHeight(rows)
	out := strings.Split(m.qform.View(), "\n")
	// The blank row the form may lack, then the label and at least one question.
	gap := m.queryFormGap()
	if room := rows - len(out) - gap; len(m.history) > 0 && room >= 2 {
		out = append(out, make([]string, gap)...)
		out = append(out, style.SubLabel("Recent", w, style.Faintc))
		shown := m.history[:min(len(m.history), room-1)]
		markW := 0
		for _, h := range shown {
			markW = max(markW, lipgloss.Width(h.mark()))
		}
		for _, h := range shown {
			mark := h.mark()
			out = append(out, strings.Repeat(" ", markW-lipgloss.Width(mark))+mark+" "+histRow(h))
		}
	}
	for i := range out {
		out[i] = ansi.Truncate(out[i], w, "…")
	}
	return out
}

// queryFormGap is the blank rows to add under the form so that one stands
// between its last input and what follows.
func (m Model) queryFormGap() int {
	if m.qform.EndsWithNoteRow() {
		return 0
	}
	return 1
}

// askedType writes the bare type a list query asks for as the ids it looks for:
// "repo:?", or "team:?#member" for a userset. ok is false for anything else.
func askedType(s string) (string, bool) {
	if s == "" || strings.Contains(s, ":") {
		return "", false
	}
	typ, rel, userset := strings.Cut(s, "#")
	if userset {
		return typ + ":?#" + rel, true
	}
	return typ + ":?", true
}

// explaining reports whether the right column is about the assertion `w` came
// from and not about the fields, which hold what the user typed: in two columns,
// from `w` until its tree opens, while no field has the keyboard.
func (m Model) explaining() bool {
	return m.resFromAssert && !m.editing && !m.showRes && m.wideQuery() && m.qmode == 0
}

// askedParts is the user, relation and object of the question on screen: what
// the fields hold, or the assertion's own while it is explained.
func (m Model) askedParts() (user, relation, object string) {
	var vals [3]string
	if m.explaining() {
		vals = m.result.vals
	} else {
		copy(vals[:], m.qform.Values())
	}
	user, relation, object = queryParts(queryModes[m.qmode], vals)
	return strings.TrimSpace(user), strings.TrimSpace(relation), strings.TrimSpace(object)
}

// drawnParts is the question as it is drawn. A part is open while it is empty
// or half typed; the part a list query asks for shows "?".
func (m Model) drawnParts() (user, relation, object viz.Part) {
	mode := queryModes[m.qmode]
	u, r, o := m.askedParts()
	word := func(s, empty string) viz.Part {
		if s == "" {
			return viz.Part{Text: empty, Open: true}
		}
		return viz.Part{Text: s}
	}
	id := func(s, empty string) viz.Part {
		p := word(s, empty)
		_, name, _ := strings.Cut(s, ":")
		p.Open = name == ""
		return p
	}
	// A bare type is all there is to say of the part asked for.
	asked := func(s, empty string) viz.Part {
		if text, ok := askedType(s); ok {
			return viz.Part{Text: text}
		}
		return id(s, empty)
	}
	user, relation, object = id(u, "who"), word(r, "can what"), id(o, "on what")
	switch mode {
	case "list-objects":
		object = asked(o, "on what")
	case "list-users":
		user = asked(u, "who")
	case "list-relations":
		relation = viz.Part{Text: "?"}
	}
	return user, relation, object
}

// questionView draws the question on screen, w cells wide, with its
// answer on the arrow.
func (m Model) questionView(w int) string {
	user, relation, object := m.drawnParts()
	verdict := viz.Unanswered
	if m.answerShown() {
		verdict = viz.No
		if answeredYes(m.result) {
			verdict = viz.Yes
		}
	}
	return viz.Question(user, relation, object, verdict, w)
}

// answerShown reports whether the screen shows a finished answer, not an error,
// of the current mode.
func (m Model) answerShown() bool { return m.resultShown() && m.result.err == nil }

// resultShown reports whether the screen shows the stored answer or error. In
// two columns the fields stand beside it, so they must still hold the question
// it answers, unless that is an assertion being explained.
func (m Model) resultShown() bool {
	switch r := m.result; {
	case !m.hasResult || m.queryPendingGen != 0:
		return false
	case r.mode == "": // why nothing was sent: there is no question to compare
		return true
	default:
		return r.mode == queryModes[m.qmode] && (!m.wideQuery() || m.explaining() || m.fieldsAsk(r))
	}
}

// fieldsAsk reports whether running the fields as they are would ask r's
// question again.
func (m Model) fieldsAsk(r queryResultMsg) bool {
	vals, n := m.qform.Values(), queryFieldCount(r.mode)
	for i := range n {
		if strings.TrimSpace(vals[i]) != r.vals[i] {
			return false
		}
	}
	qctx, err := m.formContext(vals, n)
	return err == nil && sameContext(qctx, r.qctx)
}

// questionSentence is the question in words, or "" while a part of it is open.
func (m Model) questionSentence() string {
	if u, r, o := m.drawnParts(); u.Open || r.Open || o.Open {
		return ""
	}
	user, relation, object := m.askedParts()
	user = viz.Bold(style.TupleUser, safeText(user))
	relation = viz.Bold(style.TupleRelation, safeText(relation))
	object = viz.Bold(style.TupleObject, safeText(object))
	say := func(s string) string { return viz.Fg(style.Muted, s) }
	switch queryModes[m.qmode] {
	case "list-objects":
		return say("On which ") + object + say(" does ") + user + say(" have ") + relation + say("?")
	case "list-users":
		return say("Which ") + user + say(" has ") + relation + say(" on ") + object + say("?")
	case "list-relations":
		return say("Which relations does ") + user + say(" have on ") + object + say("?")
	}
	return say("Does ") + user + say(" have ") + relation + say(" on ") + object + say("?")
}

// fieldErrorOn reports whether form, the fields as drawn, already says the
// field's own error that the answer would repeat. A message the field cuts, or
// one it no longer draws, is not there.
func (m Model) fieldErrorOn(form string) bool {
	r := m.result
	return m.hasResult && r.ofField && r.err != nil && strings.Contains(ansi.Strip(form), r.err.Error())
}

// droppedAnswerNote stands where an answer a tuple change took away was.
func droppedAnswerNote(w int) string {
	return style.Warn.Width(max(w, 1)).Render("The tuples changed, so the last answer is gone.\nctrl+s asks again.")
}

// answerView is what stands under the drawing, at most w by rows: the query's
// progress, its error or answer, or else the question in words.
func (m Model) answerView(w, rows int, onForm bool) string {
	var s string
	switch r := m.result; {
	case m.queryPendingGen != 0:
		s = m.spinner.View() + " asking…"
	case m.answersDropped && !m.hasResult:
		s = droppedAnswerNote(w)
	case !m.resultShown() || onForm:
		s = ansi.Wrap(m.questionSentence(), w, "")
	case r.err != nil:
		s = style.Failure.Width(w).Render("error: " + errStr(r.err))
	case r.badge:
		s = m.checkCard(w, rows, false)
	default:
		s = listAnswer(r, w, rows, false, m.queryCopies())
	}
	return clip(strings.Split(s, "\n"), w, rows)
}
