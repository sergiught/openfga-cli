// Package shell renders the notebook frame: a top bar (badge and pills), a
// full-width rule, an unboxed sidebar of nav items beside
// one dim divider and the main pane with its heading row, and a bottom status
// bar, composited flat on a lipgloss canvas with no painted panel
// backgrounds. The boxed exceptions are the centered modal dialog (over a dim
// scrim) and the bottom-right toast, which layers on top of everything.
// Styling is driven by the active theme via the style package.
package shell

import (
	"image/color"
	"math"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/logo"
)

const (
	collapseBelow = 76 // total width under which the sidebar hides
	sidebarMin    = 24
	sidebarMax    = 34
	statusHeight  = 1
)

// Focus identifies which region owns the highlight: the sidebar's selected
// item keeps its bar, and the main panel lights its heading row. Exactly one is
// focused at a time.
type Focus int

const (
	FocusSidebar Focus = iota
	FocusPanel
)

// NavItem is one sidebar navigation row.
type NavItem struct {
	Label string
	Icon  string
	Badge string
	// Key is the item's accelerator. The expanded sidebar prints it faint, left
	// of the icon; the collapsed strip does not, except that it falls back to
	// "[k]" for an item with no Icon to show in its place.
	Key    string
	Active bool
	// Group labels the sidebar group the item belongs to. The expanded
	// sidebar draws a faint header row wherever a non-empty Group differs from
	// the previous item's; the collapsed strip ignores it.
	Group string
}

// Status describes the segmented bottom bar.
type Status struct {
	Mode     string   // filled keycap, e.g. "CHECK" (empty = none)
	Position string   // right-aligned counter, e.g. "4 types · 12 relations"
	Spinner  string   // prepended to Left when non-empty
	Left     string   // free status text
	Keys     []string // right-aligned keycaps
}

// Shell holds the current size and the content of each region.
type Shell struct {
	width, height int

	nav []NavItem

	mainTitle string
	mainSub   string
	mainBody  string

	version string

	topLeft, topRight, mainMeta string
	topBar                      *TopBar

	focus Focus

	status Status

	dialogTitle, dialogBody string
	dialogFooter            string      // key-hint block pinned as the dialog's last lines
	dialogAccent            color.Color // border + title tint (defaults to Primary)
	dialogScroll            int         // body lines scrolled off the top of a tall dialog
	dialogWide              bool        // the dialog spans the terminal instead of half of it
	toast                   string

	navGlide      float64 // fractional bar row; -1 = at the active item
	dialogP       float64 // dialog open progress, 0..1
	toastIn       float64 // toast slide-in progress, 0..1
	entranceFrac  float64
	logoP         float64 // sidebar mark entrance progress, 0..1
	entranceGhost bool

	// navTop is the screen row (0-indexed, in the full frame) of the first nav
	// item, recorded during renderSidebar for mouse hit-testing.
	navTop int
	// navRowItem maps each sidebar row (from navTop) to its nav index, or -1
	// for a group header or the blank row above it; recorded during renderSidebar.
	navRowItem []int
	// statusRow and keySpans are the footer's row and per-key column spans,
	// recorded during renderStatus for mouse hit-testing.
	statusRow int
	keySpans  []keySpan
	actions   []Action
}

// Action is one section-level footer action: a key and what it does.
type Action struct{ Key, Label string }

// SetActions sets the actions the footer shows after the mode chip. With none
// set the footer shows Status.Keys as before.
func (s *Shell) SetActions(a []Action) { s.actions = a }

// SplitKeys separates status-style hints ("key label") into footer actions and
// the right-hand tail: the first exit hint, then "? help". The tail keeps only
// what actions don't already say.
func SplitKeys(keys []string) (actions []Action, tail []string) {
	exit, help := "", ""
	for _, k := range keys {
		switch {
		case k == helpHint:
			help = k
		case exit == "" && isExitHint(k):
			exit = k
		default:
			key, label, _ := strings.Cut(k, " ")
			actions = append(actions, Action{Key: key, Label: label})
		}
	}
	for _, t := range []string{exit, help} {
		if t != "" {
			tail = append(tail, t)
		}
	}
	return actions, tail
}

