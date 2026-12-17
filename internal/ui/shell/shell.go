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
	"github.com/sergiught/openfga-cli/internal/ui/logo"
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
	Profile string   // filled identity chip, shown first (empty = none)
	Mode    string   // filled keyword chip, e.g. "CHECK" (empty = none)
	Store   string   // raised chip (empty = none)
	Model   string   // raised chip (empty = none)
	Spinner string   // prepended to Left when non-empty
	Left    string   // free status text
	Keys    []string // right-aligned keycaps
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
	if s.Collapsed() || x >= s.sidebarOccupied() {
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
	y := 2
	if s.Collapsed() {
		y = 3 // the collapsed tab strip adds one row above the header
	}
	return s.sidebarOccupied() + 1, y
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
	h := s.height - statusHeight
	if h < 1 {
		h = 1
	}
	return h
}

// MainSize returns the drawable interior for main-pane content: the pane is
// flat (1-col margins, header + blank row) — no border rows or columns.
func (s *Shell) MainSize() (int, int) {
	w := s.width - s.sidebarOccupied() - 2 // margins
	if w < 1 {
		w = 1
	}
	h := s.bodyHeight() - 2 // header + blank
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
		s.composeTop(body)+"\n"+s.renderStatus(),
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
			lipgloss.JoinHorizontal(lipgloss.Top,
				strings.Repeat(" ", s.sidebarOccupied()), s.renderMain(body)),
			s.renderStatus(),
		)
		rest = clampFrame(rest, s.width, s.height)
		layers = append(layers,
			lipgloss.NewLayer(rest).X(0).Y(0).Z(0),
			lipgloss.NewLayer(s.renderSidebar(body)).X(-off).Y(0).Z(1),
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
	inner := w - 2
	var b strings.Builder
	// Brand row: a slim drifting wordmark with the version, then a constant dim
	// gradient hairline directly beneath it.
	b.WriteString(logo.Slim(s.version, inner, s.drift) + "\n")
	b.WriteString(dimRule(inner) + "\n")
	// The context lines carry the same 1-col horizontal padding that a keyless
	// nav row opens with, so their icon (e.g. the connection dot) aligns with
	// the tab icons in that case. A nav row with a Key prefix shifts its icon
	// right by the "[k]" width and no longer lines up with the context lines.
	for _, line := range s.context {
		b.WriteString(lipgloss.NewStyle().Padding(0, 1).Render(line) + "\n")
	}
	b.WriteString("\n")
	// Record the row where the nav list starts, for mouse hit-testing. The
	// sidebar is the first element in the frame, so this row is also the
	// absolute screen row.
	s.navTop = strings.Count(b.String(), "\n")
	badgeW := 4 // fixed, so every badge ends in the same column on every screen
	for _, n := range s.nav {
		if n.Badge != "" {
			badgeW = max(badgeW, lipgloss.Width(n.Badge)+1)
		}
	}
	pill := s.pillRow()
	for i, n := range s.nav {
		b.WriteString(s.renderNav(n, i == pill, inner, badgeW) + "\n")
	}
	content := b.String()
	footer := s.footer
	gap := height - lipgloss.Height(content) - 1
	if gap > 0 {
		content += strings.Repeat("\n", gap)
	}
	content += footer
	// Truncate each line to the interior width (Width(w) includes the 2 padding
	// cols in lipgloss v1) so long store names/IDs never wrap and push rows down.
	content = fitLines(content, w-2)
	// Cap to the available height: lipgloss's Height() only pads content that's
	// shorter than requested, it never truncates content that's taller (the
	// block wordmark + context + nav can easily exceed a short terminal's
	// budget), which would silently grow the sidebar past `height` and push the
	// status bar off the bottom of the frame.
	if lines := strings.Split(content, "\n"); len(lines) > height {
		content = strings.Join(lines[:height], "\n")
	}

	// The sidebar sits on the darker panel surface (a no-op under mono).
	return style.PaintBg(padBlock(content, w, height), style.BgPanel)
}

