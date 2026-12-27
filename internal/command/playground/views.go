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
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/list"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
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
	// Text without a colour of its own must show on that background.
	if v.BackgroundColor != nil {
		v.ForegroundColor = style.Fg
	}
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
		msg := "Terminal too small. It needs 40x10."
		// Wrapped on word boundaries, so a narrow terminal still reads the size.
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			style.Faint.Render(ansi.Wrap(msg, max(m.width, 1), "")))
	}
	m.feedListFocus()
	if m.section == secTestResults {
		m.drawnResults = m.wbResultsByStem() // built once: every part of the frame reads it
	}
	m.sh.SetSidebar(m.sidebarNav())
	m.sh.SetBrand(m.version, m.server)
	m.drawn = m.sidePanel() // built once: the hints and the frame both read it
	title := m.mainTitle()
	m.sh.SetMain(icons.ASCII(title), m.sectionBody())
	m.sh.SetMainSubtitle("")
	if title == sectionNames[m.section] && !m.detailShown() { // not under a "▸ Edit DSL"-style suffix
		// The Tests subtitle speaks of a workspace, so it waits for an open one.
		if (m.section != secModel || m.modelCount() == "") && (m.section != secTestResults || m.wb.workspace != nil) {
			sub := sectionSubtitles[m.section]
			if m.section == secAssertions && m.mutationStatus == "" {
				sub = assertionsSubtitle(len(m.assertions), sub)
			}
			m.sh.SetMainSubtitle(sub)
		}
	}
	m.sh.SetMainFilter(nil)
	m.sh.SetMainHints()
	m.sh.SetMainActions(m.titleButtons())
	// "a add" beside the Add button says one thing twice.
	m.sh.SetSaidByButton("add")
	if lst := m.sectionList(); lst != nil && !m.detailShown() {
		// A find being typed keeps its field when its rows go, as with a store
		// that is deleted: keys still go to it.
		if len(lst.Model.Items()) > 0 || lst.SettingFilter() {
			m.sh.SetMainFilter(lst.FilterView)
			m.sh.SetMainFilterTyping(lst.SettingFilter())
			m.sh.SetMainHints("f") // the field itself names "/"
		}
	}
	// Always advertise the help overlay so every binding is discoverable.
	acts, tail := m.footerActions()
	st := shell.Status{Left: safeText(m.mutationStatus), Keys: tail}
	dlgTitle, dlgBody := m.dialogContent()
	// While something is being typed, a pressed hint is that key and no more.
	if dlgBody != "" || m.editorOpen || m.filterTyping() || m.section == secQuery && m.editing {
		st.Typing = slices.Clone(tail)
		for _, a := range acts {
			st.Typing = append(st.Typing, a.Key+" "+a.Label)
		}
		// Its press leaves the fields, which the key alone would type into.
		st.Typing = slices.DeleteFunc(st.Typing, func(h string) bool { return h == saveHint || h == writeHint })
	}
	m.drawPalette()
	m.sh.SetHover(m.hover)
	if m.formDialogActive() {
		// A short dialog scrolls its fields, so its title says how many there are.
		if m.formClipped() {
			at, n := m.form.Position()
			dlgTitle += fmt.Sprintf(" · field %d/%d", at, n)
		}
	}
	if dlgBody == "" && m.pal == nil {
		st.Position = m.positionText() // a dialog's own hints stand alone on the row
	}
	if m.loading {
		st.Spinner = m.spinner.View()
		if st.Left != "" && !m.rateLimitedUntil.IsZero() {
			st.Left = m.rateWords()
		}
	}
	if st.Left == "" {
		st.Left = m.waitNote()
	}
	m.sh.SetTop("", "", m.headingCount())
	m.sh.SetMainShortMeta(m.shortCounts()...)
	m.sh.SetActions(acts)
	m.sh.SetTopBar(m.topBar())
	m.sh.SetStatus(st)

	footer := m.dialogFooter()
	if dlgBody != "" {
		m.sh.SetDialogProgress(m.clock.Progress("dialog"))
		if m.formErr != "" || m.confirm != nil {
			m.sh.SetDialog(dlgTitle, dlgBody, style.Red) // error / destructive: red title + border
		} else if m.opt.dialog || m.helpOpen || m.shownReview() != nil || m.formDialogActive() && sideBySide(m.formKind) {
			m.sh.SetWideDialog(dlgTitle, dlgBody)
		} else {
			m.sh.SetDialog(dlgTitle, dlgBody)
		}
		m.sh.SetDialogFooter(footer)
		m.sh.SetDialogButtons(m.dialogButtons())
		m.sh.SetDialogScroll(m.dialogScrollOffset())
		if m.helpOpen {
			m.sh.SetDialogScroll(m.helpScroll)
		}
	} else {
		m.sh.SetDialog("", "")
	}
	m.sh.SetToast(m.toasts.View())
	// The first message stays until a key, so it must not lie on the panel's text.
	m.sh.SetToastClearOfPanel(m.toasts.Has(hintToast))
	m.sh.SetMessage(m.toasts.Line())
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
	m.sh.SetPanel(m.drawn)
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
			l.SetFocused(m.focus == shell.FocusPanel && !m.panelFocused())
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
			// Under a server filter the list is not the store, so there is no
			// count of the store to give.
			if m.tuplesLoaded && !m.tupleFilters.applied.Active() {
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
	w, h := m.contentSize()
	return m.ui().body(m, w, h)
}