type keySpan struct {
	start, end int
	hint       string
}

// KeyHit returns the footer key-hint text at screen cell (x, y), or "" if the
// click didn't land on a footer keycap.
func (s *Shell) KeyHit(x, y int) string {
	if y != s.statusRow {
		return ""
	}
	for _, sp := range s.keySpans {
		if x >= sp.start && x < sp.end {
			return sp.hint
		}
	}
	return ""
}

// NavHit returns the nav index at screen cell (x, y), or -1 if the click didn't
// land on a nav item (sidebar collapsed, click in the panel, or off the list).
func (s *Shell) NavHit(x, y int) int {
	// Column 0 is the margin; items span columns 1..w-2, then a spacer column
	// before the divider line.
	if s.Collapsed() || x < 1 || x >= s.sidebarOccupied()-1 {
		return -1
	}
	row := y - s.navTop
	if s.navRowItem != nil {
		if row < 0 || row >= len(s.navRowItem) {
			return -1
		}
		return s.navRowItem[row]
	}
	if row < 0 || row >= len(s.nav) {
		return -1
	}
	return row
}

// groupHeaders reports whether the sidebar draws group headers in height rows
// (some item names a group and every item plus every header fits), and whether
// there is also room for a blank row above each header but a topmost one. The
// blank rows come after the logo and its name: they never push either out.
func (s *Shell) groupHeaders(height int) (headers, air bool) {
	count, blanks, prev := 0, 0, ""
	for i, n := range s.nav {
		if n.Group != "" && n.Group != prev {
			count++
			if i > 0 {
				blanks++
			}
		}
		prev = n.Group
	}
	headers = count > 0 && len(s.nav)+count <= height
	return headers, headers && len(s.nav)+count+blanks+s.logoRows() <= height
}

// InSidebar reports whether screen column x falls in the sidebar (vs the panel).
func (s *Shell) InSidebar(x int) bool {
	return !s.Collapsed() && x < s.sidebarOccupied()
}

// MainBodyOrigin returns the screen cell (x, y) of the top-left of the main
// pane's body — the row under its heading — for mouse hit-testing. The pane
// sits after the divider and a one-column spacer; collapsed, the tab strip adds
// a row above the heading.
func (s *Shell) MainBodyOrigin() (int, int) {
	y := s.topRows() + 1 // the title heading sits on row topRows()
	if s.hasStrip() {
		y++ // the collapsed tab strip adds one row above the heading
	}
	return s.sidebarOccupied() + 2, y
}

// OverlayOrigin is the top-left screen cell of a w x h overlay (dialog,
// palette or help) centred in the whole window. An overlay larger than the
// window sits at the edge, never at a negative offset.
func (s *Shell) OverlayOrigin(w, h int) (int, int) {
	return max((s.width-w)/2, 0), max((s.height-h)/2, 0)
}

// fullTopRows is the height of the top bar, its rule and a blank row.
const fullTopRows = 3

// shortHeight is the terminal height under which the blank row is dropped so
// the body keeps room on a short terminal.
const shortHeight = 24

// topRows is the number of rows above the body: the top bar and its rule,
// plus a blank breathing row unless the terminal is short.
func (s *Shell) topRows() int {
	if s.height < shortHeight {
		return fullTopRows - 1
	}
	return fullTopRows
}

// New returns an empty shell.
func New() *Shell { return &Shell{navGlide: -1, dialogP: 1, toastIn: 1, logoP: 1} }

// SetNavGlide sets the selection bar's fractional nav row (-1 = at the active
// item). Otherwise the bar is drawn on row round(pos), clamped to the nav range;
// hit-testing is unaffected.
// The collapsed nav strip ignores glide.
func (s *Shell) SetNavGlide(pos float64) { s.navGlide = pos }

// SetDialogProgress sets the dialog's open progress (1 = settled). It only
// changes colours and a one-row rise; the dialog's box never moves for hit-testing.
func (s *Shell) SetDialogProgress(p float64) { s.dialogP = p }

// SetToastMotion sets the toast's slide-in progress (1 = settled).
func (s *Shell) SetToastMotion(in float64) { s.toastIn = in }