// pillRow is the nav row carrying the pill: the gliding row when a glide is
// set, else the active item (-1 when none).
func (s *Shell) pillRow() int {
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

// renderNav renders one nav row exactly width cells wide. The active row is a
// soft gradient pill spanning the whole row with its badge muted inside it;
// an inactive row is muted text with its badge in the same right-hand column.
func (s *Shell) renderNav(n NavItem, pill bool, width, badgeW int) string {
	label := strings.TrimSpace(n.Icon + " " + n.Label)
	// The key prefix sits outside the pill/padding, immediately before it, and
	// deliberately carries no trailing space of its own: the pill's bar and the
	// inactive row's leading space already act as the separator.
	// style.Keycap is intentionally not used here: it paints a BgRaised
	// background that would fight the active row's gradient pill.
	var prefix string
	if n.Key != "" {
		prefix = style.Faint.Render("[" + n.Key + "]")
	}
	rowW := max(width-lipgloss.Width(prefix), 0)
	if pill {
		return prefix + style.SoftPillTrail(label, n.Badge, rowW)
	}
	labelW := max(rowW-badgeW-1, 0)
	text := ansi.Truncate(" "+label, labelW, "…")
	text += strings.Repeat(" ", max(labelW-lipgloss.Width(text), 0))
	out := prefix + lipgloss.NewStyle().Foreground(style.Muted).Render(text)
	if badgeW > 0 {
		badge := ansi.Truncate(n.Badge, badgeW-1, "")
		out += strings.Repeat(" ", badgeW-lipgloss.Width(badge)) + lipgloss.NewStyle().Foreground(style.Muted).Render(badge) + " "
	}
	return out
}

// dimRule is the sidebar header's hairline: a constant dim cyan-to-mint fade.
func dimRule(w int) string {
	c0, c1, ok := style.GradientEnds()
	if !ok {
		return style.Faint.Render(strings.Repeat("─", w))
	}
	a, z := style.Blend(style.BgPanel, c0, 0.4), style.Blend(style.BgPanel, c1, 0.1)
	var b strings.Builder
	for i := range w {
		k := float64(i) / float64(max(w-1, 1))
		b.WriteString(lipgloss.NewStyle().Foreground(style.Blend(a, z, k)).Render("─"))
	}
	return b.String()
}

func (s *Shell) renderMain(height int) string {
	// Flat main pane: a section header + hairline rule over left-aligned
	// content, on the shared base background. Structure comes from typography
	// and whitespace; dialogs are the only boxed surface.
	mainTotal := s.width - s.sidebarOccupied()
	if mainTotal < 6 {
		mainTotal = 6
	}
	innerW := mainTotal - 2 // 1-col margin each side
	var header string
	if style.Active.Name == "mono" {
		header = style.SectionHeader(s.mainTitle, innerW)
		if s.focus == FocusPanel {
			// Under the mono theme the Primary focus tint collapses to no color, so
			// add a caret marker to keep the focused panel distinguishable.
			header = style.SectionHeaderFocused("▸ "+s.mainTitle, innerW)
		}
	} else {
		header = glassHeader(s.mainTitle, innerW, s.focus == FocusPanel)
	}
	body := fitLines(s.mainBody, innerW)
	if s.entranceGhost {
		body = lipgloss.NewStyle().Foreground(style.Faintc).Render(ansi.Strip(body))
	}
	content := header + "\n\n" + body
	// When the sidebar is hidden, prepend a compact tab strip so the section
	// context (and the other sections) stay visible.
	if s.Collapsed() {
		content = s.navStrip(innerW) + "\n" + content
	}
	block := padBlock(content, mainTotal, height)
	if s.Collapsed() {
		if style.Active.Name == "mono" {
			return block
		}
		return style.PaintBg(block, style.BgBase)
	}
	if style.Active.Name == "mono" {
		// Plain text edge: the divider has no colour to fade, but the panes
		// still need a line between them.
		lines := strings.Split(block, "\n")
		for i, ln := range lines {
			lines[i] = "│" + ansi.TruncateLeft(ln, 1, "")
		}
		return strings.Join(lines, "\n")
	}
	block = style.PaintBg(block, style.BgBase)
	// A 1-column glass edge down the left of the main pane (in place of its
	// padding cell, so nothing shifts) separates it from the sidebar panel,
	// fading from cyan over its top rows into a slate hairline, the same lerp
	// as the rule under the wordmark.
	lines := strings.Split(block, "\n")
	for i, ln := range lines {
		k := min(float64(i)/dividerFadeRows, 1)
		c := style.Blend(style.Blend(style.BgBase, style.Primary, 0.6), style.BgHighlight, k)
		edge := lipgloss.NewStyle().Foreground(c).Background(style.BgBase).Render("▏")
		lines[i] = edge + ansi.TruncateLeft(ln, 1, "")
	}
	return strings.Join(lines, "\n")
}

// glassHeader is the main pane's section header: the title on a tinted strip
// that runs the pane's width, over a gentle gradient rule that fades out. The
// strip and title brighten while the panel owns focus.
func glassHeader(title string, width int, focused bool) string {
	// The title wears the same Primary on every screen; only the strip's tint
	// brightens with focus.
	tint := style.Blend(style.BgBase, style.Primary, 0.13)
	tc := style.Primary
	if focused {
		tint = style.Blend(style.BgBase, style.Primary, 0.2)
	}
	t := ansi.Truncate(" "+title+" ", width, "…")
	out := lipgloss.NewStyle().Bold(true).Foreground(tc).Background(tint).Render(t)
	rem := width - lipgloss.Width(t)
	if rem <= 0 {
		return out
	}
	c0, c1, _ := style.GradientEnds()
	hi := style.Blend(style.BgBase, c0, 0.55)
	lo := style.Blend(style.BgBase, c1, 0.4)
	var b strings.Builder
	b.WriteString(out)
	for i := range rem {
		k := float64(i) / float64(max(rem-1, 1))
		fg := style.Blend(style.Blend(hi, lo, min(k*2, 1)), style.BgHighlight, max(k*2-1, 0))
		b.WriteString(lipgloss.NewStyle().Foreground(fg).Background(tint).Render("─"))
	}
	return b.String()
}

// padBlock lays content out as a block w columns wide and at least h lines
// tall: each line gets a column of padding on both sides, lines over the
// interior width are truncated, and blank lines fill to h. It replaces a
// lipgloss style with Width, Height and Padding(0, 1), which measured, wrapped
// and aligned every line several times over and dominated a redraw of a large
// terminal; padBlock measures each line once, and its lines are exactly w
// columns, so blocks can be joined side by side without measuring again.
func padBlock(content string, w, h int) string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\t", "    ")
	inner := max(0, w-2)
	lines := strings.Split(content, "\n")
	var b strings.Builder
	b.Grow(len(content) + max(len(lines), h)*(w+1))
	for i := range max(len(lines), h) {
		if i > 0 {
			b.WriteByte('\n')
		}
		ln := ""
		if i < len(lines) {
			ln = lines[i]
		}
		lw := ansi.StringWidth(ln)
		if lw > inner {
			ln, lw = ansi.Truncate(ln, inner, ""), inner
		}
		b.WriteByte(' ')
		b.WriteString(ln)
		b.WriteString(strings.Repeat(" ", max(0, w-1-lw)))
	}
	return b.String()
}

