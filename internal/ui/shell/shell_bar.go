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

// renderBar is the command bar across the window: one row, with a row above and
// below it on a tall terminal.
func (s *Shell) renderBar() string {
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
	room := max(s.width-lipgloss.Width(left)-lipgloss.Width(key)-1, 0)
	body = ansi.Truncate(body, room, "…")
	line := left + body + strings.Repeat(" ", max(room-lipgloss.Width(body), 0)+1) + key
	if s.height >= tallHeight {
		line = edge + "\n" + line + "\n" + edge
	}
	return mark(style.TintRows(line, s.width, style.BgRaised))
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