// SetSize records the available terminal size.
func (s *Shell) SetSize(w, h int) { s.width, s.height = w, h }

// Collapsed reports whether the sidebar is hidden at the current width.
func (s *Shell) Collapsed() bool { return s.width < collapseBelow }

// hasStrip reports whether the one-line tab strip sits above the main heading:
// the sidebar is collapsed and there are nav items to show. A shell with no nav
// items (the mappings start screen) has neither sidebar nor strip.
func (s *Shell) hasStrip() bool { return s.Collapsed() && len(s.nav) > 0 }

// sidebarWidth returns the CONTENT width passed to lipgloss Width().
// The sidebar's total column occupation = sidebarWidth() + 2 (padding) + 1 (border).
func (s *Shell) sidebarWidth() int {
	if s.Collapsed() || len(s.nav) == 0 {
		return 0
	}
	w := s.width / 4
	if w < sidebarMin {
		w = sidebarMin
	}
	if w > sidebarMax {
		w = sidebarMax
	}
	return w
}

// sidebarOccupied returns the column count the sidebar takes up. The sidebar is
// a flat column with no border; Width(w) already includes its padding in
// lipgloss v1. Zero when collapsed.
func (s *Shell) sidebarOccupied() int {
	if s.hasStrip() {
		return 0
	}
	return s.sidebarWidth()
}

func (s *Shell) bodyHeight() int {
	h := s.height - statusHeight - s.topRows()
	if h < 1 {
		h = 1
	}
	return h
}

// MainSize returns the drawable interior for main-pane content: the pane is
// flat (1-col margins, header + blank row) — no border rows or columns.
func (s *Shell) MainSize() (int, int) {
	w := s.width - s.sidebarOccupied() - 3 // divider, padding, right margin
	if w < 1 {
		w = 1
	}
	h := s.bodyHeight() - 1 // title heading row
	if s.hasStrip() {
		h-- // tab strip
	}
	if h < 1 {
		h = 1
	}
	return w, h
}

// SetSidebar sets the sidebar's nav items.
func (s *Shell) SetSidebar(nav []NavItem) { s.nav = nav }

// SetMain sets the main pane title and body.
func (s *Shell) SetMain(title, body string) { s.mainTitle, s.mainBody = title, body }

// SetMainSubtitle sets faint text after the main title, dropped whole when it
// does not fit. The default, "", draws nothing.
func (s *Shell) SetMainSubtitle(sub string) { s.mainSub = sub }

// SetBrand sets the version shown in the top-bar badge.
func (s *Shell) SetBrand(version string) { s.version = version }

// SetStatus sets the bottom status bar's segments.
func (s *Shell) SetStatus(st Status) { s.status = st }

// SetToast sets (or clears, when empty) the bottom-right toast slot.
func (s *Shell) SetToast(view string) { s.toast = view }

// SetFocus sets which region carries the focus highlight (sidebar or panel).
func (s *Shell) SetFocus(f Focus) { s.focus = f }

// SetEntrance drives the launch animation: frac slides the sidebar in from
// the left (1 = fully off-screen, 0 = settled) and ghost dims the main pane.
// frac 0 with ghost false is the steady state.
func (s *Shell) SetEntrance(frac float64, ghost bool) {
	s.entranceFrac, s.entranceGhost = frac, ghost
}

