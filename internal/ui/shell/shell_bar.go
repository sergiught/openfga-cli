package shell

import (
	"slices"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// CommandBar opens the palette. It is the start of the status row, and all of
// that row while it is typed into.
type CommandBar struct {
	Prompt, Input, Key string
	Typing             bool // Input (an input's view) is drawn, not Prompt
	Dim                bool // drawn faint and without its key, not pressable
}

// SetCommandBar sets the command bar.
func (s *Shell) SetCommandBar(c CommandBar) { s.bar = c }

// barChrome is what the bar takes of its row beside the typed text: the edge and
// the prompt before it, the cursor and a margin after it. barKeys is what is
// left at the row's end for the key that closes the menu.
const barChrome, barKeys = 8, 12

// InputWidth is the columns the command bar has for what is typed into it: no
// more than the menu over it is wide, which leaves the rest to the menu's keys.
func (s *Shell) InputWidth() int {
	return max(min(s.width-barChrome-barKeys, menuWidest), 1)
}

// StatusWidth is the columns the command bar leaves the status row.
func (s *Shell) StatusWidth() int {
	if s.bar.Typing || s.bar.Key == "" {
		return s.width
	}
	return max(s.width-lipgloss.Width(s.renderCorner()), 0)
}

// barDim is whether the bar does nothing: it was asked to, or a dialog is open.
func (s *Shell) barDim() bool {
	return s.bar.Dim || s.dialogTitle != "" || s.dialogBody != ""
}

// renderBar is the command bar while it is typed into: the whole row, with a
// short message or else the menu's keys at its far end.
func (s *Shell) renderBar() string {
	accent := lipgloss.NewStyle().Foreground(style.Primary)
	line := accent.Render(icons.Bar()) + "  " + accent.Bold(true).Render(icons.ASCII("›")) + " " + s.bar.Input
	end := s.message
	if end == "" {
		actions, tail := s.footKeys()
		keys := slices.Concat(hintsOf(actions), tail)
		for len(keys) > 1 && lipgloss.Width(s.joinHints(keys, 3))+3 > s.width-barChrome-s.InputWidth() {
			keys = keys[1:]
		}
		end = s.joinHints(keys, 3)
	}
	end = " " + end + "  "
	line = ansi.Truncate(line, max(s.width-lipgloss.Width(end), 0), "")
	line += strings.Repeat(" ", max(s.width-lipgloss.Width(line)-lipgloss.Width(end), 0))
	return style.TintRows(ansi.Truncate(hit.Mark("bar", line)+end, s.width, ""), s.width, style.BgRaised)
}

// renderCorner is the command bar at rest. In a window with room for the open
// sidebar it is as wide as that, in the same columns; in a smaller one it is
// the key alone, and nothing while the key does nothing.
func (s *Shell) renderCorner() string {
	dim := s.barDim()
	if dim && s.width < OpenFrom {
		return ""
	}
	accent, words := lipgloss.NewStyle().Foreground(style.Primary), lipgloss.NewStyle().Foreground(style.Muted)
	key := icons.ASCII(s.bar.Key)
	if dim {
		accent, words = style.Faint, style.Faint
		key = strings.Repeat(" ", lipgloss.Width(key))
	}
	text := " " + accent.Render(icons.ASCII("›")) + " "
	if s.width >= OpenFrom {
		text = " " + text + " " + words.Render(icons.ASCII(s.bar.Prompt))
		text += strings.Repeat(" ", max(SidebarWidth-2-lipgloss.Width(text)-lipgloss.Width(key), 1))
	}
	text += accent.Render(key) + " "
	text = style.TintRows(text, lipgloss.Width(text), style.BgRaised)
	if dim {
		return text
	}
	return hit.Mark("bar", text)
}
