package shell

import (
	"image/color"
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
	RailWidth       = 7   // columns of the rail it closes to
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
// one gives up the air between items, then the mark, then the versions, then the
// blank rows between groups, then the group headings; nav rows that still do not
// fit scroll with the marked one in view. The rail has a gap for a heading.
func (s *Shell) sideColumn(open bool, height int) string {
	w := SidebarWidth
	if !open {
		w = RailWidth
		if s.width < RailNarrowBelow {
			w = RailNarrow
		}
	}
	inner := w - 1 // the last column is not part of its surface

	starts := make([]bool, len(s.nav)) // the items that begin a group
	groups, prev := 0, ""
	for i, n := range s.nav {
		if n.Group != "" && n.Group != prev {
			starts[i] = true
			groups++
		}
		prev = n.Group
	}
	gaps := groups // between groups; the first one has none before it
	if len(starts) > 0 && starts[0] {
		gaps--
	}
	headings := 0
	if open {
		headings = groups
	}
	least := len(s.nav) + 1 // and the toggle
	roomy := func(rows int) bool { return least+rows <= height }
	named := roomy(headings)
	parted := named && roomy(headings+gaps)
	top := parted && roomy(headings+gaps+1) // a blank row under the header
	var foot []string                       // what is under the nav, over the toggle
	fits := func(rows int) bool { return open && roomy(headings+gaps+2+len(foot)+rows) }
	if versions := s.sideVersions(inner); fits(len(versions)) {
		foot = versions
	}
	mark := fits(logo.MarkHeight)
	if mark {
		if fits(logo.MarkHeight + 1) {
			foot = append([]string{""}, foot...)
		}
		foot = slices.Concat(s.mark(inner), foot)
	}
	need := headings + 1 + len(s.nav) - 1 + 1 + len(foot)
	if !open {
		need += gaps
	}
	airy := parted && (mark || !open) && roomy(need)

	marked := s.markedRow()
	var rows []string
	if top {
		rows = append(rows, "")
	}
	at := 0 // the row of the marked item
	for i, n := range s.nav {
		if i > 0 && (airy || starts[i] && parted) {
			rows = append(rows, "")
			if starts[i] && airy && !open {
				rows = append(rows, "")
			}
		}
		if starts[i] && named && open {
			rows = append(rows, "  "+style.Faint.Render(ansi.Truncate(n.Group, inner-2, "")))
		}
		var row string
		if open {
			row = s.renderNav(n, i == marked, inner)
		} else {
			row = s.renderRail(n, i == marked, w)
		}
		if i == marked {
			at = len(rows)
			row = style.TintRows(row, inner, s.navTint())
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
	label = strings.Repeat(" ", max(min(2, inner-lipgloss.Width(label)-1), 0)) + label
	label += strings.Repeat(" ", max(inner-lipgloss.Width(label), 0))
	tail := append(foot, hit.Mark("sidebar", style.Faint.Render(label)))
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
	rows = strings.Split(style.TintRows(strings.Join(rows, "\n"), inner, style.BgPanel), "\n")
	for i := range rows {
		rows[i] += edge
	}
	return strings.Join(rows, "\n")
}

// sideVersions are the versions of the CLI and of the OpenFGA server in it, in
// the sidebar's columns: the name, and the version where the counts are.
func (s *Shell) sideVersions(w int) []string {
	var rows []string
	add := func(name, version string) {
		if version == "" {
			return
		}
		version = ansi.Truncate(version, max(w-4-lipgloss.Width(name), 0), "…")
		gap := strings.Repeat(" ", max(w-3-lipgloss.Width(name)-lipgloss.Width(version), 1))
		rows = append(rows, "  "+style.Faint.Render(name+gap+version)+" ")
	}
	add(cliName, s.version)
	add("with OpenFGA", s.server)
	return rows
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

// navTint is the marked row's background, coloured while the sidebar has the
// keys.
func (s *Shell) navTint() color.Color {
	if s.focus == FocusSidebar {
		return style.SelectionTint(true)
	}
	return style.BgHighlight
}

// navStyle is a nav row's bar and the styles of its icon and its name. The
// marked row's name is in the accent colour while the sidebar has the keys.
func (s *Shell) navStyle(active bool) (bar string, icon, name lipgloss.Style) {
	name = lipgloss.NewStyle().Foreground(style.Muted)
	if !active {
		return " ", name, name
	}
	icon = lipgloss.NewStyle().Foreground(style.Primary)
	name = lipgloss.NewStyle().Foreground(style.Fg).Bold(true)
	if s.focus == FocusSidebar {
		name = name.Foreground(style.Primary)
	}
	if style.Active.Name == "mono" {
		// No colour to show the active item; bold is left for focus.
		name = name.Underline(true).Bold(s.focus == FocusSidebar)
	}
	edge := icons.Bar()
	return icon.Render(edge), icon, name
}

// navIcon is the item's icon. Its digit, or the label's first letter, stands in
// for a missing one.
func navIcon(n NavItem) string {
	for _, v := range []string{n.Icon, n.Key} {
		if v != "" {
			return v
		}
	}
	return ansi.Truncate(n.Label, 1, "")
}

// renderNav renders one row of the open sidebar, exactly width cells wide: the
// bar, the icon, the name and the count at the far end.
func (s *Shell) renderNav(n NavItem, active bool, width int) string {
	bar, icon, name := s.navStyle(active)
	left := bar + " " + icon.Render(navIcon(n))
	left += strings.Repeat(" ", max(5-lipgloss.Width(left), 1))
	room := max(width-lipgloss.Width(left)-1, 0)
	badge := ansi.Truncate(n.Badge, room, "")
	if badge != "" {
		room -= lipgloss.Width(badge) + 1
	}
	label := ansi.Truncate(n.Label, max(room, 0), "…")
	pad := strings.Repeat(" ", max(width-1-lipgloss.Width(left)-lipgloss.Width(label)-lipgloss.Width(badge), 0))
	return left + name.Render(label) + pad + style.Faint.Render(badge) + " "
}

// renderRail renders one row of a rail w cells wide: the digit and the icon, or
// in a narrow one the icon alone.
func (s *Shell) renderRail(n NavItem, active bool, w int) string {
	bar, icon, _ := s.navStyle(active)
	if style.Active.Name == "mono" && active {
		icon = icon.Underline(true).Bold(s.focus == FocusSidebar)
	}
	view := navIcon(n)
	if w == RailNarrow {
		return bar + icon.Render(view)
	}
	digit := ""
	if n.Key != "" && n.Key != view {
		number := style.Faint
		if active {
			number = icon.Underline(false)
		}
		digit = number.Render(n.Key) + " "
	}
	return bar + " " + digit + icon.Render(view)
}
