package playground

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/list"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
)

// View implements tea.Model in v2, owning terminal background and alt-screen
// state.
func (m Model) View() tea.View {
	v := tea.NewView(m.viewString())
	v.AltScreen = true
	// Ask the terminal for focus events so Update can repaint when we come back
	// to the foreground, recovering from a screen cleared behind our back (see
	// the Ctrl+L handler in update.go). Terminals that don't support focus
	// reporting simply never send the event; Ctrl+L stays the manual fallback.
	v.ReportFocus = true
	v.BackgroundColor = style.ViewBackground()
	// Enable wheel events so the scrollable panes (model graph, resolution tree)
	// respond to the mouse. Note: this captures the mouse, so native terminal
	// text selection then needs Shift held.
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// viewString renders the whole screen via the shell frame.
func (m Model) viewString() string {
	if !m.ready {
		return "\n  " + m.spinner.View() + " starting ofga…"
	}
	if m.width < 40 || m.height < 10 {
		msg := "terminal too small — need at least 40×10"
		if icons.Current() == icons.ModeOff {
			msg = "terminal too small - need at least 40x10"
		}
		// Wrapped on word boundaries, so a narrow terminal still reads the size.
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			style.Faint.Render(ansi.Wrap(msg, max(m.width, 1), "")))
	}
	m.feedListFocus()
	m.sh.SetSidebar(m.sidebarNav())
	m.sh.SetBrand(m.version)
	title := m.mainTitle()
	m.sh.SetMain(icons.ASCII(title), m.sectionBody())
	m.sh.SetMainSubtitle("")
	if title == sectionNames[m.section] { // not under a "▸ Edit DSL"-style suffix
		m.sh.SetMainSubtitle(sectionSubtitles[m.section])
	}
	// Always advertise the help overlay so every binding is discoverable.
	acts, tail := m.footerActions()
	st := shell.Status{Left: m.mutationStatus, Keys: tail}
	st.Mode = strings.ToUpper(sectionNames[m.section])
	if m.section == secQuery {
		st.Mode = strings.ToUpper(queryModes[m.qmode])
		if m.queryStripNarrow() && !m.showRes {
			st.Mode = "" // the strip already names the mode; the row needs the room
		}
	}
	dlgTitle, dlgBody := m.dialogContent()
	if m.formDialogActive() {
		// A short dialog scrolls its fields, so its title says how many there are.
		if _, h := m.sh.DialogSize(); h <= 3 {
			if at, n := m.form.Position(); n > 1 {
				dlgTitle += fmt.Sprintf(" · field %d/%d", at, n)
			}
		}
	}
	if dlgBody == "" {
		st.Position = m.positionText() // a dialog's own hints stand alone on the row
	}
	if m.loading {
		st.Spinner = m.spinner.View()
	}
	m.sh.SetTop("", "", style.Faint.Render(m.sectionStatus()))
	m.sh.SetActions(acts)
	m.sh.SetTopBar(m.topBarPills())
	m.sh.SetStatus(st)

	footer := m.dialogFooter()
	if dlgBody != "" {
		m.sh.SetDialogProgress(m.clock.Progress("dialog"))
		if m.formErr != "" || m.confirm != nil {
			m.sh.SetDialog(dlgTitle, dlgBody, style.Red) // error / destructive: red title + border
		} else if m.opt.dialog || m.helpOpen {
			m.sh.SetWideDialog(dlgTitle, dlgBody)
		} else {
			m.sh.SetDialog(dlgTitle, dlgBody)
		}
		m.sh.SetDialogFooter(footer)
		m.sh.SetDialogScroll(m.dialogScrollOffset())
		if m.helpOpen {
			m.sh.SetDialogScroll(m.helpScroll)
		}
	} else {
		m.sh.SetDialog("", "")
	}
	m.sh.SetToast(m.toasts.View())
	m.sh.SetToastMotion(m.clock.Progress("toast"))
	if m.clock.Moving("nav") {
		m.sh.SetNavGlide(m.clock.Value("nav"))
	} else {
		m.sh.SetNavGlide(-1)
	}
	m.feedListMotion()
	entrance := m.clock.Value("entrance")
	m.sh.SetEntrance(entrance, entrance > 0.55 || m.clock.Linear("section") < 1)
	m.sh.SetLogoProgress(m.clock.Linear("logo"))
	m.sh.SetFocus(m.focus)
	return m.sh.View()
}

// dialogOpen reports whether a modal dialog is showing.
func (m Model) dialogOpen() bool {
	_, body := m.dialogContent()
	return body != ""
}

// feedListFocus dims the section lists' selection while the sidebar owns focus.
// It runs before the body renders. (The model and history pickers are overlays
// that always hold focus, so they are not fed.)
func (m Model) feedListFocus() {
	for _, l := range []*list.List{m.profilesList, m.storesList, m.tuplesList, m.changesList, m.assertionsList} {
		if l != nil {
			l.SetFocused(m.focus == shell.FocusPanel)
		}
	}
}

// feedListMotion hands the lists the clock's selection-trail progress.
func (m Model) feedListMotion() {
	for _, l := range []*list.List{m.profilesList, m.storesList, m.tuplesList, m.changesList, m.assertionsList} {
		if l == nil {
			continue
		}
		l.SetMotion(m.clock.Linear("trail"), l.TrailFrom())
	}
}

