package list

import (
	"image/color"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/list"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// Column is one column of a table.
type Column struct {
	Title  string
	Min    int         // the cells it asks for at least
	Weight int         // its share of what is left over
	Drop   int         // above 0, hidden when the pane is short, the lowest first
	Tint   color.Color // nil for a name: Fg, and Primary in bold when selected
	Lit    color.Color // instead of Tint on the selected row
	Bold   bool        // on the selected row
	Center bool
}

const (
	gutter    = 2 // the selection bar and the space after it
	columnGap = 2
	rowPad    = 2 // left after the last column, when no column pays for it
)

// placed is a column that fits the pane, with its width.
type placed struct{ col, w int }

// SetColumns makes the list a table with a header row, one line per item drawn
// from its Cells. nil goes back to title and description.
func (l *List) SetColumns(cols []Column) {
	l.cols = cols
	l.reshape()
}

// SetTwoLine draws a table's items as title over description, for a pane too
// narrow for its columns.
func (l *List) SetTwoLine(on bool) {
	if l.twoLine != on {
		l.twoLine = on
		l.reshape()
	}
}

func (l *List) table() bool { return len(l.cols) > 0 && !l.twoLine }

// reshape gives bubbles the new row height, and the height left under the
// header, so a page is what is on screen.
func (l *List) reshape() {
	l.Model.SetDelegate(l.md)
	l.SetSize(l.Model.Width(), l.height)
}

// fits is whether every column gets the cells it asks for.
func fits(cols []Column, width int) bool {
	need := columnGap * max(len(cols)-1, 0)
	for _, c := range cols {
		need += max(c.Min, 1)
	}
	return need <= width
}

// place fits the columns into width cells.
func place(cols []Column, width int) []placed {
	out := make([]placed, len(cols))
	for i, c := range cols {
		out[i] = placed{col: i, w: max(c.Min, 1)}
	}
	need := func() int {
		n := columnGap * max(len(out)-1, 0)
		for _, p := range out {
			n += p.w
		}
		return n
	}
	for need() > width {
		drop := -1
		for i, p := range out {
			if d := cols[p.col].Drop; d > 0 && (drop < 0 || d < cols[out[drop].col].Drop) {
				drop = i
			}
		}
		if drop < 0 {
			break
		}
		out = slices.Delete(out, drop, drop+1)
	}
	// Nothing left to drop: narrow the widest, and only then lose the last.
	for len(out) > 0 && need() > width {
		widest := 0
		for i, p := range out {
			if p.w > out[widest].w {
				widest = i
			}
		}
		if out[widest].w > 1 {
			out[widest].w--
		} else {
			out = out[:len(out)-1]
		}
	}
	weights := 0
	for _, p := range out {
		weights += cols[p.col].Weight
	}
	if spare := width - need(); weights > 0 && spare > 0 {
		left := spare
		for i := range out {
			share := spare * cols[out[i].col].Weight / weights
			out[i].w += share
			left -= share
		}
		for i := 0; left > 0; i = (i + 1) % len(out) {
			if cols[out[i].col].Weight > 0 {
				out[i].w++
				left--
			}
		}
	}
	return out
}

func (l *List) header() string {
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", gutter))
	for i, p := range l.layout {
		if i > 0 {
			b.WriteString(strings.Repeat(" ", columnGap))
		}
		c := l.cols[p.col]
		title := ansi.Truncate(c.Title, p.w, "…")
		b.WriteString(fit(style.TableHeader.Render(title), p.w, c.Center))
	}
	return b.String()
}

// tableRow draws one item as a line of cells.
func (l *List) tableRow(m list.Model, index int, it Item) string {
	selected := index == m.Index()
	filtering := m.FilterState() == list.Filtering
	// Nothing typed yet: every row is dimmed, as in the two-line form.
	dim := filtering && m.FilterValue() == ""

	var words []string
	searched := ""
	if m.FilterState() != list.Unfiltered {
		words = strings.Fields(strings.Map(unicode.ToLower, m.FilterValue()))
		searched = strings.Map(unicode.ToLower, it.FilterValue())
	}

	mono := style.Active.Name == "mono"
	bar := " "
	switch {
	case selected && !dim && (mono || !l.unfocused):
		accent := SelectedStyle(!l.unfocused).GetBorderLeftForeground()
		bar = lipgloss.NewStyle().Foreground(accent).Render(icons.Bar())
	case !selected && index == l.trailFrom && l.trail < 1:
		bar = lipgloss.NewStyle().Foreground(style.Blend(style.Secondary, style.BgBase, l.trail)).Render(icons.ASCII("▏"))
	}

	var b strings.Builder
	b.WriteString(bar + " ")
	for i, p := range l.layout {
		if i > 0 {
			b.WriteString(strings.Repeat(" ", columnGap))
		}
		c := l.cols[p.col]
		text := ""
		switch {
		case p.col < len(it.Cells):
			text = it.Cells[p.col]
		case p.col == 0:
			text = it.TitleText
		}
		base := lipgloss.NewStyle().Foreground(l.cellColor(c, selected, dim)).
			Bold(selected && !dim && !l.unfocused && (c.Bold || c.Tint == nil))
		// Only a cell the filter looked through shows what it found.
		marked := words
		if !strings.Contains(searched, strings.Map(unicode.ToLower, text)) {
			marked = nil
		}
		b.WriteString(fit(paintCell(text, marked, base), p.w, c.Center))
	}
	return b.String()
}

// cellColor is what a cell of column c is written in.
func (l *List) cellColor(c Column, selected, dim bool) color.Color {
	switch {
	case dim:
		return style.Muted
	case selected && c.Lit != nil:
		return c.Lit
	case c.Tint != nil:
		return c.Tint
	case selected && !l.unfocused:
		return style.Primary
	}
	return style.Fg
}

// paintCell styles a cell and underlines the filter's words in it. A cell that
// brought its own escape codes is not marked: the underline would split them.
func paintCell(text string, words []string, base lipgloss.Style) string {
	var marks []int
	if len(words) > 0 && !strings.ContainsRune(text, ansi.ESC) {
		lower := strings.Map(unicode.ToLower, text)
		for _, word := range words {
			if at := strings.Index(lower, word); at >= 0 {
				from := utf8.RuneCountInString(lower[:at])
				for p := range utf8.RuneCountInString(word) {
					marks = append(marks, from+p)
				}
			}
		}
	}
	if len(marks) == 0 {
		return base.Render(text)
	}
	return lipgloss.StyleRunes(text, marks, base.Underline(true).Foreground(style.Keyword), base)
}

// fit cuts or pads s to w cells. A single word is an identifier and loses its
// middle; a phrase loses its end.
func fit(s string, w int, center bool) string {
	n := lipgloss.Width(s)
	if n > w {
		if strings.ContainsRune(ansi.Strip(s), ' ') {
			s = ansi.Truncate(s, w, "…")
		} else {
			head := w / 2
			tail := w - 1 - head
			end := ""
			// A wide character astride the cut would overrun by one.
			for skip := n - tail; ; skip++ {
				if end = ansi.TruncateLeft(s, skip, ""); lipgloss.Width(end) <= tail {
					break
				}
			}
			s = ansi.Truncate(s, head, "") + "…" + end
		}
		n = lipgloss.Width(s)
	}
	pad := max(w-n, 0)
	left := 0
	if center {
		left = pad / 2
	}
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", pad-left)
}
