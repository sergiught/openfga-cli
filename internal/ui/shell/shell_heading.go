package shell

import (
	"slices"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// DetailGutter is the space between a list and the detail beside it.
const DetailGutter = 2

// SetMain sets the main pane title and body.
func (s *Shell) SetMain(title, body string) { s.mainTitle, s.mainBody = title, body }

// SetMainSubtitle sets faint text after the main title, dropped whole when it
// does not fit. The default, "", draws nothing.
func (s *Shell) SetMainSubtitle(sub string) { s.mainSub = sub }

// SetMainDetail names the detail in the main pane. Beside a list listW columns
// wide it heads a column of its own; with listW 0 it has the pane to itself and
// is named after the main title, "Tuples ▸ Selected tuple". With title "" the
// column stays empty; "" and 0 clear it.
func (s *Shell) SetMainDetail(title string, listW int) {
	s.detailTitle, s.detailListW = style.SanitizeTerminal(title), listW
	s.detailNotes = nil
}

// SetMainDetailNotes sets faint text at the far end of the detail's column,
// longest first: the first that fits beside its title shows. SetMainDetail,
// called before it, clears them.
func (s *Shell) SetMainDetailNotes(notes ...string) { s.detailNotes = notes }

// SetMainFilter sets what draws the main list's filter in at most w cells. While
// that is not empty it stands in for the subtitle.
func (s *Shell) SetMainFilter(view func(w int) string) { s.mainFilter = view }

// SetMainMetaOptional says the heading's counter only repeats what the sidebar
// and the footer show, so it gives way to the subtitle.
func (s *Shell) SetMainMetaOptional(on bool) { s.metaOptional = on }

// SetMainHints names the action keys the heading shows, in place of the
// subtitle, when the footer has no room for one of them.
func (s *Shell) SetMainHints(keys ...string) { s.mainHints = keys }

// headRows is the height of the main pane's heading: a row of air, the title
// and its rule, or the title alone under tallHeight.
func (s *Shell) headRows() int {
	if s.height < tallHeight {
		return 1
	}
	return 3
}

// renderHeading draws the main pane's heading rows, w cells wide.
func (s *Shell) renderHeading(w int) []string {
	name := lipgloss.NewStyle().Bold(true).Foreground(style.Fg)
	detailRule := style.Subtle
	if s.focus == FocusPanel {
		name = name.Foreground(style.Primary)
		detailRule = style.Primary
	} else if style.Active.Name == "mono" {
		// No colour to show which region has focus: only the focused title
		// stays bold.
		name = name.Bold(false)
	}
	line := func(n int) string { return strings.Repeat("─", max(n, 0)) }

	title, listW := s.mainTitle, w
	detailW := w - s.detailListW - DetailGutter
	beside := s.detailListW > 0 && detailW > 0
	if beside {
		listW = s.detailListW
	} else if s.detailTitle != "" {
		title += icons.ASCII(" ▸ ") + s.detailTitle
	}
	head := s.titleRow(title, name, listW)
	rule := lipgloss.NewStyle().Foreground(style.Subtle).Render(line(listW))
	if beside && s.detailTitle != "" {
		gutter := strings.Repeat(" ", DetailGutter)
		head += strings.Repeat(" ", max(listW-lipgloss.Width(head), 0)) + gutter +
			s.detailRow(name, detailW)
		rule += gutter + lipgloss.NewStyle().Foreground(detailRule).Render(line(detailW))
	}
	if s.headRows() == 1 {
		return []string{head}
	}
	return []string{"", head, rule}
}

// detailRow is the detail's title and the note that fits at the far end.
func (s *Shell) detailRow(name lipgloss.Style, w int) string {
	row := name.Render(ansi.Truncate(s.detailTitle, w, "…"))
	for _, note := range s.detailNotes {
		note = icons.ASCII(style.SanitizeTerminal(note))
		if gap := w - lipgloss.Width(row) - lipgloss.Width(note); note != "" && gap >= 2 {
			return row + strings.Repeat(" ", gap) + style.Faint.Render(note)
		}
	}
	return row
}

// titleRow is a title and what stands beside it, in at most w cells: the
// list's filter, or the subtitle and the right-aligned counter.
func (s *Shell) titleRow(title string, name lipgloss.Style, w int) string {
	meta, metaW := s.mainMeta, lipgloss.Width(s.mainMeta)
	// row puts the counter at the far end when it fits whole.
	row := func(left string) string {
		if gap := w - lipgloss.Width(left) - metaW; meta != "" && gap >= 2 {
			return left + strings.Repeat(" ", gap) + style.Faint.Render(meta)
		}
		return left
	}
	if s.mainFilter != nil {
		if fw := lipgloss.Width(s.mainFilter(w)); fw > 0 {
			title = ansi.Truncate(title, max(w-2-min(fw, w/2), 1), "…")
			return row(name.Render(title) + "  " + s.mainFilter(max(w-2-lipgloss.Width(title), 1)))
		}
	}

	titleW := lipgloss.Width(title)
	keep := 0 // what the counter takes from the subtitle
	if meta != "" && !s.metaOptional {
		meta = ansi.Truncate(meta, max(w-min(titleW, w/2)-2, 1), "…")
		metaW = lipgloss.Width(meta)
		keep = metaW + 2
	}
	if titleW+keep > w {
		return row(name.Render(ansi.Truncate(title, max(w-keep, 1), "…")))
	}
	head := name.Render(title)
	for _, sub := range s.subtitles() {
		if titleW+2+lipgloss.Width(sub)+keep <= w {
			head += "  " + sub
			break
		}
	}
	return row(head)
}

// setHeadHints picks the actions the heading names, given that the footer shows
// the first n: those named by SetMainHints, all of them once one is missing. A
// dialog's own keys leave the heading behind it as it was.
func (s *Shell) setHeadHints(n int) {
	if s.dialogTitle != "" || s.dialogBody != "" {
		return
	}
	s.headHints = nil
	named := func(a Action) bool { return slices.Contains(s.mainHints, a.Key) }
	if slices.ContainsFunc(s.actions[n:], named) {
		for _, a := range s.actions {
			if named(a) {
				s.headHints = append(s.headHints, a)
			}
		}
	}
}

// subtitles are the texts to put after the title, best first: the action keys
// for the heading, as many as fit, or else the subtitle.
func (s *Shell) subtitles() []string {
	var hints, out []string
	for _, a := range s.headHints {
		hints = append(hints, lipgloss.NewStyle().Foreground(style.Muted).Render(icons.ASCII(a.Key))+
			" "+style.Faint.Render(icons.ASCII(a.Label)))
	}
	for n := len(hints); n > 0; n-- {
		out = append(out, strings.Join(hints[:n], style.Faint.Render(" · ")))
	}
	if len(out) == 0 && s.mainSub != "" {
		out = append(out, style.Faint.Render(s.mainSub))
	}
	return out
}
