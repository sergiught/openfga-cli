package viz

import (
	"image/color"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// The names of a tuple's parts, as its drawing heads them.
const (
	userName     = "User"
	relationName = "Relation"
	objectName   = "Object"
)

// TupleRef is a relationship tuple as the diagrams draw it.
type TupleRef struct{ User, Relation, Object string }

// clean drops what an id could use to drive the terminal, so that widths are
// measured on what is drawn.
func (t TupleRef) clean() TupleRef {
	return TupleRef{
		User:     style.SanitizeTerminal(t.User),
		Relation: style.SanitizeTerminal(t.Relation),
		Object:   style.SanitizeTerminal(t.Object),
	}
}

// Tuple draws user ─ relation ─▶ object under the names of the three: side by
// side when both ids fit in w whole, else stacked.
func Tuple(t TupleRef, w int) string {
	t = t.clean()
	user, object := cardText(t.User), cardText(t.Object)
	li, ri := textWidth(user, userName), textWidth(object, objectName)
	relW := lipgloss.Width(t.Relation)
	name := func(s string) string { return Fg(style.Muted, s) }
	line := func(s string) string { return Fg(style.Faintc, s) }
	rel := Bold(style.TupleRelation, t.Relation)

	// Two borders and paddings per card leave this much for the arrow, which
	// needs a blank and a stub on both sides of the relation or its name.
	relMin := max(relW, len(relationName))
	arrowW := min(w-li-ri-8, relMin+17)
	if arrowW < relMin+8 {
		inner := max(min(max(li, ri), w-4), 1)
		out := append([]string{"  " + name(userName)}, card(user, style.TupleUser, inner)...)
		out = append(out,
			ansi.Truncate("  "+line("│ ")+name(relationName), w, "…"),
			ansi.Truncate("  "+line(head("▼")+" ")+rel, w, "…"),
			"  "+name(objectName))
		return strings.Join(append(out, card(object, style.TupleObject, inner)...), "\n")
	}

	dashes := arrowW - relW - 4 // the arrow less a blank at its ends and around the relation
	lead := dashes / 2
	arrow := " " + line(strings.Repeat("─", lead)) + " " + rel + " " +
		line(strings.Repeat("─", dashes-lead-1)+head("▶")) + " "

	left, right := card(user, style.TupleUser, li), card(object, style.TupleObject, ri)
	rows := []string{"  " + name(userName) + strings.Repeat(" ", li+4+lead-len(userName)) + name(relationName) +
		strings.Repeat(" ", arrowW-lead-len(relationName)) + name(objectName)}
	for i := range max(len(left), len(right)) {
		l, mid, r := strings.Repeat(" ", li+4), strings.Repeat(" ", arrowW), ""
		if i < len(left) {
			l = left[i]
		}
		if i == 1 { // the id row of both cards
			mid = arrow
		}
		if i < len(right) {
			r = right[i]
		}
		rows = append(rows, l+mid+r)
	}
	return strings.Join(rows, "\n")
}

// TupleLine is the one-row form of Tuple, cut with … to w.
func TupleLine(t TupleRef, w int) string {
	t = t.clean()
	line := Fg(style.TupleUser, t.User) + " " + Fg(style.Faintc, "─") + " " + Fg(style.TupleRelation, t.Relation) + " " +
		Fg(style.Faintc, "─"+head("▶")) + " " + Fg(style.TupleObject, t.Object)
	return ansi.Truncate(line, max(w, 0), "…")
}

// head is the arrow head, plain when glyphs are off.
func head(glyph string) string {
	if icons.Current() == icons.ModeOff {
		return ">"
	}
	return glyph
}

// cardText is what one end's card says: its id and, for a userset, which of
// its members are meant.
func cardText(ref string) []string {
	if _, rel, ok := strings.Cut(ref, "#"); ok {
		return []string{ref, "every " + rel}
	}
	return []string{ref}
}

// textWidth is the width of rows, and at least that of the name above them.
func textWidth(rows []string, name string) int {
	n := len(name)
	for _, r := range rows {
		n = max(n, lipgloss.Width(r))
	}
	return n
}

// card boxes an id and what follows it in inner cells a row, cutting what is
// longer.
func card(text []string, c color.Color, inner int) []string {
	out := []string{Fg(c, "╭"+strings.Repeat("─", inner+2)+"╮")}
	for i, s := range text {
		s = ansi.Truncate(s, inner, "…")
		pad := strings.Repeat(" ", max(inner-lipgloss.Width(s), 0))
		if i == 0 {
			s = Bold(c, s)
		} else {
			s = Fg(style.Muted, s)
		}
		out = append(out, Fg(c, "│")+" "+s+pad+" "+Fg(c, "│"))
	}
	return append(out, Fg(c, "╰"+strings.Repeat("─", inner+2)+"╯"))
}
