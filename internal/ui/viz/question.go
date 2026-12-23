package viz

import (
	"image/color"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// Part is one part of a question: what it says, and whether it is still open
// (empty or half typed), which draws it faint and dashed.
type Part struct {
	Text string
	Open bool
}

// Verdict is what is known of a question's answer.
type Verdict int

// The verdicts a question can have.
const (
	Unanswered Verdict = iota
	Yes
	No
)

// Cell counts of a question's drawing.
const (
	cardPad   = 10 // the room a short text's card is padded to
	leastPart = 3  // the fewest cells a part is cut to
	cardEdges = 4  // a card's borders and the blank inside each
	arrowRest = 10 // the arrow less its relation: blanks and 3 cells of line a side
)

// Question draws a question as Tuple draws a tuple, always side by side in
// four rows: the names, then user ─ relation ─▶ object.
func Question(user, relation, object Part, v Verdict, w int) string {
	user.Text = style.SanitizeTerminal(user.Text)
	relation.Text = style.SanitizeTerminal(relation.Text)
	object.Text = style.SanitizeTerminal(object.Text)
	ul, rw, ol := lipgloss.Width(user.Text), lipgloss.Width(relation.Text), lipgloss.Width(object.Text)
	li, ri := padded(ul), padded(ol)

	over := li + rw + ri + 2*cardEdges + arrowRest - w
	give := func(n *int, floor, most int) {
		d := max(min(most, *n-floor), 0)
		*n -= d
		over -= d
	}
	longer, other := &li, &ri
	longW, otherW := ul, ol
	if ol > ul {
		longer, other = other, longer
		longW, otherW = otherW, longW
	}
	// Padding goes first, two cells at a time so that a text stays centred.
	give(longer, max(longW, leastPart), over+over%2)
	give(other, max(otherW, leastPart), over+over%2)
	// Then text: the longer id, the other, the relation.
	give(longer, leastPart, over)
	give(other, leastPart, over)
	give(&rw, min(rw, leastPart), over)

	rel := ansi.Truncate(relation.Text, rw, "…")
	rw = lipgloss.Width(rel) // a wide rune may leave a cell unused
	if relation.Open {
		rel = Fg(style.Faintc, rel)
	} else {
		rel = Bold(style.TupleRelation, rel)
	}

	stroke, tip, c := "─", head("▶", ">"), style.Faintc
	switch {
	case user.Open || relation.Open || object.Open:
		stroke = "╌"
	case v == Yes:
		stroke, c = "━", style.Green
	case v == No:
		stroke, tip, c = "╌", icons.I().Cross, style.Red
	}
	arrow := " " + Fg(c, strings.Repeat(stroke, 3)) + " " + rel + " " + Fg(c, stroke+stroke+tip) + " "

	arrowW := rw + arrowRest
	name := func(s string) string { return Fg(style.Muted, s) }
	before := 5 + (rw-len(relationName))/2 // from the user's card to the relation's name
	left, right := user.card(style.TupleUser, li), object.card(style.TupleObject, ri)
	gap := strings.Repeat(" ", arrowW)
	rows := []string{
		centred(name(userName), li+cardEdges) + strings.Repeat(" ", before) + name(relationName) +
			strings.Repeat(" ", arrowW-before-len(relationName)) + centred(name(objectName), ri+cardEdges),
		left[0] + gap + right[0],
		left[1] + arrow + right[1],
		left[2] + gap + right[2],
	}
	for i, row := range rows {
		rows[i] = ansi.Truncate(row, max(w, 0), "…")
	}
	return strings.Join(rows, "\n")
}

// padded is the inner width of the card of a text w cells wide, when there is
// room: at least cardPad, with as many blanks left of the text as right.
func padded(w int) int {
	n := max(w, cardPad)
	return n + (n-w)%2
}

// card boxes the part in three rows of inner cells, faint and dashed while it
// is open.
func (p Part) card(c color.Color, inner int) [3]string {
	across, down, text := "─", "│", ansi.Truncate(p.Text, inner, "…")
	if p.Open {
		c, across, down = style.Faintc, "╌", "╎"
		text = Fg(c, text)
	} else {
		text = Bold(c, text)
	}
	edge := strings.Repeat(across, inner+2)
	return [3]string{
		Fg(c, "╭"+edge+"╮"),
		Fg(c, down) + " " + centred(text, inner) + " " + Fg(c, down),
		Fg(c, "╰"+edge+"╯"),
	}
}