// View composes the full frame on a canvas: a flat sidebar/main/status base
// with no painted surface backgrounds, an optional dimmed scrim + bordered
// dialog centered on top, and a bottom-right toast layered above everything.
func (s *Shell) View() string {
	body := s.bodyHeight()
	// Safety net: never emit more than height rows or wider than width. Any
	// residual overflow would scroll the terminal and corrupt the layout.
	base := clampFrame(
		s.renderTop()+"\n"+s.composeTop(body)+"\n"+s.renderStatus(),
		s.width, s.height,
	)

	// Layers are collected and drawn through a single Compositor: a bare
	// Layer's X()/Y()/Z() only take effect once the layer hierarchy has been
	// flattened into absolute bounds, which Compositor.Draw does — composing a
	// Layer straight onto a Canvas draws it at the canvas origin regardless of
	// its offset.
	var layers []*lipgloss.Layer
	if s.dialogTitle != "" || s.dialogBody != "" {
		dlg := s.renderDialog()
		dw, dh := lipgloss.Width(dlg), lipgloss.Height(dlg)
		dx, dy := s.dialogOrigin(dw, dh)
		if s.dialogP < 0.5 {
			if dy > s.topRows() {
				dy-- // rises into place, never above the body area
			}
		}
		// Dim the base frame into a scrim behind the dialog, so the screen
		// under it stays visible but recedes.
		lines := strings.Split(ansi.Strip(base), "\n")
		dimStyle := lipgloss.NewStyle().Foreground(style.Blend(style.Fg, style.Blend(style.Faintc, style.BgBase, 0.55), s.dialogP))
		dim := dimStyle.Render(strings.Join(lines, "\n"))
		if last := len(lines) - 1; last >= 0 {
			if row, ok := s.dimStatusBadge(lines[last], dimStyle); ok {
				dim = dimStyle.Render(strings.Join(lines[:last], "\n")) + "\n" + row
			}
		}
		layers = append(layers, lipgloss.NewLayer(dim).X(0).Y(0).Z(0))
		layers = append(layers, lipgloss.NewLayer(dlg).X(dx).Y(dy).Z(2))
	} else if s.entranceFrac > 0 && s.sidebarOccupied() > 0 {
		// Entrance: sidebar slides in from the left as its own layer; the
		// main pane and status stay at their final positions.
		off := int(s.entranceFrac * float64(s.sidebarOccupied()))
		rest := lipgloss.JoinVertical(lipgloss.Left,
			s.renderTop(),
			lipgloss.JoinHorizontal(lipgloss.Top,
				strings.Repeat(" ", s.sidebarOccupied()), s.renderMain(body)),
			s.renderStatus(),
		)
		rest = clampFrame(rest, s.width, s.height)
		layers = append(layers,
			lipgloss.NewLayer(rest).X(0).Y(0).Z(0),
			lipgloss.NewLayer(s.renderSidebar(body)).X(-off).Y(s.topRows()).Z(1),
		)
	} else if s.toast == "" {
		// Nothing layered on top: the base frame is the frame. Drawing it
		// through a canvas re-parses every cell of the screen, the single
		// largest cost of a redraw on a big terminal.
		return base
	} else {
		layers = append(layers, lipgloss.NewLayer(base).X(0).Y(0).Z(0))
	}
	if s.toast != "" {
		tx := s.width - lipgloss.Width(s.toast) - 2
		ty := s.height - lipgloss.Height(s.toast) - 2
		if tx < 0 {
			tx = 0
		}
		if ty < 0 {
			ty = 0
		}
		if s.toastIn < 1 {
			tx += int((1 - max(s.toastIn, 0)) * float64(lipgloss.Width(s.toast)+2))
		}
		layers = append(layers, lipgloss.NewLayer(s.toast).X(tx).Y(ty).Z(3))
	}

	cv := lipgloss.NewCanvas(s.width, s.height)
	cv.Compose(lipgloss.NewCompositor(layers...))
	return cv.Render()
}

// composeTop lays out the sidebar (when shown) beside the main pane.
func (s *Shell) composeTop(body int) string {
	main := s.renderMain(body)
	if s.sidebarOccupied() == 0 {
		return main
	}
	return joinColumns(s.renderSidebar(body), s.sidebarOccupied(), main)
}

// joinColumns puts left, a block every line of which is exactly leftW columns
// wide, beside right, line by line, without measuring either; a missing left
// line is blank.
func joinColumns(left string, leftW int, right string) string {
	ls, rs := strings.Split(left, "\n"), strings.Split(right, "\n")
	blank := strings.Repeat(" ", leftW)
	var b strings.Builder
	b.Grow(len(left) + len(right) + len(rs))
	for i := range max(len(ls), len(rs)) {
		if i > 0 {
			b.WriteByte('\n')
		}
		if i < len(ls) {
			b.WriteString(ls[i])
		} else {
			b.WriteString(blank)
		}
		if i < len(rs) {
			b.WriteString(rs[i])
		}
	}
	return b.String()
}

