// Package shell renders the frame: a header (badge, breadcrumb, connection), a
// sidebar of nav items or the rail it closes to, the main pane with its heading
// row, a command bar and a status row. Over these go the sidebar of a narrow
// window, the centred modal dialog (over a dim scrim) and the bottom-right
// toast. What can be pressed is marked as it is drawn and read back from the
// finished frame.
// Styling is driven by the active theme via the style package.
package shell

import (
	"image/color"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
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
	// Key is the item's accelerator, printed faint beside the icon. A rail too
	// narrow for both shows it only for an item with no Icon.
	Key    string
	Active bool
	// Group labels the sidebar group the item belongs to. A faint header row is
	// drawn wherever a non-empty Group differs from the previous item's.
	Group string
}

// Status describes the segmented bottom bar.
type Status struct {
	Mode     string   // filled keycap, e.g. "CHECK" (empty = none)
	Position string   // right-aligned counter, e.g. "4 types · 12 relations"
	Spinner  string   // prepended to Left when non-empty
	Left     string   // free status text
	Keys     []string // key hints, "key label"
	Typing   []string // the hints, as drawn, that belong to the text being typed
}

// Shell holds the current size and the content of each region.
type Shell struct {
	width, height int

	nav []NavItem

	mainTitle string
	mainSub   string
	mainBody  string

	detailTitle string // the detail's name, "" with none
	detailListW int    // width of the list it stands beside, 0 when it is alone
	detailNotes []string
	mainFilter  func(w int) string
	mainActions []widget.Button
	mainHints   []string // action keys the heading shows when the footer cannot
	panel       *Panel
	menu        string

	version string
	server  string

	topLeft, topRight, mainMeta string
	shortMeta                   []string
	topBar                      *TopBar

	focus Focus

	status Status

	dialogTitle, dialogBody string
	dialogFooter            string      // key-hint block pinned as the dialog's last lines
	dialogAccent            color.Color // border + title tint (defaults to Primary)
	dialogScroll            int         // body lines scrolled off the top of a tall dialog
	dialogWide              bool        // the dialog spans the terminal instead of half of it
	dialogButtons           []widget.Button
	toast                   string

	navGlide      float64 // fractional bar row; -1 = at the active item
	dialogP       float64 // dialog open progress, 0..1
	toastIn       float64 // toast slide-in progress, 0..1
	entranceFrac  float64
	logoP         float64 // sidebar mark entrance progress, 0..1
	markOf        markOf  // what markRows was drawn for
	markRows      []string
	entranceGhost bool

	sidebar SidebarMode
	bar     CommandBar
	hover   string
	regions hit.Map // of the last View
	actions []Action
	// headHints are the actions the heading names because the footer had to drop
	// one of them, recorded during renderStatus.
	headHints []Action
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

// SetHover names the region under the pointer, "" for none.
func (s *Shell) SetHover(id string) { s.hover = id }

// Regions is what can be pressed in the last View.
func (s *Shell) Regions() hit.Map { return s.regions }

// InSidebar reports whether screen column x falls in the sidebar or the rail
// (vs the panel).
func (s *Shell) InSidebar(x int) bool {
	if s.sidebarOver() {
		return x < SidebarWidth
	}
	return x < s.sideWidth()
}

// MainBodyOrigin returns the screen cell (x, y) of the top-left of the main
// pane's body, the row under its heading, for mouse hit-testing.
func (s *Shell) MainBodyOrigin() (int, int) {
	return s.sideWidth() + 1, topRows + s.headRows()
}

// OverlayOrigin is the top-left screen cell of a w x h overlay (dialog,
// palette or help) centred in the whole window. An overlay larger than the
// window sits at the edge, never at a negative offset.
func (s *Shell) OverlayOrigin(w, h int) (int, int) {
	return max((s.width-w)/2, 0), max((s.height-h)/2, 0)
}

// topRows is the number of rows above the body: the header.
const topRows = 1

// shortHeight is the terminal height under which the command bar and the status
// row share one row.
const shortHeight = 24

// tallHeight is the terminal height from which the command bar has a row of air
// above and below its prompt, and the heading has its own.
const tallHeight = 30

// bottomRows is the number of rows below the body: the command bar and the
// status row.
func (s *Shell) bottomRows() int {
	switch {
	case s.height >= tallHeight:
		return 4
	case s.height >= shortHeight:
		return 2
	}
	return 1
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

// Collapsed reports whether the sidebar is closed to the rail.
func (s *Shell) Collapsed() bool { return s.SidebarShown() != SidebarOpen }

func (s *Shell) bodyHeight() int {
	return max(s.height-s.bottomRows()-topRows, 1)
}

// MainSize returns the drawable interior for main-pane content: the window less
// the sidebar or rail, a column of margin on each side, and the rows of the
// header, the heading, the command bar and the status row.
func (s *Shell) MainSize() (int, int) {
	return max(s.width-s.sideWidth()-2, 1), max(s.bodyHeight()-s.headRows(), 1)
}

// SetSidebar sets the sidebar's nav items.
func (s *Shell) SetSidebar(nav []NavItem) { s.nav = nav }

// SetBrand sets the versions of the CLI and of the OpenFGA server embedded in
// it ("" when there is none to name).
func (s *Shell) SetBrand(version, server string) { s.version, s.server = version, server }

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

// View composes the full frame: the header, the sidebar or rail beside the main
// pane, the command bar and status row; over them the sidebar of a narrow
// window, or the dialog on a dimmed scrim, and the toast on top. Each layer's
// regions are read before it is composed, which drops the marks.
func (s *Shell) View() string {
	body, side := s.bodyHeight(), s.sideWidth()
	dialog := s.dialogTitle != "" || s.dialogBody != ""
	// Entrance: the sidebar slides in from the left as its own layer; the rest
	// stays at its final position.
	sliding := !dialog && s.entranceFrac > 0 && side > 0

	// First: the heading shows what the footer has no room for.
	foot := s.renderFoot()
	middle := s.composeTop(body, sliding)
	// Safety net: never emit more than height rows or wider than width. Any
	// residual overflow would scroll the terminal and corrupt the layout.
	base, regions := s.scan(clampFrame(s.renderTopBar()+"\n"+middle+"\n"+foot, s.width, s.height))
	s.regions = regions

	// Layers are collected and drawn through a single Compositor: a bare
	// Layer's X()/Y()/Z() only take effect once the layer hierarchy has been
	// flattened into absolute bounds, which Compositor.Draw does — composing a
	// Layer straight onto a Canvas draws it at the canvas origin regardless of
	// its offset.
	var layers []*lipgloss.Layer
	add := func(view string, x, y, z int) {
		view, top := s.scan(view)
		s.regions = s.regions.Over(top, x, y, lipgloss.Width(view), lipgloss.Height(view))
		layers = append(layers, lipgloss.NewLayer(view).X(x).Y(y).Z(z))
	}
	if sliding {
		add(s.sideColumn(side == SidebarWidth, body), -int(s.entranceFrac*float64(side)), topRows, 1)
	}
	if !dialog && s.sidebarOver() {
		side := s.sideColumn(true, body)
		if s.menu != "" {
			side = recede(side) // and the menu's own cover is what is pressed
		} else {
			s.regions = s.regions.Over(hit.Cover("do:sidebar-outside", s.width, s.height), 0, 0, s.width, s.height)
		}
		add(side, 0, topRows, 1)
	}
	if !dialog && s.menu != "" {
		// The command bar and the status row stay in reach: the menu is typed
		// into the one and its keys are in the other.
		above := s.height - s.bottomRows()
		rows := strings.Split(base, "\n")
		base = recede(strings.Join(rows[:above], "\n")) + "\n" + strings.Join(rows[above:], "\n")
		s.regions = s.regions.Over(hit.Cover("do:menu-outside", s.width, above), 0, 0, s.width, above)
		menu := s.renderMenu()
		add(menu, min(menuIndent, max(s.width-lipgloss.Width(menu), 0)),
			max(s.height-s.bottomRows()-lipgloss.Height(menu), 0), 2)
	}
	if dialog {
		dlg := s.renderDialog()
		dw, dh := lipgloss.Width(dlg), lipgloss.Height(dlg)
		dx, dy := s.dialogOrigin(dw, dh)
		if s.dialogP < 0.5 {
			if dy > topRows {
				dy-- // rises into place, never above the body area
			}
		}
		base = s.dim(base)
		// The status row's hints work in a dialog too, so the cover stops
		// short of it.
		s.regions = s.regions.Over(hit.Cover("do:dialog-outside", s.width, s.height-1), 0, 0, s.width, s.height-1)
		add(dlg, dx, dy, 3)
	}
	if s.toast != "" {
		tw, th := lipgloss.Width(s.toast), lipgloss.Height(s.toast)
		tx := max(s.width-tw-2, 0)
		ty := max(s.height-th-s.bottomRows(), 0)
		if s.toastIn < 1 {
			tx += int((1 - max(s.toastIn, 0)) * float64(tw+2))
		}
		add(s.toast, tx, ty, 4)
	}
	if len(layers) == 0 {
		// Nothing layered on top: the base frame is the frame. Drawing it
		// through a canvas re-parses every cell of the screen, the single
		// largest cost of a redraw on a big terminal.
		return base
	}

	cv := lipgloss.NewCanvas(s.width, s.height)
	cv.Compose(lipgloss.NewCompositor(append(layers, lipgloss.NewLayer(base).X(0).Y(0).Z(0))...))
	return cv.Render()
}

// scan takes the marks out of one layer, lighting up what is under the pointer.
func (s *Shell) scan(view string) (string, hit.Map) {
	return hit.Scan(view, s.hover, style.HoverPaint)
}

// dim turns the base frame into a scrim behind a dialog, so the screen under it
// stays visible but recedes.
func (s *Shell) dim(base string) string {
	lines := strings.Split(ansi.Strip(base), "\n")
	scrim := style.Blend(style.Faintc, style.BgBase, 0.55)
	dimmed := func(c color.Color) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(style.Blend(style.Fg, c, s.dialogP))
	}
	out := strings.Split(dimmed(scrim).Render(strings.Join(lines, "\n")), "\n")
	// The command bar and the status row say what works here: they stay readable.
	hints := dimmed(style.Readable(scrim))
	last := len(out) - 1
	for y := max(len(out)-s.bottomRows(), 0); y <= last; y++ {
		out[y] = hints.Render(lines[y])
	}
	if row, ok := s.dimStatusBadge(lines[last], hints); ok {
		out[last] = row
	}
	// The dim took the hover off the status row's hints, which still work.
	if r, ok := s.regions.Find(s.hover); ok && r.Y == last {
		before := ansi.Cut(out[last], 0, r.X)
		out[last] = before + style.HoverPaint(before, ansi.Cut(out[last], r.X, r.X+r.W)) +
			ansi.Cut(out[last], r.X+r.W, s.width)
	}
	return strings.Join(out, "\n")
}

// recede is dim for what lies behind the menu, which opens at once.
func recede(view string) string {
	faint := style.Blend(style.Faintc, style.BgBase, 0.55)
	return lipgloss.NewStyle().Foreground(faint).Render(ansi.Strip(view))
}

// composeTop lays out the sidebar or rail beside the main pane. While it slides
// in, its columns are left blank for its own layer.
func (s *Shell) composeTop(body int, sliding bool) string {
	main := s.renderMain(body)
	side := s.sideWidth()
	switch {
	case side == 0:
		return main
	case sliding:
		return joinColumns("", side, main)
	}
	return joinColumns(s.sideColumn(side == SidebarWidth, body), side, main)
}

// versionLines names the CLI and the OpenFGA server built into it, with their
// versions, which are drawn brighter than the names.
func (s *Shell) versionLines() []string {
	line := func(name, version string) string {
		return style.Faint.Render(name) + " " + style.Subtitle.Render(version)
	}
	lines := []string{line(cliName, s.version)}
	if s.server != "" {
		lines = append(lines, line("embedded OpenFGA server", s.server))
	}
	return lines
}

// VersionsHelp is versionLines as the last group of a help overlay, the one
// place that shows them.
func (s *Shell) VersionsHelp() string {
	return style.Faint.Render("VERSIONS") + "\n" + strings.Join(s.versionLines(), "\n")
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

// dimStatusBadge re-renders the footer row under a modal scrim with its mode
// pill still a filled badge, its text and fill both blended toward the
// background so it reads as dimmed rather than gone. row is the plain text of
// the status line; ok is false when there is no pill to restore (no mode, the
// dialog blanked the row, or mono, where the scrim stays as it is).
func (s *Shell) dimStatusBadge(row string, rest lipgloss.Style) (string, bool) {
	if s.status.Mode == "" || style.Active.Name == "mono" {
		return "", false
	}
	plain := ansi.Strip(style.Badge(s.status.Mode, style.Primary))
	at := strings.Index(row, plain)
	if at < 0 {
		return "", false
	}
	k := 0.55 * s.dialogP
	pill := style.Chip(s.status.Mode, style.Blend(style.OnAccent, style.BgBase, k), style.Blend(style.Primary, style.BgBase, k))
	return rest.Render(row[:at]) + pill + rest.Render(row[at+len(plain):]), true
}

func (s *Shell) renderMain(height int) string {
	side := s.sideWidth()
	innerW := max(s.width-side-2, 1)
	head := s.headRows()
	boxH := max(height-head, 0)
	listW := innerW
	var panel []string
	if s.panel != nil {
		panel = s.renderPanel(boxH)
		listW, _ = s.ListSize()
		if !s.SideBySide() {
			listW = 0 // the panel covers the list
		}
	}
	body := s.mainBody
	if s.entranceGhost {
		body = ghost(fitLines(body, listW))
	}
	lines := strings.Split(body, "\n")
	if len(lines) > boxH {
		lines = lines[:boxH]
	}
	for len(lines) < boxH {
		lines = append(lines, "")
	}
	lines = append(s.renderHeading(innerW), lines...)
	out := make([]string, height)
	for i := range out {
		ln := ""
		if i < len(lines) {
			ln = lines[i]
		}
		switch {
		case i < head || panel == nil:
			out[i] = " " + padLine(ln, innerW) + " "
		case listW == 0:
			out[i] = panel[i-head]
		default:
			out[i] = " " + padLine(ln, listW) + " " + panel[i-head]
		}
	}
	return strings.Join(out, "\n")
}

// ghost is s with its own colours and marks gone, as the launch shows it.
func ghost(s string) string {
	return lipgloss.NewStyle().Foreground(style.Faintc).Render(ansi.Strip(s))
}

// padLine cuts or pads ln to w columns.
func padLine(ln string, w int) string {
	// Each line is measured once: it is the dearest part of a redraw.
	n := ansi.StringWidth(ln)
	if n > w {
		ln = ansi.Truncate(ln, w, "…")
		n = ansi.StringWidth(ln)
	}
	return ln + strings.Repeat(" ", max(w-n, 0))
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
