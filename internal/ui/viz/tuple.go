package viz

import (
	"image/color"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// The names of a tuple's two ends, as its drawing gives them.
const (
	userName   = "User"
	objectName = "Object"
)

// TupleRef is a relationship tuple as the diagrams draw it.
type TupleRef struct{ User, Relation, Object string }

// clean drops what an id could use to drive the terminal, so that widths are
// measured on what is drawn.
func (t TupleRef) clean() TupleRef {
	return TupleRef{
		User:     style.SanitizeValue(t.User),
		Relation: style.SanitizeValue(t.Relation),
		Object:   style.SanitizeValue(t.Object),
	}
}

// A tuple's cards stand one over the other below sideFrom cells, whatever their
// ids, so that the drawing keeps its shape from one tuple to the next. Up to
// there they are as wide as the drawing may be.
const sideFrom = 60

// Tuple draws user ─ relation ─▶ object, each id in a card with its name: side by
// side when both fit in w whole, else stacked.
func Tuple(t TupleRef, w int) string {
	t = t.clean()
	li, ri := max(lipgloss.Width(t.User), len(userName)), max(lipgloss.Width(t.Object), len(objectName))
	relW := lipgloss.Width(t.Relation)
	name := func(s string) string { return Fg(style.Faintc, s) }
	rel := Bold(style.TupleRelation, t.Relation)

	// Two borders and paddings per card leave this much for the arrow, which
	// needs a blank and a stub on both sides of the relation.
	arrowW := min(w-li-ri-8, relW+17)
	if w < sideFrom || arrowW < relW+8 {
		// Both cards are as wide as the widest part.
		full := min(max(li+4, ri+4, relW, sideFrom), max(w, 5))
		out := append([]string{centred(name(userName), full)}, card(t.User, style.TupleUser, full-4)...)
		for _, row := range []string{Fg(style.Green, bar()), ansi.Truncate(rel, full, "…"), Fg(style.Green, head("▼", "v"))} {
			out = append(out, centred(row, full))
		}
		out = append(out, card(t.Object, style.TupleObject, full-4)...)
		return strings.Join(append(out, centred(name(objectName), full)), "\n")
	}

	dashes := arrowW - relW - 4 // the arrow less a blank at its ends and around the relation
	lead := dashes / 2
	arrow := " " + Fg(style.Primary, strings.Repeat("─", lead)) + " " + rel + " " +
		Fg(style.Green, strings.Repeat("─", dashes-lead-1)+head("▶", ">")) + " "

	left, right := card(t.User, style.TupleUser, li), card(t.Object, style.TupleObject, ri)
	gap := strings.Repeat(" ", arrowW)
	return strings.Join([]string{
		centred(name(userName), li+4) + gap + centred(name(objectName), ri+4),
		left[0] + gap + right[0],
		left[1] + arrow + right[1],
		left[2] + gap + right[2],
	}, "\n")
}

// TupleLine is the one-row form of Tuple, cut with … to w.
func TupleLine(t TupleRef, w int) string {
	t = t.clean()
	return tupleRow(Fg(style.TupleUser, t.User), Fg(style.TupleRelation, t.Relation), Fg(style.TupleObject, t.Object), w)
}

// TupleAsk is TupleLine for a tuple that is still being typed: what is missing
// is asked for.
func TupleAsk(t TupleRef, w int) string {
	t = t.clean()
	part := func(v, ask string, c color.Color) string {
		if v = strings.TrimSpace(v); v == "" {
			v, c = ask, style.Muted
		}
		return Fg(c, v)
	}
	return tupleRow(part(t.User, "who", style.TupleUser), part(t.Relation, "can what", style.TupleRelation),
		part(t.Object, "on what", style.TupleObject), w)
}

func tupleRow(user, relation, object string, w int) string {
	line := user + " " + Fg(style.Faintc, "─") + " " + relation + " " + Fg(style.Faintc, "─"+head("▶", ">")) + " " + object
	return ansi.Truncate(line, max(w, 0), "…")
}

// head is the arrow head, or plain when glyphs are off.
func head(glyph, plain string) string {
	if icons.Current() == icons.ModeOff {
		return plain
	}
	return glyph
}

// bar is the stem of an arrow that points down.
func bar() string { return head("│", "|") }

// centred pads s on both sides to w cells.
func centred(s string, w int) string { return lipgloss.PlaceHorizontal(w, lipgloss.Center, s) }

// card boxes an id, centred in inner cells and cut when it is longer.
func card(id string, c color.Color, inner int) []string {
	edge := Fg(c, "│")
	return []string{
		Fg(c, "╭"+strings.Repeat("─", inner+2)+"╮"),
		edge + " " + centred(Bold(c, CutMiddle(id, inner)), inner) + " " + edge,
		Fg(c, "╰"+strings.Repeat("─", inner+2)+"╯"),
	}
}

// CutMiddle shortens s to w columns with … in its middle: its end tells it from
// its neighbours as much as its start does. The start keeps the longer half.
func CutMiddle(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	if w <= 1 {
		return "…"
	}
	// Cut by columns, not runes: a wide character takes two. Truncate drops
	// one its cut would split; TruncateLeft keeps it, so it cuts once more.
	head, tail := w/2, (w-1)/2 // head + tail + 1 = w
	sw := lipgloss.Width(s)
	end := ansi.TruncateLeft(s, sw-tail, "")
	for cut := sw - tail + 1; lipgloss.Width(end) > tail; cut++ {
		end = ansi.TruncateLeft(s, cut, "")
	}
	return ansi.Truncate(s, head, "") + "…" + end
}