// mainTitle is the panel header: the section name, with a "▸ sub-mode"
// breadcrumb appended when a layered sub-mode (DSL editor, model picker,
// resolution tree) is active, so it's clear where you are.
func (m Model) mainTitle() string {
	base := sectionNames[m.section]
	switch {
	case m.section == secModel && m.editorOpen:
		return base + " ▸ Edit DSL"
	case m.section == secModel && m.opt.view != optNone:
		return base + " ▸ Optimize"
	case m.section == secModel && m.modelPicking:
		return base + " ▸ Switch model"
	case m.section == secQuery && m.historyPicking:
		return base + " ▸ Recent queries"
	case m.section == secQuery && m.showRes:
		return base + " ▸ Resolution"
	case m.section == secTuples && m.tupleFilters.applied.Active():
		label := base + " ▸ "
		if m.tuplesCapped {
			// Ahead of the fields: the header truncates from the right, and a long
			// filter would otherwise always eat the cap marker.
			label += "first " + itoa(tuplesDisplayCap) + " · "
		}
		return label + "filter: " + tupleFilterFields(m.tupleFilters.applied)
	case m.section == secTuples && m.tuplesCapped:
		// "/" can only search what was loaded, so at the cap it cannot reach the
		// rows the user is missing — point at the filter that reads a different
		// slice of the store rather than a bigger one.
		return base + " ▸ first " + itoa(tuplesDisplayCap) + " — press f to narrow"
	}
	return base
}

// tupleFilterFields renders the filter's set fields compactly for the panel
// header, e.g. "object=document: user=user:anne".
func tupleFilterFields(f tupleFilter) string {
	// Object leads: it is the field the server requires, and the header
	// truncates from the right on narrow panes.
	var parts []string
	if f.Object != "" {
		parts = append(parts, "object="+safeText(f.Object))
	}
	if f.User != "" {
		parts = append(parts, "user="+safeText(f.User))
	}
	if f.Relation != "" {
		parts = append(parts, "relation="+safeText(f.Relation))
	}
	return strings.Join(parts, " ")
}

// narrowBelow is the terminal width under which the sidebar's labels shorten
// to fit its fixed column.
const narrowBelow = 110

func (m Model) narrow() bool { return m.width < narrowBelow }

// sectionGroups names the sidebar group each section sits under, indexed by
// section; the shell draws a header where the group changes.
var sectionGroups = []string{"Setup", "Setup", "Setup", "Data", "Data", "Verify", "Verify", "Verify", "Logs"}

func (m Model) sidebarNav() []shell.NavItem {
	ic := icons.I()
	sectionIcons := []string{ic.Profile, ic.Store, ic.Model, ic.Tuple, ic.Change, ic.Query, ic.Assert, ic.Check, ic.APILog}
	if icons.Current() == icons.ModeOff {
		// With glyphs off the Tests row would be left with a lone ✓, which
		// reads as a status rather than a label. Plain words only.
		sectionIcons[secTestResults] = ""
	}
	items := make([]shell.NavItem, len(sectionNames))
	for i, name := range sectionNames {
		if m.narrow() && section(i) == secQuery {
			name = "Queries"
		}
		it := shell.NavItem{Label: name, Icon: sectionIcons[i], Key: itoa(i + 1), Active: section(i) == m.section, Group: sectionGroups[i]}
		switch section(i) {
		case secProfiles:
			it.Badge = itoa(len(m.profilesList.Model.Items()))
		case secStores:
			if m.storesLoaded {
				it.Badge = itoa(len(m.stores))
			}
		case secTuples:
			if m.tuplesLoaded {
				it.Badge = itoa(len(m.tuples))
				if m.tuplesCapped {
					it.Badge = itoa(tuplesDisplayCap) + "+"
				}
			}
		case secChanges:
			if m.changesLoaded {
				it.Badge = itoa(len(m.changes))
				if m.changesKind != feedExact {
					it.Badge = itoa(changesDisplayCap) + "+"
				}
			}
		case secAssertions:
			// Always shown (including 0) — assertions are loaded up front, so 0
			// genuinely means none rather than "not loaded yet".
			it.Badge = itoa(len(m.assertions))
		case secAPILogs:
			if m.recorder != nil {
				it.Badge = itoa(m.recorder.Len())
			}
		case secTestResults:
			if m.wb.workspace != nil {
				n := 0
				for _, tf := range m.wb.files {
					n += len(tf.Tests)
				}
				it.Badge = itoa(n)
			}
		}
		items[i] = it
	}
	return items
}

