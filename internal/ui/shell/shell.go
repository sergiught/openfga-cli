// Package shell renders the Crush-style playground frame: a left sidebar
// (gradient logo + context + nav + status footer), a main content pane, and a
// bottom status bar, composited flat on a lipgloss canvas with no painted
// panel backgrounds — structure comes from headers and rules. The one boxed
// exception is the centered modal dialog (with dim scrim and drop shadow);
// a bottom-right toast layers on top of everything. Styling is driven by the
// active theme via the style package.
package shell

import (
	"image/color"
	"math"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

const (
	collapseBelow = 76 // total width under which the sidebar hides
	sidebarMin    = 24
	sidebarMax    = 34
	statusHeight  = 1
)

// Focus identifies which region owns the highlight: the sidebar (tab
// selection) lights up its hatch bands + version; the main panel lights up its
// section header. Exactly one is focused at a time.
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
	// Key is an accelerator advertised as a faint "[k]" prefix; "" renders
	// none. In the collapsed one-line strip (navStrip) it is not shown at all
	// unless the item has no Icon to show in its place, and the active item
	// there always renders as an icon+label pill. Nothing constrains its
	// length: the strip and the expanded rows both budget for a short chord, so
	// a long Key ("ctrl+shift+q") eats the width the label needed and truncates
	// the label instead of itself.
	Key    string
	Active bool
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

	context []string
	nav     []NavItem
	footer  string

	mainTitle string
	mainBody  string

	tagline, version string

	topLeft, topRight, toolbar, mainMeta string
	topBar                               *TopBar

	focus Focus

	status Status

	dialogTitle, dialogBody string
	dialogAccent            color.Color // border + title tint (defaults to Primary)
	dialogWide              bool        // the dialog spans the terminal instead of half of it
	toast                   string

	drift         float64
	navGlide      float64 // fractional pill row; -1 = at the active item
	dialogP       float64 // dialog open progress, 0..1
	toastIn       float64 // toast slide-in progress, 0..1
	toastOut      float64 // toast fade-out progress, 0..1
	entranceFrac  float64
	entranceGhost bool

	// navTop is the screen row (0-indexed, in the full frame) of the first nav
	// item, recorded during renderSidebar for mouse hit-testing.
	navTop int
	// statusRow and keySpans are the footer's row and per-key column spans,
	// recorded during renderStatus for mouse hit-testing.
	statusRow int
	keySpans  []keySpan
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
	idx := y - s.navTop
	if idx < 0 || idx >= len(s.nav) {
		return -1
	}
	return idx
}

// InSidebar reports whether screen column x falls in the sidebar (vs the panel).
func (s *Shell) InSidebar(x int) bool {
	return !s.Collapsed() && x < s.sidebarOccupied()
}

// MainBodyOrigin returns the screen cell (x, y) of the top-left of the main
// pane's body — below the section header and its blank rule line — for mouse
// hit-testing. The main pane has a 1-col left padding and renders as
// "header\n\nbody", so the body starts at row 2.
func (s *Shell) MainBodyOrigin() (int, int) {
	y := topRows + 1 // the title heading sits on row topRows
	if s.Collapsed() {
		y++ // the collapsed tab strip adds one row above the heading
	}
	return s.sidebarOccupied() + 2, y
}

// InDialog reports whether screen cell (x, y) is inside the currently-open
// dialog box. It mirrors the centering used when the dialog layer is drawn.
func (s *Shell) InDialog(x, y int) bool {
	if s.dialogTitle == "" && s.dialogBody == "" {
		return false
	}
	dlg := s.renderDialog()
	dw, dh := lipgloss.Width(dlg), lipgloss.Height(dlg)
	dx := (s.width - dw) / 2
	dy := (s.height - dh) / 2
	return x >= dx && x < dx+dw && y >= dy && y < dy+dh
}

// SetTop sets the pre-styled top bar (left: store name etc., right: meta), the
// toolbar row and the main box's right-inset meta text.
func (s *Shell) SetTop(left, right, toolbar, mainMeta string) {
	s.topLeft, s.topRight, s.toolbar, s.mainMeta = left, right, toolbar, mainMeta
}

// topRows is the height of the top bar, its rule, the toolbar row and a blank row.
const topRows = 4

// New returns an empty shell.
func New() *Shell { return &Shell{navGlide: -1, dialogP: 1, toastIn: 1} }