// solidify keeps bg active across the resets that pre-styled segments emit, so
// a dialog's text cells never fall back to the terminal (or the layer below).
// A colourless bg (mono) leaves s untouched.
func solidify(s string, bg color.Color) string {
	probe := lipgloss.NewStyle().Background(bg).Render("x")
	pre, _, ok := strings.Cut(probe, "x")
	if !ok || pre == "" || !strings.HasPrefix(pre, "\x1b[") {
		return s
	}
	for _, reset := range []string{"\x1b[m", "\x1b[0m"} {
		s = strings.ReplaceAll(s, reset, reset+pre)
	}
	return strings.ReplaceAll(pre+s, "\n", "\n"+pre)
}

// fitLines truncates every line of s to at most w display columns (ANSI-aware)
// so lipgloss never wraps over-wide content into extra rows.
func fitLines(s string, w int) string {
	if w < 1 {
		w = 1
	}
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		lines[i] = ansi.Truncate(ln, w, "…")
	}
	return strings.Join(lines, "\n")
}

// clampFrame forces s to exactly h lines, each no wider than w columns.
func clampFrame(s string, w, h int) string {
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		if lipgloss.Width(ln) > w {
			lines[i] = ansi.Truncate(ln, w, "")
		}
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (s *Shell) renderSidebar(height int) string {
	w := s.sidebarWidth()
	inner := max(w-2, 1)   // one margin column left, one spacer before the divider
	s.navTop = s.topRows() // first nav row shares the main pane's title row
	badgeW := 4            // fixed, so every badge ends in the same column on every screen
	for _, n := range s.nav {
		if n.Badge != "" {
			badgeW = max(badgeW, lipgloss.Width(n.Badge)+1)
		}
	}
	rows := make([]string, 0, height)
	marked := s.markedRow()
	headers, air := s.groupHeaders(height)
	s.navRowItem = s.navRowItem[:0]
	prev := ""
	for i, n := range s.nav {
		if headers && n.Group != "" && n.Group != prev {
			if air && len(rows) > 0 {
				rows = append(rows, strings.Repeat(" ", w))
				s.navRowItem = append(s.navRowItem, -1)
			}
			head := ansi.Truncate(strings.ToUpper(n.Group), max(inner-1, 0), "")
			head = " " + style.Faint.Render(" "+head) + strings.Repeat(" ", max(inner-1-lipgloss.Width(head), 0)) + " "
			rows = append(rows, head)
			s.navRowItem = append(s.navRowItem, -1)
		}
		prev = n.Group
		rows = append(rows, " "+s.renderNav(n, i == marked, inner, badgeW)+" ")
		s.navRowItem = append(s.navRowItem, i)
	}
	if len(rows) > height {
		rows = rows[:height]
		s.navRowItem = s.navRowItem[:height]
	}
	navRows := len(rows)
	for len(rows) < height {
		rows = append(rows, strings.Repeat(" ", w))
	}
	s.paintLogo(rows, w, inner, navRows)
	return strings.Join(rows, "\n")
}

// paintLogo draws the OpenFGA mark over the blank rows at the bottom of the
// sidebar, left-aligned with the nav text, with "OpenFGA" and the CLI version
// on one line centred under it, one blank row below. It needs one blank row between the
// last nav item and the footer. Nothing is ever clipped: the label is dropped
// when it does not fit, and when the mark does not fit nothing is drawn.
func (s *Shell) paintLogo(rows []string, w, inner, navRows int) {
	if w == 0 || inner < logo.MarkWidth || navRows+1+logo.MarkHeight > len(rows) {
		return
	}
	lines := logo.Mark(s.logoP)
	widths := make([]int, len(lines))
	for i := range widths {
		widths[i] = logo.MarkWidth
	}

	label, labelW := s.logoLabel()
	if labelW <= inner && navRows+1+len(lines)+2 <= len(rows) {
		lines = append(lines, "", label)
		widths = append(widths, 0, labelW)
	}

	start := len(rows) - len(lines)
	if navRows+1+len(lines) < len(rows) {
		start-- // keep one blank row under the footer when there is room
	}
	// Start at the nav's text column (2), or at the margin (1) when the
	// sidebar is too narrow for that.
	// The label is centred on the mark.
	markLead := min(2, 1+inner-logo.MarkWidth)
	for i, ln := range lines {
		lead := markLead
		if widths[i] > 0 && widths[i] < logo.MarkWidth {
			lead += (logo.MarkWidth - widths[i]) / 2
		}
		rows[start+i] = strings.Repeat(" ", lead) + ln + strings.Repeat(" ", max(w-lead-widths[i], 0))
	}
}

// logoLabel is the name and version under the mark, and its width.
func (s *Shell) logoLabel() (string, int) {
	label := lipgloss.NewStyle().Bold(true).Foreground(style.Fg).Render("OpenFGA")
	labelW := lipgloss.Width("OpenFGA")
	if ver := strings.TrimSpace(s.version); ver != "" {
		label += " " + lipgloss.NewStyle().Foreground(style.Faintc).Render(ver)
		labelW += 1 + lipgloss.Width(ver)
	}
	return label, labelW
}

// logoRows is how many rows under the nav the whole logo takes: a blank one,
// the mark and, when the sidebar is wide enough for it, a blank row and the
// name. It is 0 when the sidebar is too narrow for the mark.
func (s *Shell) logoRows() int {
	w := s.sidebarWidth()
	inner := max(w-2, 1)
	if w == 0 || inner < logo.MarkWidth {
		return 0
	}
	rows := 1 + logo.MarkHeight
	if _, labelW := s.logoLabel(); labelW <= inner {
		rows += 2
	}
	return rows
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

// renderNav renders one nav row exactly width cells wide: muted text, or for
// the active row cyan text behind a thick cyan bar (dim bar while the panel
// owns focus). No fills.
func (s *Shell) renderNav(n NavItem, active bool, width, badgeW int) string {
	label := strings.TrimSpace(n.Icon + " " + n.Label)
	rowW := max(width, 0)
	bar, fg := " ", style.Muted
	if active {
		barC := style.Primary
		if s.focus != FocusSidebar {
			barC = style.Subtle
		}
		bar = lipgloss.NewStyle().Foreground(barC).Render("▎")
		fg = style.Primary
	}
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
	st := lipgloss.NewStyle().Foreground(fg)
	if active && s.focus == FocusSidebar {
		st = st.Bold(true)
	}
	if active && style.Active.Name == "mono" {
		st = st.Underline(true) // no colour to show the active item; bold stays for focus
	}
	out := bar + keyCell + st.Render(text)
	badge := ansi.Truncate(n.Badge, badgeW-1, "")
	out += strings.Repeat(" ", badgeW-lipgloss.Width(badge)) + lipgloss.NewStyle().Foreground(style.Muted).Render(badge)
	return out
}

// dimStatusBadge re-renders the footer row under a modal scrim with its mode
// pill still a filled badge, its text and fill both blended toward the
// background so it reads as dimmed rather than gone. row is the plain text of
// the status line; ok is false when there is no pill to restore (no mode, the
// dialog blanked the row, or mono, where the scrim stays as it is).
func (s *Shell) dimStatusBadge(row string, rest lipgloss.Style) (string, bool) {
	if s.status.Mode == "" || style.Active.Name == "mono" {
		return "", false
	}
	plain := ansi.Strip(badge(s.status.Mode, style.Primary))
	at := strings.Index(row, plain)
	if at < 0 {
		return "", false
	}
	k := 0.55 * s.dialogP
	pill := style.Chip(s.status.Mode, style.Blend(style.OnAccent, style.BgBase, k), style.Blend(style.Primary, style.BgBase, k))
	return rest.Render(row[:at]) + pill + rest.Render(row[at+len(plain):]), true
}

// badge is a reverse-video label: dark text on the accent (reverse under mono).
func badge(text string, bg color.Color) string {
	if style.Active.Name == "mono" {
		return lipgloss.NewStyle().Bold(true).Reverse(true).Render(" " + text + " ")
	}
	return style.Chip(text, style.OnAccent, bg)
}

// renderRule is a full-width dim hairline under the top bar.
func (s *Shell) renderRule() string {
	return lipgloss.NewStyle().Foreground(style.Subtle).Render(strings.Repeat("─", s.width))
}

// renderTop is the top bar, its rule and, when there is room, a blank row.
func (s *Shell) renderTop() string {
	top := s.renderTopBar() + "\n" + s.renderRule()
	if s.topRows() == fullTopRows {
		top += "\n" + strings.Repeat(" ", s.width)
	}
	return top
}

func (s *Shell) renderMain(height int) string {
	mainTotal := s.width - s.sidebarOccupied()
	if mainTotal < 8 {
		mainTotal = 8
	}
	innerW := mainTotal - 3 // divider column, left pad, right margin
	boxH := height - 1      // title heading row
	strip := ""
	if s.hasStrip() {
		boxH--
		strip = " " + s.navStrip(mainTotal-2)
		strip += strings.Repeat(" ", max(mainTotal-lipgloss.Width(strip), 0))
	}
	body := fitLines(s.mainBody, innerW)
	if s.entranceGhost {
		body = lipgloss.NewStyle().Foreground(style.Faintc).Render(ansi.Strip(body))
	}
	lines := strings.Split(body, "\n")
	if len(lines) > boxH {
		lines = lines[:boxH]
	}
	for len(lines) < boxH {
		lines = append(lines, "")
	}
	focused := s.focus == FocusPanel
	// Heading: bold title (cyan when focused), dim counter right-aligned.
	tstyle := lipgloss.NewStyle().Bold(true).Foreground(style.Fg)
	if focused {
		tstyle = tstyle.Foreground(style.Primary)
	} else if style.Active.Name == "mono" {
		// No colour to show which region has focus: only the focused title
		// stays bold.
		tstyle = tstyle.Bold(false)
	}
	meta := ""
	if s.mainMeta != "" {
		meta = ansi.Truncate(s.mainMeta, max(innerW/2, 1), "…")
	}
	title := ansi.Truncate(s.mainTitle, max(innerW-lipgloss.Width(meta)-1, 1), "…")
	head := tstyle.Render(title)
	used := lipgloss.Width(title)
	if sub := s.mainSub; sub != "" && s.mainTitle == title {
		// Dropped whole, never truncated: it needs two spaces on each side,
		// the second pair separating it from the right-hand meta.
		need := used + 2 + lipgloss.Width(sub)
		if meta != "" {
			need += 2 + lipgloss.Width(meta)
		}
		if need <= innerW {
			head += "  " + style.Faint.Render(sub)
			used += 2 + lipgloss.Width(sub)
		}
	}
	if meta != "" {
		head += strings.Repeat(" ", max(innerW-used-lipgloss.Width(meta), 1)) + style.Faint.Render(meta)
	}
	lines = append([]string{head}, lines...)
	// One thin dim vertical line between sidebar and main, full body height.
	div := " "
	if s.sidebarOccupied() > 0 {
		div = lipgloss.NewStyle().Foreground(style.Subtle).Render("│")
	}
	out := make([]string, 0, height)
	if strip != "" {
		out = append(out, strip)
	}
	for _, ln := range lines {
		pad := strings.Repeat(" ", max(innerW-lipgloss.Width(ln), 0))
		out = append(out, div+" "+ln+pad+" ")
	}
	for len(out) < height {
		out = append(out, div+strings.Repeat(" ", mainTotal-1))
	}
	return strings.Join(out, "\n")
}

// navStrip renders a one-line horizontal tab strip for the collapsed layout:
// icons only, the active one marked by a bar and bold primary.
func (s *Shell) navStrip(width int) string {
	segs := make([]string, 0, len(s.nav))
	for _, n := range s.nav {
		if n.Active {
			// The heading row under the strip already names the section, so the
			// active tab is its icon alone; the label stands in only when the
			// glyph set is off and there is no icon.
			seg := n.Icon
			if seg == "" {
				seg = n.Label
			}
			segs = append(segs, lipgloss.NewStyle().Bold(true).Foreground(style.Primary).Render("▎"+seg))
		} else {
			// "[k]" is three columns where an icon is one, so keying every
			// inactive item costs the nine-tab strip ~16 columns and truncates
			// its tail at the documented 40-column minimum — dropping the very
			// tabs the strip exists to advertise. Fall back to the key only
			// when the glyph set is off and the icon would be blank.
			seg := n.Icon
			if seg == "" && n.Key != "" {
				seg = "[" + n.Key + "]"
			}
			segs = append(segs, lipgloss.NewStyle().Foreground(style.Muted).Render(seg))
		}
	}
	return ansi.Truncate(strings.Join(segs, " "), width, "…")
}

// EmptyState renders a "nothing here" pane exactly h lines of w cells: a
// centred block (icon, blank, title, hint) sitting at about 40% of the height.
// The hint may hold several lines split on "\n", each centred and cut on its
// own; one that starts with a "[k]" token shows k as a keycap. Panes too small
// for the block (h < 5, w < 24 or fewer rows than it has) get the title alone on
// one faint line.
func EmptyState(icon, title, hint string, w, h int) string {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	pad := func(s string) string {
		s = ansi.Truncate(s, w, "…")
		return s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0))
	}
	center := func(s string) string {
		s = ansi.Truncate(s, w, "…")
		gap := max(w-lipgloss.Width(s), 0)
		l := gap / 2
		return strings.Repeat(" ", l) + s + strings.Repeat(" ", gap-l)
	}
	var block []string
	if h >= 5 && w >= 24 {
		if icon != "" {
			block = append(block, center(lipgloss.NewStyle().Foreground(style.Muted).Render(icon)), center(""))
		}
		block = append(block, center(lipgloss.NewStyle().Bold(true).Foreground(style.Muted).Render(title)))
		if hint != "" {
			for _, line := range strings.Split(hint, "\n") {
				block = append(block, center(emptyHint(line)))
			}
		}
	}
	if len(block) == 0 || len(block) > h {
		block = []string{pad(style.Faint.Render(title))}
	}
	top := 0
	if len(block) < h {
		top = max((h*2/5)-len(block)/2, 0)
		top = min(top, h-len(block))
	}
	lines := make([]string, 0, h)
	for i := 0; i < top; i++ {
		lines = append(lines, pad(""))
	}
	lines = append(lines, block...)
	for len(lines) < h {
		lines = append(lines, pad(""))
	}
	return strings.Join(lines[:h], "\n")
}