func (m Model) sectionBody() string {
	var body string
	switch m.section {
	case secProfiles:
		w, h := m.contentSize()
		pt, pb := m.profilePreview()
		body = m.split(m.profilesList.View(), pt, pb, w, h)
	case secStores:
		if len(m.stores) == 0 {
			switch {
			case m.loading:
				body = m.spinner.View() + " loading stores…"
			case m.storesForbidden:
				// Listing stores was rejected for lack of permission — don't imply
				// the server is simply empty or invite a create that will be denied.
				body = style.Warn.Render("No permission to manage stores on this server.") + "\n" +
					style.Faint.Render("Your credentials can't list or create stores — check the profile's\n"+
						"auth method, or connect with one that has store access.")
			case m.connLost:
				// The server is unreachable — don't invite a create that will
				// just fail; point at retry (r) instead.
				body = style.Failure.Render("Can't reach " + safeText(m.activeAPIURL()) + " — press r to retry")
			default:
				body = m.emptyState(icons.I().Store, "No stores yet", "[a] create a store")
			}
		} else {
			w, h := m.contentSize()
			pt, pb := m.storePreview()
			body = m.split(m.storesList.View(), pt, pb, w, h)
		}
	case secModel:
		if m.editorOpen {
			body = m.editorBody()
		} else if m.storeID == "" {
			body = style.Faint.Render("Select a store first (press 2)")
		} else if m.loading && len(m.graph.Types) == 0 {
			body = m.spinner.View() + " loading model…"
		} else if len(m.graph.Types) == 0 {
			body = m.emptyState(icons.I().Model, "No authorization model", "[e] write one in the DSL editor")
		} else if m.opt.view != optNone {
			w, h := m.contentSize()
			body = m.optimizerBody(w, h)
		} else {
			body = m.graphVP.View()
			if m.graphHeader != "" {
				body = m.graphHeader + "\n\n" + body
			}
		}
	case secTuples:
		switch {
		case m.loading && m.storeID != "" && len(m.tuples) == 0:
			body = m.spinner.View() + " loading tuples…"
		case len(m.tuples) == 0:
			body = m.tupleEmptyBody()
		case len(m.tuplesList.Model.VisibleItems()) == 0 && !m.tuplesList.SettingFilter():
			body = style.Faint.Render(findHidesAllHint(len(m.tuples)))
		case m.compact:
			body = m.tuplesList.View()
		default:
			w, h := m.contentSize()
			pt, pb := m.tuplePreview()
			body = m.split(m.tuplesList.View(), pt, pb, w, h)
		}
	case secChanges:
		switch {
		case m.loading && m.storeID != "" && len(m.changes) == 0:
			body = m.spinner.View() + " loading changes…"
		case len(m.changes) == 0:
			body = m.changeEmptyBody()
		case m.compact:
			body = m.changesList.View()
		default:
			w, h := m.contentSize()
			pt, pb := m.changePreview()
			body = m.split(m.changesList.View(), pt, pb, w, h)
		}
	case secQuery:
		body = m.queryBody()
	case secAssertions:
		body = m.assertionsBody()
	case secAPILogs:
		body = m.apiLogsBody()
	case secTestResults:
		body = m.testResultsBody()
	}
	return body
}

// splitListWidth returns the 40% base share of the list pane in masterDetail's
// list/card split; listPaneWidth is the single source of truth for the share
// actually used —
// resize() must size the section lists (storesList/tuplesList/changesList)
// to this same width so the list's rendered content matches the box
// masterDetail wraps it in; otherwise lipgloss word-wraps the over-wide
// rows to fit.
func splitListWidth(w int) int { return w * 2 / 5 }

// narrowMainBelow is the main-pane width under which the list takes the larger
// share of the split: a row is a long identifier that is cut when the list is
// narrow, while the card beside it wraps and loses nothing.
const narrowMainBelow = 90

// listPaneWidth is the list's width in the master/detail split, three fifths of
// a narrow pane and two fifths of a wide one.
func listPaneWidth(w int) int {
	if w < narrowMainBelow {
		return w * 3 / 5
	}
	return splitListWidth(w)
}

// listWidth is the list pane's width for the current section: the usual split,
// except Changes, whose rows are one long tuple each, and Stores, whose
// overview needs the room.
func (m Model) listWidth(w int) int {
	switch m.section {
	case secChanges:
		return m.changesListWidth(w)
	case secStores:
		return splitListWidth(w)
	}
	return listPaneWidth(w)
}

// changesRowChrome is the columns a Changes row spends beside its title: the
// selection bar, its space and one spare column.
const changesRowChrome = 3

// changesMaxShare caps the Changes list at three fifths of the pane, so the
// detail keeps at least two fifths.
const changesMaxShare = 6

// changesListWidth widens the Changes list from the usual split to fit its
// longest title, up to changesMaxShare tenths of the pane. A narrow pane
// keeps its own layout.
func (m Model) changesListWidth(w int) int {
	base := listPaneWidth(w)
	if narrowPane(w) || m.compact {
		return base
	}
	need := 0
	for _, ch := range m.changes {
		need = max(need, lipgloss.Width(safeText(fga.FormatTuple(ch.TupleKey))))
	}
	return min(max(base, need+changesRowChrome), w*changesMaxShare/10)
}

// masterDetail joins a list (40%) and a flat preview pane (60%) into a
// single row. The preview's title sits under a style.SubLabel
// instead of a bordered card; the whole split is borderless and
// background-free, matching the main pane's flat treatment.
func masterDetail(list, title, card string, w, h int) string {
	return masterDetailW(list, title, card, listPaneWidth(w), w, h, false)
}

