package playground

import (
	"strconv"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// sentenceWindow is the narrowest window that reads the question as one line.
const sentenceWindow = 90

// runPlace is the cells left free at the end of the sentence.
const runPlace = 9

// sentenceMin is the narrowest each field of the sentence gets on average.
const sentenceMin = 16

// querySentence is each mode's question, as the words around its fields.
var querySentence = map[string][]string{
	"check":          {"Does ", " have ", " on ", " ?"},
	"list-objects":   {"", " has ", " on which ", " ?"},
	"list-users":     {"Which ", " has ", " on ", " ?"},
	"list-relations": {"What does ", " have on ", " ?"},
}

// sentenceWidths is how wide each field of the current mode's sentence is in a
// pane w cells wide, or nil where the sentence does not fit and the fields
// stack. The object gets the most and the relation the least.
func (m Model) sentenceWidths(w int) []int {
	mode := queryModes[m.qmode]
	shares := []int{6, 5, 8}
	if mode == "list-relations" {
		shares = []int{6, 8}
	}
	room, total := w-runPlace, 0
	for _, word := range querySentence[mode] {
		room -= len(word)
	}
	for _, s := range shares {
		total += s
	}
	if _, h := m.sh.MainSize(); m.width < sentenceWindow || h < 11 || room < sentenceMin*len(shares) {
		return nil
	}
	widths, left := make([]int, len(shares)), room
	for i, s := range shares[:len(shares)-1] {
		widths[i] = room * s / total
		left -= widths[i]
	}
	widths[len(widths)-1] = left
	return widths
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
	m.qform.SetSentence(querySentence[queryModes[m.qmode]], m.sentenceWidths(w))
	m.qform.SetHeight(rows)
	out := strings.Split(m.qform.View(), "\n")
	onForm := m.fieldErrorOn(strings.Join(out, "\n"))
	if gap := m.queryFormGap(); len(out)+gap < rows {
		out = append(out, make([]string, gap)...)
	}
	if said := m.questionSentence(); said != "" && len(out)+2 < rows {
		out = append(out, ansi.Truncate(said, w, "…"), "")
	}
	room := rows - len(out)
	if room <= 0 {
		return clip(out, w, rows)
	}
	// The answer comes first; Recent keeps a third of the rows where it can.
	reserve := 0
	if len(m.history) > 0 && room >= 6 {
		reserve = min(len(m.history)+2, room/3)
	}
	if answer := m.answerView(w, room-reserve, onForm); answer != "" {
		out = append(out, strings.Split(answer, "\n")...)
		if len(m.history) > 0 {
			out = append(out, "")
		}
	}
	// The label and at least one question.
	if left := rows - len(out); len(m.history) > 0 && left >= 2 {
		out = append(out, m.recentRows(min(len(m.history), left-1))...)
	}
	return clip(out, w, rows)
}

// recentRows is the newest n questions under their label, each pressable.
func (m Model) recentRows(n int) []string {
	out := []string{style.Faint.Render("Recent")}
	markW := 0
	for _, h := range m.history[:n] {
		markW = max(markW, lipgloss.Width(h.mark()))
	}
	for i, h := range m.history[:n] {
		mark := h.mark()
		out = append(out, hit.Mark("do:recent:"+strconv.Itoa(i), strings.Repeat(" ", markW-lipgloss.Width(mark))+mark+" "+histRow(h)))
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

// explaining reports whether the answer is about the assertion `w` came from
// and not about the fields, which hold what the user typed: beside the sentence,
// from `w` until its tree opens, while no field has the keyboard.
func (m Model) explaining() bool {
	return m.resFromAssert && !m.editing && !m.showRes && m.wideQuery() && m.qmode == 0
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

// questionSentence is the question of an explained assertion in words, or ""
// when the fields themselves say what is asked.
func (m Model) questionSentence() string {
	if !m.explaining() {
		return ""
	}
	v := m.result.vals
	say := func(s string) string { return viz.Fg(style.Muted, s) }
	return say("Does ") + viz.Bold(style.TupleUser, safeText(v[0])) +
		say(" have ") + viz.Bold(style.TupleRelation, safeText(v[1])) +
		say(" on ") + viz.Bold(style.TupleObject, safeText(v[2])) + say("?")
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
		s = m.loadingLine("asking…", w)
	case m.answersDropped && !m.hasResult:
		s = droppedAnswerNote(w)
	case !m.resultShown() || onForm:
		s = ansi.Wrap(m.questionSentence(), w, "")
	case r.err != nil:
		s = style.Failure.Width(w).Render(m.answerError(r))
	case r.badge:
		s = m.checkCard(w, rows, false)
	default:
		s = listAnswer(m.worded(r), w, rows, false, m.queryCopies())
	}
	return clip(strings.Split(s, "\n"), w, rows)
}
