package shell

import (
	"image/color"
	"strconv"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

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

// InBody reports whether screen row y is between the header and the command
// bar, where the sidebar and the panes are.
func (s *Shell) InBody(y int) bool { return y >= topRows && y < s.height-s.bottomRows() }

// DialogBodyOrigin is the screen cell the open dialog's body starts on, for
// mouse hit-testing: past the border and padding, under the title.
func (s *Shell) DialogBodyOrigin() (int, int) {
	dlg := s.renderDialog()
	x, y := s.dialogOrigin(lipgloss.Width(dlg), lipgloss.Height(dlg))
	y++ // the border
	if s.dialogTitle != "" {
		l := s.layout(s.dialogBody)
		y += l.titleRows + l.titleGap
	}
	return x + 3, y
}

// dialogOrigin is the top-left screen cell of the dialog box: centred, but
// never above the first body row (the top bar stays visible) and never so low
// that it runs into the command bar or the status row.
func (s *Shell) dialogOrigin(w, h int) (int, int) {
	x, y := s.OverlayOrigin(w, h)
	y = min(y, s.height-s.bottomRows()-h)
	return x, max(y, topRows)
}

// SetDialog sets (or clears, when both title and body are empty) the centered
// modal dialog. The title is chrome and is folded to ASCII with glyphs off; the
// body is not, since it carries server data. Callers fold their own chrome
// with icons.ASCII where they build the body.
func (s *Shell) SetDialog(title, body string, accent ...color.Color) {
	s.dialogTitle, s.dialogBody, s.dialogAccent = icons.ASCII(title), body, style.Primary
	s.dialogFooter = ""
	s.dialogButtons = nil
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

// SetDialogButtons puts a row of buttons at the foot of the current dialog,
// over its footer: like the footer they stay put while the body scrolls. Call
// it after SetDialog, which clears them.
func (s *Shell) SetDialogButtons(bs []widget.Button) { s.dialogButtons = bs }

// buttonRows are bs at the far end of as many rows of w cells as they need.
func buttonRows(bs []widget.Button, w int) []string {
	if len(bs) == 0 {
		return nil
	}
	rows := strings.Split(widget.ButtonRow(bs, w), "\n")
	for i, row := range rows {
		row = ansi.Truncate(row, w, "…")
		rows[i] = strings.Repeat(" ", max(w-ansi.StringWidth(row), 0)) + row
	}
	return rows
}

// dialogInner is the columns inside a dialog, within its border and padding.
func (s *Shell) dialogInner(wide bool) int { return max(s.dialogOuterWidth(wide)-6, 1) }

// DialogRoom is the width of a dialog with these buttons and this footer under
// a one-row title, and the body rows it shows without scrolling, at least one.
// It answers from its arguments and the window size alone.
func (s *Shell) DialogRoom(bs []widget.Button, footer string, wide bool) (int, int) {
	w := s.dialogInner(wide)
	// 2 of border and the title.
	free := s.bodyHeight() - 3 - len(buttonRows(bs, w))
	if footer != "" {
		// A footer there is no room for is left out.
		if rows := strings.Count(WrapHint(icons.ASCII(footer), w), "\n") + 1; free > rows {
			free -= rows
		}
	}
	// As DialogSize: a blank under the title and one over the buttons, given up
	// for up to 3 rows of body.
	return w, max(free-2, min(free, 3), 1)
}

// scrollCue is the hint a scrolling dialog appends to its footer line.
const scrollCue = "↑↓ pgup/pgdn scroll"

// dialogLayout is the rows a dialog's box is made of: whether its body
// scrolls, and how many rows its title, its body and what is under it take.
type dialogLayout struct {
	scrolling           bool
	titleRows           int
	titleGap, footerGap int
	bodyRows            int
	footerRows          int // button and wrapped footer lines, spacer excluded
	noFooter            bool
}

// layoutFor lays the box out with buttons and footer rows under the body. A box
// that would not fit the body area with need body rows gives up the blank over
// those, then the blank under the title; one that would not fit with a single
// row then cuts the title to one line, leaves the footer out, and at last the
// title. The buttons always stay.
func (s *Shell) layoutFor(buttons, footer, need int) dialogLayout {
	need = max(need, 1)
	l := dialogLayout{titleGap: 1, footerGap: 1, footerRows: buttons + footer}
	if s.dialogTitle == "" {
		l.titleGap = 0
	} else {
		l.titleRows = strings.Count(ansi.Wrap(s.dialogTitle, s.dialogInner(s.dialogWide), ""), "\n") + 1
	}
	if l.footerRows == 0 {
		l.footerGap = 0
	}
	// 2 of border.
	room := func() int { return s.bodyHeight() - 2 - l.titleRows - l.footerRows - l.titleGap - l.footerGap }
	if room() < need {
		l.footerGap = 0
	}
	if room() < need {
		l.titleGap = 0
	}
	if room() < 1 {
		l.titleRows = min(l.titleRows, 1)
	}
	if room() < 1 && footer > 0 {
		l.footerRows, l.noFooter = buttons, true
	}
	if room() < 1 {
		l.titleRows = 0
	}
	l.bodyRows = max(room(), 1)
	return l
}

// layout is the box for body. A body taller than its rows scrolls, and the
// scroll cue then rides on the footer line (the footer itself, or the cue
// alone when there is none) so the body keeps every row. The footer is sized
// for its widest form, with " · N more" at the largest N, so the box does not
// change height while scrolling.
func (s *Shell) layout(body string) dialogLayout {
	n := strings.Count(s.wrapDialogBody(body), "\n") + 1
	buttons := len(buttonRows(s.dialogButtons, s.dialogInner(s.dialogWide)))
	l := s.layoutFor(buttons, s.footerLines(), n)
	if n <= l.bodyRows {
		return l
	}
	l = s.layoutFor(buttons, s.wrappedRows(s.scrollFooter(n, n)), 3)
	// Leaving the footer out may have made room for the whole body.
	l.scrolling = n > l.bodyRows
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
		lines[i] = lipgloss.Wrap(l, w, bp)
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
// the terminal (width-8, up to wideDialog) instead of half of it.
func (s *Shell) SetWideDialog(title, body string, accent ...color.Color) {
	s.SetDialog(title, body, accent...)
	s.dialogWide = true
}

// wideDialog is the most columns a wide dialog takes: past it, its fields and
// lines only get further apart.
const wideDialog = 120

// dialogOuterWidth is the dialog's outer width: half the terminal (or
// width-8 up to wideDialog when wide), at least 36, at most width-4.
func (s *Shell) dialogOuterWidth(wide bool) int {
	dw := s.width / 2
	if wide {
		dw = max(min(s.width-8, wideDialog), dw)
	}
	if dw < 36 {
		dw = 36
	}
	if dw > s.width-4 {
		dw = s.width - 4
	}
	return dw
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
	body := s.dialogBody
	l := s.layout(body)
	inner := s.dialogInner(s.dialogWide)
	title := ansi.Wrap(s.dialogTitle, inner, "")
	if strings.Count(title, "\n") >= l.titleRows {
		title = ansi.Truncate(s.dialogTitle, inner, "…")
	}
	footer := s.dialogFooter
	if l.scrolling {
		lines := strings.Split(s.wrapDialogBody(body), "\n")
		off := min(max(s.dialogScroll, 0), len(lines)-l.bodyRows)
		body = strings.Join(lines[off:off+l.bodyRows], "\n")
		footer = s.scrollFooter(len(lines)-off-l.bodyRows, len(lines))
	}
	if l.noFooter {
		footer = ""
	}
	tail := buttonRows(s.dialogButtons, inner)
	if footer != "" {
		tail = append(tail, strings.Split(s.wrapDialogFooter(footer), "\n")...)
	}
	if len(tail) > 0 {
		// Padded to the widest footer, so the box keeps its height at every offset.
		pad := strings.Repeat("\n", max(l.footerRows-len(tail), 0))
		body += strings.Repeat("\n", 1+l.footerGap) + strings.Join(tail, "\n") + pad
	}
	if l.titleRows > 0 {
		title = lipgloss.NewStyle().Bold(true).Foreground(accent).Render(title)
		if rest := inner - ansi.StringWidth(title) - 1; l.titleRows == 1 && rest > 0 {
			title += " " + widget.Filler(rest, accent)
		}
		body = title + strings.Repeat("\n", 1+l.titleGap) + body
	}
	return hit.Area("scroll:dialog", card(accent, dw, 2, body))
}

// card is content on a raised box w cells wide, border and padding included.
func card(accent color.Color, w, pad int, content string) string {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(accent).
		BorderBackground(style.BgPanel).Background(style.BgPanel).
		Width(w).Padding(0, pad).
		Render(solidify(content, style.BgPanel))
}

// A menu is a card at the left, over the command bar: this far in, and never
// wider than this.
const (
	menuIndent = 2
	menuWidest = 72
)

// SetMenu sets (or clears, when empty) the menu drawn over the command bar.
// view is its inside, cut to MenuSize.
func (s *Shell) SetMenu(view string) { s.menu = view }

// MenuSize is the room inside a menu: the columns it is wide and the most rows
// it can show.
func (s *Shell) MenuSize() (int, int) {
	// 2 of border, 2 of padding.
	return max(min(s.width-2*menuIndent, menuWidest)-4, 1), max(s.height-s.bottomRows()-topRows-2, 1)
}

func (s *Shell) renderMenu() string {
	w, h := s.MenuSize()
	lines := strings.Split(s.menu, "\n")
	lines = lines[:min(len(lines), h)]
	for i, ln := range lines {
		lines[i] = padLine(ln, w)
	}
	return card(style.Primary, w+4, 1, strings.Join(lines, "\n"))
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
	// A dialog with buttons is sized by DialogRoom instead.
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
