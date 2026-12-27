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
// heading, and under it Head, which stays, and Body, Buttons and After, which
// scroll together under it. Foot are buttons that stay at the bottom. Head, Body
// and After are wrapped by the caller to PanelSize; wider lines are cut.
type Panel struct {
	Title, Body string
	Head        string
	Buttons     []widget.Button
	After       string
	Foot        []widget.Button
	Closable    bool // the heading has a ×
	Focused     bool // it has the keys
	Scroll      int  // rows of content scrolled off the top
}

// SetPanel sets the side panel, nil for none.
func (s *Shell) SetPanel(p *Panel) { s.panel = p }

const (
	sideBySideFrom = 100 // content columns from which list and panel share the row
	panelNarrowest = 40
	roomyPanel     = 48 // panel columns from which its content stands in further
	panelMargin    = 2  // columns either side of the panel's heading
	roomyList      = 84 // columns beside the panel from which the gap is wider
)

// contentWidth is the columns beside the sidebar or rail.
func (s *Shell) contentWidth() int { return max(s.width-s.sideWidth(), 1) }

// SideBySide reports whether a panel stands beside the list; otherwise it
// covers it.
func (s *Shell) SideBySide() bool { return s.contentWidth() >= sideBySideFrom }

// panelWidth is two fifths of the content, or all of it over the list.
func (s *Shell) panelWidth() int {
	if !s.SideBySide() {
		return s.contentWidth()
	}
	return max(s.contentWidth()*2/5, panelNarrowest)
}

// panelInset is the columns either side of a panel's content, which stands in
// from its heading where there is room.
func (s *Shell) panelInset() int {
	if s.SideBySide() && s.panelWidth() >= roomyPanel {
		return 2 * panelMargin
	}
	return panelMargin
}

// ListSize is the room the list has: MainSize, less the panel beside it.
func (s *Shell) ListSize() (int, int) {
	w, h := s.MainSize()
	if s.panel != nil && s.SideBySide() {
		w = s.contentWidth() - s.startMargin() - s.panelWidth() - s.panelGap()
	}
	return w, h
}

// panelGap is the columns between the list and the panel beside it: wider where
// the list can spare them.
func (s *Shell) panelGap() int {
	if s.contentWidth()-s.panelWidth() >= roomyList {
		return 3
	}
	return 1
}

// panelChrome is the rows around a panel's content: over and under its heading,
// and below the panel.
func (s *Shell) panelChrome() (over, under, below int) {
	if s.height >= tallHeight {
		over, below = 1, 1
	}
	if s.height >= shortHeight {
		under = 1
	}
	return over, under, below
}

// PanelSize is the room for a panel's content.
func (s *Shell) PanelSize() (int, int) {
	_, rows := s.MainSize()
	over, under, below := s.panelChrome()
	return max(s.panelWidth()-2*s.panelInset(), 1), max(rows-over-1-under-below, 1)
}

// PanelMaxScroll is the furthest p.Scroll can usefully go, 0 when p fits.
func (s *Shell) PanelMaxScroll(p *Panel) int {
	if p == nil {
		return 0
	}
	w, _ := s.PanelSize()
	return max(len(panelContent(p, w))-s.PanelRows(p), 0)
}

// PanelRows is how many rows of p's content are in view at once.
func (s *Shell) PanelRows(p *Panel) int {
	_, h := s.PanelSize()
	return h - len(s.panelHead(p)) - len(s.panelFoot(p))
}

// panelFoot is the rows of p's Foot with the blank over them, and one under them
// where the window has a row to give. One row of content is left.
func (s *Shell) panelFoot(p *Panel) []string {
	if p == nil || len(p.Foot) == 0 {
		return nil
	}
	w, h := s.PanelSize()
	rows := append([]string{""}, strings.Split(widget.ButtonRow(p.Foot, w, 1), "\n")...)
	if s.height >= shortHeight {
		rows = append(rows, "")
	}
	return rows[:min(len(rows), h-len(s.panelHead(p))-1)]
}

// panelHead is the rows of p that stay, with a blank under them, cut so that one
// row of content is left.
func (s *Shell) panelHead(p *Panel) []string {
	if p == nil || p.Head == "" {
		return nil
	}
	_, h := s.PanelSize()
	rows := strings.Split(strings.TrimRight(p.Head, "\n")+"\n", "\n")
	return rows[:min(len(rows), h-1)]
}

// panelContent is what scrolls in p, row by row, a blank between its parts.
func panelContent(p *Panel, w int) []string {
	var parts []string
	for _, part := range []string{p.Body, widget.ButtonRow(p.Buttons, w, 1), p.After} {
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
	w, _ := s.PanelSize()
	over, under, below := s.panelChrome()

	content := panelContent(p, w)
	head, foot := s.panelHead(p), s.panelFoot(p)
	h := s.PanelRows(p)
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
	margin := strings.Repeat(" ", s.panelInset()-1)
	row := func(text, end string) string {
		return edge + margin + padLine(text, w) + margin + end
	}

	var out []string
	for range over {
		out = append(out, row("", " "))
	}
	out = append(out, edge+s.panelMark()+padLine(s.panelHeading(pw-2*panelMargin), pw-2*panelMargin)+"  ")
	for range under {
		out = append(out, row("", " "))
	}
	for _, line := range head {
		out = append(out, row(line, " "))
	}
	for i := range h {
		text, end := "", " "
		if offset+i < len(content) {
			text = content[offset+i]
		}
		if bar != nil {
			end = hit.Area("scrollbar:panel", bar[i])
		}
		out = append(out, row(text, end))
	}
	for _, line := range foot {
		out = append(out, row(line, " "))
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
	return lipgloss.NewStyle().Foreground(style.Primary).Render(icons.Bar())
}

// panelHeading is the title, a filler and the ×, in w cells.
func (s *Shell) panelHeading(w int) string {
	closer, closeW := "", 0
	if s.panel.Closable {
		x := "×"
		if icons.Current() == icons.ModeOff {
			x = "x"
		}
		closer = hit.Mark("do:close-panel", " "+lipgloss.NewStyle().Foreground(style.Muted).Render(x))
		closeW = 2
	}
	name := style.Gradient
	if style.Active.Name == "mono" {
		// As in the main heading, only the focused title is bold.
		st := lipgloss.NewStyle().Bold(s.panel.Focused).Foreground(style.Fg)
		name = func(title string) string { return st.Render(title) }
	}
	title := name(ansi.Truncate(style.SanitizeTerminal(s.panel.Title), max(w-closeW, 1), "…"))
	gap := max(w-lipgloss.Width(title)-closeW, 0)
	fill := strings.Repeat(" ", gap)
	if gap > 1 {
		fill = " " + widget.BrandFiller(gap-1)
	}
	return title + fill + closer
}
