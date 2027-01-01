// Package picker is a small vertical single-select list with per-row
// descriptions. It is the chooser `ofga init` and the `ofga mappings` workspace
// use for short, fixed sets of options, where bubbles' filterable list would be
// more machinery than the choice deserves.
package picker

import (
	"slices"
	"strconv"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// Item is one row: a title, an optional description line, and the value the
// caller switches on once it is selected. Neighbours with the same Group stand
// under one heading of that name.
type Item struct {
	Title string
	Desc  string
	Value string
	Group string
	Key   string // stands at the right edge of a menu's row
}

// Picker holds the rows and the cursor.
type Picker struct {
	// Note is a faint line under the rows, such as why there are none.
	Note string
	// Find is the words a menu's rows were searched for, in lower case.
	Find []string
	// Columns puts each description beside its title, in a column of its own,
	// where the view is wide enough.
	Columns bool
	// Tint fills the selected row's lines, as a table's selected row is.
	Tint bool

	items  []Item
	cursor int

	name    string // of its regions; none without it
	drawn   []int  // the item of each row region in the last view
	top     int    // first line of the last window
	last    int    // the lowest top that window allowed
	total   int    // lines that window is cut from
	held    bool   // the window stays at top instead of following the cursor
	wheeled bool   // and may leave the cursor out of it
	menu    bool   // rows are drawn as a command menu's
}

// SetName makes every row of the view a region, "row:<name>:<n>".
func (p *Picker) SetName(name string) { p.name = name }

// Press highlights the row h landed on, and reports whether it was one.
func (p *Picker) Press(h hit.Hit) bool {
	s, ok := strings.CutPrefix(h.ID, "row:"+p.name+":")
	n, err := strconv.Atoi(s)
	if !ok || err != nil || n < 0 || n >= len(p.drawn) {
		return false
	}
	p.cursor, p.held, p.wheeled = p.drawn[n], true, false
	return true
}

// Wheel moves the window of ViewRows by rows, leaving the selection.
func (p *Picker) Wheel(rows int) {
	p.top, p.held, p.wheeled = max(0, min(p.top+rows, p.last)), true, true
}

// Scroll is the first line of the last window of ViewRows and how many lines it
// is cut from: what a scrollbar draws.
func (p *Picker) Scroll() (top, total int) { return p.top, p.total }

// New builds a picker over items, with the first row selected.
func New(items []Item) *Picker { return &Picker{items: items} }

// Move advances the cursor by d rows, wrapping at both ends.
func (p *Picker) Move(d int) {
	if len(p.items) == 0 {
		return
	}
	p.cursor, p.held = (p.cursor+d+len(p.items))%len(p.items), false
}

// pageRows is how many rows a page key moves.
const pageRows = 10

// Page moves the cursor by d pages, stopping at the ends.
func (p *Picker) Page(d int) { p.SetCursor(p.cursor + d*pageRows) }

// Key moves the cursor for a key that moves along a list, and reports whether it
// was one.
func (p *Picker) Key(key string) bool {
	switch key {
	case "up", "k":
		p.Move(-1)
	case "down", "j":
		p.Move(1)
	case "pgup":
		p.Page(-1)
	case "pgdown":
		p.Page(1)
	case "home", "g":
		p.SetCursor(0)
	case "end", "G":
		p.SetCursor(len(p.items) - 1)
	default:
		return false
	}
	return true
}

// Selected returns the highlighted item, or the zero Item when there are none.
func (p *Picker) Selected() Item {
	if p.cursor < 0 || p.cursor >= len(p.items) {
		return Item{}
	}
	return p.items[p.cursor]
}

// SetCursor highlights row i, clamped into range. Used to pre-select the row
// matching a value carried in from a flag or an existing document.
func (p *Picker) SetCursor(i int) {
	p.held = false
	switch {
	case len(p.items) == 0:
		p.cursor = 0
	case i < 0:
		p.cursor = 0
	case i >= len(p.items):
		p.cursor = len(p.items) - 1
	default:
		p.cursor = i
	}
}

// Cursor returns the highlighted row index.
func (p *Picker) Cursor() int { return p.cursor }

// Len returns the number of rows.
func (p *Picker) Len() int { return len(p.items) }

// View renders the rows stacked, the selected one marked and bolded.
func (p *Picker) View(width int) string { return p.ViewRows(width, 0) }

// ViewRows renders the rows in at most rows lines (0 means no limit). When
// they do not all fit it windows them around the selected row, or where Wheel
// or Press left the window.
func (p *Picker) ViewRows(width, rows int) string {
	lines, items := p.lines(width, nil)
	p.last, p.total = 0, len(lines)
	// All of it shows, so there is no window to keep: a smaller one that comes
	// later follows the cursor.
	if rows <= 0 || len(lines) <= rows {
		p.top, p.held = 0, false
	}
	if rows > 0 && len(lines) > rows {
		cursorAt, cursorLen := 0, 0
		for at, i := range items {
			if i == p.cursor {
				if cursorLen == 0 {
					cursorAt = at
				}
				cursorLen++
			}
		}
		p.last = len(lines) - rows
		start := cursorAt - (rows-max(cursorLen, 1))/2
		// A window that shrank after a press may have lost the row.
		if at := min(p.top, p.last); p.held && (p.wheeled || at < cursorAt+cursorLen && cursorAt < at+rows) {
			start = at
		}
		p.top = max(min(start, p.last), 0)
		lines, items = lines[p.top:p.top+rows], items[p.top:p.top+rows]
	}
	p.mark(width, lines, items)
	return strings.Join(lines, "\n")
}

// Lines is every line of the view, and the row each one belongs to (-1 for a
// group heading): what a host that windows or clicks the picker needs.
func (p *Picker) Lines(width int) (lines []string, items []int) {
	lines, items = p.lines(width, nil)
	p.mark(width, lines, items)
	return lines, items
}

// mark makes the lines of each row one region over the full width.
func (p *Picker) mark(width int, lines []string, items []int) {
	if p.name == "" {
		return
	}
	p.drawn = p.drawn[:0]
	for at, i := range items {
		if i < 0 {
			continue
		}
		if len(p.drawn) == 0 || p.drawn[len(p.drawn)-1] != i {
			p.drawn = append(p.drawn, i)
		}
		if lines[at] == "" { // a menu's, out of its window
			continue
		}
		pad := strings.Repeat(" ", max(width-lipgloss.Width(lines[at]), 0))
		lines[at] = hit.Mark("row:"+p.name+":"+strconv.Itoa(len(p.drawn)-1), lines[at]+pad)
	}
}

// lines is what Lines says. A menu's can be a great many, so those not in rows,
// unless that is nil, are left empty.
func (p *Picker) lines(width int, rows []int) (lines []string, items []int) {
	names := p.nameColumn(width)
	for i, it := range p.items {
		if it.Group != "" && (i == 0 || p.items[i-1].Group != it.Group) {
			head := it.Group
			if p.menu {
				head = "  " + strings.ToUpper(head)
			}
			lines = append(lines, lipgloss.NewStyle().Foreground(style.Faintc).Render(Clamp(head, width)))
			items = append(items, -1)
		}
		if p.menu {
			line := ""
			if rows == nil || slices.Contains(rows, len(lines)) {
				line = menuRow(it, p.Find, i == p.cursor, width)
			}
			lines = append(lines, line)
			items = append(items, i)
			continue
		}
		if names > 0 {
			lines = append(lines, columnRow(it, names, i == p.cursor, width))
			items = append(items, i)
			continue
		}
		// A title wider than the row wraps under its own first word, not at
		// column 0 where it would read as a row of its own.
		title := []string{it.Title}
		if width > 2 {
			title = strings.Split(lipgloss.Wrap(it.Title, width-2, ""), "\n")
		}
		for j, t := range title {
			switch {
			case i == p.cursor && j == 0:
				lines = append(lines, lipgloss.NewStyle().Foreground(style.Primary).Render(icons.Bar()+" ")+
					lipgloss.NewStyle().Bold(true).Foreground(style.Fg).Render(t))
			case i == p.cursor:
				lines = append(lines, "  "+lipgloss.NewStyle().Bold(true).Foreground(style.Fg).Render(t))
			default:
				lines = append(lines, "  "+lipgloss.NewStyle().Foreground(style.Muted).Render(t))
			}
		}
		if it.Desc != "" {
			lines = append(lines, "    "+lipgloss.NewStyle().Foreground(style.Faintc).Render(Clamp(it.Desc, width-4)))
		}
		if p.Tint && i == p.cursor {
			for at := len(items); at < len(lines); at++ {
				lines[at] = style.ReadableRows(lines[at], width, style.SelectionTint(true))
			}
		}
		for len(items) < len(lines) {
			items = append(items, i)
		}
	}
	if p.Note != "" {
		lines = append(lines, lipgloss.NewStyle().Foreground(style.Faintc).Render(Clamp(p.Note, width)))
		items = append(items, -1)
	}
	return lines, items
}

// columnGap is the blanks between the titles and the descriptions beside them,
// leastDesc the fewest cells a description is worth putting there for.
const columnGap, leastDesc = 3, 24

// nameColumn is the width of the titles' column, 0 where the descriptions go
// under them.
func (p *Picker) nameColumn(width int) int {
	if !p.Columns {
		return 0
	}
	w := 0
	for _, it := range p.items {
		w = max(w, lipgloss.Width(it.Title))
	}
	if width < 2+w+columnGap+leastDesc {
		return 0
	}
	return w
}

// columnRow is a row as a table has it: the bar and the tint of the selected
// one, the title, and the description beside it.
func columnRow(it Item, names int, selected bool, width int) string {
	title, desc := lipgloss.NewStyle().Foreground(style.Fg), lipgloss.NewStyle().Foreground(style.Muted)
	bar := " "
	if selected {
		title = title.Foreground(style.Primary).Bold(true)
		bar = lipgloss.NewStyle().Foreground(style.Primary).Render(icons.Bar())
	}
	row := bar + " " + title.Render(it.Title) + strings.Repeat(" ", names-lipgloss.Width(it.Title)+columnGap) +
		desc.Render(ansi.Truncate(it.Desc, width-2-names-columnGap, "…"))
	if selected {
		return style.ReadableRows(row, width, style.SelectionTint(true))
	}
	return row
}

// Clamp truncates s to w display cells, marking the cut with an ellipsis. A
// non-positive width leaves s alone.
func Clamp(s string, w int) string {
	if w < 1 {
		return s
	}
	return ansi.Truncate(s, w, "…")
}