// narrowPaneBelow is the main-pane width (a 110-column window) under which a
// list's detail pane no longer sits beside it: split rows would be cut or
// wrapped mid-identifier, so the list keeps the whole width and the detail
// opens full-width on tab.
const narrowPaneBelow = 80

func narrowPane(w int) bool { return w < narrowPaneBelow }

// splitNarrow reports whether the main pane is too narrow for a list/detail split.
func (m Model) splitNarrow() bool {
	if m.sh == nil {
		return false
	}
	w, _ := m.contentSize()
	return narrowPane(w)
}

// hasDetail reports whether the current section has a detail pane to show
// full-width: a list section with a selected row and no compact view.
func (m Model) hasDetail() bool {
	switch m.section {
	case secProfiles:
		return true
	case secStores:
		return len(m.stores) > 0
	case secTuples:
		return len(m.tuples) > 0 && !m.compact && len(m.tuplesList.Model.VisibleItems()) > 0
	case secChanges:
		return len(m.changes) > 0 && !m.compact
	case secAssertions:
		return len(m.assertions) > 0 && !m.compact
	case secAPILogs:
		return m.recorder != nil && m.recorder.Len() > 0
	}
	return false
}

// narrowList is whether the section shows a bare list with its detail one tab
// away (a narrow window, a section with a detail pane).
func (m Model) narrowList() bool { return m.splitNarrow() && m.hasDetail() && !m.detailFull }

// detailShown is whether the full-width detail has replaced the list.
func (m Model) detailShown() bool { return m.splitNarrow() && m.hasDetail() && m.detailFull }

// split lays a list and its detail out for the pane: side by side normally; in
// a narrow pane the list alone, or the detail alone once tab opened it.
func (m Model) split(list, title, card string, w, h int) string {
	if !narrowPane(w) {
		return masterDetailW(list, title, card, m.listWidth(w), w, h, m.focus == shell.FocusPanel)
	}
	if !m.detailFull {
		return list
	}
	right := card
	if title != "" {
		right = detailCard(title, card, w, m.focus == shell.FocusPanel)
	}
	return lipgloss.NewStyle().Width(w).Height(h).Render(right)
}

// detailGutter is the blank columns between a master list and its detail pane.
const detailGutter = 2

// detailCard renders a titled detail card, its title and rule in the accent
// only while focus is in the right pane.
func detailCard(title, body string, w int, focused bool) string {
	if focused {
		return style.CardFocused(title, body, w)
	}
	return style.Card(title, body, w)
}

// masterDetailW is masterDetail with an explicit list-pane width lw, letting a
// section widen the list beyond the default split (the API Logs tab uses it to
// give long URLs more room). focused is whether the right pane has focus.
func masterDetailW(list, title, card string, lw, w, h int, focused bool) string {
	cw := w - lw - detailGutter
	if cw < 10 {
		return list // too narrow: list only
	}
	left := lipgloss.NewStyle().Width(lw).Height(h).Render(list)
	right := card
	if title != "" {
		right = detailCard(title, card, cw, focused)
	}
	right = lipgloss.NewStyle().Width(cw).Height(h).Render(right)
	return lipgloss.JoinHorizontal(lipgloss.Top, left, strings.Repeat(" ", detailGutter), right)
}

func (m Model) editorBody() string {
	w, h := m.contentSize()
	footer := m.cappedFooter(w, h)
	rows := m.editorViewportRows()
	pane := m.editorPane(w, rows)
	// A short buffer is padded to the viewport so the mode line stays on the
	// bottom row whether or not a diagnostic is showing above it.
	if n := strings.Count(pane, "\n") + 1; n < rows {
		pane += strings.Repeat("\n", rows-n)
	}
	return pane + "\n" + strings.Join(footer, "\n")
}

// editorFooterLines builds the footer: a wrapped error (a live diagnostic, or
// the apply-time editorErr) followed by the editor's status line. Wrapping to
// w keeps each line within the content width so the shell's per-line
// truncation never clips it.
func (m Model) editorFooterLines(w int) []string {
	status := m.editorStatusLine(w)
	var errMsg string
	switch {
	case len(m.editorDiags) > 0:
		d := m.editorDiags[0]
		errMsg = fmt.Sprintf("error line %d, col %d: %s", d.Line+1, d.Col+1, d.Msg)
		if len(m.editorDiags) > 1 {
			errMsg += fmt.Sprintf("  (+%d more)", len(m.editorDiags)-1)
		}
	case m.editorErr != "":
		errMsg = "error: " + m.editorErr
	default:
		return []string{status}
	}
	wrapped := style.Failure.Width(w).Render(errMsg)
	return append(strings.Split(wrapped, "\n"), status)
}

