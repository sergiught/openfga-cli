package playground

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// resHeader builds the resolution-view header line: the checked tuple and the
// "full tree · ACL path" toggle.
func (m Model) resHeader() string {
	full, path := style.Faint.Render(resToggleFull), style.Faint.Render(resTogglePath)
	if m.resPathOnly {
		path = style.Heading.Render(resTogglePath)
	} else {
		full = style.Heading.Render(resToggleFull)
	}
	views := hit.Mark("do:path:full", full) + " " + style.Faint.Render("·") + " " + hit.Mark("do:path:acl", path)
	const gap = "   "
	// The switch is always shown whole, so it can be clicked at any width: the
	// tuple gives way to it and to the note, and then the note to it.
	w, _ := m.sh.MainSize()
	room := max(0, w-lipgloss.Width(gap+views))
	checked, note := tupleParts(m.result.vals[0], m.result.vals[1], m.result.vals[2]), ""
	if m.resCut {
		note = style.Faint.Render(" · partly checked")
	}
	checked = ansi.Truncate(checked, max(1, room-lipgloss.Width(note)), "…")
	prefix := ansi.Truncate(checked+note, room, "…") + gap
	return prefix + views
}

// renderResult renders the current query result inline, with no box. A check
// draws its card (see checkCard); a list result is a listAnswer under its
// title. The verdict/flash tint that used to color this card's border now
// colors the "Result" section header in queryBody.
func (m Model) renderResult() string {
	w, h := m.sh.MainSize()
	if m.result.badge {
		// Short of the mode strip, the form's summary and the Result label.
		return m.checkCard(w, h-3, true)
	}
	return listAnswer(m.worded(m.result), w, 0, true, false)
}

// listAnswer is a list result: its chip and time, and what was found or a
// sentence saying nothing was. In one column it has a title; in two the drawing
// above asks the question, and a blank row stands for it. rows above 0 is how
// many lines there are for it: a longer list ends saying how many it left out,
// and, where copies, that y copies those too. Under the list stand the
// relations that could not be checked, and why.
func listAnswer(msg queryResultMsg, w, rows int, stacked, copies bool) string {
	meta := style.Faint.Render(itoa(int(msg.ms)) + "ms")
	head := []string{answerChip(msg) + "  " + meta, ""}
	if stacked {
		head = []string{viz.Spread(answerChip(msg), meta, w)}
		if rows != 2 { // the second is better spent on the count
			head = append(head, lipgloss.NewStyle().Bold(true).Foreground(style.Muted).Render(safeText(msg.title)))
		}
	}
	if none := emptyAnswer(msg); none != "" {
		return strings.Join(append(head, ansi.Wrap(none, max(w, 1), "")), "\n")
	}
	var tail []string
	if rows != 1 { // one row is the chip's
		// Long reasons give way to the first relations that hold.
		room := rows - 1
		if keep := min(len(msg.lines), 2); keep > 0 {
			room = rows - len(head) - keep
		}
		if rows > 0 {
			room = max(room, 1)
		}
		tail = uncheckedRows(msg, w, room)
	}
	// Where the rows are short the line under the chip goes before the list does.
	if len(tail) > 0 && rows > 0 && rows-1-len(tail) < 2 {
		head = head[:1]
	}
	part := style.TupleObject
	switch msg.mode {
	case "list-users":
		part = style.TupleUser
	case "list-relations":
		part = style.TupleRelation
	}
	room, used := rows-len(head)-len(tail), 0
	var found []string
	for _, l := range msg.lines {
		row := style.Bullet() + " " + viz.Fg(part, safeText(l))
		if typ, public := strings.CutSuffix(l, ":*"); public {
			note := style.Faint.Render("any " + safeText(typ) + ", unless the model excludes them")
			row = ansi.Wrap(row+"  "+note, max(w, 1), "")
		}
		found = append(found, row)
		if used += lipgloss.Height(row); rows > 0 && used > room {
			break
		}
	}
	switch {
	case rows > 0 && len(tail) > 0 && room < 1:
		found = nil // the chip has the count
	case rows > 0 && used > room:
		for len(found) > 0 && used > room-1 {
			used -= lipgloss.Height(found[len(found)-1])
			found = found[:len(found)-1]
		}
		more := icons.ASCII("⋯ ") + itoa(len(msg.lines)-len(found)) + " more"
		if all := more + " · y copies all"; copies && lipgloss.Width(all) <= w {
			more = all
		}
		found = append(found, style.Faint.Render(more))
	}
	return strings.Join(append(append(head, found...), tail...), "\n")
}

// uncheckedRows are the lines under a list that name what could not be checked
// and say why, at most rows of them when rows is above 0. The reason stays when
// there is not room for both.
func uncheckedRows(msg queryResultMsg, w, rows int) []string {
	if len(msg.unchecked) == 0 {
		return nil
	}
	names := make([]string, len(msg.unchecked))
	for i, n := range msg.unchecked {
		names[i] = viz.Fg(style.TupleRelation, safeText(n))
	}
	wrap := func(s string) []string { return strings.Split(ansi.Wrap(s, max(w, 1), ""), "\n") }
	named := wrap("Not checked: " + strings.Join(names, ", "))
	why := wrap(msg.note)
	for i := range why {
		why[i] = style.Warn.Render(why[i])
	}
	switch {
	case rows <= 0 || len(named)+len(why) <= rows:
		return append(named, why...)
	case len(why) > rows:
		why = why[:rows]
		why[rows-1] = ansi.Truncate(why[rows-1], max(w-1, 0), "") + style.Warn.Render(icons.ASCII("…"))
	}
	return why
}

// historyStrip renders up to 5 chips for recent query results, newest
// first: the answer's mark plus the query. Returns "" when there is no
// history yet.
func (m Model) historyStrip(maxW int) string {
	if len(m.history) == 0 {
		return ""
	}
	var chips []string
	used := 0
	for _, h := range m.history {
		chip := h.mark() + " " + histRow(h)
		// Keep only the (newest-first) chips that fit on the one-line strip;
		// otherwise the panel's fitLines hard-truncates it with a stray ellipsis.
		sep := 0
		if len(chips) > 0 {
			sep = 1
		}
		if maxW > 0 && used+sep+lipgloss.Width(chip) > maxW {
			break
		}
		used += sep + lipgloss.Width(chip)
		chips = append(chips, chip)
	}
	return strings.Join(chips, " ")
}

// histParts is a recorded query as the user, relation and object of a
// question, with "?" where a list query asked.
func histParts(h histEntry) (user, relation, object string) {
	user, relation, object = queryParts(h.mode, h.vals)
	switch h.mode {
	case "list-objects":
		if t, ok := askedType(object); ok {
			object = t
		}
	case "list-users":
		if t, ok := askedType(user); ok {
			user = t
		}
	case "list-relations":
		relation = "?"
	}
	return user, relation, object
}

// histNotation renders a recorded query as "user relation object" in plain text.
func histNotation(h histEntry) string {
	user, relation, object := histParts(h)
	return user + " " + relation + " " + object
}

// histRow is histNotation as Recent draws it, each part in its colour.
func histRow(h histEntry) string {
	return tupleParts(histParts(h))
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
