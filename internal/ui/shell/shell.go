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
	"strconv"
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
	toastOut      float64 // toast fade-out progress, 0..1
	entranceFrac  float64
	logoP         float64 // sidebar mark entrance progress, 0..1
	entranceGhost bool

	// navTop is the screen row (0-indexed, in the full frame) of the first nav
	// item, recorded during renderSidebar for mouse hit-testing.
	navTop int
	// navRowItem maps each sidebar row (from navTop) to its nav index, or -1
	// for a group header; recorded during renderSidebar.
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

// groupHeaders reports whether the sidebar draws group headers in height rows:
// some item names a group and every item plus every header fits.
func (s *Shell) groupHeaders(height int) bool {
	headers, prev := 0, ""
	for _, n := range s.nav {
		if n.Group != "" && n.Group != prev {
			headers++
		}
		prev = n.Group
	}
	return headers > 0 && len(s.nav)+headers <= height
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

// InDialog reports whether screen cell (x, y) is inside the currently-open
// dialog box. It mirrors the centering used when the dialog layer is drawn.
func (s *Shell) InDialog(x, y int) bool {
	if s.dialogTitle == "" && s.dialogBody == "" {
		return false
	}
	dlg := s.renderDialog()
	dw, dh := lipgloss.Width(dlg), lipgloss.Height(dlg)
	dx, dy := s.dialogOrigin(dw, dh)
	return x >= dx && x < dx+dw && y >= dy && y < dy+dh
}

// OverlayOrigin is the top-left screen cell of a w x h overlay (dialog,
// palette or help) centred in the whole window. An overlay larger than the
// window sits at the edge, never at a negative offset.
func (s *Shell) OverlayOrigin(w, h int) (int, int) {
	return max((s.width-w)/2, 0), max((s.height-h)/2, 0)
}

// dialogOrigin is the top-left screen cell of the dialog box: centred, but
// never above the first body row (the top bar stays visible) and never so low
// that it runs into the status row.
func (s *Shell) dialogOrigin(w, h int) (int, int) {
	x, y := s.OverlayOrigin(w, h)
	y = min(y, s.height-statusHeight-h)
	return x, max(y, s.topRows())
}

// SetTop sets the pre-styled text beside the badge (left) and at the far right
// (right) of the plain top bar and the main heading's right-aligned counter.
// SetTopBar's pills take precedence over right.
func (s *Shell) SetTop(left, right, mainMeta string) {
	s.topLeft, s.topRight, s.mainMeta = left, right, mainMeta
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

// SetToastMotion sets the toast's slide-in (1 = settled) and fade-out
// (0 = fully visible) progress.
func (s *Shell) SetToastMotion(in, out float64) { s.toastIn, s.toastOut = in, out }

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

// SetDialog sets (or clears, when both title and body are empty) the centered
// modal dialog. The title is chrome and is folded to ASCII with glyphs off; the
// body is not, since it carries server data. Callers fold their own chrome
// with icons.ASCII where they build the body.
func (s *Shell) SetDialog(title, body string, accent ...color.Color) {
	s.dialogTitle, s.dialogBody, s.dialogAccent = icons.ASCII(title), body, style.Primary
	s.dialogFooter = ""
	s.dialogWide = false
	if len(accent) > 0 && accent[0] != nil {
		s.dialogAccent = accent[0]
	}
}

// SetDialogScroll sets how many body lines the dialog is scrolled by when its
// content is taller than the terminal. It is clamped when drawn, and applies to
// the current dialog only until the next SetDialogScroll.
func (s *Shell) SetDialogScroll(off int) { s.dialogScroll = off }

// SetDialogFooter pins footer (a key-hint line) as the last lines inside the
// current dialog: a body taller than the terminal scrolls above it, never
// over it. Call it after SetDialog, which clears it.
func (s *Shell) SetDialogFooter(footer string) { s.dialogFooter = icons.ASCII(footer) }

// scrollCue is the hint a scrolling dialog appends to its footer line.
const scrollCue = "↑↓ pgup/pgdn scroll"

// dialogLayout is the rows a dialog's box is made of: whether its body
// scrolls, how many body rows it shows, and the footer line under them.
type dialogLayout struct {
	scrolling           bool
	titleGap, footerGap int
	bodyRows            int
	footerRows          int // wrapped footer lines, spacer excluded; 0 = no footer
}

// layoutFor lays the box out with footerLines footer rows (none when footer is
// empty). The blank above the footer and the blank under the title are the
// first rows given up (in that order) when the box would not fit the body
// area with at least need body rows.
func (s *Shell) layoutFor(footer string, footerLines, need int) dialogLayout {
	need = max(need, 1)
	l := dialogLayout{titleGap: 1, footerGap: 1, footerRows: footerLines}
	fixed := 2 // border
	if s.dialogTitle == "" {
		l.titleGap = 0
	} else {
		fixed++
	}
	if footer == "" {
		l.footerGap = 0
	} else {
		fixed += footerLines
	}
	if s.bodyHeight()-fixed-l.titleGap-l.footerGap < need {
		l.footerGap = 0
	}
	if s.bodyHeight()-fixed-l.titleGap-l.footerGap < need {
		l.titleGap = 0
	}
	l.bodyRows = max(s.bodyHeight()-fixed-l.titleGap-l.footerGap, 1)
	return l
}

// layout is the box for body. A body taller than its rows scrolls, and the
// scroll cue then rides on the footer line (the footer itself, or the cue
// alone when there is none) so the body keeps every row. The footer is sized
// for its widest form, with " · N more" at the largest N, so the box does not
// change height while scrolling.
func (s *Shell) layout(body string) dialogLayout {
	n := strings.Count(s.wrapDialogBody(body), "\n") + 1
	l := s.layoutFor(s.dialogFooter, s.footerLines(), n)
	if n <= l.bodyRows {
		return l
	}
	l = s.layoutFor(scrollCue, s.wrappedRows(s.scrollFooter(n, n)), 3)
	l.scrolling = true
	return l
}

// scrollFooter is the footer line of a scrolling dialog of total body lines
// with more lines below. With no footer of its own, the cue shortens to
// "↑↓ scroll" when the full cue and the largest " · N more" would wrap.
func (s *Shell) scrollFooter(more, total int) string {
	footer := s.dialogFooter
	if footer == "" {
		cue := scrollCue
		widest := icons.ASCII(cue) + " · " + strconv.Itoa(total) + " more"
		if ansi.StringWidth(widest) > max(s.dialogOuterWidth(s.dialogWide)-6, 1) {
			cue = "↑↓ scroll"
		}
		footer = style.Faint.Render(icons.ASCII(cue))
	}
	if more <= 0 {
		return footer
	}
	return footer + style.Faint.Render(" · "+strconv.Itoa(more)+" more")
}

func (s *Shell) wrappedRows(text string) int {
	return strings.Count(s.wrapDialogFooter(text), "\n") + 1
}

// footerLines is the wrapped rows of the pinned footer, 0 without one.
func (s *Shell) footerLines() int {
	if s.dialogFooter == "" {
		return 0
	}
	return s.wrappedRows(s.dialogFooter)
}

// DialogFooterRows is the rows a footer takes inside the dialog (its wrapped
// lines plus the spacer), so a caller can size the content above it.
func (s *Shell) DialogFooterRows(footer string) int {
	return strings.Count(s.wrapDialogFooter(icons.ASCII(footer)), "\n") + 2
}

// wrapDialogFooter wraps a key-hint footer between actions only.
func (s *Shell) wrapDialogFooter(footer string) string {
	return WrapHint(footer, max(s.dialogOuterWidth(s.dialogWide)-6, 1))
}

// wrapDialogBody wraps body to the dialog's interior, so scrolling counts the
// rows the box really draws rather than the source lines.
func (s *Shell) wrapDialogBody(body string) string {
	w := max(s.dialogOuterWidth(s.dialogWide)-6, 1)
	lines := strings.Split(body, "\n")
	for i, l := range lines {
		// A word wider than the dialog (an object#relation@user tuple in a
		// server error) may break after a separator; a plain wrap would cut it
		// at the first column that runs out, inside a name.
		bp := ""
		for _, f := range strings.Fields(l) {
			if ansi.StringWidth(f) > w {
				bp = "/#@"
				break
			}
		}
		lines[i] = ansi.Wrap(l, w, bp)
	}
	return strings.Join(lines, "\n")
}

// DialogMaxScroll is the furthest SetDialogScroll can usefully go for body,
// zero when it fits.
func (s *Shell) DialogMaxScroll(body string) int {
	l := s.layout(body)
	if !l.scrolling {
		return 0
	}
	return strings.Count(s.wrapDialogBody(body), "\n") + 1 - l.bodyRows
}

// DialogBodyLines is body wrapped the way the dialog draws it, one entry per
// row, so a caller can inspect what a scroll offset would show.
func (s *Shell) DialogBodyLines(body string) []string {
	return strings.Split(s.wrapDialogBody(body), "\n")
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
		// Dim the base frame into a scrim behind the dialog. The whole body
		// area is blanked: a sliver of the sidebar or pane peeking out around
		// the box reads as a rendering fault, not as depth. The top bar and
		// the status row stay, dimmed.
		lines := strings.Split(ansi.Strip(base), "\n")
		for y := s.topRows(); y < min(s.topRows()+s.bodyHeight(), len(lines)); y++ {
			lines[y] = strings.Repeat(" ", s.width)
		}
		dimStyle := lipgloss.NewStyle().Foreground(style.Blend(style.Fg, style.Faintc, s.dialogP))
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

// renderDialog draws the modal box: a rounded panel bordered in the dialog accent (the
// theme primary unless the caller set one), with the accent-coloured title bold above the body. The interior is flat (base surface) — the active
// form field carries the only highlight; the dimmed scrim gives the modal its
// depth.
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
	body := s.dialogBody
	l := s.layout(body)
	footer := s.dialogFooter
	if l.scrolling {
		lines := strings.Split(s.wrapDialogBody(body), "\n")
		off := min(max(s.dialogScroll, 0), len(lines)-l.bodyRows)
		body = strings.Join(lines[off:off+l.bodyRows], "\n")
		footer = s.scrollFooter(len(lines)-off-l.bodyRows, len(lines))
	}
	if footer != "" {
		wrapped := s.wrapDialogFooter(footer)
		// Padded to the widest footer, so the box keeps its height at every offset.
		pad := strings.Repeat("\n", max(l.footerRows-(strings.Count(wrapped, "\n")+1), 0))
		body += strings.Repeat("\n", 1+l.footerGap) + wrapped + pad
	}
	if s.dialogTitle == "" {
		return lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).BorderForeground(accent).
			BorderBackground(style.BgBase).Background(style.BgBase).
			Width(dw).Padding(0, 2).
			Render(solidify(body, style.BgBase))
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(accent).
		BorderBackground(style.BgBase).Background(style.BgBase).
		Width(dw).Padding(0, 2).
		Render(solidify(title+strings.Repeat("\n", 1+l.titleGap)+body, style.BgBase))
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
	// With both gap rows (border 2, title+blank 2, footer spacer 2) the budget
	// is bodyHeight-6. layout gives the gaps up before it scrolls, so a short
	// terminal may spend them on up to 3 content rows. A caller whose title or
	// footer takes more than one row each subtracts the extra (DialogFooterRows).
	h := max(s.bodyHeight()-6, min(s.bodyHeight()-4, 3))
	if h < 1 {
		h = 1
	}
	return w, h
}

// DialogBodyRows is the most body rows a dialog can show once it has given up
// its gap rows and has no pinned footer: the room a self-windowing dialog
// (a picker, the palette) may fill without the shell scrolling it. titled
// says whether the dialog has a title row.
func (s *Shell) DialogBodyRows(titled bool) int {
	fixed := 2
	if titled {
		fixed++
	}
	return max(s.bodyHeight()-fixed, 1)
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
	headers := s.groupHeaders(height)
	s.navRowItem = s.navRowItem[:0]
	prev := ""
	for i, n := range s.nav {
		if headers && n.Group != "" && n.Group != prev {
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

	label := lipgloss.NewStyle().Bold(true).Foreground(style.Fg).Render("OpenFGA")
	labelW := lipgloss.Width("OpenFGA")
	if ver := strings.TrimSpace(s.version); ver != "" {
		label += " " + lipgloss.NewStyle().Foreground(style.Faintc).Render(ver)
		labelW += 1 + lipgloss.Width(ver)
	}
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

// TopSeg is one top-bar pill: an icon and its text.
type TopSeg struct{ Icon, Text string }

// ConnState is the connection pill's state; the zero value shows no pill.
type ConnState int

const (
	ConnNone    ConnState = iota // no connection pill
	ConnOnline                   // green pill, the dot breathes
	ConnOffline                  // red pill (disconnected)
	ConnLost                     // red pill (connection lost)
)

// TopBar describes the right side of the top bar as pills: profile, store and
// model, then the connection pill. Suffix trails the model ID (such as
// " (latest)") and survives truncation of the ID itself.
type TopBar struct {
	Profile, Store, Model TopSeg
	Suffix                string
	Busy                  bool
	// Conn is the connection state and ConnLabel its words ("connected"); the
	// words are the first thing the pill gives up when width runs short, the
	// dot stays. ConnPhase (0..1) drives the online dot's breathing.
	Conn      ConnState
	ConnLabel string
	ConnPhase float64
}

// connPill is the connection pill: dark text on the theme's green (online) or
// red, plain faint text under mono. short drops the words, leaving the dot.
func connPill(t *TopBar, short bool) string {
	collapsed := short || t.ConnLabel == ""
	mark := icons.I().Dot
	if collapsed && t.Conn != ConnOnline {
		// Collapsed to the mark alone, the mark itself says the state; glyphs
		// off already gives the dot and the cross their ASCII forms.
		mark = "✕"
		if icons.Current() == icons.ModeOff {
			mark = icons.I().Cross
		}
	}
	rest := " "
	if !collapsed {
		rest = " " + t.ConnLabel + " "
	}
	if style.Active.Name == "mono" {
		if t.Conn == ConnOnline {
			return lipgloss.NewStyle().Reverse(true).Render(" " + mark + rest)
		}
		return style.Faint.Render(" " + mark + rest)
	}
	bg := style.Red
	if t.Conn == ConnOnline {
		bg = style.Connected
	}
	base := lipgloss.NewStyle().Bold(true).Foreground(style.OnAccent).Background(bg)
	dot := base
	if t.Conn == ConnOnline {
		// The dark dot fades toward the pill so the breathing stays visible.
		k := 0.55 * (0.5 - 0.5*math.Cos(2*math.Pi*t.ConnPhase))
		dot = dot.Foreground(style.Blend(style.OnAccent, bg, k))
	}
	return base.Render(" ") + dot.Render(mark) + base.Render(rest)
}

// SetTopBar sets the pill-based top bar; it takes precedence over the plain
// right text of SetTop.
func (s *Shell) SetTopBar(t TopBar) { s.topBar = &t }

// crumb is a breadcrumb segment: "icon text" in the segment's colour, or plain
// faint text under mono.
func crumb(seg TopSeg, fg color.Color) string {
	text := strings.TrimSpace(seg.Icon + " " + seg.Text)
	if style.Active.Name == "mono" {
		return style.Faint.Render(text)
	}
	return lipgloss.NewStyle().Foreground(fg).Render(text)
}

// topFit is one step of the top bar's shrink order: how far the right side has
// been squeezed. The zero value is the full, untruncated bar.
type topFit struct {
	modelMax, storeMax int // 0 = untruncated
	shortConn          bool
	noStore, noProfile bool
	noModel            bool
}

// topBarRightFor renders the breadcrumb and connection pill for one shrink step.
func (s *Shell) topBarRightFor(f topFit) (string, []crumbSpan) {
	t := s.topBar
	cut := func(txt string, n int) string {
		if n > 0 {
			return ansi.Truncate(txt, n, "…")
		}
		return txt
	}
	store := TopSeg{t.Store.Icon, cut(t.Store.Text, f.storeMax)}
	if t.Busy && store.Text != "" {
		store.Text += " " + icons.ASCII("●")
	}
	// A segment with no text is left out, so a caller without a profile or a
	// store (the mappings workspace) shows only the pills it has.
	var segs []string
	var spans []crumbSpan
	x := 0
	add := func(name, text string) {
		if len(segs) > 0 {
			x += 3 // the " › " separator
		}
		w := lipgloss.Width(text)
		spans = append(spans, crumbSpan{name: name, start: x, end: x + w})
		x += w
		segs = append(segs, text)
	}
	if t.Profile.Text != "" && !f.noProfile {
		add("profile", crumb(t.Profile, style.Secondary))
	}
	if store.Text != "" && !f.noStore {
		add("store", crumb(store, style.Violet))
	}
	if t.Model.Text != "" && !f.noModel {
		add("model", crumb(TopSeg{t.Model.Icon, cutModelID(t.Model.Text, f.modelMax) + t.Suffix}, style.Orange))
	}
	sep := " › "
	if icons.Current() == icons.ModeOff {
		sep = " > " // glyphs off: plain ASCII, same width
	}
	right := strings.Join(segs, style.Faint.Render(sep))
	if t.Conn != ConnNone {
		if right != "" {
			right += " "
		}
		right += connPill(t, f.shortConn)
	}
	return right, spans
}

// crumbSpan is one rendered breadcrumb segment's columns, relative to the
// start of the bar's right side.
type crumbSpan struct {
	name       string
	start, end int
}

// BreadcrumbHit returns which top-bar segment ("profile", "store" or "model")
// is at screen cell (x, y), or "" when the click missed or the segment was
// dropped for width. It reads the layout renderTopBar draws.
func (s *Shell) BreadcrumbHit(x, y int) string {
	if y != 0 || s.topBar == nil {
		return ""
	}
	_, spans, origin := s.layoutTopBar()
	for _, sp := range spans {
		if x >= origin+sp.start && x < origin+sp.end {
			return sp.name
		}
	}
	return ""
}

// topBarBadge is the app badge. The CLI version is shown under the sidebar
// mark, not here.
func (s *Shell) topBarBadge() string {
	text := "openfga"
	if mark := icons.I().Brand; mark != "" {
		text = mark + " " + text
	}
	return badge(text, style.Primary)
}

// BadgeWidth is the width of the top bar's app badge.
func (s *Shell) BadgeWidth() int { return lipgloss.Width(s.topBarBadge()) }

// renderTopBar is row 0: the app badge on the left and the profile, store and
// model pills plus connection status on the right. When width runs short the
// bar gives up, in order: the word "connected" (the dot stays), the model ID down to a floor, the store name
// down to a floor, the store pill, the profile pill and the model pill. A pill
// is never cut mid-way, and the bar never wraps.
func (s *Shell) renderTopBar() string {
	if s.topBar == nil {
		return s.renderTopBarPlain()
	}
	line, _, _ := s.layoutTopBar()
	return line
}

// layoutTopBar renders the pill bar and returns its line, the breadcrumb
// segment spans and the screen column where the right side starts. Drawing and
// hit-testing both go through it, so they cannot drift.
func (s *Shell) layoutTopBar() (string, []crumbSpan, int) {
	room := s.width - 2 // one margin column each side
	bd := s.topBarBadge()
	fits := func(right string) bool { return lipgloss.Width(bd)+1+lipgloss.Width(right) <= room }
	right, spans := s.topBarRightFor(topFit{})
	pick := func(f topFit) bool {
		right, spans = s.topBarRightFor(f)
		return fits(right)
	}
	modelW := lipgloss.Width(s.topBar.Model.Text)
	storeW := lipgloss.Width(s.topBar.Store.Text)
	done := fits(right)
	f := topFit{shortConn: true}
	if !done {
		done = pick(f)
	}
	for f.modelMax = modelW - 1; !done && f.modelMax >= 9; f.modelMax-- {
		done = pick(f)
	}
	if !done {
		f.modelMax = min(modelW, 9)
	}
	for f.storeMax = storeW - 1; !done && f.storeMax >= 4; f.storeMax-- {
		done = pick(f)
	}
	for _, drop := range []func(*topFit){
		func(f *topFit) { f.noStore = true },
		func(f *topFit) { f.noProfile = true },
		func(f *topFit) { f.noModel = true },
	} {
		if done {
			break
		}
		drop(&f)
		done = pick(f)
	}
	gap := max(room-lipgloss.Width(bd)-lipgloss.Width(right), 1)
	line := ansi.Truncate(" "+bd+strings.Repeat(" ", gap)+right+" ", s.width, "")
	return line, spans, 1 + lipgloss.Width(bd) + gap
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
	left := s.topBarBadge() + rest
	left = ansi.Truncate(left, avail, "…")
	gap := max(s.width-1-lipgloss.Width(left)-rw, 1)
	return ansi.Truncate(" "+left+strings.Repeat(" ", gap-1)+right+" ", s.width, "")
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

// maxStatusHints caps the footer's keycaps so the bar stays calm.
const maxStatusHints = 3

const helpHint = "? help"

// moreHint stands in for helpHint when the footer has had to hide hints, so the
// bar says so instead of dropping them silently. It is the same width, so no
// span moves, and "?" still opens the help that lists every key.
const moreHint = "? more"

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

// markMore swaps "? help" for "? more" in a hint list that has lost hints.
func markMore(hints []string) []string {
	out := append([]string{}, hints...)
	for i, h := range out {
		if h == helpHint {
			out[i] = moreHint
		}
	}
	return out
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
	if len(s.actions) > 0 {
		return s.renderStatusActions()
	}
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
			key, desc, _ := strings.Cut(icons.ASCII(h), " ")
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
	dropped := false
	for lipgloss.Width(txt) > avail {
		next := dropLowestHint(hints)
		if len(next) == len(hints) {
			break
		}
		hints, dropped = next, true
		txt, starts = render(hints)
	}
	if dropped {
		hints = markMore(hints)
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
		end := base + lipgloss.Width(icons.ASCII(strings.Join(hints[:i+1], " · ")))
		s.keySpans = append(s.keySpans, keySpan{start: start, end: end, hint: h})
	}
	lw := lipgloss.Width(left) + lipgloss.Width(txt)
	gap := max(s.width-1-1-lw-pw, 1)
	return ansi.Truncate(" "+left+txt+strings.Repeat(" ", gap)+pos+" ", s.width, "")
}

// fitPosition shortens a footer position text of " · "-separated segments to
// at most max cells by dropping whole segments from the right; it is empty
// when not even the first segment fits.
func fitPosition(pos string, max int) string {
	for lipgloss.Width(pos) > max {
		i := strings.LastIndex(pos, " · ")
		if i < 0 {
			return ""
		}
		pos = pos[:i]
	}
	return pos
}

// renderStatusActions draws the footer when actions are set: mode chip, the
// actions, then the exit hint and "? help" from Status.Keys on the right, then
// the position. Actions drop from the right, whole pairs, before the exit hint
// or help are touched.
func (s *Shell) renderStatusActions() string {
	left := ""
	if s.status.Mode != "" {
		left = badge(s.status.Mode, style.Primary) + " "
	}
	var right []string
	for _, k := range s.status.Keys {
		if isExitHint(k) {
			right = append(right, k)
			break
		}
	}
	for _, k := range s.status.Keys {
		if k == helpHint {
			right = append(right, k)
			break
		}
	}
	// buildRight lays out the right-hand block and its per-key column offsets.
	buildRight := func(right []string) (txt string, starts, ends []int) {
		var parts []string
		rx := 0
		for i, h := range right {
			key, desc, _ := strings.Cut(icons.ASCII(h), " ")
			if desc == "" && key == "esc" {
				desc = "back"
			}
			seg := lipgloss.NewStyle().Foreground(style.Muted).Render(key)
			if desc != "" {
				seg += " " + style.Faint.Render(desc)
			}
			if i > 0 {
				rx += 3
			}
			starts = append(starts, rx)
			rx += lipgloss.Width(seg)
			ends = append(ends, rx)
			parts = append(parts, seg)
		}
		return strings.Join(parts, style.Faint.Render(" · ")), starts, ends
	}
	rtxt, rstarts, rends := buildRight(right)
	rw := lipgloss.Width(rtxt)
	// The position is dropped whole, segment by segment from the right, rather
	// than left to be cut mid-word by the final truncation: the narrowest line
	// is the margins, the left chip, one gap, the right block, the two cells
	// before the position and the position itself.
	pos := style.Faint.Render(fitPosition(s.status.Position, s.width-lipgloss.Width(left)-rw-5))
	pw := lipgloss.Width(pos)

	segs := make([]string, len(s.actions))
	widths := make([]int, len(s.actions))
	for i, a := range s.actions {
		key, label := icons.ASCII(a.Key), icons.ASCII(a.Label)
		segs[i] = lipgloss.NewStyle().Foreground(style.Primary).Render(key) + " " +
			lipgloss.NewStyle().Foreground(style.Muted).Render(label)
		widths[i] = lipgloss.Width(key) + 1 + lipgloss.Width(label)
	}
	// 2 margin cells, 2 between actions and the right block, 2 before the position.
	room := s.width - 2 - lipgloss.Width(left) - rw - 2
	if pw > 0 {
		room -= pw + 2
	}
	extra := strings.TrimSpace(s.status.Spinner + " " + s.status.Left)
	ew := 0
	if extra != "" {
		ew = lipgloss.Width(extra)
	}
	// Actions drop first (whole pairs, from the right); then the status text
	// is truncated.
	need := func(n int) int {
		w := ew
		for i := 0; i < n; i++ {
			if i > 0 || ew > 0 {
				w += 2
			}
			w += widths[i]
		}
		return w
	}
	n := len(segs)
	for n > 0 && need(n) > room {
		n--
	}
	if ew > room {
		extra = ansi.Truncate(extra, max(room, 0), "…")
	}
	if n < len(segs) {
		// Same width as "? help", so rw and every span above stay valid.
		right = markMore(right)
		rtxt, rstarts, rends = buildRight(right)
	}
	if extra != "" {
		extra = style.Faint.Render(extra)
	}

	s.statusRow = s.height - 1
	s.keySpans = s.keySpans[:0]
	base := 1 + lipgloss.Width(left)
	x := base + lipgloss.Width(extra)
	for i := 0; i < n; i++ {
		if i > 0 || extra != "" {
			x += 2
		}
		s.keySpans = append(s.keySpans, keySpan{start: x, end: x + widths[i], hint: s.actions[i].Key + " " + s.actions[i].Label})
		x += widths[i]
	}
	atxt := strings.Join(segs[:n], "  ")
	if extra != "" && n > 0 {
		atxt = extra + "  " + atxt
	} else {
		atxt = extra + atxt
	}

	tail := 1
	if pw > 0 {
		tail = pw + 3
	}
	rbase := s.width - tail - rw
	if pw == 0 {
		rbase = s.width - 1 - rw
	}
	for i, h := range right {
		s.keySpans = append(s.keySpans, keySpan{start: rbase + rstarts[i], end: rbase + rends[i], hint: h})
	}
	gap := max(rbase-base-lipgloss.Width(atxt), 1)
	line := " " + left + atxt + strings.Repeat(" ", gap) + rtxt
	if pw > 0 {
		line += "  " + pos
	}
	return ansi.Truncate(line+" ", s.width, "")
}

// EmptyState renders a "nothing here" pane exactly h lines of w cells: a
// centred block (icon, blank, title, hint) sitting at about 40% of the height.
// A hint that starts with a "[k]" token shows k as a keycap. Panes too small
// for the block (h < 5 or w < 24) get the title alone on one faint line.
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
	if h < 5 || w < 24 {
		block = []string{pad(style.Faint.Render(title))}
	} else {
		if icon != "" {
			block = append(block, center(lipgloss.NewStyle().Foreground(style.Muted).Render(icon)), center(""))
		}
		block = append(block, center(lipgloss.NewStyle().Bold(true).Foreground(style.Muted).Render(title)))
		if hint != "" {
			block = append(block, center(emptyHint(hint)))
		}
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
