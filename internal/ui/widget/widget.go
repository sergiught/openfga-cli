// Package widget draws the small things the screens share: buttons, the
// scrollbar and the header's filler.
package widget

import (
	"image/color"
	"strings"
	"unicode"
	"unicode/utf8"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// Button is an action drawn as something to press.
type Button struct {
	ID    string // its region; "key:"+Key when empty
	Label string
	Key   string // underlined where it is a letter of the label

	Main     bool // the one the screen is for: filled
	Danger   bool // deletes something: red once it is the main one or focused
	Focused  bool
	Disabled bool // drawn faint, not pressable
	On       bool // what it switches is on: filled, as the Tab shown is
}

// View draws the button and marks it. Its width is the same in every state.
func (b Button) View() string {
	mono := style.Active.Name == "mono"
	fg, bg := style.Fg, style.BgHighlight
	switch {
	case b.Disabled:
		fg, bg = style.Faintc, style.BgRaised
	case b.Danger && (b.Main || b.Focused):
		fg, bg = style.OnAccent, style.Red
	case b.Main || b.On:
		fg, bg = style.OnAccent, style.Primary
	}
	base := lipgloss.NewStyle().Foreground(fg).Bold(b.Main || b.Focused || b.On)
	left, right := "  ", "  "
	if mono {
		left, right = "[ ", " ]"
		base = base.Reverse(b.Focused || b.On).Faint(b.Disabled)
	} else {
		base = base.Background(bg)
	}
	if b.Focused {
		caret := style.IconCaret
		if icons.Current() == icons.ModeOff {
			caret = ">"
		}
		left = caret + " "
	}
	s := base.Render(left) + label(b.Label, b.Key, base) + base.Render(right)
	if b.Disabled {
		return s
	}
	id := b.ID
	if id == "" {
		id = "key:" + b.Key
	}
	return hit.Mark(id, s)
}

// label underlines the key's letter in text. A key that is no letter of it is
// left to the status row.
func label(text, key string, base lipgloss.Style) string {
	if at := keyLetter(text, key); at >= 0 {
		_, n := utf8.DecodeRuneInString(text[at:])
		return base.Render(text[:at]) + base.Underline(true).Render(text[at:at+n]) + base.Render(text[at+n:])
	}
	return base.Render(text)
}

// keyLetter is where a one-letter key stands in text, at the start of a word if
// it can. A capital key is never found: an underlined letter reads as the plain one.
func keyLetter(text, key string) int {
	r, n := utf8.DecodeRuneInString(key)
	if n == 0 || n != len(key) || !unicode.IsLower(r) {
		return -1
	}
	found, start := -1, true
	for i, c := range text {
		if unicode.ToLower(c) == r {
			if start {
				return i
			}
			if found < 0 {
				found = i
			}
		}
		start = c == ' '
	}
	return found
}

// KeyName is how a key is written on screen.
func KeyName(key string) string {
	switch key {
	case "enter":
		key = "↵"
	case "up":
		key = "↑"
	case "down":
		key = "↓"
	}
	return icons.ASCII(key)
}

// Tab is one name of a strip of tabs, which touch: the one shown is filled with
// the accent, the others stand on a quiet ground.
func Tab(name string, on bool) string {
	if on {
		return style.Badge(" "+name+" ", style.Primary)
	}
	return lipgloss.NewStyle().Foreground(style.Muted).Background(style.BgRaised).Padding(0, 2).Render(name)
}

// TightTab is a Tab with one cell either side of its name, for a strip that
// would not fit otherwise.
func TightTab(name string, on bool) string {
	if on {
		return style.Badge(name, style.Primary)
	}
	return lipgloss.NewStyle().Foreground(style.Muted).Background(style.BgRaised).Padding(0, 1).Render(name)
}

// ButtonRow puts buttons side by side, gap cells apart, on as many rows of w
// cells as they need.
func ButtonRow(bs []Button, w, gap int) string {
	var rows []string
	row, used := "", 0
	for _, b := range bs {
		v := b.View()
		n := lipgloss.Width(v)
		if used > 0 && used+gap+n > w {
			rows = append(rows, row)
			row, used = "", 0
		}
		if used > 0 {
			row += strings.Repeat(" ", gap)
			used += gap
		}
		row += v
		used += n
	}
	if used > 0 {
		rows = append(rows, row)
	}
	return strings.Join(rows, "\n")
}

// Scrollbar is one column showing which of total rows are in view, "" when they
// all fit.
func Scrollbar(height, total, offset int) string {
	if height <= 0 || total <= height {
		return ""
	}
	thumb := max(1, height*height/total)
	top := 0
	if last := total - height; last > 0 {
		top = (min(max(offset, 0), last)*(height-thumb) + last/2) / last
	}
	bar, track := "┃", "│"
	if icons.Current() == icons.ModeOff {
		bar, track = "#", "|"
	}
	bar = lipgloss.NewStyle().Foreground(style.Muted).Render(bar)
	track = lipgloss.NewStyle().Foreground(style.Subtle).Render(track)
	rows := make([]string, height)
	for i := range rows {
		rows[i] = track
		if i >= top && i < top+thumb {
			rows[i] = bar
		}
	}
	return strings.Join(rows, "\n")
}

// ScrollAt is the offset a press on row y of a scrollbar asks for: the top row
// is the start, the bottom row the end.
func ScrollAt(y, height, total int) int {
	last := total - height
	if last <= 0 || height <= 1 {
		return 0
	}
	y = min(max(y, 0), height-1)
	return (y*last + (height-1)/2) / (height - 1)
}

// Filler is a run of slashes on a panel, fading from one colour to another and
// into the panel as it goes.
func Filler(w int, from, to color.Color) string {
	if w <= 0 {
		return ""
	}
	slash := "╱"
	if icons.Current() == icons.ModeOff {
		slash = "/"
	}
	if style.Active.Name == "mono" {
		return strings.Repeat(slash, w)
	}
	const steps = 24
	var b strings.Builder
	for i := range steps {
		start, end := w*i/steps, w*(i+1)/steps
		if start == end {
			continue
		}
		at := float64(i) / (steps - 1)
		c := style.Blend(style.Blend(from, to, at), style.BgPanel, 0.45+0.4*at)
		b.WriteString(lipgloss.NewStyle().Foreground(c).Render(strings.Repeat(slash, end-start)))
	}
	return b.String()
}

// BrandFiller is Filler in the theme's gradient.
func BrandFiller(w int) string {
	from, to, _ := style.GradientEnds()
	return Filler(w, from, to)
}
