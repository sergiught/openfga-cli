package picker

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// menuChoices is how many choices a menu shows, room allowing, before it keeps
// to half the window.
const menuChoices = 8

// Menu is the inside of a command menu: a title row, p's rows in v's window and
// the lines of note under them. It takes half lines, more if that holds too few
// choices, and never more than room.
func Menu(v *View, p *Picker, title, note string, width, half, room int) string {
	p.menu = true
	var notes []string
	if note != "" && room > 1 {
		for _, l := range strings.Split(note, "\n") {
			notes = append(notes, lipgloss.NewStyle().Foreground(style.Faintc).Render(Clamp(l, width)))
		}
		notes = notes[:min(len(notes), room-1)]
	}
	need := len(notes) + choiceLines(p, width)
	var head []string
	if room >= 6 {
		head = []string{lipgloss.NewStyle().Bold(true).Foreground(style.Primary).Render(title) + " " +
			widget.Filler(width-lipgloss.Width(title)-1, style.Primary)}
		// The empty row under it goes before a choice does.
		if need+2 <= room {
			head = append(head, "")
		}
	}
	height := min(max(half, need+len(head)), room)
	var rows []string
	if p.Len() > 0 {
		rows = strings.Split(v.Draw(p, width, max(height-len(head)-len(notes), 1)), "\n")
	}
	return strings.Join(append(append(head, rows...), notes...), "\n")
}

// choiceLines is how many lines of p's rows hold the first menuChoices of them,
// with the mark that says there are more.
func choiceLines(p *Picker, width int) int {
	_, items := p.lines(width)
	seen := 0
	for at, i := range items {
		if i < 0 {
			continue
		}
		if seen++; seen == menuChoices {
			if at+1 < len(items) {
				return at + 2
			}
			break
		}
	}
	return len(items)
}

// menuRow is a choice of a menu: its name, cut before its key is, and the key
// at the right edge. The highlighted one is filled like a list's selected row.
func menuRow(it Item, selected bool, width int) string {
	key, keyW := "", 0
	if it.Key != "" {
		keyW = lipgloss.Width(it.Key) + 2
		key = lipgloss.NewStyle().Foreground(style.Faintc).Render(it.Key)
	}
	room := max(width-2-keyW, 1)
	name := ansi.Truncate(it.Title, room, "…")
	mark, look := "  ", lipgloss.NewStyle().Foreground(style.Fg)
	if selected {
		mark = lipgloss.NewStyle().Foreground(style.Primary).Render("▌ ")
		look = look.Bold(true).Foreground(style.Primary)
	}
	line := mark + look.Render(name)
	if key != "" {
		line += strings.Repeat(" ", max(room-lipgloss.Width(name), 0)+1) + key + " "
	}
	if !selected {
		return line
	}
	return style.TintRows(line, width, style.SelectionTint(true))
}