// editorStatusLine is the vim-style line under the buffer: a mode chip, then
// the ex/search line being typed, the editor's last message, or the keys of a
// pending command, with the cursor position on the right.
func (m Model) editorStatusLine(w int) string {
	mode := m.editor.Mode()
	bg := style.Primary
	switch mode {
	case vimedit.Insert:
		bg = style.Green
	case vimedit.Visual, vimedit.VisualLine:
		bg = style.Magenta
	case vimedit.Command:
		bg = style.Amber
	}
	left := lipgloss.NewStyle().Bold(true).Foreground(bg).Render(mode.String()) + " "
	cur := m.editor.Cursor()
	right := style.Faint.Render(fmt.Sprintf("%d:%d", cur.Row+1, cur.Col+1))
	switch {
	case mode == vimedit.Command:
		// A command line too long to fit keeps its end, where the typing is.
		cmd := style.SanitizeTerminal(m.editor.CommandLine())
		room := max(1, w-lipgloss.Width(left)-lipgloss.Width(right)-2) // cursor + gap
		if cw := ansi.StringWidth(cmd); cw > room {
			cmd = "…" + ansi.TruncateLeft(cmd, cw-room+1, "")
		}
		left += cmd + lipgloss.NewStyle().Reverse(true).Render(" ")
	case m.editor.Status() != "":
		left += style.SanitizeTerminal(m.editor.Status())
	default:
		left += style.Faint.Render(style.SanitizeTerminal(m.editor.Pending()))
	}
	left = ansi.Truncate(left, max(0, w-lipgloss.Width(right)-1), "…")
	gap := max(1, w-lipgloss.Width(left)-lipgloss.Width(right))
	return left + strings.Repeat(" ", gap) + right
}

