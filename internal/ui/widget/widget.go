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
	Key   string // shown in the label by an underline, or after it

	Main     bool // the one the screen is for: filled
	Danger   bool // deletes something: red once it is the main one or focused
	Focused  bool
	Disabled bool // drawn faint, not pressable
	Joined   bool // half of a pair: a heading keeps or drops it with the one before
	Inert    bool // drawn as it is, but a press or the pointer does nothing to it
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
	case b.Main:
		fg, bg = style.OnAccent, style.Primary
	}
	base := lipgloss.NewStyle().Foreground(fg).Bold(b.Main || b.Focused)
	left, right := "  ", "  "
	if mono {
		left, right = "[ ", " ]"
		base = base.Reverse(b.Focused).Faint(b.Disabled)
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
	s := base.Render(left) + label(b.Label, b.Key, base, fg) + base.Render(right)
	if b.Disabled || b.Inert {
		return s
	}
	id := b.ID
	if id == "" {
		id = "key:" + b.Key
	}
	return hit.Mark(id, s)
}

// label underlines the key's letter in text, or puts the key after it.
func label(text, key string, base lipgloss.Style, fg color.Color) string {
	if at := keyLetter(text, key); at >= 0 {
		_, n := utf8.DecodeRuneInString(text[at:])
		return base.Render(text[:at]) + base.Underline(true).Render(text[at:at+n]) + base.Render(text[at+n:])
	}
	if key == "" {
		return base.Render(text)
	}
	return base.Render(text+" ") + base.Bold(false).Foreground(style.Blend(fg, style.Muted, 0.5)).Render(KeyName(key))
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

// ButtonRow puts buttons side by side, on as many rows of w cells as they need.
func ButtonRow(bs []Button, w int) string {
	var rows []string
	row, used := "", 0
	for _, b := range bs {
		v := b.View()
		n := lipgloss.Width(v)
		if used > 0 && used+1+n > w {
			rows = append(rows, row)
			row, used = "", 0
		}
		if used > 0 {
			row += " "
			used++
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
	bar, track := "▐", "│"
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

// Filler is a run of slashes in accent, fading out to the right.
func Filler(w int, accent color.Color) string {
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
	const steps = 12
	var b strings.Builder
	for i := range steps {
		from, to := w*i/steps, w*(i+1)/steps
		if from == to {
			continue
		}
		c := style.Blend(accent, style.BgBase, 0.35+0.6*float64(i)/steps)
		b.WriteString(lipgloss.NewStyle().Foreground(c).Render(strings.Repeat(slash, to-from)))
	}
	return b.String()
}