// tupleParts renders "user relation object", each part in its colour.
func tupleParts(user, relation, object string) string {
	return viz.Fg(style.TupleUser, safeText(user)) + " " +
		viz.Fg(style.TupleRelation, safeText(relation)) + " " +
		viz.Fg(style.TupleObject, safeText(object))
}

// assertionsSubtitle follows the count of n assertions, so it agrees with it.
func assertionsSubtitle(n int, none string) string {
	switch n {
	case 0:
		return none
	case 1:
		return "check with its expected answer"
	}
	return "checks with their expected answers"
}

// askedTuple is the tuple a question is about, set apart from its words.
func askedTuple(user, relation, object string) string {
	return viz.Bold(style.TupleUser, safeText(user)) + "  " +
		viz.Bold(style.TupleRelation, safeText(relation)) + "  " +
		viz.Bold(style.TupleObject, safeText(object))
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
func countRows(l *list.List, total int) string {
	if shown, ok := filteredRows(l); ok {
		return fmt.Sprintf("%d of %d", shown, total)
	}
	return itoa(total)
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
// that can't be reached is the reason there is none to select, and what names
// what could not be read for it.
func (m Model) noStoreBody(sec section, what string) string {
	if m.connLost {
		return m.unreachedBody(sec, what)
	}
	return style.Faint.Render("Select a store first (press 2).")
}

// noModelBody is what a section says of a store that has no model: the same
// next step everywhere, wrapped so that none of it is cut off.
func (m Model) noModelBody(icon, title string) string {
	w, _ := m.contentSize()
	return m.emptyState(icon, title, ansi.Wordwrap(noModelAdvice, max(w, 1), ""))
}

// emptyState sizes a shell.EmptyState to the main pane.
func (m Model) emptyState(icon, title, hint string) string {
	w, h := m.contentSize()
	return shell.EmptyState(icon, title, hint, w, h)
}

// findHidesAllHint explains an empty pane that holds rows: the "/" filter is
// hiding them. The section's heading names the applied term, but this
// branch replaces the list entirely, so the pane would otherwise be blank.
func findHidesAllHint(rows int) string {
	// Lead with the remedy: at 80 columns the other order clipped exactly the
	// half that says what to do, which is what shortened the sibling hint above.
	return "esc clear filter (hiding " + plural(rows, "row") + ")"
}

// topBar is where the playground is, the profile, the store and the model, and
// its connection.
func (m Model) topBar() shell.TopBar {
	store := "no store"
	if n := m.currentStoreName(); n != "" {
		store = safeText(n)
	} else if m.storeID != "" {
		// A profile that may not list stores never learns the name.
		store = midElide(safeText(m.storeID))
	}
	t := shell.TopBar{
		Profile: safeText(m.profile),
		Store:   store,
		Busy:    m.mutationStatus != "" || m.loading,
	}
	if m.modelID != "" {
		t.Model = safeText(m.modelID)
		if !m.modelIsLatest && (m.modelIsOlder || len(m.models) > 0) {
			t.Suffix = " (not latest)"
		}
	}
	t.Conn, t.ConnLabel = m.connState()
	t.ConnPhase = m.clock.Phase("breathe")
	return t
}

// scrollCue names the side(s) of a viewport that hide
// content: "← scroll", "→ scroll" or "← → scroll", in the glyphs the icon mode
// allows, and "" when everything fits. It names the action ("scroll") so it is
// not mistaken for the footer's "? more" overflow.
func scrollCue(vp viewport.Model) string {
	left := vp.XOffset() > 0
	right := vp.HorizontalScrollPercent() < 1
	switch {
	case left && right:
		return icons.ArrowLeft() + " " + icons.Arrow() + " scroll"
	case left:
		return icons.ArrowLeft() + " scroll"
	case right:
		return icons.Arrow() + " scroll"
	}
	return ""
}

// pickerBody is a picker's list cut to the rows the box has, so the first item
// stays on screen at the smallest sizes.
func (m Model) pickerBody(list string) string {
	_, h := m.sh.DialogRoom(m.dialogButtons(), "", false)
	return clipRows(list, h)
}

// clipRows keeps the first rows lines of s.
func clipRows(s string, rows int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= rows {
		return s
	}
	return strings.Join(lines[:max(rows, 1)], "\n")
}
