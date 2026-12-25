package shell

import (
	"math"
	"slices"
	"strconv"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/logo"
)

const (
	SidebarWidth    = 26  // columns of the open sidebar
	RailWidth       = 8   // columns of the rail it closes to
	RailNarrow      = 4   // columns of the rail in a narrow window
	RailNarrowBelow = 76  // total width under which the rail is narrow
	OpenFrom        = 126 // total width from which the sidebar stands open
)

// SidebarMode is whether the sidebar is open.
type SidebarMode int

const (
	SidebarAuto   SidebarMode = iota // open from OpenFrom columns, else the rail
	SidebarOpen                      // open where there is room, else the rail
	SidebarClosed                    // the rail
	SidebarOver                      // open over the content of a narrow window
)

// SetSidebarMode sets whether the sidebar is open.
func (s *Shell) SetSidebarMode(m SidebarMode) { s.sidebar = m }

// SidebarShown is what the mode comes to at this width: SidebarOpen,
// SidebarClosed or SidebarOver.
func (s *Shell) SidebarShown() SidebarMode {
	switch {
	case s.sidebar == SidebarClosed:
		return SidebarClosed
	case s.width >= OpenFrom:
		return SidebarOpen
	case s.sidebar == SidebarOver:
		return SidebarOver
	}
	return SidebarClosed
}

// sideWidth is the columns taken from the main pane by the sidebar or rail. A
// shell with no nav items (the mappings start screen) has neither.
func (s *Shell) sideWidth() int {
	switch {
	case len(s.nav) == 0:
		return 0
	case s.SidebarShown() == SidebarOpen:
		return SidebarWidth
	case s.width < RailNarrowBelow:
		return RailNarrow
	}
	return RailWidth
}

func (s *Shell) sidebarOver() bool { return len(s.nav) > 0 && s.SidebarShown() == SidebarOver }

// sideColumn draws the open sidebar, or else the rail, in height rows. A short
// one gives up the mark, then the blank rows between groups, then the group
// headers; nav rows that still do not fit scroll with the marked one in view.
func (s *Shell) sideColumn(open bool, height int) string {
	w := SidebarWidth
	if !open {
		w = RailWidth
		if s.width < RailNarrowBelow {
			w = RailNarrow
		}
	}
	inner := w - 1 // the last column is the edge

	groups, blanks, prev := 0, 0, ""
	badgeW := 4 // fixed, so every badge ends in the same column on every screen
	for i, n := range s.nav {
		if n.Group != "" && n.Group != prev {
			groups++
			if i > 0 {
				blanks++
			}
		}
		prev = n.Group
		if n.Badge != "" {
			badgeW = max(badgeW, lipgloss.Width(n.Badge)+1)
		}
	}
	if w == RailNarrow {
		blanks = 0 // a gap stands for each header, which is air enough
	}
	// One more row is the toggle's.
	headers := groups > 0 && len(s.nav)+groups+1 <= height
	air := headers && len(s.nav)+groups+blanks+1 <= height
	mark := open && len(s.nav)+groups+blanks+logo.MarkHeight+3 <= height

	marked := s.markedRow()
	var rows []string
	at := 0 // the row of the marked item
	prev = ""
	for i, n := range s.nav {
		if headers && n.Group != "" && n.Group != prev {
			if air && w != RailNarrow && len(rows) > 0 {
				rows = append(rows, "")
			}
			head := ""
			if w != RailNarrow {
				head = " " + style.Faint.Render(ansi.Truncate(strings.ToUpper(n.Group), inner-1, ""))
			}
			rows = append(rows, head)
		}
		prev = n.Group
		var row string
		if open {
			row = s.renderNav(n, i == marked, inner-1, badgeW)
		} else {
			row = s.renderRail(n, i == marked, w)
		}
		if i == marked {
			at = len(rows)
			row = style.TintRows(row, inner, style.SelectionTint(s.focus == FocusSidebar))
		}
		rows = append(rows, hit.Mark("nav:"+strconv.Itoa(i), row+strings.Repeat(" ", max(inner-lipgloss.Width(row), 0))))
	}

	room := max(height-1, 0)
	if len(rows) > room {
		from := min(max(at-room/2, 0), len(rows)-room)
		rows = rows[from : from+room]
	}

	label := "»"
	if open {
		label = "« hide"
	}
	if icons.Current() == icons.ModeOff {
		label = strings.NewReplacer("»", ">>", "«", "<<").Replace(label)
	}
	tail := []string{hit.Mark("sidebar", " "+style.Faint.Render(label))}
	if mark {
		tail = slices.Concat(s.mark(inner), []string{""}, tail)
	}
	if len(rows)+len(tail) < height {
		tail = append(tail, "")
	}
	for len(rows)+len(tail) < height {
		rows = append(rows, "")
	}
	rows = append(rows, tail...)[:height]

	edge := " "
	if style.Active.Name == "mono" {
		// No surface to set the column apart.
		edge = "│"
		if icons.Current() == icons.ModeOff {
			edge = "|"
		}
		edge = style.Faint.Render(edge)
	}
	for i, row := range rows {
		rows[i] = row + strings.Repeat(" ", max(inner-lipgloss.Width(row), 0)) + edge
	}
	return style.TintRows(strings.Join(rows, "\n"), w, style.BgPanel)
}