// navStrip renders a one-line horizontal tab strip for the collapsed layout:
// the active section as a labeled pill, the rest as dim icons.
func (s *Shell) navStrip(width int) string {
	segs := make([]string, 0, len(s.nav))
	for _, n := range s.nav {
		if n.Active {
			segs = append(segs, style.GradientPillPhase(strings.TrimSpace(n.Icon+" "+n.Label), s.drift))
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

// capChip wraps a filled chip with powerline end caps when the active icon
// rung provides them; otherwise it returns the plain chip.
func capChip(text string, fg, bg color.Color) string {
	ic := icons.I()
	chip := style.Chip(text, fg, bg)
	if ic.CapL == "" || style.Active.Name == "mono" {
		return chip
	}
	capSt := lipgloss.NewStyle().Foreground(bg)
	return capSt.Render(ic.CapL) + chip + capSt.Render(ic.CapR)
}

// maxStatusHints caps the footer's keycaps so the bar stays calm.
const maxStatusHints = 3

// dividerFadeRows is how many rows the divider takes to fade from cyan to slate.
const dividerFadeRows = 8

// minStatusText is the free text the status bar keeps before it drops the
// model pill to make room.
const minStatusText = 8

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

// keycapChip is style.Keycap with the same rounded caps the segments wear.
func keycapChip(k string) string {
	ic := icons.I()
	kc := style.Keycap(k)
	if ic.CapL == "" || style.Active.Name == "mono" {
		return kc
	}
	capSt := lipgloss.NewStyle().Foreground(style.BgRaised)
	return capSt.Render(ic.CapL) + kc + capSt.Render(ic.CapR)
}

// profileChip is the profile segment: a drifting gradient pill capped with
// the gradient's end colours, or today's plain chip under mono.
func (s *Shell) profileChip() string {
	c0, c1, ok := style.GradientEnds()
	if !ok {
		return capChip(s.status.Profile, style.OnAccent, style.Primary)
	}
	chip := style.GradientPillPhase(s.status.Profile, s.drift)
	ic := icons.I()
	if ic.CapL == "" {
		return chip
	}
	return lipgloss.NewStyle().Foreground(c0).Render(ic.CapL) + chip +
		lipgloss.NewStyle().Foreground(c1).Render(ic.CapR)
}

func (s *Shell) renderStatus() string {
	var segs []string
	if s.status.Profile != "" {
		segs = append(segs, s.profileChip())
	}
	if s.status.Mode != "" {
		segs = append(segs, capChip(s.status.Mode, style.Fg, style.BgRaised))
	}
	if s.status.Store != "" {
		storeBg := style.BgRaised
		if style.Active.Name != "mono" {
			// A faint cyan wash ties the store pill to the profile gradient.
			storeBg = style.Blend(style.BgRaised, style.Primary, 0.14)
		}
		segs = append(segs, capChip(s.status.Store, style.Fg, storeBg))
	}
	txt := s.status.Left
	if s.status.Spinner != "" {
		txt = s.status.Spinner + " " + txt
	}
	hints := StatusHints(s.status.Keys)
	var keys []string
	var right string
	var rw int
	for {
		keys = keys[:0]
		for _, k := range hints {
			keys = append(keys, keycapChip(k))
		}
		right = strings.Join(keys, " ")
		rw = lipgloss.Width(right)
		// Never overflow: shed the lowest-priority hints first.
		next := dropLowestHint(hints)
		if rw <= max(s.width-2, 0) || len(next) == len(hints) {
			break
		}
		hints = next
	}
	// The model pill is the first thing to go when the bar is tight: a cut-off
	// id is useless, while the free text (a count) still says something.
	if s.status.Model != "" {
		model := capChip(s.status.Model, style.Muted, style.BgRaised)
		withModel := strings.Join(append(append([]string{}, segs...), model), " ")
		need := lipgloss.Width(withModel)
		if txt != "" {
			need += 1 + min(lipgloss.Width(txt), minStatusText)
		}
		if need <= max(s.width-rw-2, 0) {
			segs = append(segs, model)
		}
	}
	left := strings.Join(segs, " ")

	// Record each keycap's column span (right-aligned block) and the footer row
	// for mouse hit-testing.
	s.statusRow = s.bodyHeight()
	s.keySpans = s.keySpans[:0]
	kx := s.width - 1 - rw // one-column right margin, shared with the main pane
	for i, k := range hints {
		w := lipgloss.Width(keys[i])
		s.keySpans = append(s.keySpans, keySpan{start: kx, end: kx + w, hint: k})
		kx += w + 1 // + separator space
	}
	// Truncate the (possibly long) status text so the bar fits one line and never
	// wraps; keep the right-side key hints and the profile/mode/store pills
	// whole, so only the free text gives way.
	maxLeft := max(s.width-rw-2, 0)
	if txt != "" {
		room := maxLeft - lipgloss.Width(left) - 1
		if left == "" {
			room = maxLeft
		}
		if room > 0 {
			sep := ""
			if left != "" {
				sep = " "
			}
			left += sep + lipgloss.NewStyle().Foreground(style.Faintc).Render(ansi.Truncate(txt, room, "…"))
		}
	}
	left = ansi.Truncate(left, maxLeft, "…")
	gap := s.width - 1 - lipgloss.Width(left) - rw
	if gap < 1 {
		gap = 1
	}
	line := ansi.Truncate(left+strings.Repeat(" ", gap)+right+" ", s.width, "")
	return style.PaintBg(line, style.BgPanel)
}
