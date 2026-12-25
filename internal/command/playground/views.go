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
	m.drawn = m.sidePanel() // built once: the hints and the frame both read it
	title := m.mainTitle()
	m.sh.SetMain(icons.ASCII(title), m.sectionBody())
	m.sh.SetMainSubtitle("")
	if title == sectionNames[m.section] && !m.detailShown() { // not under a "▸ Edit DSL"-style suffix
		m.sh.SetMainSubtitle(sectionSubtitles[m.section])
	}
	m.sh.SetMainFilter(nil)
	m.sh.SetMainHints()
	m.sh.SetMainActions(m.titleButtons())
	if lst, _ := m.sectionList(); lst != nil && !m.detailShown() {
		if len(lst.Model.Items()) > 0 {
			m.sh.SetMainFilter(lst.FilterView)
			m.sh.SetMainHints("f") // the field itself names "/"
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
	m.sh.SetCommandBar(commandBar(m.editorOpen || m.sidebarCoversTyping()))
	m.sh.SetHover(m.hover)
	if m.formDialogActive() {
		// A short dialog scrolls its fields, so its title says how many there are.
		if _, h := m.formRoom(""); h <= 3 {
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
		} else if m.opt.dialog || m.helpOpen || m.formDialogActive() && sideBySide(m.formKind) {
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
	w, h := m.contentSize()
	return m.ui().body(m, w, h)
}

// narrowPaneBelow is the main-pane width under which Tuple Queries has no room
// for its wide layout.
const narrowPaneBelow = 80

func narrowPane(w int) bool { return w < narrowPaneBelow }

// tupleParts renders "user relation object", each part in its colour.
func tupleParts(user, relation, object string) string {
	return viz.Fg(style.TupleUser, safeText(user)) + " " +
		viz.Fg(style.TupleRelation, safeText(relation)) + " " +
		viz.Fg(style.TupleObject, safeText(object))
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

// pickerBody is a picker's list over its one-row hint: the short hint in the
// small layout, and the list cut to the rows the box has left, so the
// first item stays on screen at the smallest sizes.
func (m Model) pickerBody(list, long, short string) string {
	w, h := m.sh.DialogRoom(m.dialogButtons(), "", false)
	long, short = buttonHint(long), buttonHint(short)
	hint := icons.ASCII(pressable(long))
	if h <= 3 { // only the small regime swaps in the short hint
		hint = icons.ASCII(pressable(short))
	}
	hint = shell.WrapHint(hint, w)
	return clipRows(list, h-strings.Count(hint, "\n")-1) + "\n" + style.Faint.Render(hint)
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