// markOf is all the drawn logo depends on.
type markOf struct {
	theme    theme.Theme
	glyphs   icons.Mode
	progress float64
	width    int
}

// mark is the logo centred in w columns. It is the dearest part of the sidebar
// and seldom changes, so it is kept from one frame to the next.
func (s *Shell) mark(w int) []string {
	of := markOf{style.Active, icons.Current(), s.logoP, w}
	if s.markRows == nil || s.markOf != of {
		s.markOf, s.markRows = of, logo.Mark(s.logoP)
		for i, row := range s.markRows {
			s.markRows[i] = lipgloss.PlaceHorizontal(w, lipgloss.Center, row)
		}
	}
	return s.markRows
}

// SetLogoProgress sets the mark's entrance progress; 1 (the default) is the
// finished, static mark.
func (s *Shell) SetLogoProgress(p float64) { s.logoP = p }

// markedRow is the nav row carrying the bar: the gliding row when a glide is
// set, else the active item (-1 when none).
func (s *Shell) markedRow() int {
	if s.navGlide >= 0 && len(s.nav) > 0 {
		return min(int(math.Round(s.navGlide)), len(s.nav)-1)
	}
	for i, n := range s.nav {
		if n.Active {
			return i
		}
	}
	return -1
}

// navStyle is a nav row's bar and text style: muted, or for the marked row cyan
// behind a cyan bar (dim bar while the panel owns focus).
func (s *Shell) navStyle(active bool) (string, lipgloss.Style) {
	if !active {
		return " ", lipgloss.NewStyle().Foreground(style.Muted)
	}
	barC := style.Primary
	if s.focus != FocusSidebar {
		barC = style.Subtle
	}
	st := lipgloss.NewStyle().Foreground(style.Primary).Bold(s.focus == FocusSidebar)
	if style.Active.Name == "mono" {
		st = st.Underline(true) // no colour to show the active item; bold stays for focus
	}
	return lipgloss.NewStyle().Foreground(barC).Render("▎"), st
}

// renderNav renders one row of the open sidebar, exactly width cells wide.
func (s *Shell) renderNav(n NavItem, active bool, width, badgeW int) string {
	label := strings.TrimSpace(n.Icon + " " + n.Label)
	rowW := max(width, 0)
	bar, st := s.navStyle(active)
	// The accelerator number sits left of the icon, faint; the count stays
	// right-aligned in a different (muted) style so the two never blur together.
	key := " "
	if n.Key != "" {
		key = ansi.Truncate(n.Key, 1, "")
	}
	keyCell := style.Faint.Render(key) + " "
	labelW := max(rowW-badgeW-1-lipgloss.Width(keyCell), 0)
	text := ansi.Truncate(label, labelW, "…")
	text += strings.Repeat(" ", max(labelW-lipgloss.Width(text), 0))
	out := bar + keyCell + st.Render(text)
	badge := ansi.Truncate(n.Badge, badgeW-1, "")
	out += strings.Repeat(" ", badgeW-lipgloss.Width(badge)) + lipgloss.NewStyle().Foreground(style.Muted).Render(badge)
	return out
}

// renderRail renders one row of a rail w cells wide: the icon and the digit, or
// in a narrow one the icon alone. The digit, or the label's first letter, stands
// in for a missing icon.
func (s *Shell) renderRail(n NavItem, active bool, w int) string {
	bar, st := s.navStyle(active)
	icon, key := n.Icon, n.Key
	if icon == "" {
		icon, key = key, ""
	}
	if icon == "" {
		icon = ansi.Truncate(n.Label, 1, "")
	}
	if w == RailNarrow {
		return bar + st.Render(icon)
	}
	row := bar + " " + st.Render(icon)
	if key != "" {
		row += " " + style.Faint.Render(key)
	}
	return row
}
