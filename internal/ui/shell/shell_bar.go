package shell

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// CommandBar is the line over the status row that opens the palette.
type CommandBar struct {
	Prompt, Input, Key string
	Typing             bool // Input (an input's view) is drawn, not Prompt
	Dim                bool // drawn faint, not pressable
}

// SetCommandBar sets the command bar.
func (s *Shell) SetCommandBar(c CommandBar) { s.bar = c }

// barBeside reports whether the command bar stands under the content, beside the
// sidebar. On a short terminal it shares the status row instead.
func (s *Shell) barBeside() bool { return s.height >= shortHeight }

// barSpan is the column the command bar starts on and its width, in line with
// the content over it. On a short terminal it has the status row while it is
// typed into.
func (s *Shell) barSpan() (x, w int) {
	if !s.barBeside() {
		return 0, s.width
	}
	w, _ = s.MainSize()
	return s.sideWidth() + s.startMargin(), w
}

// InputWidth is the columns the command bar has for what is typed into it.
func (s *Shell) InputWidth() int {
	_, w := s.barSpan()
	return max(w-barChrome, 1)
}

// barDim is whether the bar does nothing: it was asked to, or a dialog that it
// is not being typed into is open.
func (s *Shell) barDim() bool {
	return s.bar.Dim || !s.bar.Typing && (s.dialogTitle != "" || s.dialogBody != "")
}

// barFaint is whether the bar is drawn faint. Behind a dialog it recedes with
// the page instead, unless it shares the status row, which does not.
func (s *Shell) barFaint() bool {
	return s.bar.Dim || s.barDim() && s.height < shortHeight
}

// barStyles is the bar's accent colour and its mark, which a dim bar has not.
func (s *Shell) barStyles() (lipgloss.Style, func(string) string) {
	accent, mark := lipgloss.NewStyle().Foreground(style.Primary), func(v string) string { return v }
	if s.barFaint() {
		accent = style.Faint
	}
	if !s.barDim() {
		mark = func(v string) string { return hit.Mark("bar", v) }
	}
	return accent, mark
}

// barChrome is what the bar takes of its row beside the typed text: the edge and
// the prompt before it, the cursor and a margin after it.
const barChrome = 8

// renderBar is the command bar: one row, with a row above and below it on a tall
// terminal.
func (s *Shell) renderBar() string {
	_, w := s.barSpan()
	accent, mark := s.barStyles()
	edge := icons.Bar()
	edge = accent.Render(edge)
	left := edge + "  " + accent.Bold(true).Render(icons.ASCII("›")) + " "
	key := ""
	if s.bar.Key != "" {
		key = accent.Render(icons.ASCII(s.bar.Key)) + "  "
	}
	body := s.bar.Input
	if !s.bar.Typing {
		words := lipgloss.NewStyle().Foreground(style.Muted)
		if s.barFaint() {
			words = style.Faint
		}
		body = words.Render(icons.ASCII(s.bar.Prompt))
	}
	room := max(w-lipgloss.Width(left)-lipgloss.Width(key)-1, 0)
	body = ansi.Truncate(body, room, "…")
	line := left + body + strings.Repeat(" ", max(room-lipgloss.Width(body), 0)+1) + key
	if s.height >= tallHeight {
		line = edge + "\n" + line + "\n" + edge
	}
	return mark(style.TintRows(line, w, style.BgRaised))
}

// renderShortBar is what is left of the bar where it shares the status row.
func (s *Shell) renderShortBar() string {
	accent, mark := s.barStyles()
	text := " " + accent.Render(icons.ASCII("›"))
	if s.bar.Key != "" {
		text += " " + accent.Render(icons.ASCII(s.bar.Key))
	}
	text += " "
	return mark(style.TintRows(text, lipgloss.Width(text), style.BgRaised))
}