// SetNavGlide sets the pill's fractional nav row (-1 = at the active item).
// Otherwise the pill is drawn on row round(pos), clamped to the nav range;
// hit-testing is unaffected.
// The collapsed nav strip ignores glide.
func (s *Shell) SetNavGlide(pos float64) { s.navGlide = pos }

// SetDialogProgress sets the dialog's open progress (1 = settled). It only
// changes colours and a one-row rise; the dialog's box never moves for hit-testing.
func (s *Shell) SetDialogProgress(p float64) { s.dialogP = p }

// SetToastMotion sets the toast's slide-in (1 = settled) and fade-out
// (0 = fully visible) progress.
func (s *Shell) SetToastMotion(in, out float64) { s.toastIn, s.toastOut = in, out }

// SetSize records the available terminal size.
func (s *Shell) SetSize(w, h int) { s.width, s.height = w, h }

// Collapsed reports whether the sidebar is hidden at the current width.
func (s *Shell) Collapsed() bool { return s.width < collapseBelow }

// sidebarWidth returns the CONTENT width passed to lipgloss Width().
// The sidebar's total column occupation = sidebarWidth() + 2 (padding) + 1 (border).
func (s *Shell) sidebarWidth() int {
	if s.Collapsed() {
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
	if s.Collapsed() {
		return 0
	}
	return s.sidebarWidth()
}

func (s *Shell) bodyHeight() int {
	h := s.height - statusHeight - topRows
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
	if s.Collapsed() {
		h-- // tab strip
	}
	if h < 1 {
		h = 1
	}
	return w, h
}

// SetSidebar sets the sidebar content. The logo is rendered by the shell itself
// (sized to the sidebar width).
func (s *Shell) SetSidebar(context []string, nav []NavItem, footer string) {
	s.context, s.nav, s.footer = context, nav, footer
}

// SetMain sets the main pane title and body.
func (s *Shell) SetMain(title, body string) { s.mainTitle, s.mainBody = title, body }

// SetBrand sets the sidebar's tagline and version. The slim brand row shows
// only the wordmark and the version; the tagline is retained for callers.
func (s *Shell) SetBrand(tagline, version string) { s.tagline, s.version = tagline, version }

// SetStatus sets the bottom status bar's segments.
func (s *Shell) SetStatus(st Status) { s.status = st }

// SetDialog sets (or clears, when both title and body are empty) the centered
// modal dialog.
func (s *Shell) SetDialog(title, body string, accent ...color.Color) {
	s.dialogTitle, s.dialogBody, s.dialogAccent = title, body, style.Primary
	s.dialogWide = false
	if len(accent) > 0 && accent[0] != nil {
		s.dialogAccent = accent[0]
	}
}

// SetWideDialog is SetDialog for content that needs room: the dialog spans
// the terminal (width-8) instead of half of it.
func (s *Shell) SetWideDialog(title, body string, accent ...color.Color) {
	s.SetDialog(title, body, accent...)
	s.dialogWide = true
}

// dialogOuterWidth is the dialog's outer width: half the terminal (or
// width-8 when wide), at least 36, at most width-4.
func (s *Shell) dialogOuterWidth(wide bool) int {
	dw := s.width / 2
	if wide {
		dw = s.width - 8
	}
	if dw < 36 {
		dw = 36
	}
	if dw > s.width-4 {
		dw = s.width - 4
	}
	return dw
}

// SetToast sets (or clears, when empty) the bottom-right toast slot.
func (s *Shell) SetToast(view string) { s.toast = view }

// SetDrift sets the ambient gradient phase for the wordmark and active pill.
func (s *Shell) SetDrift(p float64) { s.drift = p }

// SetFocus sets which region carries the focus highlight (sidebar or panel).
func (s *Shell) SetFocus(f Focus) { s.focus = f }

// SetEntrance drives the launch animation: frac slides the sidebar in from
// the left (1 = fully off-screen, 0 = settled) and ghost dims the main pane.
// frac 0 with ghost false is the steady state.
func (s *Shell) SetEntrance(frac float64, ghost bool) {
	s.entranceFrac, s.entranceGhost = frac, ghost
}

// View composes the full frame on a canvas: a flat sidebar/main/status base
// with no painted surface backgrounds, an optional dimmed scrim + shadowed
// dialog centered on top, and a bottom-right toast layered above everything.
func (s *Shell) View() string {
	body := s.bodyHeight()
	// Safety net: never emit more than height rows or wider than width. Any
	// residual overflow would scroll the terminal and corrupt the layout.
	base := clampFrame(
		s.renderTopBar()+"\n"+s.renderRule()+"\n"+s.renderToolbar()+"\n"+s.composeTop(body)+"\n"+s.renderStatus(),
		s.width, s.height,
	)

	// Layers are collected and drawn through a single Compositor: a bare
	// Layer's X()/Y()/Z() only take effect once the layer hierarchy has been
	// flattened into absolute bounds, which Compositor.Draw does — composing a
	// Layer straight onto a Canvas draws it at the canvas origin regardless of
	// its offset.
	var layers []*lipgloss.Layer
	if s.dialogTitle != "" || s.dialogBody != "" {
		// Dim the base frame into a scrim behind the dialog.
		dim := lipgloss.NewStyle().Foreground(style.Blend(style.Fg, style.Faintc, s.dialogP)).Render(ansi.Strip(base))
		layers = append(layers, lipgloss.NewLayer(dim).X(0).Y(0).Z(0))

		dlg := s.renderDialog()
		dw, dh := lipgloss.Width(dlg), lipgloss.Height(dlg)
		dx := (s.width - dw) / 2
		dy := (s.height - dh) / 2
		if s.dialogP < 0.5 {
			if dy > 0 {
				dy-- // rises into place, never above the top
			}
		} else {
			// Shadow: a BgOverlay-filled block offset +1,+1 behind the dialog.
			shadow := lipgloss.NewStyle().Background(style.BgOverlay).
				Width(dw).Height(dh).Render("")
			layers = append(layers, lipgloss.NewLayer(shadow).X(dx+1).Y(dy+1).Z(1))
		}
		layers = append(layers, lipgloss.NewLayer(dlg).X(dx).Y(dy).Z(2))
	} else if s.entranceFrac > 0 && !s.Collapsed() {
		// Entrance: sidebar slides in from the left as its own layer; the
		// main pane and status stay at their final positions.
		off := int(s.entranceFrac * float64(s.sidebarOccupied()))
		rest := lipgloss.JoinVertical(lipgloss.Left,
			s.renderTopBar(), s.renderRule(), s.renderToolbar(),
			lipgloss.JoinHorizontal(lipgloss.Top,
				strings.Repeat(" ", s.sidebarOccupied()), s.renderMain(body)),
			s.renderStatus(),
		)
		rest = clampFrame(rest, s.width, s.height)
		layers = append(layers,
			lipgloss.NewLayer(rest).X(0).Y(0).Z(0),
			lipgloss.NewLayer(s.renderSidebar(body)).X(-off).Y(topRows).Z(1),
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
		toast := s.toast
		if s.toastOut > 0 {
			fade := lipgloss.NewStyle().Foreground(style.Blend(style.Fg, style.BgBase, s.toastOut))
			lines := strings.Split(ansi.Strip(toast), "\n")
			for i, ln := range lines {
				lines[i] = fade.Render(ln)
			}
			toast = strings.Join(lines, "\n")
		}
		if s.toastIn < 1 {
			tx += int((1 - max(s.toastIn, 0)) * float64(lipgloss.Width(s.toast)+2))
		}
		layers = append(layers, lipgloss.NewLayer(toast).X(tx).Y(ty).Z(3))
	}

	cv := lipgloss.NewCanvas(s.width, s.height)
	cv.Compose(lipgloss.NewCompositor(layers...))
	return cv.Render()
}

// composeTop lays out the sidebar (when shown) beside the main pane.
func (s *Shell) composeTop(body int) string {
	main := s.renderMain(body)
	if s.Collapsed() {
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

// renderDialog draws the modal box: a rounded, primary-bordered panel with the
// title bold above the body. The interior is flat (base surface) — the active
// form field carries the only highlight; the drop shadow and dimmed scrim give
// the modal its depth.
func (s *Shell) renderDialog() string {
	dw := s.dialogOuterWidth(s.dialogWide)
	accent := s.dialogAccent
	if accent == nil {
		accent = style.Primary
	}
	if s.dialogP < 1 {
		accent = style.Blend(style.BgBase, accent, max(s.dialogP, 0))
	}
	title := lipgloss.NewStyle().Bold(true).Foreground(accent).Render(s.dialogTitle)
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(accent).
		Width(dw).Padding(0, 2).
		Render(title + "\n\n" + s.dialogBody)
}

// DialogSize returns the interior content budget of the modal dialog:
// renderDialog's width math (half the terminal, min 36, max width-4) minus
// its border+padding, and a height that leaves the dialog fully on-screen.
func (s *Shell) DialogSize() (int, int) { return s.dialogSize(false) }

func (s *Shell) dialogSize(wide bool) (int, int) {
	dw := s.dialogOuterWidth(wide)
	w := dw - 6 // border(2) + padding(4)
	if w < 1 {
		w = 1
	}
	h := s.height - 8 // border(2), title+blank(2), hint(1), margins(3)
	if h < 1 {
		h = 1
	}
	return w, h
}

// WideDialogSize is DialogSize for a dialog set with SetWideDialog: the same
// height, with the interior width of the wide dialog (width-8 outer).
func (s *Shell) WideDialogSize() (int, int) {
	return s.dialogSize(true)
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
	inner := max(w-2, 1) // one margin column left, one spacer before the divider
	s.navTop = topRows   // first nav row shares the main pane's title row
	badgeW := 4          // fixed, so every badge ends in the same column on every screen
	for _, n := range s.nav {
		if n.Badge != "" {
			badgeW = max(badgeW, lipgloss.Width(n.Badge)+1)
		}
	}
	rows := make([]string, 0, height)
	marked := s.markedRow()
	for i, n := range s.nav {
		rows = append(rows, " "+s.renderNav(n, i == marked, inner, badgeW)+" ")
	}
	if len(rows) > height {
		rows = rows[:height]
	}
	for len(rows) < height {
		rows = append(rows, strings.Repeat(" ", w))
	}
	return strings.Join(rows, "\n")
}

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
	labelW := max(rowW-badgeW-1, 0)
	text := ansi.Truncate(label, labelW, "…")
	text += strings.Repeat(" ", max(labelW-lipgloss.Width(text), 0))
	st := lipgloss.NewStyle().Foreground(fg)
	if active && s.focus == FocusSidebar {
		st = st.Bold(true)
	}
	out := bar + st.Render(text)
	badge := ansi.Truncate(n.Badge, badgeW-1, "")
	out += strings.Repeat(" ", badgeW-lipgloss.Width(badge)) + lipgloss.NewStyle().Foreground(style.Faintc).Render(badge)
	return out
}

// badge is a reverse-video label: dark text on the accent (reverse under mono).
func badge(text string, bg color.Color) string {
	if style.Active.Name == "mono" {
		return lipgloss.NewStyle().Bold(true).Reverse(true).Render(" " + text + " ")
	}
	return style.Chip(text, style.OnAccent, bg)
}

// TopSeg is one top-bar pill: an icon and its text.
type TopSeg struct{ Icon, Text string }

// TopBar describes the right side of the top bar as pills: profile, store and
// model, then the pre-styled connection status. Suffix trails the model ID
// (such as " (latest)") and survives truncation of the ID itself.
type TopBar struct {
	Profile, Store, Model TopSeg
	Suffix                string
	Busy                  bool
	Conn                  string
}

// SetTopBar sets the pill-based top bar; it takes precedence over the plain
// right text of SetTop.
func (s *Shell) SetTopBar(t TopBar) { s.topBar = &t }

// pill is a dark-on-colour segment, or plain faint text under mono.
func pill(seg TopSeg, bg color.Color) string {
	text := strings.TrimSpace(seg.Icon + " " + seg.Text)
	if style.Active.Name == "mono" {
		return style.Faint.Render(" " + text + " ")
	}
	return style.Chip(text, style.OnAccent, bg)
}

// topBarRightFor renders the pills with the model ID and store name capped at
// the given widths (0 = untruncated).
func (s *Shell) topBarRightFor(modelMax, storeMax int) string {
	t := s.topBar
	cut := func(txt string, n int) string {
		if n > 0 {
			return ansi.Truncate(txt, n, "…")
		}
		return txt
	}
	store := TopSeg{t.Store.Icon, cut(t.Store.Text, storeMax)}
	if t.Busy {
		store.Text += " ●"
	}
	segs := []string{
		pill(t.Profile, style.Secondary),
		pill(store, style.Violet),
	}
	if t.Model.Text != "" {
		segs = append(segs, pill(TopSeg{t.Model.Icon, cut(t.Model.Text, modelMax) + t.Suffix}, style.Orange))
	}
	return strings.Join(segs, " ") + "  " + t.Conn
}

// topBarBadge is the app badge, with the CLI version inside it when asked.
func (s *Shell) topBarBadge(withVersion bool) string {
	text := "openfga"
	if mark := icons.I().Brand; mark != "" {
		text = mark + " " + text
	}
	if v := strings.TrimSpace(s.version); withVersion && v != "" {
		text += " (" + ansi.Truncate(v, 14, "…") + ")"
	}
	return badge(text, style.Primary)
}

// renderTopBar is row 0: the app badge (with the version) on the left and the
// profile, store and model pills plus connection status on the right. When
// width runs short the version goes first, then the model ID is truncated,
// then the store name; the bar never wraps.
func (s *Shell) renderTopBar() string {
	if s.topBar == nil {
		return s.renderTopBarPlain()
	}
	room := s.width - 2 // one margin column each side
	badgeFull, badgeShort := s.topBarBadge(true), s.topBarBadge(false)
	fits := func(bd, right string) bool { return lipgloss.Width(bd)+1+lipgloss.Width(right) <= room }
	bd, right := badgeFull, s.topBarRightFor(0, 0)
	if !fits(bd, right) {
		bd = badgeShort
	}
	if !fits(bd, right) {
		over := lipgloss.Width(bd) + 1 + lipgloss.Width(right) - room
		idW := lipgloss.Width(s.topBar.Model.Text)
		modelMax := max(idW-over, 9)
		right = s.topBarRightFor(modelMax, 0)
		if over -= idW - min(modelMax, idW); over > 0 {
			storeW := lipgloss.Width(s.topBar.Store.Text)
			right = s.topBarRightFor(modelMax, max(storeW-over, 4))
		}
	}
	gap := max(room-lipgloss.Width(bd)-lipgloss.Width(right), 1)
	return ansi.Truncate(" "+bd+strings.Repeat(" ", gap)+right+" ", s.width, "")
}

// renderTopBarPlain is the pill-less bar used when SetTopBar was not called.
func (s *Shell) renderTopBarPlain() string {
	right := s.topRight
	rw := lipgloss.Width(right)
	avail := max(s.width-rw-3, 1)
	rest := ""
	if s.topLeft != "" {
		rest = " " + s.topLeft
	}
	left := s.topBarBadge(false)
	if wv := s.topBarBadge(true); lipgloss.Width(wv+rest) <= avail {
		left = wv
	}
	left += rest
	left = ansi.Truncate(left, avail, "…")
	gap := max(s.width-1-lipgloss.Width(left)-rw, 1)
	return ansi.Truncate(" "+left+strings.Repeat(" ", gap-1)+right+" ", s.width, "")
}

// renderRule is a full-width dim hairline between the top bar and the toolbar.
func (s *Shell) renderRule() string {
	return lipgloss.NewStyle().Foreground(style.Subtle).Render(strings.Repeat("─", s.width))
}

// renderToolbar is row 2: plain-text actions of the current section.
func (s *Shell) renderToolbar() string {
	row := ansi.Truncate(" "+s.toolbar, s.width, "…")
	// Pad to the full width so every frame row is exactly s.width wide; the
	// second line is the blank breathing row.
	return row + strings.Repeat(" ", max(s.width-lipgloss.Width(row), 0)) + "\n" + strings.Repeat(" ", s.width)
}

func (s *Shell) renderMain(height int) string {
	mainTotal := s.width - s.sidebarOccupied()
	if mainTotal < 8 {
		mainTotal = 8
	}
	innerW := mainTotal - 3 // divider column, left pad, right margin
	boxH := height - 1      // title heading row
	strip := ""
	if s.Collapsed() {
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
	}
	meta := ""
	if s.mainMeta != "" {
		meta = ansi.Truncate(s.mainMeta, max(innerW/2, 1), "…")
	}
	title := ansi.Truncate(s.mainTitle, max(innerW-lipgloss.Width(meta)-1, 1), "…")
	head := tstyle.Render(title)
	if meta != "" {
		head += strings.Repeat(" ", max(innerW-lipgloss.Width(title)-lipgloss.Width(meta), 1)) + style.Faint.Render(meta)
	}
	lines = append([]string{head}, lines...)
	// One thin dim vertical line between sidebar and main, full body height.
	div := " "
	if !s.Collapsed() {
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
// the active section as a labeled pill, the rest as dim icons.
func (s *Shell) navStrip(width int) string {
	segs := make([]string, 0, len(s.nav))
	for _, n := range s.nav {
		if n.Active {
			segs = append(segs, lipgloss.NewStyle().Bold(true).Foreground(style.Primary).Render("▎"+strings.TrimSpace(n.Icon+" "+n.Label)))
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

// maxStatusHints caps the footer's keycaps so the bar stays calm.
const maxStatusHints = 3

const helpHint = "? help"

// isExitHint reports whether a hint is the screen's exit or cancel key (esc, q,
// "esc/q" or ctrl+c), which the footer must never drop.
func isExitHint(h string) bool {
	key, _, _ := strings.Cut(h, " ")
	if key == "ctrl+c" {
		return true
	}
	for _, part := range strings.Split(key, "/") {
		if part == "esc" || part == "q" {
			return true
		}
	}
	return false
}

// StatusHints is the subset of keys the footer actually shows: the first two
// and the last (conventionally "? help"), plus the screen's exit hint (esc or
// q) when it would otherwise be dropped, which can make four. With no
// "? help" (a field has the keys) the exit hint stands in for the last one.
// Mouse hit-testing and the footer both use it, so a clickable keycap is
// always a visible one.
func StatusHints(keys []string) []string {
	if len(keys) <= maxStatusHints {
		return keys
	}
	exit := -1
	for i, k := range keys {
		if isExitHint(k) {
			exit = i
			break
		}
	}
	tail := len(keys) - 1
	if keys[tail] != helpHint && exit >= 2 {
		tail = exit
	}
	out := []string{keys[0], keys[1]}
	if exit >= 2 && exit != tail {
		out = append(out, keys[exit])
	}
	return append(out, keys[tail])
}

// dropLowestHint removes the lowest-priority hint: the earliest one that is
// neither the exit hint nor "? help".
func dropLowestHint(hints []string) []string {
	for i, h := range hints {
		if h != helpHint && !isExitHint(h) {
			return append(append([]string{}, hints[:i]...), hints[i+1:]...)
		}
	}
	return hints
}

func (s *Shell) renderStatus() string {
	left := ""
	if s.status.Mode != "" {
		left = badge(s.status.Mode, style.Primary) + " "
	}
	pos := style.Faint.Render(s.status.Position)
	pw := lipgloss.Width(pos)
	avail := max(s.width-lipgloss.Width(left)-pw-3, 0)
	hints := StatusHints(s.status.Keys)
	render := func(hs []string) (string, []int) {
		var parts []string
		var starts []int
		x := 0
		sep := style.Faint.Render(" · ")
		for i, h := range hs {
			key, desc, _ := strings.Cut(h, " ")
			if desc == "" && key == "esc" {
				desc = "back"
			}
			seg := lipgloss.NewStyle().Foreground(style.Muted).Render(key)
			if desc != "" {
				seg += " " + style.Faint.Render(desc)
			}
			if i > 0 {
				x += 3
			}
			starts = append(starts, x)
			x += lipgloss.Width(seg)
			parts = append(parts, seg)
		}
		return strings.Join(parts, sep), starts
	}
	txt, starts := render(hints)
	for lipgloss.Width(txt) > avail {
		next := dropLowestHint(hints)
		if len(next) == len(hints) {
			break
		}
		hints = next
		txt, starts = render(hints)
	}
	if s.status.Left != "" || s.status.Spinner != "" {
		extra := strings.TrimSpace(s.status.Spinner + " " + s.status.Left)
		if room := avail - lipgloss.Width(txt) - 3; room > 4 {
			txt += style.Faint.Render(" · " + ansi.Truncate(extra, room, "…"))
		}
	}
	txt = ansi.Truncate(txt, avail, "…")

	s.statusRow = s.height - 1
	s.keySpans = s.keySpans[:0]
	base := 1 + lipgloss.Width(left)
	for i, h := range hints {
		start := base + starts[i]
		end := base + lipgloss.Width(strings.Join(hints[:i+1], " · "))
		s.keySpans = append(s.keySpans, keySpan{start: start, end: end, hint: h})
	}
	lw := lipgloss.Width(left) + lipgloss.Width(txt)
	gap := max(s.width-1-1-lw-pw, 1)
	return ansi.Truncate(" "+left+txt+strings.Repeat(" ", gap)+pos+" ", s.width, "")
}