// cappedFooter returns the footer lines capped so the editor keeps at least a
// few rows (h-3) even for a very long error.
func (m Model) cappedFooter(w, h int) []string {
	lines := m.editorFooterLines(w)
	maxLines := h - 3
	if maxLines < 1 {
		maxLines = 1
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return lines
}

// editorViewportRows is the number of editor rows rendered: main-area height
// minus footer height. Single source of truth for the pane render and reflow.
func (m Model) editorViewportRows() int {
	w, h := m.contentSize()
	rows := h - len(m.cappedFooter(w, h))
	if rows < 1 {
		rows = 1
	}
	return rows
}

// Resolution-view header labels, shared by the header renderer and the click
// hit-test (resHeader) so their rendered widths can never drift apart. The
// scroll hint is informational (no click action); the rest are clickable.
const (
	resToggleFull = "full tree"
	resTogglePath = "ACL path"
	resHintToggle = "p toggle"
	resHintScroll = "↑↓←→ scroll"
	resHintClose  = "w/esc close"
	resHeaderSep  = " · " // visible separator between labels/hints
)

// resHeaderZones holds the absolute column ranges [start,end) of the clickable
// segments in the resolution header, for handleClick's hit-testing.
type resHeaderZones struct {
	full, path, toggle, close [2]int
}

// resHeader builds the resolution-view header line — the title, the checked
// tuple, the "full tree · ACL path" toggle and the key hints — and returns the
// clickable segments' absolute column ranges given the main body's left column
// bx. The head string is independent of bx (only the zones consume it), so the
// renderer can pass bx=0 and ignore the zones.
func (m Model) resHeader(bx int) (head string, zones resHeaderZones) {
	full, path := style.Faint.Render(resToggleFull), style.Faint.Render(resTogglePath)
	if m.resPathOnly {
		path = style.Heading.Render(resTogglePath)
	} else {
		full = style.Heading.Render(resToggleFull)
	}
	checked := safeText(m.result.vals[0]) + " " + safeText(m.result.vals[1]) + " " + safeText(m.result.vals[2])
	// The note sits by the tuple, which gives way to it in a narrow pane.
	if m.resCut {
		const note = " · not every branch was checked"
		w, _ := m.contentSize()
		// One cell is left for the pane's own cut of the rest of the line.
		checked = ansi.Truncate(checked, max(0, w-lipgloss.Width(note)-1), "…") + note
	}
	prefix := style.Faint.Render(checked) + "   "

	// Walk the line left-to-right, recording each clickable label's range as we
	// advance the column cursor past every rendered segment.
	col := bx + lipgloss.Width(prefix)
	zones.full = span(&col, resToggleFull)
	col += lipgloss.Width(resHeaderSep)
	zones.path = span(&col, resTogglePath)
	col += lipgloss.Width("   ") // gap before the hint group
	zones.toggle = span(&col, resHintToggle)
	col += lipgloss.Width(resHeaderSep)
	col += lipgloss.Width(resHintScroll) // scroll hint isn't clickable
	col += lipgloss.Width(resHeaderSep)
	zones.close = span(&col, resHintClose)

	head = prefix +
		full + " " + style.Faint.Render("·") + " " + path +
		"   " + style.Faint.Render(resHintToggle+resHeaderSep+resHintScroll+resHeaderSep+resHintClose)
	return head, zones
}

// span records [start,end) for a label of the given text at *col, advancing
// *col past its rendered width.
func span(col *int, label string) [2]int {
	start := *col
	*col += lipgloss.Width(label)
	return [2]int{start, *col}
}

// queryModeGap separates the mode labels; mouse.go hit-tests against it.
const queryModeGap = "   "

// queryStripNarrow is whether the pane is too narrow for every mode tab, so
// the strip shows only the active mode between two cues.
func (m Model) queryStripNarrow() bool {
	n := len(queryModes) - 1
	total := n * len(queryModeGap)
	for _, name := range queryModes {
		total += len(name)
	}
	w, _ := m.contentSize()
	return total > w
}

func (m Model) queryBody() string {
	if m.storeID == "" {
		return style.Faint.Render("Select a store first (press 2)")
	}

	// Resolution tree takes over the panel when open.
	if m.showRes && m.resTree != nil {
		head, _ := m.resHeader(0)
		return head + "\n" + m.resVP.View()
	}

	// Mode selector: every query mode is shown as a strip with the active one a
	// bold cyan label and the rest faint; `tab` cycles between them (the keys
	// live in the status bar, not here). The fields carry their own focus
	// accents, so no extra box is drawn around them — the main panel frames the
	// whole section.
	segs := make([]string, len(queryModes))
	for i, name := range queryModes {
		if i == m.qmode {
			segs[i] = lipgloss.NewStyle().Bold(true).Foreground(style.Primary).Render(name)
			continue
		}
		segs[i] = lipgloss.NewStyle().Foreground(style.Faintc).Render(name)
	}
	strip := strings.Join(segs, queryModeGap)

	w, h := m.contentSize()
	if m.queryStripNarrow() {
		// Too narrow for every tab: the active one whole, with cues that more
		// modes sit either side (tab / shift+tab, or a click on a cue).
		cue := style.Faint
		strip = cue.Render(icons.ASCII("‹ ")) + segs[m.qmode] + cue.Render(icons.ASCII(" ›"))
	}
	// The outcome (running spinner, error, or result) is laid out first so a
	// short pane gives the form what is left rather than cutting the verdict.
	var core, full []string
	switch {
	case m.queryPendingGen != 0:
		core = []string{m.spinner.View() + " running…"}
		full = core
	case m.hasResult && m.result.mode != "" && m.result.mode != queryModes[m.qmode]:
		// A result belonging to another mode never renders under this one.
	case m.hasResult && m.result.err != nil:
		// Wrap a long error so it stays fully readable instead of running off
		// the right edge. On a wide section it sits in the left half; once the
		// section is too narrow for that to be legible, it wraps full width.
		ew := w
		if w >= 135 {
			ew = w / 2
		}
		core = strings.Split(style.Failure.Width(ew).Render("error: "+safeMultiline(m.result.err.Error())), "\n")
		full = core
	case m.hasResult:
		tint := style.Faintc
		if r := m.result; m.flash && r.badge {
			tint = style.Green
			if !r.ok {
				tint = style.Red
			}
		}
		core = strings.Split(m.renderResult(), "\n")
		full = append([]string{style.SubLabel("Result", w, tint)}, core...)
	}

	// The form's natural height, to tell whether everything fits at once.
	m.qform.SetHeight(1 << 20)
	nat := strings.Count(m.qform.View(), "\n") + 1
	// The form is shared state: leave it at the height this frame uses, not the
	// measuring height. The roomy layout shows it whole; the tight one resets it.
	m.qform.SetHeight(nat)
	rem := h - 1 // the mode strip takes one row
	history := ""
	if len(m.history) > 0 {
		history = style.SubLabel("Recent", w, style.Faintc) + "\n" + m.historyStrip(w)
	}
	spaced := nat + 1
	if len(full) > 0 {
		spaced += 1 + len(full)
	}
	if rem >= spaced {
		// Everything fits: the roomy layout, history last when it has room.
		var b strings.Builder
		b.WriteString(strip + "\n\n" + m.qform.View())
		if len(full) > 0 {
			b.WriteString("\n\n" + strings.Join(full, "\n"))
		}
		if history != "" && rem >= spaced+3 {
			b.WriteString("\n\n" + history)
		}
		return capLines(b.String(), h)
	}

	// Tight: no spacer rows. The outcome keeps its first rows, and the form
	// gets the rest, or collapses to a one-line summary when blurred.
	out := full
	if rem-len(out) < min(nat, 5) {
		out = core
		if limit := max(1, rem-2); len(out) > limit {
			out = out[:limit]
		}
	}
	formRows := rem - len(out)
	var formView string
	if !m.editing && formRows < nat {
		formView = m.queryFormSummary(w)
		if keep := rem - 1; len(out) > keep {
			if len(core) <= keep {
				out = core
			} else {
				out = core[:max(keep, 0)]
			}
		}
	} else {
		m.qform.SetHeight(max(formRows, 1))
		formView = m.qform.View()
	}
	rows := []string{strip, formView}
	rows = append(rows, out...)
	return capLines(strings.Join(rows, "\n"), h)
}

// queryFormSummary is the blurred form as one line ("check user:anne viewer
// document:roadmap"), shown when the pane is too short for the fields.
func (m Model) queryFormSummary(w int) string {
	parts := []string{queryModes[m.qmode]}
	for _, v := range m.qform.Values()[:queryFieldCount(queryModes[m.qmode])] {
		if v = strings.TrimSpace(v); v != "" {
			parts = append(parts, safeText(v))
		}
	}
	return style.Faint.Render(ansi.Truncate(strings.Join(parts, " "), max(w, 1), "…"))
}

// renderResult renders the current query result inline, with no box. A check
// draws its card (see checkCard); list-objects/list-users results show the
// title+bullets layout instead. The verdict/flash tint that used to color this
// card's border now colors the "Result" section header in queryBody.
func (m Model) renderResult() string {
	msg := m.result
	if msg.badge {
		return m.checkCard()
	}
	body := lipgloss.NewStyle().Bold(true).Foreground(style.Muted).Render(safeText(msg.title))
	for _, l := range msg.lines {
		body += "\n" + style.Bullet() + " " + style.Value.Render(safeText(l))
	}
	return body
}

// historyStrip renders up to 5 chips for recent query results, newest
// first: a colored check/cross plus the first field value. Returns "" when
// there is no history yet.
func (m Model) historyStrip(maxW int) string {
	if len(m.history) == 0 {
		return ""
	}
	var chips []string
	used := 0
	for _, h := range m.history {
		// Checks carry an allow/deny verdict (green ✓ / red ✗); list-objects and
		// list-users have no verdict, so they get a neutral marker.
		ic, c := icons.I().Dot, style.Muted
		if h.mode == "check" {
			ic, c = icons.I().Cross, style.Red
			if h.ok {
				ic, c = icons.I().Check, style.Green
			}
		}
		chip := lipgloss.NewStyle().Foreground(c).Render(ic) + " " +
			lipgloss.NewStyle().Foreground(style.Muted).Render(safeText(histNotation(h)))
		// Keep only the (newest-first) chips that fit on the one-line strip;
		// otherwise the panel's fitLines hard-truncates it with a stray ellipsis.
		sep := 0
		if len(chips) > 0 {
			sep = 1
		}
		if maxW > 0 && used+sep+lipgloss.Width(chip) > maxW {
			break
		}
		used += sep + lipgloss.Width(chip)
		chips = append(chips, chip)
	}
	return strings.Join(chips, " ")
}

// histNotation renders a recorded query as "user relation object", the notation
// the result line uses, so Recent and the result agree. Only
// check queries are recorded (see pushHistory), whose fields are ordered
// [user, relation, object]; the list-mode ordering (object/type first) is
// handled too so the label stays correct if that ever changes.
func histNotation(h histEntry) string {
	switch h.mode {
	case "check":
		return h.vals[0] + " " + h.vals[1] + " " + h.vals[2]
	case "list-relations":
		// No single relation to show — it tests every relation on the object.
		return h.vals[0] + " " + icons.Arrow() + " " + h.vals[1]
	}
	return h.vals[2] + " " + h.vals[1] + " " + h.vals[0]
}

func (m Model) assertionsBody() string {
	if m.storeID == "" {
		return style.Faint.Render("Select a store first (press 2)")
	}
	if m.loading && len(m.assertions) == 0 {
		return m.spinner.View() + " loading…"
	}
	if len(m.assertions) == 0 {
		return m.emptyState(icons.I().Assert, "No assertions yet",
			"An assertion is a check saved with the answer you expect.\n[a] add an assertion")
	}
	w, h := m.contentSize()
	// Key hints live in the status bar like every other panel; here we show only
	// the pass/fail tally above the list/detail split, and only once a run has
	// produced one (the list is sized one line shorter to make room — see resize).
	var tally string
	if m.assertHasResults() {
		tally = m.assertTally(w) + "\n"
		h--
	}
	if m.compact {
		return tally + m.assertionsList.View()
	}
	at, ab := m.assertionPreview()
	return tally + m.split(m.assertionsList.View(), at, ab, w, h)
}

// assertTally is the Tests pass meter over the assertions that ran, followed by
// how many did not, on one row of at most w columns.
func (m Model) assertTally(w int) string {
	pass, ran := 0, 0
	for _, r := range m.assertResults {
		if !r.ran {
			continue
		}
		ran++
		if r.pass {
			pass++
		}
	}
	var rest string
	if n := len(m.assertions) - ran; n > 0 {
		rest = style.Faint.Render(" · " + itoa(n) + " not run")
	}
	return ansi.Truncate(passMeter(pass, ran, ran, w-lipgloss.Width(rest))+rest, max(w, 0), "…")
}

// filteredRows is how many rows the list's "/" filter leaves, and whether a
// filter is in force at all.
func filteredRows(l *list.List) (int, bool) {
	if l == nil || (!l.FilterApplied() && !l.SettingFilter()) || l.Model.FilterValue() == "" {
		return 0, false
	}
	return len(l.Model.VisibleItems()), true
}

// countRows is a section's "7 stores", or "1 of 7 stores" while a filter hides
// some.
func countRows(l *list.List, total int, noun string) string {
	if shown, ok := filteredRows(l); ok {
		return fmt.Sprintf("%d of %s", shown, plural(total, noun))
	}
	return plural(total, noun)
}

// testCount is how many tests the Tests section's files hold.
func (m Model) testCount() int {
	n := 0
	for _, tf := range m.wb.files {
		n += len(tf.Tests)
	}
	return n
}

func itoa(n int) string { return strconv.Itoa(n) }

// localStamp and localClock are the one way the TUI shows an instant: in local
// time, so a store's Created, a change's Timestamp and an API log row agree.
func localStamp(t time.Time) string { return t.Local().Format("2006-01-02 15:04:05") }
func localClock(t time.Time) string { return t.Local().Format("15:04:05") }

// --- helpers ---

func tupleHint(storeID string, filtered bool) string {
	if storeID == "" {
		return "Select a store first (press 2)"
	}
	if filtered {
		// Shorter than it wants to be: at 80 columns the longer phrasing clipped
		// exactly the half that says what to do about it.
		return "No matches — press f to edit or clear the server filter"
	}
	return "No tuples yet — press a to add one"
}

// emptyState sizes a shell.EmptyState to the main pane.
func (m Model) emptyState(icon, title, hint string) string {
	w, h := m.contentSize()
	return shell.EmptyState(icon, title, hint, w, h)
}

// tupleEmptyBody is the Tuples pane when it holds no rows. A filter that
// matches nothing keeps its single line; a genuinely empty store gets the
// centred empty state.
func (m Model) tupleEmptyBody() string {
	if m.storeID == "" || m.tupleFilters.applied.Active() {
		return style.Faint.Render(tupleHint(m.storeID, m.tupleFilters.applied.Active()))
	}
	return m.emptyState(icons.I().Tuple, "No tuples yet", "[a] add a tuple")
}

func (m Model) changeEmptyBody() string {
	if m.storeID == "" {
		return style.Faint.Render(changeHint(m.storeID))
	}
	return m.emptyState(icons.I().Change, "No changes yet", "Changes appear as tuples are written")
}

// findHidesAllHint explains an empty pane that holds rows: the "/" filter is
// hiding them. The list names the applied term in its own title bar, but this
// branch replaces the list entirely, so the pane would otherwise be blank.
func findHidesAllHint(rows int) string {
	// Lead with the remedy: at 80 columns the other order clipped exactly the
	// half that says what to do, which is what shortened the sibling hint above.
	return "esc clear filter (hiding " + plural(rows, "row") + ")"
}

func changeHint(storeID string) string {
	if storeID == "" {
		return "Select a store first (press 2)"
	}
	return "No changes recorded yet"
}

// topBarPills is the right side of the top bar: profile, store and model
// pills plus the connection status.
func (m Model) topBarPills() shell.TopBar {
	ic := icons.I()
	store := "no store"
	if n := m.currentStoreName(); n != "" {
		store = safeText(n)
	}
	t := shell.TopBar{
		Profile: shell.TopSeg{Icon: ic.Profile, Text: safeText(m.profile)},
		Store:   shell.TopSeg{Icon: ic.Store, Text: store},
		Busy:    m.mutationStatus != "" || m.loading,
	}
	if m.modelID != "" {
		t.Model = shell.TopSeg{Icon: ic.Model, Text: midElide(safeText(m.modelID))}
		if m.modelIsLatest {
			t.Suffix = " (latest)"
		}
	}
	t.Conn, t.ConnLabel, t.ConnPhase = shell.ConnOnline, "connected", m.clock.Phase("breathe")
	switch {
	case m.connLost:
		t.Conn, t.ConnLabel = shell.ConnLost, "connection lost"
	case m.storeID == "":
		t.Conn, t.ConnLabel = shell.ConnOffline, "disconnected"
	}
	return t
}

// scrollCue is the status-bar prefix naming the side(s) of a viewport that hide
// content: "← scroll", "→ scroll" or "← → scroll", in the glyphs the icon mode
// allows, and "" when everything fits. It names the action ("scroll") so it is
// not mistaken for the footer's "? more" overflow.
func scrollCue(vp viewport.Model) string {
	left := vp.XOffset() > 0
	right := vp.HorizontalScrollPercent() < 1
	switch {
	case left && right:
		return icons.ArrowLeft() + " " + icons.Arrow() + " scroll · "
	case left:
		return icons.ArrowLeft() + " scroll · "
	case right:
		return icons.Arrow() + " scroll · "
	}
	return ""
}

// resNodeCount is the number of nodes in a resolution tree.
func resNodeCount(n *fga.ResNode) int {
	c := 1
	for _, ch := range n.Children {
		c += resNodeCount(ch)
	}
	return c
}

// relationCount is the number of relation definitions across every type of
// the current model.
func (m Model) relationCount() int {
	n := 0
	for _, t := range m.graph.Types {
		n += len(t.Relations)
	}
	return n
}

// pickerBody is a picker's list over its one-row hint: the short hint when the
// long one would wrap, and the list cut to the rows the box has left, so the
// first item stays on screen at the smallest sizes.
func (m Model) pickerBody(list, long, short string) string {
	w, h := m.sh.DialogSize()
	hint := icons.ASCII(long)
	if h <= 3 && ansi.StringWidth(hint) > w { // only the small regime swaps in the short hint
		hint = icons.ASCII(short)
	}
	hint = shell.WrapHint(hint, w)
	return clipRows(list, m.sh.DialogBodyRows(true)-strings.Count(hint, "\n")-1) + "\n" + style.Faint.Render(hint)
}

// clipRows keeps the first rows lines of s.
func clipRows(s string, rows int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= rows {
		return s
	}
	return strings.Join(lines[:max(rows, 1)], "\n")
}

// paletteCompact reports whether the terminal is short enough that the
// palette drops its title and spacer rows.
func (m Model) paletteCompact() bool { return m.height < 20 }
