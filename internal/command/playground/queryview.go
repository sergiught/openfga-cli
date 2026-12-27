package playground

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// sentenceWindow is the narrowest window that reads the question as one line.
const sentenceWindow = 90

// runGap sets Run apart from the sentence, and runPlace is the cells both take.
const (
	runGap   = "   "
	runPlace = len(runGap) + len("  Run  ")
)

// sentenceMin is the narrowest each field of the sentence gets on average.
const sentenceMin = 16

// querySentence is each mode's question, as the words around its fields.
var querySentence = map[string][]string{
	"check":          {"Can ", " be ", " of ", ""},
	"list-objects":   {"Which ", " can ", " ", ""},
	"list-users":     {"Which ", " can be ", " of ", ""},
	"list-relations": {"What can ", " be of ", ""},
}

// sentenceWidths is how wide each field of the current mode's sentence is in a
// pane w cells wide, or nil where the sentence does not fit and the fields
// stack. The object gets the most and the relation the least.
func (m Model) sentenceWidths(w int) []int {
	mode := queryModes[m.qmode]
	shares := []int{34, 24, 42}
	if mode == "list-objects" {
		shares = []int{26, 44, 30} // as drawn: type, user, relation
	}
	if mode == "list-relations" {
		shares = []int{45, 55}
	}
	room := w - runPlace
	for _, word := range querySentence[mode] {
		room -= len(word)
	}
	if _, h := m.sh.MainSize(); m.width < sentenceWindow || h < 11 || room < sentenceMin*len(shares) {
		return nil
	}
	widths, left := make([]int, len(shares)), room
	for i, s := range shares[:len(shares)-1] {
		widths[i] = room * s / 100
		left -= widths[i]
	}
	widths[len(widths)-1] = left
	return widths
}

// sentenceOrder is the order the sentence draws the question's fields in, or
// nil for the form's own. "Which <type> can <user> <relation>?" starts with the
// type, the form's third.
func (m Model) sentenceOrder() []int {
	if queryModes[m.qmode] != "list-objects" || !m.wideQuery() {
		return nil
	}
	return []int{2, 0, 1}
}

// firstField and lastPart are the question's fields that are drawn first and
// last.
func (m Model) firstField() int {
	if order := m.sentenceOrder(); order != nil {
		return order[0]
	}
	return 0
}

func (m Model) lastPart() int {
	if order := m.sentenceOrder(); order != nil {
		return order[len(order)-1]
	}
	return queryFieldCount(queryModes[m.qmode]) - 1
}

// layoutQueryForm sets the query form out as a sentence where that fits, and
// stacked where not. The keys go by it, so it is set before a frame is drawn.
func (m Model) layoutQueryForm() {
	w, _ := m.sh.MainSize()
	m.qform.SetSentence(querySentence[queryModes[m.qmode]], m.sentenceWidths(w), m.sentenceOrder()...)
}

// wideQuery reports whether Tuple Queries reads as a sentence.
func (m Model) wideQuery() bool {
	w, _ := m.sh.MainSize()
	return m.sentenceWidths(w) != nil
}

// queryFormWidth is the width the query form is built for.
func (m Model) queryFormWidth() int {
	w, _ := m.sh.MainSize()
	return max(w, 1)
}

// sentenceView is the question as a sentence, then its answer and the recent
// questions in the rows left, at most w by rows.
func (m Model) sentenceView(w, rows int) string {
	m.layoutQueryForm()
	m.qform.SetAfter(runGap + m.runButton().View())
	m.qform.SetHeight(rows)
	out := strings.Split(m.qform.View(), "\n")
	onForm := m.fieldErrorOn(strings.Join(out, "\n"))
	if gap := m.queryFormGap(); len(out)+gap < rows {
		out = append(out, make([]string, gap)...)
	}
	if room := rows - len(out); room > 0 {
		if answer := m.answerView(w, room, onForm); answer != "" {
			out = append(out, strings.Split(answer, "\n")...)
		}
	}
	return clip(out, w, rows)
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

// explaining reports whether the answer is about the assertion `w` came from
// and not about the fields, which hold what the user typed: beside the sentence,
// from `w` until its tree opens, while no field has the keyboard.
func (m Model) explaining() bool {
	return m.resFromAssert && !m.editing && !m.showRes && m.qmode == 0
}

// answerShown reports whether the screen shows a finished answer, not an error,
// of the current mode.
func (m Model) answerShown() bool { return m.resultShown() && m.result.err == nil }

// resultShown reports whether the screen shows the stored answer or error. The
// fields stay above it, so they must still hold the question it answers, unless
// that is an assertion being explained.
func (m Model) resultShown() bool {
	switch r := m.result; {
	case !m.hasResult || m.queryPendingGen != 0:
		return false
	case r.mode == "": // why nothing was sent: there is no question to compare
		return true
	default:
		return r.mode == queryModes[m.qmode] && (m.explaining() || m.fieldsAsk(r))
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

// questionSentence is the question of an explained assertion in words, or ""
// when the fields themselves say what is asked.
func (m Model) questionSentence() string {
	if !m.explaining() {
		return ""
	}
	v := m.result.vals
	say := func(s string) string { return viz.Fg(style.Muted, s) }
	return say("Can ") + viz.Bold(style.TupleUser, safeText(v[0])) +
		say(" be ") + viz.Bold(style.TupleRelation, safeText(v[1])) +
		say(" of ") + viz.Bold(style.TupleObject, safeText(v[2])) + say("?")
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