// emptyHint styles an empty-state hint, turning a leading "[k]" into a keycap.
func emptyHint(hint string) string {
	rest, ok := strings.CutPrefix(hint, "[")
	key, after, found := strings.Cut(rest, "]")
	if !ok || !found {
		return style.Faint.Render(hint)
	}
	keycap := lipgloss.NewStyle().Bold(true).Foreground(style.Primary).Background(style.BgHighlight).Padding(0, 1)
	if style.Active.Name == "mono" {
		keycap = lipgloss.NewStyle().Bold(true).Reverse(true).Padding(0, 1)
	}
	return keycap.Render(key) + style.Faint.Render(after)
}

// WrapHint wraps a key-hint line to w columns, breaking only between actions
// (at " · "): the spaces inside an action are non-breaking while wrapping and
// restored afterwards, and a "·" leads the action it introduces.
func WrapHint(hint string, w int) string {
	const nbsp = "\u00a0"
	parts := strings.Split(hint, " · ")
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(p, " ", nbsp)
	}
	glued := strings.Join(parts, " ·"+nbsp)
	return strings.ReplaceAll(ansi.Wrap(glued, w, ""), nbsp, " ")
}

// cutModelID shortens a model ID to n columns once. An ID the caller already
// elided in the middle ("01MAA1…0123") keeps its head and gives up tail
// characters first, so the result never holds a second ellipsis.
func cutModelID(txt string, n int) string {
	head, tail, ok := strings.Cut(txt, "…")
	if n <= 0 || !ok || ansi.StringWidth(txt) <= n {
		if n > 0 && !ok {
			return ansi.Truncate(txt, n, "…")
		}
		return txt
	}
	room := n - 1
	h, t := []rune(head), []rune(tail)
	k := min(len(t), max(room-len(h), 1))
	t = t[len(t)-k:]
	h = h[:min(len(h), max(room-len(t), 0))]
	return string(h) + "…" + string(t)
}
