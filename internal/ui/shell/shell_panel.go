package shell

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// Panel is what stands beside the list, or over it in a narrow window: a
// heading, and under it Body, Buttons and After, which scroll together. Body and
// After are wrapped by the caller to PanelSize; wider lines are cut.
type Panel struct {
	Title, Body string
	Buttons     []widget.Button
	After       string
	Closable    bool // the heading has a ×
	Focused     bool // it has the keys
	Scroll      int  // rows of content scrolled off the top
}

// SetPanel sets the side panel, nil for none.
func (s *Shell) SetPanel(p *Panel) { s.panel = p }

const (
	sideBySideFrom = 100 // content columns from which list and panel share the row
	panelNarrowest = 40
	panelWidest    = 56
	panelMargin    = 2 // columns either side of the panel's content
)

// contentWidth is the columns beside the sidebar or rail.
func (s *Shell) contentWidth() int { return max(s.width-s.sideWidth(), 1) }

// SideBySide reports whether a panel stands beside the list; otherwise it
// covers it.
func (s *Shell) SideBySide() bool { return s.contentWidth() >= sideBySideFrom }

// panelWidth is a third of the content, or all of it over the list.
func (s *Shell) panelWidth() int {
	if !s.SideBySide() {
		return s.contentWidth()
	}
	return min(max(s.contentWidth()/3, panelNarrowest), panelWidest)
}

// ListSize is the room the list has: MainSize, less the panel beside it.
func (s *Shell) ListSize() (int, int) {
	w, h := s.MainSize()
	if s.panel != nil && s.SideBySide() {
		w = s.contentWidth() - s.panelWidth() - 2 // the margin and the gap
	}
	return w, h
}

// panelChrome is the rows around a panel's content: above its heading, under its
// heading, and below the panel.
func (s *Shell) panelChrome() (above, under, below int) {
	if s.height >= tallHeight {
		above, below = 1, 1
	}
	if s.height >= shortHeight {
		under = 1
	}
	return above, under, below
}

// PanelSize is the room for a panel's content.
func (s *Shell) PanelSize() (int, int) {
	_, rows := s.MainSize()
	above, under, below := s.panelChrome()
	return max(s.panelWidth()-2*panelMargin, 1), max(rows-above-1-under-below, 1)
}

// PanelMaxScroll is the furthest p.Scroll can usefully go, 0 when p fits.
func (s *Shell) PanelMaxScroll(p *Panel) int {
	if p == nil {
		return 0
	}
	w, h := s.PanelSize()
	return max(len(panelContent(p, w))-h, 0)
}

// panelContent is what scrolls in p, row by row, a blank between its parts.
func panelContent(p *Panel, w int) []string {
	var parts []string
	for _, part := range []string{p.Body, widget.ButtonRow(p.Buttons, w), p.After} {
		if part = strings.TrimRight(part, "\n"); part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return strings.Split(strings.Join(parts, "\n\n"), "\n")
}

// renderPanel is the panel in exactly rows rows, each panelWidth cells.
func (s *Shell) renderPanel(rows int) []string {
	p, pw := s.panel, s.panelWidth()
	w, h := s.PanelSize()
	above, under, below := s.panelChrome()

	content := panelContent(p, w)
	offset := min(max(p.Scroll, 0), max(len(content)-h, 0))
	var bar []string
	if v := widget.Scrollbar(h, len(content), offset); v != "" {
		bar = strings.Split(v, "\n")
	}

	// Without a background to raise it, a line parts it from the list.
	edge := " "
	if style.Active.Name == "mono" && s.SideBySide() {
		edge = style.Faint.Render("│")
		if icons.Current() == icons.ModeOff {
			edge = style.Faint.Render("|")
		}
	}
	row := func(mark, text, end string) string {
		return edge + mark + padLine(text, w) + " " + end
	}

	var out []string
	for range above {
		out = append(out, row(" ", "", " "))
	}
	out = append(out, row(s.panelMark(), s.panelHeading(w), " "))
	for range under {
		out = append(out, row(" ", "", " "))
	}
	for i := range h {
		text, end := "", " "
		if offset+i < len(content) {
			text = content[offset+i]
		}
		if bar != nil {
			end = hit.Area("scrollbar:panel", bar[i])
		}
		out = append(out, row(" ", text, end))
	}
	out = out[:min(len(out), max(rows-below, 0))]

	block := strings.Join(out, "\n")
	if s.entranceGhost {
		block = ghost(block)
	}
	out = strings.Split(hit.Area("panel", style.TintRows(block, pw, style.BgPanel)), "\n")
	for len(out) < rows {
		out = append(out, strings.Repeat(" ", pw))
	}
	return out[:rows]
}

// panelMark is the bar beside the heading of a focused panel, so that focus is
// not told by colour alone.
func (s *Shell) panelMark() string {
	if !s.panel.Focused {
		return " "
	}
	bar := "▌"
	if icons.Current() == icons.ModeOff {
		bar = "|"
	}
	return lipgloss.NewStyle().Foreground(style.Primary).Render(bar)
}

// panelHeading is the title, a filler and the ×, in w cells.
func (s *Shell) panelHeading(w int) string {
	name := lipgloss.NewStyle().Bold(true).Foreground(style.Fg)
	if s.panel.Focused {
		name = name.Foreground(style.Primary)
	}
	closer, closeW := "", 0
	if s.panel.Closable {
		x := "×"
		if icons.Current() == icons.ModeOff {
			x = "x"
		}
		closer = hit.Mark("do:close-panel", " "+lipgloss.NewStyle().Foreground(style.Muted).Render(x))
		closeW = 2
	}
	title := name.Render(ansi.Truncate(style.SanitizeTerminal(s.panel.Title), max(w-closeW, 1), "…"))
	gap := max(w-lipgloss.Width(title)-closeW, 0)
	fill := strings.Repeat(" ", gap)
	if gap > 1 {
		fill = " " + widget.Filler(gap-1)
	}
	return title + fill + closer
}
