package picker

import (
	"strings"
	"unicode"
	"unicode/utf8"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// menuChoices is how many choices a menu shows, room allowing, before it keeps
// to half the window.
const menuChoices = 8

// menuPad is the blanks either side of a menu's rows. Its title stands one cell
// in, and the headings of its groups two.
const menuPad = 3

// Menu is the inside of a command menu: a title row, p's rows in v's window and
// the lines of note under them. It takes half lines, more if that holds too few
// choices, and never more than room.
func Menu(v *View, p *Picker, title, note string, width, half, room int) string {
	p.menu = true
	var notes []string
	if note != "" && room > 1 {
		for _, l := range strings.Split(note, "\n") {
			notes = append(notes, lipgloss.NewStyle().Foreground(style.Faintc).Render("  "+Clamp(l, width-4)))
		}
		notes = notes[:min(len(notes), room-1)]
	}
	need := len(notes) + choiceLines(p, width)
	var head []string
	if room >= 6 {
		head = []string{" " + style.Gradient(title) + " " + widget.BrandFiller(max(width-lipgloss.Width(title)-3, 0)) + " "}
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
	_, items := p.lines(width, []int{})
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
// near the right edge, the words searched for underlined. The highlighted one is
// a solid bar.
func menuRow(it Item, find []string, selected bool, width int) string {
	keyW := 0
	if it.Key != "" {
		keyW = lipgloss.Width(it.Key) + 1
	}
	room := max(width-2*menuPad-keyW, 1)
	name := ansi.Truncate(it.Title, room, "…")
	look := lipgloss.NewStyle().Foreground(style.Fg)
	mark := lipgloss.NewStyle().Foreground(style.Primary).Bold(true).Underline(true)
	key := lipgloss.NewStyle().Foreground(style.Faintc)
	pad := lipgloss.NewStyle()
	if selected {
		pad = pad.Foreground(style.OnAccent).Background(style.Primary)
		if style.Active.Name == "mono" {
			pad = lipgloss.NewStyle().Reverse(true)
		}
		name = ansi.Strip(name)
		look, key = pad.Bold(true), pad
		mark = look.Underline(true)
	}
	gap := max(width-2*menuPad-lipgloss.Width(name)-lipgloss.Width(it.Key), 0)
	return pad.Render(strings.Repeat(" ", menuPad)) + paintFound(name, find, look, mark) +
		pad.Render(strings.Repeat(" ", gap)) + key.Render(it.Key) + pad.Render(strings.Repeat(" ", menuPad))
}

// paintFound writes name in look, and the first place of each word of find in
// mark. A name with colours of its own keeps them.
func paintFound(name string, find []string, look, mark lipgloss.Style) string {
	if strings.ContainsRune(name, ansi.ESC) {
		return look.Render(name)
	}
	lower := []rune(strings.Map(unicode.ToLower, name))
	var at []int
	for _, w := range find {
		if before, _, ok := strings.Cut(string(lower), w); ok && w != "" {
			from := utf8.RuneCountInString(before)
			for i := range utf8.RuneCountInString(w) {
				at = append(at, from+i)
			}
		}
	}
	if len(at) == 0 {
		return look.Render(name)
	}
	return lipgloss.StyleRunes(name, at, mark, look)
}
