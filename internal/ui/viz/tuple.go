package viz

import (
	"image/color"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// minCardText is the least text a card is cut to before the diagram stacks.
const minCardText = 12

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

// Tuple draws user ─ relation ─▶ object as two cards, side by side when they
// fit in w and stacked when they do not. A nil tint uses the brand gradient.
func Tuple(t TupleRef, w int, tint color.Color) string {
	t = t.clean()
	at := tintAt(tint)
	user, object := cardText(t.User), cardText(t.Object)
	li, ri := textWidth(user), textWidth(object)
	rel := t.Relation
	relW := lipgloss.Width(rel)

	// Two borders and paddings per card, and the shortest arrow that holds the
	// relation, leave this much for the two cards' text.
	room := w - 8 - (relW + 7)
	if min(li, minCardText)+min(ri, minCardText) > room {
		inner := max(min(max(li, ri), w-4), 1)
		out := card(user, at(0), inner)
		out = append(out,
			ansi.Truncate("  "+Fg(at(0.3), "│"), w, ""),
			ansi.Truncate("  "+Fg(at(0.5), "│ ")+Bold(style.Fg, rel), w, "…"),
			ansi.Truncate("  "+Fg(at(0.8), head("▼")), w, ""))
		return strings.Join(append(out, card(object, at(1), inner)...), "\n")
	}
	if li+ri > room {
		switch half := room / 2; {
		case li <= half:
			ri = room - li
		case ri <= half:
			li = room - ri
		default:
			li, ri = half, room-half
		}
	}

	arrowW := min(w-li-ri-8, relW+16)
	lead := (arrowW - relW - 2) / 2
	var line strings.Builder
	for i := range arrowW {
		c := at(float64(i) / float64(arrowW-1))
		switch {
		case i == lead:
			line.WriteString(" " + Bold(style.Fg, rel) + " ")
		case i > lead && i < lead+relW+2: // under the relation
		case i == arrowW-1:
			line.WriteString(Fg(c, head("▶")))
		default:
			line.WriteString(Fg(c, "─"))
		}
	}

	left, right := card(user, at(0), li), card(object, at(1), ri)
	rows := make([]string, max(len(left), len(right)))
	for i := range rows {
		l, mid, r := strings.Repeat(" ", li+4), strings.Repeat(" ", arrowW), ""
		if i < len(left) {
			l = left[i]
		}
		if i == 2 { // the id row of both cards
			mid = line.String()
		}
		if i < len(right) {
			r = right[i]
		}
		rows[i] = l + mid + r
	}
	return strings.Join(rows, "\n")
}

// TupleLine is the one-row form of Tuple, cut with … to w.
func TupleLine(t TupleRef, w int, tint color.Color) string {
	t = t.clean()
	at := tintAt(tint)
	line := Fg(style.Fg, t.User) + " " + Fg(at(0.3), "─") + " " + Fg(style.Accent, t.Relation) + " " +
		Fg(at(0.8), "─"+head("▶")) + " " + Fg(style.Fg, t.Object)
	return ansi.Truncate(line, max(w, 0), "…")
}

// tintAt colours a diagram along its length. Under mono a tint is dropped.
func tintAt(tint color.Color) func(float64) color.Color {
	if tint == nil || mono() {
		return GradAt
	}
	return func(float64) color.Color { return tint }
}

// head is the arrow head, plain when glyphs are off.
func head(glyph string) string {
	if icons.Current() == icons.ModeOff {
		return ">"
	}
	return glyph
}

// cardText is what one end's card says: its type, its id and, for a userset,
// which of its members are meant.
func cardText(ref string) []string {
	typ, id, _ := strings.Cut(ref, ":")
	id, rel, _ := strings.Cut(id, "#")
	if rel != "" {
		return []string{typ, id, "every " + rel}
	}
	return []string{typ, id}
}

func textWidth(rows []string) int {
	n := 0
	for _, r := range rows {
		n = max(n, lipgloss.Width(r))
	}
	return n
}

// card boxes text in inner cells a row, cutting what is longer.
func card(text []string, border color.Color, inner int) []string {
	out := []string{Fg(border, "╭"+strings.Repeat("─", inner+2)+"╮")}
	for i, s := range text {
		s = ansi.Truncate(s, inner, "…")
		s += strings.Repeat(" ", max(inner-lipgloss.Width(s), 0))
		switch i {
		case 0:
			s = Fg(border, s)
		case 1:
			s = Bold(style.Fg, s)
		default:
			s = Fg(style.Muted, s)
		}
		out = append(out, Fg(border, "│")+" "+s+" "+Fg(border, "│"))
	}
	return append(out, Fg(border, "╰"+strings.Repeat("─", inner+2)+"╯"))
}
