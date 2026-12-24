package playground

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/list"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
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
	// Report the mouse, moves included, for presses, the wheel and the hover
	// colour. Note: this captures the mouse, so native terminal
	// text selection then needs Shift held.
	v.MouseMode = tea.MouseModeAllMotion
	return v
}

// tooSmall is whether the window shows only the "terminal too small" note.
func (m Model) tooSmall() bool { return m.width < 40 || m.height < 10 }

// viewString renders the whole screen via the shell frame.
func (m Model) viewString() string {
	if !m.ready {
		return "\n  " + m.spinner.View() + " starting ofga…"
	}
	if m.tooSmall() {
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
	m.sh.SetBrand(m.version, m.server)
	title := m.mainTitle()
	m.sh.SetMainDetail("", 0) // split names the detail while it draws the body
	m.sh.SetMain(icons.ASCII(title), m.sectionBody())
	m.sh.SetMainSubtitle("")
	if title == sectionNames[m.section] && !m.detailShown() { // not under a "▸ Edit DSL"-style suffix
		m.sh.SetMainSubtitle(sectionSubtitles[m.section])
	}
	m.sh.SetMainFilter(nil)
	m.sh.SetMainHints()
	if lst, _ := m.sectionList(); lst != nil && !m.detailShown() {
		if len(lst.Model.Items()) > 0 {
			m.sh.SetMainFilter(lst.FilterView)
			m.sh.SetMainHints("/", "f")
		}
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
	// While something is being typed, a pressed hint is that key and no more.
	if dlgBody != "" || m.editorOpen || m.filterTyping() || m.section == secQuery && m.editing {
		st.Typing = slices.Clone(tail)
		for _, a := range acts {
			st.Typing = append(st.Typing, a.Key+" "+a.Label)
		}
	}
	m.sh.SetCommandBar(commandBar(m.editorOpen))
	m.sh.SetHover(m.hover)
	if m.formDialogActive() {
		// A short dialog scrolls its fields, so its title says how many there are.
		if _, h := m.sh.DialogSize(); h <= 3 {
			if at, n := m.form.Position(); n > 1 {
				dlgTitle += fmt.Sprintf(" · field %d/%d", at, n)
			}
		}
	}
	// On the row it shares with the command bar, how to run outranks which
	// field this is.
	crowded := m.height < 24 && m.section == secQuery && m.editing && m.queryStripNarrow()
	if dlgBody == "" && !crowded {
		st.Position = m.positionText() // a dialog's own hints stand alone on the row
	}
	if m.loading {
		st.Spinner = m.spinner.View()
		if st.Left != "" && !m.rateLimitedUntil.IsZero() {
			st.Left = m.rateWords()
		}
	}
	m.sh.SetTop("", "", style.Faint.Render(m.headingCount()))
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

// commandBar is the line that opens the command palette, dim while the DSL
// editor has the keyboard.
func commandBar(dim bool) shell.CommandBar {
	return shell.CommandBar{Prompt: "Go to a section, find a tuple or run a command", Key: "ctrl+k", Dim: dim}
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

// paneHeading is the one look of a heading inside a pane.
func paneHeading(s string) string { return viz.Bold(style.Fg, s) }

// mainTitle is the panel header: the section name, with a "▸ sub-mode"
// breadcrumb appended when a layered sub-mode (DSL editor, model picker,
// resolution tree) is active, so it's clear where you are.
func (m Model) mainTitle() string {
	base := sectionNames[m.section]
	switch {
	case m.detailShown():
		return base // the heading names the detail after it
	case m.section == secModel && m.editorOpen:
		return base + " ▸ Edit DSL"
	case m.section == secModel && m.opt.view == optBench:
		return base + " ▸ Benchmark"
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
		label := base + " ▸ first " + itoa(tuplesDisplayCap)
		if m.tuplesList.SettingFilter() || m.tuplesList.FilterApplied() {
			return label // the filter shares the row
		}
		return label + " — press f to narrow"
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
			if m.assertionsLoaded {
				it.Badge = itoa(len(m.assertions))
			}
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
				w, _ := m.contentSize()
				body = m.loadingLine("loading stores…", w)
			case m.loadErr[secStores] != nil:
				body, _ = m.loadFailed(secStores, "stores")
			case m.connLost:
				// The server is unreachable — don't invite a create that will
				// just fail; point at retry (r) instead.
				body = style.Failure.Render("Can't reach " + safeURL(m.activeAPIURL()) + " — press r to retry")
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
			body = m.noStoreBody()
		} else if m.loading && len(m.graph.Types) == 0 {
			w, _ := m.contentSize()
			body = m.loadingLine("loading model…", w)
		} else if failed, ok := m.loadFailed(secModel, "model"); ok && len(m.graph.Types) == 0 {
			body = failed
		} else if len(m.graph.Types) == 0 {
			body = m.emptyState(icons.I().Model, "No authorization model", "[e] write one in the DSL editor")
		} else if m.opt.view != optNone {
			w, h := m.contentSize()
			body = m.optimizerBody(w, h)
		} else {
			body = hit.Area("scroll:graph", m.graphVP.View())
			if m.graphHeader != "" {
				body = m.graphHeader + "\n\n" + body
			}
			if m.graphDetailView != "" {
				body += "\n\n" + m.graphDetailView
			}
		}
	case secTuples:
		switch {
		case m.loading && m.storeID != "" && len(m.tuples) == 0:
			w, _ := m.contentSize()
			body = m.loadingLine("loading tuples…", w)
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
			w, _ := m.contentSize()
			body = m.loadingLine("loading changes…", w)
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
// except Stores, whose overview needs the room.
func (m Model) listWidth(w int) int {
	if m.section == secStores {
		return splitListWidth(w)
	}
	return listPaneWidth(w)
}

// narrowPaneBelow is the main-pane width (a 90-column window) under which a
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
// a narrow pane the list alone, or the detail alone once tab opened it. The
// detail's title goes in the heading, beside the section's.
func (m Model) split(list, title, card string, w, h int) string {
	return m.splitAt(list, title, card, m.listWidth(w), w, h)
}

// splitAt is split with an explicit list-pane width lw, for a section that
// gives its list another share.
func (m Model) splitAt(list, title, card string, lw, w, h int) string {
	if !narrowPane(w) {
		m.sh.SetMainDetail(title, lw)
		return masterDetail(list, card, lw, w, h)
	}
	if !m.detailFull {
		return list
	}
	m.sh.SetMainDetail(title, 0)
	return lipgloss.NewStyle().Width(w).Height(h).Render(style.WrapID(card, w))
}

// detailGutter is the blank columns between a master list and its detail pane.
const detailGutter = shell.DetailGutter

// masterDetail joins a list lw columns wide and the flat detail beside it into
// one block. The detail wraps rather than cuts: a long id or URL stays readable.
func masterDetail(list, card string, lw, w, h int) string {
	cw := w - lw - detailGutter
	left := lipgloss.NewStyle().Width(lw).Height(h).Render(list)
	right := lipgloss.NewStyle().Width(cw).Height(h).Render(style.WrapID(card, cw))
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
	// Padded, so a press past the end of a line still lands on it.
	pane = hit.Area("scroll:editor", lipgloss.NewStyle().Width(w).Render(pane))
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
// hit-test (resHeader) so their rendered widths can never drift apart.
const (
	resToggleFull = "full tree"
	resTogglePath = "ACL path"
	resHeaderSep  = " · " // visible separator between the labels
)

// resGap is the number of blank rows between the header and the tree in a pane
// of h rows: one, unless that would leave the tree fewer than three.
func resGap(h int) int {
	if h-2 >= 3 {
		return 1
	}
	return 0
}

// resHeader builds the resolution-view header line: the checked tuple and the
// "full tree · ACL path" toggle.
func (m Model) resHeader() string {
	full, path := style.Faint.Render(resToggleFull), style.Faint.Render(resTogglePath)
	if m.resPathOnly {
		path = style.Heading.Render(resTogglePath)
	} else {
		full = style.Heading.Render(resToggleFull)
	}
	views := hit.Mark("do:path:full", full) + " " + style.Faint.Render("·") + " " + hit.Mark("do:path:acl", path)
	const gap = "   "
	// The switch is always shown whole, so it can be clicked at any width: the
	// tuple gives way to it and to the note, and then the note to it.
	w, _ := m.contentSize()
	room := max(0, w-lipgloss.Width(gap+views))
	checked, note := tupleParts(m.result.vals[0], m.result.vals[1], m.result.vals[2]), ""
	if m.resCut {
		note = style.Faint.Render(" · partly checked")
	}
	checked = ansi.Truncate(checked, max(1, room-lipgloss.Width(note)), "…")
	prefix := ansi.Truncate(checked+note, room, "…") + gap
	return prefix + views
}

// queryModeGap separates the mode labels, each as wide as its fill
// (queryModeWidth).
const queryModeGap = " "

// queryModeIndent puts the first mode's name over the fields' labels, which
// start past the bar that marks the focused field.
const queryModeIndent = " "

// queryModeWidth is the width of a mode's label: its name and the fill's one
// space either side, which the labels that aren't filled keep.
func queryModeWidth(name string) int { return len(name) + 2 }

// queryStripNarrow is whether the pane is too narrow for every mode tab, so
// the strip shows only the active mode between two cues.
func (m Model) queryStripNarrow() bool {
	n := len(queryModes) - 1
	total := len(queryModeIndent) + n*len(queryModeGap)
	for _, name := range queryModes {
		total += queryModeWidth(name)
	}
	w, _ := m.contentSize()
	return total > w
}

func (m Model) queryBody() string {
	body, _ := m.queryLayout()
	return body
}

// queryLayout draws Tuple Queries, and names the body row its form starts on,
// or -1 when no field is drawn. Clicks are matched against it.
func (m Model) queryLayout() (body string, formTop int) {
	if m.storeID == "" {
		return m.noStoreBody(), -1
	}

	// Resolution tree takes over the panel when open.
	if m.showRes && m.resTree != nil {
		head := m.resHeader()
		_, h := m.contentSize()
		return head + "\n" + strings.Repeat("\n", resGap(h)) + hit.Area("scroll:res", m.resVP.View()), -1
	}

	// Mode selector: every query mode is shown as a strip with the active one
	// filled and the rest faint; `tab` cycles between them while no
	// field has the keyboard (the keys live in the status bar, not here). The fields carry their own focus
	// accents, so no extra box is drawn around them — the main panel frames the
	// whole section.
	segs := make([]string, len(queryModes))
	for i, name := range queryModes {
		if i == m.qmode {
			segs[i] = style.Badge(name, style.Primary)
			continue
		}
		segs[i] = lipgloss.NewStyle().Padding(0, 1).Foreground(style.Faintc).Render(name)
	}
	for i := range segs {
		segs[i] = hit.Mark("do:mode:"+strconv.Itoa(i), segs[i])
	}
	strip := queryModeIndent + strings.Join(segs, queryModeGap)

	w, h := m.contentSize()
	if m.wideQuery() {
		return strip + "\n\n" + m.queryColumns(h-2), 2
	}
	if m.queryStripNarrow() {
		// Too narrow for every tab: the active one whole, with cues that more
		// modes sit either side (tab / shift+tab outside the fields, or a click
		// on a cue).
		cue := style.Faint
		strip = hit.Mark("do:mode:prev", cue.Render(icons.ASCII("‹"))) + segs[m.qmode] +
			hit.Mark("do:mode:next", cue.Render(icons.ASCII("›")))
	}
	// The form's natural height, to tell whether everything fits at once.
	m.qform.SetHeight(1 << 20)
	nat := strings.Count(m.qform.View(), "\n") + 1
	// The form is shared state: leave it at the height this frame uses, not the
	// measuring height. The roomy layout shows it whole; the tight one resets it.
	m.qform.SetHeight(nat)
	rem := h - 1 // the mode strip takes one row
	// The outcome (running spinner, error, or result) is laid out first so a
	// short pane gives the form what is left rather than cutting the verdict.
	var core, full []string
	switch {
	case m.queryPendingGen != 0:
		core = strings.Split(m.loadingLine("running…", w), "\n")
		full = core
	case m.answersDropped && !m.hasResult:
		core = strings.Split(droppedAnswerNote(w), "\n")
		full = core
	case m.hasResult && m.result.mode != "" && m.result.mode != queryModes[m.qmode]:
		// A result belonging to another mode never renders under this one.
	case m.hasResult && m.result.ofField && m.fieldErrorOn(m.narrowForm(nat, rem)):
	case m.hasResult && m.result.err != nil:
		// Wrap a long error so it stays fully readable instead of running off
		// the right edge. On a wide section it sits in the left half; once the
		// section is too narrow for that to be legible, it wraps full width.
		ew := w
		if w >= 135 {
			ew = w / 2
		}
		core = strings.Split(style.Failure.Width(ew).Render(m.answerError(m.result)), "\n")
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

	history := ""
	if len(m.history) > 0 {
		history = style.SubLabel("Recent", w, style.Faintc) + "\n" + m.historyStrip(w)
	}
	// One blank row parts the form from what follows it, and one the result
	// from Recent.
	gap := m.queryFormGap()
	spaced := nat + 1
	if len(full) > 0 {
		spaced += gap + len(full)
	}
	if rem >= spaced {
		// Everything fits: the roomy layout, history last when it has room.
		var b strings.Builder
		b.WriteString(strip + "\n\n" + m.qform.View())
		if len(full) > 0 {
			b.WriteString(strings.Repeat("\n", 1+gap) + strings.Join(full, "\n"))
			gap = 1
		}
		if history != "" && rem >= spaced+gap+2 {
			b.WriteString(strings.Repeat("\n", 1+gap) + history)
		}
		return capLines(b.String(), h), 2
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
	formTop = 1
	if !m.editing && formRows < nat {
		formView, formTop = m.queryFormSummary(w), -1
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
	// A list cut short is laid out again, so that it says how many it left out.
	if len(out) > 0 && len(out) < len(core) && m.answerShown() && !m.result.badge {
		out = strings.Split(listAnswer(m.worded(m.result), w, len(out), true, m.queryCopies()), "\n")
	}
	rows := []string{strip, formView}
	rows = append(rows, out...)
	return capLines(strings.Join(rows, "\n"), h), formTop
}

// narrowForm is the single column's fields as they stand with no outcome under
// them, or "" where only their summary would show.
func (m Model) narrowForm(nat, rem int) string {
	if !m.editing && rem < nat {
		return ""
	}
	m.qform.SetHeight(max(rem, 1))
	form := m.qform.View()
	m.qform.SetHeight(nat)
	return form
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

// answeredYes reports whether a check was allowed, or a list found something.
func answeredYes(msg queryResultMsg) bool {
	if msg.badge {
		return msg.ok
	}
	return foundIn(msg) != 0
}

// answerChip is the filled label that leads a query's answer.
func answerChip(msg queryResultMsg) string {
	ok, words := answeredYes(msg), "denied"
	switch {
	case !msg.badge:
		words = answerWords(msg.mode, foundIn(msg))
	case ok:
		words = "allowed"
	}
	icon, bg := icons.I().Cross, style.Red
	if ok {
		icon, bg = icons.I().Check, style.Green
	}
	return style.Chip(" "+icon+" "+strings.ToUpper(words)+" ", style.OnAccent, bg)
}

// emptyAnswer says in words that a list query found nothing, as one unwrapped
// line. It is "" when something was found.
func emptyAnswer(msg queryResultMsg) string {
	if msg.badge || len(msg.lines) > 0 {
		return ""
	}
	user, relation, object := queryParts(msg.mode, msg.vals)
	user = viz.Fg(style.TupleUser, safeText(user))
	relation = viz.Fg(style.TupleRelation, safeText(relation))
	object = viz.Fg(style.TupleObject, safeText(object))
	say := func(s string) string { return viz.Fg(style.Muted, s) }
	switch msg.mode {
	case "list-objects":
		return user + say(" doesn't have ") + relation + say(" on any ") + object + say(".")
	case "list-users":
		return say("No ") + user + say(" has ") + relation + say(" on ") + object + say(".")
	case "list-relations":
		return user + say(" has no relation on ") + object + say(".")
	}
	return ""
}

// renderResult renders the current query result inline, with no box. A check
// draws its card (see checkCard); a list result is a listAnswer under its
// title. The verdict/flash tint that used to color this card's border now
// colors the "Result" section header in queryBody.
func (m Model) renderResult() string {
	w, h := m.contentSize()
	if m.result.badge {
		// Short of the mode strip, the form's summary and the Result label.
		return m.checkCard(w, h-3, true)
	}
	return listAnswer(m.worded(m.result), w, 0, true, false)
}

// listAnswer is a list result: its chip and time, and what was found or a
// sentence saying nothing was. In one column it has a title; in two the drawing
// above asks the question, and a blank row stands for it. rows above 0 is how
// many lines there are for it: a longer list ends saying how many it left out,
// and, where copies, that y copies those too. Under the list stand the
// relations that could not be checked, and why.
func listAnswer(msg queryResultMsg, w, rows int, stacked, copies bool) string {
	meta := style.Faint.Render(itoa(int(msg.ms)) + "ms")
	head := []string{answerChip(msg) + "  " + meta, ""}
	if stacked {
		head = []string{viz.Spread(answerChip(msg), meta, w)}
		if rows != 2 { // the second is better spent on the count
			head = append(head, lipgloss.NewStyle().Bold(true).Foreground(style.Muted).Render(safeText(msg.title)))
		}
	}
	if none := emptyAnswer(msg); none != "" {
		return strings.Join(append(head, ansi.Wrap(none, max(w, 1), "")), "\n")
	}
	var tail []string
	if rows != 1 { // one row is the chip's
		// Long reasons give way to the first relations that hold.
		room := rows - 1
		if keep := min(len(msg.lines), 2); keep > 0 {
			room = rows - len(head) - keep
		}
		if rows > 0 {
			room = max(room, 1)
		}
		tail = uncheckedRows(msg, w, room)
	}
	// Where the rows are short the line under the chip goes before the list does.
	if len(tail) > 0 && rows > 0 && rows-1-len(tail) < 2 {
		head = head[:1]
	}
	part := style.TupleObject
	switch msg.mode {
	case "list-users":
		part = style.TupleUser
	case "list-relations":
		part = style.TupleRelation
	}
	room, used := rows-len(head)-len(tail), 0
	var found []string
	for _, l := range msg.lines {
		row := style.Bullet() + " " + viz.Fg(part, safeText(l))
		if typ, public := strings.CutSuffix(l, ":*"); public {
			note := style.Faint.Render("any " + safeText(typ) + ", unless the model excludes them")
			row = ansi.Wrap(row+"  "+note, max(w, 1), "")
		}
		found = append(found, row)
		if used += lipgloss.Height(row); rows > 0 && used > room {
			break
		}
	}
	switch {
	case rows > 0 && len(tail) > 0 && room < 1:
		found = nil // the chip has the count
	case rows > 0 && used > room:
		for len(found) > 0 && used > room-1 {
			used -= lipgloss.Height(found[len(found)-1])
			found = found[:len(found)-1]
		}
		more := icons.ASCII("⋯ ") + itoa(len(msg.lines)-len(found)) + " more"
		if all := more + " · y copies all"; copies && lipgloss.Width(all) <= w {
			more = all
		}
		found = append(found, style.Faint.Render(more))
	}
	return strings.Join(append(append(head, found...), tail...), "\n")
}

// uncheckedRows are the lines under a list that name what could not be checked
// and say why, at most rows of them when rows is above 0. The reason stays when
// there is not room for both.
func uncheckedRows(msg queryResultMsg, w, rows int) []string {
	if len(msg.unchecked) == 0 {
		return nil
	}
	names := make([]string, len(msg.unchecked))
	for i, n := range msg.unchecked {
		names[i] = viz.Fg(style.TupleRelation, safeText(n))
	}
	wrap := func(s string) []string { return strings.Split(ansi.Wrap(s, max(w, 1), ""), "\n") }
	named := wrap("Not checked: " + strings.Join(names, ", "))
	why := wrap(msg.note)
	for i := range why {
		why[i] = style.Warn.Render(why[i])
	}
	switch {
	case rows <= 0 || len(named)+len(why) <= rows:
		return append(named, why...)
	case len(why) > rows:
		why = why[:rows]
		why[rows-1] = ansi.Truncate(why[rows-1], max(w-1, 0), "") + style.Warn.Render(icons.ASCII("…"))
	}
	return why
}

// historyStrip renders up to 5 chips for recent query results, newest
// first: the answer's mark plus the query. Returns "" when there is no
// history yet.
func (m Model) historyStrip(maxW int) string {
	if len(m.history) == 0 {
		return ""
	}
	var chips []string
	used := 0
	for _, h := range m.history {
		chip := h.mark() + " " + histRow(h)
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

// histParts is a recorded query as the user, relation and object of a
// question, with "?" where a list query asked.
func histParts(h histEntry) (user, relation, object string) {
	user, relation, object = queryParts(h.mode, h.vals)
	switch h.mode {
	case "list-objects":
		if t, ok := askedType(object); ok {
			object = t
		}
	case "list-users":
		if t, ok := askedType(user); ok {
			user = t
		}
	case "list-relations":
		relation = "?"
	}
	return user, relation, object
}

// histNotation renders a recorded query as "user relation object" in plain text.
func histNotation(h histEntry) string {
	user, relation, object := histParts(h)
	return user + " " + relation + " " + object
}

// histRow is histNotation as Recent draws it, each part in its colour.
func histRow(h histEntry) string {
	return tupleParts(histParts(h))
}

// tupleParts renders "user relation object", each part in its colour.
func tupleParts(user, relation, object string) string {
	return viz.Fg(style.TupleUser, safeText(user)) + " " +
		viz.Fg(style.TupleRelation, safeText(relation)) + " " +
		viz.Fg(style.TupleObject, safeText(object))
}

func (m Model) assertionsBody() string {
	if m.storeID == "" {
		return m.noStoreBody()
	}
	if m.loading && len(m.assertions) == 0 {
		w, _ := m.contentSize()
		return m.loadingLine("loading…", w)
	}
	if body, ok := m.loadFailed(secAssertions, "assertions"); ok && len(m.assertions) == 0 {
		return body
	}
	if len(m.assertions) == 0 && !m.assertionsLoaded {
		// A reply for a model since left is dropped, so nothing is known.
		return m.emptyState(icons.I().Assert, "Assertions not read", "[r] read them")
	}
	if len(m.assertions) == 0 {
		return m.emptyState(icons.I().Assert, "No assertions yet",
			"An assertion is a check with an expected answer.\n[a] add an assertion")
	}
	w, h := m.contentSize()
	at, ab := m.assertionPreview()
	list, tw := m.assertionsList.View(), w
	if !m.compact && !narrowPane(w) {
		tw = m.listWidth(w)
	}
	// The pass/fail tally sits on top of the list, and only once a run has
	// produced one (the list is sized one line shorter to make room — see resize).
	if m.assertHasResults() {
		list = m.assertTally(tw) + "\n" + list
	}
	if m.compact {
		return list
	}
	return m.split(list, at, ab, w, h)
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

// noStoreBody is what a section that needs a store shows without one. A server
// that can't be reached is the reason there is none to select.
func (m Model) noStoreBody() string {
	if m.connLost {
		return style.Failure.Render("Can't reach " + safeURL(m.activeAPIURL()) + " — press 2, then r to retry")
	}
	return style.Faint.Render("Select a store first (press 2)")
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
	if m.storeID == "" {
		return m.noStoreBody()
	}
	if body, ok := m.loadFailed(secTuples, "tuples"); ok {
		return body
	}
	if m.tupleFilters.applied.Active() {
		// Shorter than it wants to be: at 80 columns the longer phrasing clipped
		// exactly the half that says what to do about it.
		return style.Faint.Render("No matches — press f to edit or clear the server filter")
	}
	return m.emptyState(icons.I().Tuple, "No tuples yet", "[a] add a tuple")
}

func (m Model) changeEmptyBody() string {
	if m.storeID == "" {
		return m.noStoreBody()
	}
	if body, ok := m.loadFailed(secChanges, "changes"); ok {
		return body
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

// topBarPills is the right side of the top bar: profile, store and model
// pills plus the connection status.
func (m Model) topBarPills() shell.TopBar {
	ic := icons.I()
	store := "no store"
	if n := m.currentStoreName(); n != "" {
		store = safeText(n)
	} else if m.storeID != "" {
		// A profile that may not list stores never learns the name.
		store = midElide(safeText(m.storeID))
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
	t.Conn, t.ConnLabel = m.connState()
	t.ConnPhase = m.clock.Phase("breathe")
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
	hint := icons.ASCII(pressable(long))
	if h <= 3 && ansi.StringWidth(hint) > w { // only the small regime swaps in the short hint
		hint = icons.ASCII(pressable(short))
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
