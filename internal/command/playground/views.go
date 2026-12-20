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
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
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
	m.sh.SetToastMotion(m.clock.Progress("toast"), 0)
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

// confirmLead is a confirm dialog's body down to the typed-ID prompt: the
// question and its detail, ending in the blank line before "Type ... to
// confirm:" when the dialog asks for one. A typed-ID confirm carries its
// question in the dialog title (confirmTitle), so its body starts at the detail.
func (m Model) confirmLead(c *confirmAction) string {
	if c.require == "" {
		body := style.Value.Render(safeText(c.action)+" ") +
			style.Warn.Render(safeText(c.subject)) +
			style.Value.Render("?")
		if c.detail != "" {
			body += "\n\n" + style.Faint.Render(safeMultiline(c.detail))
		}
		return body
	}
	if c.detail == "" {
		return ""
	}
	return style.Faint.Render(safeMultiline(c.detail)) + "\n\n"
}

// confirmTitle is a typed-ID confirm's dialog title: the question itself, on
// one row. A subject too long for the dialog is elided in the middle.
func (m Model) confirmTitle(c *confirmAction) string {
	w, _ := m.sh.DialogSize()
	title := safeText(c.action) + " " + safeText(c.subject) + "?"
	if ansi.StringWidth(title) > w {
		title = safeText(c.action) + " " + midElide(safeText(c.subject)) + "?"
	}
	return ansi.Truncate(title, w, "…")
}

// confirmCursor is the typed-ID input's block cursor and the rest of the
// required text after it. The cursor is one reverse-video cell holding the next
// character to type (a space once nothing more is expected), so how much is
// left reads without colour; the rest is styled as a placeholder while what is
// typed so far is an exact prefix of the ID.
func confirmCursor(c *confirmAction) string {
	cursor, rest := " ", ""
	if strings.HasPrefix(c.require, c.input) && c.input != c.require {
		r := []rune(safeText(strings.TrimPrefix(c.require, c.input)))
		cursor, rest = string(r[:1]), string(r[1:])
	}
	out := lipgloss.NewStyle().Reverse(true).Render(cursor)
	if rest != "" {
		out += field.PlaceholderStyle().Render(rest)
	}
	return out
}

// dialogScrollOffset is how far the open error or confirm dialog is scrolled.
// A typed-ID confirm that has not been scrolled yet opens on its prompt, so
// what to type and where is on screen even when the box has a single body row.
func (m Model) dialogScrollOffset() int {
	switch {
	case m.formErr != "":
		return m.errScroll
	case m.opt.dialog:
		return 0
	case m.confirm != nil:
		c := m.confirm
		if c.require != "" && !c.scrolled {
			// Open with the input row last in view: with room for two rows the
			// prompt shows above it, with one the input alone shows progress.
			w, _ := m.sh.DialogSize()
			_, body := m.dialogContent()
			total := strings.Count(ansi.Wrap(body, w, ""), "\n") + 1
			bodyRows := total - m.sh.DialogMaxScroll(body)
			input := strings.Count(ansi.Wrap(m.confirmLead(c)+"Type "+safeText(c.require)+" to confirm:\n> x", w, ""), "\n")
			return max(0, input-(bodyRows-1))
		}
		return c.scroll
	}
	return 0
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

// dialogContent returns the title and body for the current modal state, or
// ("", "") when no dialog is open. The shell draws the box.
// helpBody renders the ? overlay: global keys plus the keys for the current
// section, formatted as an aligned two-column reference.
func (m Model) helpBody() string {
	global := [][2]string{
		{"1–9", "jump to a section"},
		{"↑↓ / j k", "move between sections"},
		{"↵ / l / →", "open the section"},
		{"esc / q", "back to sections; clears a filter first"},
		{"q", "quit (from sections)"},
		{"ctrl+k", "command palette (ctrl+k or esc closes it)"},
		{"ctrl+l", "redraw the screen"},
		{"ctrl+g", "cycle glyphs (nerdfont / unicode / off)"},
		{"?", "toggle this help"},
		{"ctrl+c", "quit"},
	}
	var section [][2]string
	switch m.section {
	case secProfiles:
		section = [][2]string{{"↑↓", "move"}, {"/", "filter"}, {"↵", "switch to profile"}, {"a", "add"}, {"e", "edit"}, {"d", "delete"}}
	case secStores:
		section = [][2]string{{"↑↓", "move"}, {"/", "filter"}, {"↵", "open store"}, {"a / n", "add"}, {"d", "delete"}, {"r", "reload"}}
	case secModel:
		section = [][2]string{{"↑↓ k/j", "scroll"}, {"←→ h/l", "pan"}, {"pgup/pgdn b/f/space", "page"}, {"g/G home/end", "top/bottom"}, {"v", "cost view"}, {"tab/shift+tab", "select type"}, {"↵", "expand/collapse"}, {"E", "expand/collapse all"}, {"a", "edges: selected/all lines"}, {"B", "benchmark the model"}, {"o", "review optimizations"}, {"e", "edit DSL"}, {"m", "switch model"}, {"r", "reload"}}
	case secTuples:
		section = [][2]string{
			{"↑↓", "move"},
			{"/", "filter the loaded rows"},
			{"f", "server filter"},
			{"a", "add"}, {"d", "delete"}, {"r", "reload"}, {"v", "compact view"},
		}
	case secChanges:
		section = [][2]string{{"↑↓", "move"}, {"/", "filter"}, {"r", "reload"}, {"v", "compact view"}}
	case secQuery:
		section = [][2]string{{"i / ↵", "edit query"}, {"ctrl+s", "run the query (while editing too)"}, {"esc", "stop editing (again: back to sections)"}, {"tab / shift+tab", "next / previous mode (also while editing); tab accepts a shown completion first"}, {"[ ]  m", "previous / next mode (not while editing)"}, {"↑ ↓", "move between fields while editing"}, {"→ ctrl+n/p", "accept / cycle suggested type or relation (end of text)"}, {"ctrl+w", "why, while editing"}, {"w", "why: show the check resolution"}, {"H", "recent queries"}, {"p", "resolution tree: ACL path only"}, {"↑↓←→ pgup/pgdn", "resolution tree: scroll"}}
	case secAssertions:
		section = [][2]string{{"↑↓", "move"}, {"/", "filter"}, {"↵", "run in place"}, {"w", "why: show the resolution; esc returns"}, {"a", "add"}, {"e", "edit"}, {"d", "delete"}, {"r", "reload"}, {"t", "run all"}, {"v", "compact view"}}
	case secAPILogs:
		section = [][2]string{
			{"↑↓ / j k", "select request"},
			{"pgup/pgdn g/G home/end", "page / jump the list"},
			{"tab / shift+tab", "cycle detail section"},
			{"J / K", "scroll section down / up"},
			{"ctrl+d / ctrl+u", "half-page the section"},
			{"b/f/space", "page the section"},
			{"←→", "scroll the URL"},
			{"v", "pretty / raw bodies"},
			{"x", "clear the log"},
			{"wheel", "scroll list or body"},
		}
	case secTestResults:
		section = [][2]string{{"↑↓ j/k", "move"}, {"pgup/pgdn g/G", "page / jump"}, {"↵/space", "expand file / show test explanation"}, {"a / n", "new test file"}, {"e", "edit test file"}, {"d", "delete test file"}, {"t", "run all tests"}, {"T", "run selected file"}, {"c", "toggle coverage"}, {"v", "toggle explanation"}, {"esc", "back to sidebar"}}
	}
	if m.focus == shell.FocusPanel && m.narrowList() {
		section = append([][2]string{{"tab", "show the detail full-width (narrow windows); esc returns"}}, section...)
	}
	render := func(rows [][2]string) string {
		// Folded first: the column is measured on what is drawn.
		rows = slices.Clone(rows)
		for i, r := range rows {
			rows[i] = [2]string{icons.ASCII(r[0]), icons.ASCII(r[1])}
		}
		width := 0
		for _, r := range rows {
			if w := lipgloss.Width(r[0]); w > width {
				width = w
			}
		}
		var b strings.Builder
		for _, r := range rows {
			gap := strings.Repeat(" ", width-lipgloss.Width(r[0])+2)
			b.WriteString(style.Key.Render(r[0]) + gap + style.Subtitle.Render(r[1]) + "\n")
		}
		return strings.TrimRight(b.String(), "\n")
	}
	var optGroup string
	if m.section == secModel {
		optGroup = "\n\n" + style.Faint.Render("MODEL · OPTIMIZE") + "\n" + render([][2]string{{"↑↓ j/k", "move"}, {"pgup/pgdn g/G home/end", "page / jump"}, {"space", "review: accept a rewrite"}, {"a", "review: accept / clear all"}, {"w", "review: write new model"}, {"B", "review: benchmark selection; bench: re-run"}, {"o", "review optimizations"}, {"v", "switch graph view (closes the optimizer)"}, {"esc", "back to graph"}}) +
			"\n\n" + style.Faint.Render("MODEL · EDIT DSL (vim keys)") + "\n" + render([][2]string{
			{"ctrl+s / :w", "apply the model"},
			{"esc", "insert " + icons.Arrow() + " normal mode; in normal mode, close"},
			{"i a o I A O", "insert"},
			{"v V", "visual / visual line"},
			{"hjkl w b e 0 $ gg G %", "move (with counts)"},
			{"d c y > < + motion", "delete, change, yank, indent"},
			{"dd yy p u ctrl+r .", "line ops, put, undo, redo, repeat"},
			{"/ ? n N * #", "search"},
			{":%s/a/b/g  :q  :q!", "substitute, close, discard"},
		})
	}
	globalRows := render(global)
	if m.sh != nil {
		// Two columns when both halves fit the (wide) overlay with a 4-cell gap.
		w, _ := m.sh.WideDialogSize()
		half := (len(global) + 1) / 2
		left, right := render(global[:half]), render(global[half:])
		if lipgloss.Width(left)+4+lipgloss.Width(right) <= w {
			globalRows = lipgloss.JoinHorizontal(lipgloss.Top, left, "    ", right)
		}
	}
	preamble := style.Faint.Render(icons.ASCII("1–9 sections · ctrl+k commands · esc back · ? close")) + "\n\n"
	if m.sh != nil {
		if _, h := m.sh.WideDialogSize(); h <= 3 {
			preamble = "" // the small layout spends its few rows on the bindings
		}
	}
	return preamble + style.Faint.Render(strings.ToUpper(sectionNames[m.section])) + "\n" + render(section) + optGroup +
		"\n\n" + style.Faint.Render("GLOBAL") + "\n" + globalRows
}

// helpFooter is the help overlay's pinned hint line; the shell adds its
// " · N more" while the overlay still has lines below.
const helpFooter = "↑↓ pgup/pgdn scroll · ? / esc / q / ↵ close"

// helpFooterShorter are the footers tried in turn when the long one would
// wrap and cost the overlay a body row at the smallest widths.
var helpFooterShorter = []string{"↑↓ scroll · esc close", "↑↓ scroll · esc", "↑↓ · esc"}

// helpCloseOnly is the footer of a help that fits without scrolling: no
// scroll keys, since they would do nothing.
const helpCloseOnly = "? / esc / q / ↵ close"

var helpCloseOnlyShorter = []string{"esc close"}

// helpOverflows reports whether the help has more lines than the overlay shows.
func (m Model) helpOverflows() bool {
	_, h := m.sh.WideDialogSize()
	return len(m.sh.DialogBodyLines(m.helpBody())) > h
}

// helpFooterText is the longest footer that stays on one row inside the
// overlay with the shell's " · 999 more" after it. The scroll keys appear only
// when the help overflows.
func (m Model) helpFooterText() string {
	long, shorter := helpFooter, helpFooterShorter
	if m.sh != nil && !m.helpOverflows() {
		long, shorter = helpCloseOnly, helpCloseOnlyShorter
	}
	if m.sh == nil {
		return long
	}
	w, h := m.sh.WideDialogSize()
	if h > 3 { // only the small regime trades words for a row
		return long
	}
	const more = len(" · 999 more")
	for _, f := range append([]string{long}, shorter...) {
		if ansi.StringWidth(icons.ASCII(f))+more <= w {
			return f
		}
	}
	return shorter[len(shorter)-1]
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

func (m Model) dialogContent() (string, string) {
	switch {
	case m.helpOpen:
		return "Keybindings", m.helpBody()
	case m.formErr != "":
		w, _ := m.sh.DialogSize()
		return "Error", style.Failure.Width(w).Render(safeMultiline(m.formErr)) +
			"\n\n" + style.Faint.Render(icons.ASCII("enter or esc to dismiss"))
	case m.opt.dialog:
		return "Write optimized model?", m.writeDialogBody()
	case m.confirm != nil:
		c := m.confirm
		body := m.confirmLead(c)
		if c.require != "" {
			body += style.Faint.Render("Type "+safeText(c.require)+" to confirm:") +
				"\n" + style.Value.Render("> "+safeText(c.input)) + confirmCursor(c) +
				"\n\n" + style.Faint.Render(icons.ASCII("enter confirm · esc cancel"))
		} else {
			body += "\n\n" + style.Faint.Render(icons.ASCII("y confirm · n / esc / enter cancel"))
		}
		if c.require != "" {
			return m.confirmTitle(c), body
		}
		return "Confirm", body
	case m.paletteOpen:
		prompt := lipgloss.NewStyle().Foreground(style.Primary).Render(icons.ASCII("› ")) + safeText(m.paletteQuery) + style.Faint.Render(icons.ASCII("▏"))
		if m.paletteQuery == "" {
			prompt += style.Faint.Render("type to search commands")
		}
		if m.paletteCompact() {
			// No title or spacer rows: the list gets the room.
			w, _ := m.sh.DialogSize()
			hint := shell.WrapHint(icons.ASCII("↑↓ · ↵ run · esc"), w)
			list := clipRows(m.paletteList.View(), m.sh.DialogBodyRows(false)-1-strings.Count(hint, "\n")-1)
			return "", prompt + "\n" + list + "\n" + style.Faint.Render(hint)
		}
		return "Command palette", prompt + "\n" + m.paletteList.View() + "\n" + style.Faint.Render(icons.ASCII("↑↓ choose · ↵ run · esc close"))
	case m.wb.newPromptOpen:
		// The note row: the error, else the path the name will become.
		dw, _ := m.sh.DialogSize()
		note := ""
		if strings.TrimSpace(m.wb.newPromptInput) != "" {
			note = style.Faint.Render(ansi.Truncate(safeText(wbNewRelPath(m.wb.newPromptDir, m.wb.newPromptInput)), dw, "…"))
		}
		if m.wb.newPromptErr != "" {
			mark := "✗ "
			if icons.Current() == icons.ModeOff {
				mark = "x "
			}
			note = lipgloss.NewStyle().Foreground(style.Red).Render(mark + m.wb.newPromptErr)
		}
		return "New test file", style.Faint.Render("in "+safeText(m.wb.newPromptDir)+"/") +
			"\n" + style.Value.Render("> "+safeText(m.wb.newPromptInput)) +
			"\n" + note + "\n" + style.Faint.Render(icons.ASCII("enter create · esc cancel"))
	case m.formKind == formCreateStore:
		return "Create Store", m.form.View()
	case m.formKind == formWriteTuple:
		return "Write Tuple", m.form.View()
	case m.formKind == formTupleFilter:
		subtitle := "Re-reads from the server.\nNeeds an object; blank clears."
		if m.tupleFilters.draft != m.tupleFilters.wanted {
			subtitle = "The server refused this filter:\n" + safeText(m.tupleFilters.reason)
			if !m.tupleFilters.answered {
				subtitle = "The last read never reached the server.\nTry again."
			}
		}
		// Clamp the subtitle to the rows fitForm budgets for it, so a long
		// server reason can't push the pinned footer off-screen.
		w, _ := m.sh.DialogSize()
		sub := strings.Split(ansi.Wrap(subtitle, w, ""), "\n")
		head, _ := m.formRows()
		if head == 0 { // no room above the form at this size
			return "Filter Tuples", m.form.View()
		}
		gap := "\n\n" // a blank row keeps the sentence off the first label
		if head < 2 {
			gap = "\n"
		} else {
			head--
		}
		if len(sub) > head {
			sub = sub[:head]
			sub[len(sub)-1] = ansi.Truncate(sub[len(sub)-1], max(w-1, 1), "") + "…"
		}
		return "Filter Tuples", style.Faint.Render(strings.Join(sub, "\n")) + gap + m.form.View()
	case m.formKind == formWriteAssertion:
		title := "Add Assertion"
		if m.assertEditIdx >= 0 {
			title = "Edit Assertion"
		}
		return title, m.form.View()
	case m.formKind == formAddProfile:
		return "Add Profile", m.form.View()
	case m.formKind == formEditProfile:
		return "Edit Profile", m.form.View()
	case m.section == secModel && m.modelPicking:
		inner := m.modelsList.View()
		if m.loading && len(m.models) == 0 {
			inner = m.spinner.View() + " loading models…"
		}
		return "Switch model", m.pickerBody(inner, "↑↓ choose · / filter · enter load · esc cancel", "↑↓ · / · ↵ load · esc")
	case m.section == secQuery && m.historyPicking:
		return "Recent queries", m.pickerBody(m.historyList.View(), "↑↓ choose · / filter · enter rerun · esc cancel", "↑↓ · / · ↵ rerun · esc")
	}
	return "", ""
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
			}
		case secChanges:
			if m.changesLoaded {
				it.Badge = itoa(len(m.changes))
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
// except Changes, whose rows are one long tuple each.
func (m Model) listWidth(w int) int {
	if m.section == secChanges {
		return m.changesListWidth(w)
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
	return masterDetailW(list, title, card, listPaneWidth(w), w, h)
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
		return masterDetailW(list, title, card, m.listWidth(w), w, h)
	}
	if !m.detailFull {
		return list
	}
	right := card
	if title != "" {
		right = style.Card(title, card, w)
	}
	return lipgloss.NewStyle().Width(w).Height(h).Render(right)
}

// detailGutter is the blank columns between a master list and its detail pane.
const detailGutter = 2

// masterDetailW is masterDetail with an explicit list-pane width lw, letting a
// section widen the list beyond the default split (the API Logs tab uses it to
// give long URLs more room).
func masterDetailW(list, title, card string, lw, w, h int) string {
	cw := w - lw - detailGutter
	if cw < 10 {
		return list // too narrow: list only
	}
	left := lipgloss.NewStyle().Width(lw).Height(h).Render(list)
	right := card
	if title != "" {
		right = style.Card(title, card, cw)
	}
	right = lipgloss.NewStyle().Width(cw).Height(h).Render(right)
	return lipgloss.JoinHorizontal(lipgloss.Top, left, strings.Repeat(" ", detailGutter), right)
}

// keyValueCard renders aligned key/value lines using style.Key/style.Value,
// mirroring output.KeyValues's alignment but returning a string for use as a
// masterDetail preview body instead of writing to an io.Writer. When width is
// positive, a value too long for the room beside its label wraps onto the
// following lines, indented to the value column, never back under the label.
func keyValueCard(pairs [][2]string, width int) string {
	keyW := 0
	for _, p := range pairs {
		if w := lipgloss.Width(p[0]); w > keyW {
			keyW = w
		}
	}
	valueCol := keyW + 2
	var lines []string
	for _, p := range pairs {
		key, value := safeText(p[0]), safeMultiline(p[1])
		if vw := width - valueCol; width > 0 && vw >= 8 {
			value = style.WrapID(value, vw)
		}
		pad := strings.Repeat(" ", keyW-lipgloss.Width(key))
		indent := strings.Repeat(" ", valueCol)
		for i, v := range strings.Split(value, "\n") {
			if i == 0 {
				lines = append(lines, style.Key.Render(key)+pad+"  "+style.Value.Render(v))
				continue
			}
			lines = append(lines, indent+style.Value.Render(v))
		}
	}
	return strings.Join(lines, "\n")
}

// kvCard is keyValueCard sized to the detail card beside the current list: the
// main width less the list pane and its gap.
func (m Model) kvCard(pairs [][2]string) string {
	return keyValueCard(pairs, m.kvWidth())
}

// kvWidth is the width kvCard lays out in.
func (m Model) kvWidth() int {
	w, _ := m.contentSize()
	if narrowPane(w) {
		return w // the detail has the whole pane
	}
	return w - m.listWidth(w) - detailGutter
}

// wrapTuplePartsAt lays out "user relation object" so a value too wide for w
// breaks between the three parts, never inside one.
func wrapTuplePartsAt(w int, parts ...string) string {
	var lines []string
	cur := ""
	for _, p := range parts {
		switch {
		case cur == "":
			cur = p
		case lipgloss.Width(cur)+1+lipgloss.Width(p) <= w:
			cur += " " + p
		default:
			lines = append(lines, cur)
			cur = p
		}
	}
	return strings.Join(append(lines, cur), "\n")
}

// profilePreview renders the selected profile's title and details for the
// profiles master-detail split, or ("", "") when nothing is selected. Store and
// model are tagged auto (they are managed for you); the token is masked.
func (m Model) profilePreview() (string, string) {
	it, ok := m.profilesList.Selected()
	if !ok {
		return "", ""
	}
	// The ephemeral (seeded) profile isn't in cli.Config; render it from the
	// Model's seeded-connection fields instead.
	if it.ID == m.ephemeralProfile {
		title := sparkBadge() + " " + safeText(m.ephemeralProfile)
		if it.ID == m.profile {
			title += "  · active"
		}
		rows := [][2]string{
			{"API URL", m.ephemeralEndpoint},
			{"Store", autoField(m.ephemeralStoreID)},
			{"Model", autoField(m.ephemeralModelID)},
			{"Auth", "ephemeral — seeded test server (not persisted)"},
		}
		return title, m.kvCard(rows)
	}
	p, ok := m.cli.Config.Get(it.ID)
	if !ok {
		return "", ""
	}
	title := safeText(it.ID)
	if it.ID == m.profile {
		title += "  · active"
	}
	rows := [][2]string{
		{"API URL", p.APIURL},
		{"Store", autoField(p.StoreID)},
		{"Model", autoField(p.ModelID)},
	}
	rows = append(rows, authPreviewRows(p.ResolvedAuth())...)
	return title, m.kvCard(rows)
}

// authPreviewRows renders a profile's auth for the master-detail preview, with
// secrets masked.
func authPreviewRows(a config.Auth) [][2]string {
	method := a.Method
	if method == "" {
		method = config.AuthNone
	}
	rows := [][2]string{{"Auth", method}}
	switch a.Method {
	case config.AuthAPIToken:
		rows = append(rows, [2]string{"Token", maskToken(a.Token)})
	case config.AuthClientCredentials:
		rows = append(rows,
			[2]string{"Client ID", orDash(a.ClientID)},
			[2]string{"Secret", maskToken(a.ClientSecret)},
			[2]string{"Token URL", orDash(a.TokenURL)},
		)
	case config.AuthPrivateKeyJWT:
		rows = append(rows,
			[2]string{"Client ID", orDash(a.ClientID)},
			[2]string{"Key file", orDash(a.KeyFile)},
			[2]string{"Signing", orDash(a.SigningMethod)},
		)
	}
	return rows
}

// orDash renders a value or an em dash when empty.
func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// autoField renders an auto-managed profile value (store/model id): the value
// tagged "auto", or a dash when unset.
func autoField(s string) string {
	if s == "" {
		return "— (auto)"
	}
	return s + " (auto)"
}

// maskToken renders a secret as a fixed dot mask (never a plaintext fragment,
// matching the CLI's mask policy), or a dash when unset.
func maskToken(tok string) string {
	if tok == "" {
		return "—"
	}
	return "••••••••"
}

// storePreview renders the selected store's title and details for the
// stores master-detail split, or ("", "") when nothing is selected.
func (m Model) storePreview() (string, string) {
	it, ok := m.storesList.Selected()
	if !ok || it.Index < 0 || it.Index >= len(m.stores) {
		return "", ""
	}
	s := m.stores[it.Index]
	title := safeText(s.Name)
	if title == "" {
		title = "Store"
	}
	return title, m.kvCard([][2]string{
		{"Name", s.Name},
		{"ID", s.ID},
		{"Created", localStamp(s.CreatedAt)},
	})
}

// tuplePreview renders the selected tuple's title and details for the
// tuples master-detail split, or ("", "") when nothing is selected.
func (m Model) tuplePreview() (string, string) {
	it, ok := m.tuplesList.Selected()
	if !ok || it.Index < 0 || it.Index >= len(m.tuples) {
		return "", ""
	}
	t := m.tuples[it.Index]
	rows := [][2]string{
		{"User", t.Key.User},
		{"Relation", t.Key.Relation},
		{"Object", t.Key.Object},
		{"Tuple", t.Key.User + " " + t.Key.Relation + " " + t.Key.Object},
	}
	return "Tuple", m.kvCard(append(rows, fga.ConditionRows(t.Key.Condition)...))
}

// changePreview renders the selected change's title and details for the
// changes master-detail split, or ("", "") when nothing is selected.
func (m Model) changePreview() (string, string) {
	it, ok := m.changesList.Selected()
	if !ok || it.Index < 0 || it.Index >= len(m.changes) {
		return "", ""
	}
	c := m.changes[it.Index]
	op := "write"
	if c.Operation == "TUPLE_OPERATION_DELETE" {
		op = "delete"
	}
	tuple := wrapTuplePartsAt(m.kvWidth()-lipgloss.Width("Timestamp")-2, c.TupleKey.User, c.TupleKey.Relation, c.TupleKey.Object)
	rows := [][2]string{
		{"Operation", op},
		{"Timestamp", localStamp(c.Timestamp)},
		{"Tuple", tuple},
	}
	return "Change", m.kvCard(append(rows, fga.ConditionRows(c.TupleKey.Condition)...))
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
	prefix := style.Faint.Render(safeText(m.result.vals[0])+" "+safeText(m.result.vals[1])+" "+safeText(m.result.vals[2])) +
		"   "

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

// renderResult renders the current query result inline, with no box. Badge
// results (check) show the ALLOWED/DENIED chip plus latency on one line,
// then the raw detail lines in a faint tone; list-objects/list-users
// results show the title+bullets layout instead. The verdict/flash tint
// that used to color this card's border now colors the "Result" section
// header in queryBody.
func (m Model) renderResult() string {
	msg := m.result
	var body string
	if msg.badge {
		verdict := style.Chip(" "+icons.I().Cross+" DENIED ", style.OnAccent, style.Red)
		if msg.ok {
			verdict = style.Chip(" "+icons.I().Check+" ALLOWED ", style.OnAccent, style.Green)
		}
		meta := style.Faint.Render(itoa(int(msg.ms)) + "ms")
		body = verdict + "  " + meta
		for _, l := range msg.lines {
			body += "\n" + style.Faint.Render(safeText(l))
		}
	} else {
		body = lipgloss.NewStyle().Bold(true).Foreground(style.Muted).Render(safeText(msg.title))
		for _, l := range msg.lines {
			body += "\n" + style.Bullet() + " " + style.Value.Render(safeText(l))
		}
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
		return m.emptyState(icons.I().Assert, "No assertions yet", "[a] add an assertion")
	}
	w, h := m.contentSize()
	// Key hints live in the status bar like every other panel; here we show only
	// the pass/fail tally above the list/detail split, and only once a run has
	// produced one (the list is sized one line shorter to make room — see resize).
	var tally string
	if m.assertHasResults() {
		pass, fail := 0, 0
		for _, r := range m.assertResults {
			if !r.ran {
				continue
			}
			if r.pass {
				pass++
			} else {
				fail++
			}
		}
		tally = style.Success.Render(icons.I().Check+" "+itoa(pass)) + "   " +
			style.Failure.Render(icons.I().Cross+" "+itoa(fail)) + "\n"
		h--
	}
	if m.compact {
		return tally + m.assertionsList.View()
	}
	at, ab := m.assertionPreview()
	return tally + m.split(m.assertionsList.View(), at, ab, w, h)
}

// assertionPreview renders the selected assertion's title and detail card for
// the assertions master-detail split, or ("", "") when nothing is selected. The
// contextual tuples and context are surfaced here — they appear nowhere else.
func (m Model) assertionPreview() (string, string) {
	it, ok := m.assertionsList.Selected()
	if !ok || it.Index < 0 || it.Index >= len(m.assertions) {
		return "", ""
	}
	a := m.assertions[it.Index]
	exp := "denied"
	if a.Expectation {
		exp = "allowed"
	}
	rows := [][2]string{
		{"Tuple", a.TupleKey.User + " " + a.TupleKey.Relation + " " + a.TupleKey.Object},
		{"Expect", exp},
	}
	if it.Index < len(m.assertResults) && m.assertResults[it.Index].ran {
		r := m.assertResults[it.Index]
		if r.pass {
			rows = append(rows, [2]string{"Result", style.Success.Render(icons.I().Check + " PASS")})
		} else {
			rows = append(rows, [2]string{"Result", style.Failure.Render(icons.I().Cross+" FAIL") + style.Faint.Render(": expected "+boolDenyAllow(r.expected)+", got "+boolDenyAllow(r.got))})
		}
	}
	// Each contextual tuple on its own line; only the first carries the label so
	// the rest align beneath it.
	for i, ct := range a.ContextualTuples {
		label := ""
		if i == 0 {
			label = "Contextual Tuples"
		}
		rows = append(rows, [2]string{label, fga.FormatTuple(ct)})
	}
	if ctx := fga.FormatContextJSON(a.Context); ctx != "" {
		rows = append(rows, [2]string{"Context", ctx})
	}
	return "Assertion", m.kvCard(rows)
}

// statusKeys returns the right-aligned keycap hints for the current state.
// Quit ("q") and section-switch ("tab") are only listed where those keys
// actually work: takeover forms, the model editor, and the query form all
// capture every keypress, so those states omit them.
func (m Model) statusKeys() []string {
	// Sub-editors that capture every key advertise only their own bindings.
	switch {
	case m.helpOpen:
		return []string{"↑↓ scroll", "? close"}
	case m.formErr != "":
		return []string{"↵ dismiss", "esc close"}
	case m.confirm != nil && m.confirm.require != "":
		return []string{"↵ confirm", "esc cancel"}
	case m.confirm != nil:
		return []string{"y confirm", "n cancel"}
	case m.opt.dialog && m.modelApplying:
		// The write is on its way: esc is disabled and y is a no-op.
		return []string{"↑↓ scroll", "writing…"}
	case m.opt.dialog && !m.opt.canWrite():
		return []string{"↑↓ scroll", "esc cancel"}
	case m.opt.dialog:
		return []string{"↑↓ scroll", "y write", "esc cancel"}
	case m.paletteOpen:
		return []string{"↑↓ choose", "↵ run", "esc close"}
	case m.formKind == formCreateStore:
		// Single-field form: Enter submits (ctrl+s also works); match the dialog hint.
		return []string{"↵ create", "esc cancel"}
	case m.formKind == formTupleFilter:
		// Nothing is persisted here, so "save" would be misleading.
		return []string{"ctrl+s apply", "esc cancel"}
	case m.formKind != formNone:
		return []string{"ctrl+s save", "esc cancel"}
	case m.filterTyping():
		// Every other key types a letter, "?" included.
		return []string{"↵ apply", "esc cancel"}
	case m.section == secModel && m.editorOpen:
		switch m.editor.Mode() {
		case vimedit.Insert:
			return []string{"ctrl+s apply", "esc normal mode"}
		case vimedit.Command:
			return []string{"↵ run", "esc cancel"}
		case vimedit.Visual, vimedit.VisualLine:
			return []string{"d delete", "y yank", "c change", "esc normal mode"}
		}
		return []string{"ctrl+s apply", "i insert", "u undo", ": command", "esc close"}
	case m.section == secTestResults && m.wb.newPromptOpen:
		return []string{"↵ create", "esc cancel"}
	case m.section == secTestResults && m.wb.running:
		// The run isn't independently cancellable; make clear ctrl+c exits the
		// whole playground rather than just the in-flight suite.
		return []string{"running…", "esc back", "ctrl+c quit"}
	case m.section == secModel && m.modelPicking:
		return []string{"↑↓ choose", "/ filter", "↵ load", "esc cancel"}
	case m.section == secQuery && m.historyPicking:
		return []string{"↑↓ choose", "/ filter", "↵ rerun", "esc cancel"}
	case m.section == secQuery && m.editing:
		// Enter advances between fields and only runs on the last one; ctrl+s
		// runs from anywhere. Spell both out so the hint matches reality.
		// The run keys lead: at the narrowest widths only the first action
		// survives, and "how do I run it" outranks "how do I move".
		keys := []string{"↵ next/run", "ctrl+s run", "↑↓ field", "tab complete/mode"}
		if m.queryWhyReady() {
			keys = append(keys, "ctrl+w why")
		}
		return append(keys, "esc done")
	case m.section == secQuery && m.showRes:
		return []string{"↑↓←→ scroll", "p ACL path", "w close", "esc close"}
	}
	// Sidebar (tab selection) focus: browse tabs, enter to descend.
	if m.focus == shell.FocusSidebar {
		return []string{"↑↓ move", "↵ open", "1–9 jump", "ctrl+k palette", "q quit"}
	}
	// Panel focus: section-specific keys, esc back to the tabs.
	if m.detailShown() {
		// The row actions still act on the hidden list row.
		switch m.section {
		case secProfiles:
			return []string{"↑↓ move", "↵ switch", "a add", "e edit", "d delete", "esc list"}
		case secStores:
			return []string{"↑↓ move", "↵ open", "a add", "d delete", "esc list"}
		}
		return []string{"↑↓ move", "esc list"}
	}
	switch m.section {
	case secProfiles:
		return []string{"↑↓ move", "/ filter", "↵ switch", "a add", "e edit", "d delete", m.escHint()}
	case secStores:
		return []string{"↑↓ move", "/ filter", "↵ open", "a add", "d delete", "r reload", m.escHint()}
	case secModel:
		if m.opt.view == optReview {
			return []string{"↑↓ move", "space accept", "a all", "w write new model", "B benchmark selection", "esc back to graph"}
		}
		if m.opt.view == optBench {
			return []string{"o optimize", "B re-run", "↑↓ move", "esc back to graph"}
		}
		hints := []string{"↑↓ scroll", "←→ pan", m.graphViewHint()}
		if m.graphView == 0 && len(m.graph.Types) > 0 {
			hints = append(hints, "tab select", "↵ expand")
			if m.graphSel != "" {
				hints = append(hints, "a edges")
			}
		}
		return append(hints, "B benchmark · o optimize", "e edit DSL", "m switch", "r reload", "esc back")
	case secTuples:
		if m.width < 120 {
			// The count on the other side of the footer is worth more than the
			// compact-view hint, which the ? overlay also carries.
			return []string{"↑↓ move", "/ filter", "f server filter", "a add", "d del", "r reload", m.escHint()}
		}
		return []string{"↑↓ move", "/ filter", "f server filter", "a add", "d delete", "r reload", m.compactHint(), m.escHint()}
	case secChanges:
		return []string{"↑↓ move", "/ filter", "r reload", m.compactHint(), m.escHint()}
	case secQuery:
		keys := []string{"i/↵ edit", "ctrl+s run", "tab mode"}
		if m.queryWhyReady() {
			keys = append(keys, "w why")
		}
		return append(keys, "H recent", "esc back")
	case secAssertions:
		if len(m.assertions) == 0 {
			return []string{"a add", "esc back"}
		}
		return []string{"↑↓ move", "↵ run", "w why", "a add", "e edit", "d delete", "t run all", m.compactHint(), m.escHint()}
	case secAPILogs:
		keys := []string{"↑↓/jk list", "J/K scroll", "tab section", "←→ url"}
		if m.apiLogTabIsBody() && m.apiLogDetailDrawn() {
			keys = append(keys, "v raw/pretty")
		}
		return append(keys, "x clear", "esc back")
	case secTestResults:
		return m.testResultsFooterKeys()
	}
	return nil
}

// apiLogTabIsBody reports whether the active API Logs detail section is a body,
// the only kind "v" (raw/pretty) changes; headers render the same either way.
func (m Model) apiLogTabIsBody() bool {
	return m.apiLogTab == apiLogTabReqBody || m.apiLogTab == apiLogTabRespBody
}

// apiLogDetailDrawn is whether the API Logs detail pane is on screen: beside
// the list, or full-width once tab opened it in a narrow window. "v" only
// changes what that pane shows.
func (m Model) apiLogDetailDrawn() bool {
	return m.hasDetail() && (!m.splitNarrow() || m.detailFull)
}

// filterTyping is whether the active list's "/" filter is taking the keys.
func (m Model) filterTyping() bool {
	lst := m.activeList()
	return lst != nil && lst.SettingFilter()
}

// overlayOpen is whether a modal that swallows every key (help, a confirmation,
// the optimizer's write dialog, the palette) is up, so the footer names its keys.
func (m Model) overlayOpen() bool {
	return m.helpOpen || m.confirm != nil || m.opt.dialog || m.paletteOpen
}

// escHint is the footer's way-out hint for a list section: while an applied
// "/" filter narrows the rows, the first esc clears it instead of leaving.
func (m Model) escHint() string {
	if lst := m.activeList(); lst != nil && lst.FilterApplied() {
		return "esc clear filter"
	}
	return "esc back"
}

// queryWhyReady is whether Tuple Queries has a check result "w" can explain.
func (m Model) queryWhyReady() bool { return m.hasResult && m.result.badge }

// compactHint labels the "v" view toggle for the status bar: it offers the
// mode you would switch to, not the one you are in.
func (m Model) compactHint() string {
	if m.compact {
		return "v detail"
	}
	return "v compact"
}

// testResultsFooterKeys returns the Tests section's footer keycap hints,
// tiered by terminal width (m.width) so the essential navigation ("↑↓
// select") and way-out ("esc back") hints always survive. Without tiering, the
// full hint list renders wider than even a 120-column terminal — and
// shell.Shell.renderStatus truncates the *whole* joined key row from its
// right-hand end when the row overflows, which cuts off the trailing hints
// (esc among them) instead of dropping the least essential ones first. Each
// tier keeps the run/new/coverage actions and a compact, still-accurate label
// for whichever of coverage/verbose is togglable, rather than dropping
// accessibility outright — every binding not shown here still lives in the
// "? help" overlay, always appended by the caller.
func (m Model) testResultsFooterKeys() []string {
	switch {
	case m.width >= 120:
		return []string{"↑↓ select", "↵ " + m.wbEnterLabel(), "a new", "e edit", "d delete", "t run", "T run file", m.wbCoverageFooterHint(), m.wbVerboseFooterHint(), "esc back"}
	case m.width >= 100:
		return []string{"↑↓ select", "↵ " + m.wbEnterLabelShort(), "a new", "e edit", "d del", "t run", m.wbCoverageFooterHint(), m.wbVerboseFooterHint(), "esc back"}
	case m.width >= 80:
		return []string{"↑↓ select", "a new", "t run", m.wbCoverageFooterHint(), "esc back"}
	default:
		return []string{"↑↓ select", "esc back"}
	}
}

// wbEnterLabel names what enter does on the selected Tests row: a file row
// folds or unfolds its tests, a test row shows its explanation.
func (m Model) wbEnterLabel() string {
	node, ok := m.wbSelectedNode()
	switch {
	case ok && node.kind == wbNodeTest:
		return "explain"
	case ok && !m.wb.collapsed[m.wb.files[node.fileIdx].Path]:
		return "collapse"
	}
	return "expand"
}

// wbEnterLabelShort is wbEnterLabel for the 100-column tier, which has no room
// for the long words.
func (m Model) wbEnterLabelShort() string {
	switch m.wbEnterLabel() {
	case "collapse":
		return "fold"
	case "explain":
		return "show"
	}
	return "open"
}

// wbCoverageFooterHint labels the "c" toggle on the Tests footer: what
// pressing it does depends on whether coverage is currently shown. Kept short
// (no "run first"/"unavailable" qualifier — that detail rides on the toast
// handleTestResultsKey raises when "c" can't do anything yet) so it fits the
// responsive footer's narrower tiers too.
func (m Model) wbCoverageFooterHint() string {
	if m.wb.showCoverage {
		return "c hide cov"
	}
	return "c coverage"
}

// wbVerboseFooterHint labels the "v" toggle on the Tests footer: the mode you
// would switch to, not the one you are in.
func (m Model) wbVerboseFooterHint() string {
	if m.wb.verbose {
		return "v hide"
	}
	return "v explain"
}

// graphViewHint labels the "v" toggle on the model pane, offering the view you
// would switch to (the weighted graph, or back to the node-link diagram).
func (m Model) graphViewHint() string {
	if m.graphView == 1 {
		return "v diagram"
	}
	return "v cost view"
}

// sectionStatus is the footer's left-hand message: a count of the current
// section's items. Profiles, Model and Tuple Queries have nothing to count and
// show no message. Transient feedback (errors, successes) rides on toasts, and
// the spinner marks in-flight loads.
func (m Model) sectionStatus() string {
	if m.mutationStatus != "" {
		return m.mutationStatus
	}
	switch m.section {
	case secStores:
		return countRows(m.storesList, len(m.stores), "store")
	case secTuples:
		noun := "tuple"
		if m.tupleFilters.applied.Active() {
			noun = "matching tuple"
		}
		if m.tuplesCapped {
			if shown, ok := filteredRows(m.tuplesList); ok {
				return fmt.Sprintf("%d of first %d %ss", shown, len(m.tuples), noun)
			}
			return fmt.Sprintf("first %d %ss (more exist)", len(m.tuples), noun)
		}
		return countRows(m.tuplesList, len(m.tuples), noun)
	case secChanges:
		if m.changesCapped {
			if shown, ok := filteredRows(m.changesList); ok {
				return fmt.Sprintf("%d of latest %d changes", shown, len(m.changes))
			}
			return fmt.Sprintf("latest %d of %d changes", len(m.changes), m.changesTotal)
		}
		return countRows(m.changesList, len(m.changes), "change")
	case secAssertions:
		return countRows(m.assertionsList, len(m.assertions), "assertion")
	case secQuery:
		return plural(len(m.history), "recent query")
	case secAPILogs:
		if m.recorder == nil {
			return plural(0, "request")
		}
		return plural(m.recorder.Len(), "request")
	case secTestResults:
		return plural(m.testCount(), "test") + " in " + plural(len(m.wb.files), "file")
	}
	return ""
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

// footerActions is the footer's action list and its right-hand tail (the exit
// hint and "? help"). A mode that has taken the keyboard lists its own keys, the
// status keys; otherwise the actions are the current section's main ones.
func (m Model) footerActions() ([]shell.Action, []string) {
	if m.overlayOpen() {
		// "?" does nothing inside these, so no "? help".
		return shell.SplitKeys(m.statusKeys())
	}
	keys := m.statusKeys()
	if !m.questionIsTyped() {
		keys = append(keys, "? help")
	}
	acts, tail := shell.SplitKeys(keys)
	if m.modeOwnsKeyboard() || m.filterTyping() || m.formKind != formNone || m.formErr != "" ||
		(m.section == secTestResults && (m.wb.newPromptOpen || m.wb.running)) {
		return acts, tail
	}
	var groups [][2]string
	switch m.section {
	case secProfiles:
		groups = [][2]string{{"↵", "switch"}, {"a", "add"}, {"e", "edit"}, {"d", "delete"}, {"/", "filter"}}
	case secStores:
		groups = [][2]string{{"↵", "open"}, {"a", "add"}, {"d", "delete"}, {"/", "filter"}, {"r", "reload"}}
	case secModel:
		tail := [][2]string{{"e", "edit DSL"}, {"o", "optimize"}, {"m", "switch model"}, {"B", "benchmark"}, {"r", "reload"}}
		switch {
		case m.graphView == 1 && m.focus == shell.FocusPanel:
			groups = append([][2]string{{"v", "diagram"}, {"↑↓←→", "pan"}}, tail...)
		case m.graphView == 1:
			groups = append([][2]string{{"v", "diagram"}}, tail...)
		case m.focus == shell.FocusSidebar:
			groups = append([][2]string{{"↵", "open"}, {"v", "cost view"}}, tail...) // from the tabs enter descends into the panel
		case m.graphSel == "":
			// Nothing is selected, so enter and "a" have no card to act on.
			groups = append([][2]string{{"tab", "select"}, {"v", "cost view"}}, tail...)
		default:
			groups = append([][2]string{{"↵", "expand"}, {"a", "edges"}, {"v", "cost view"}}, tail...)
		}
	case secTuples:
		groups = [][2]string{{"a", "add"}, {"d", "delete"}, {"/", "filter"}, {"f", "server filter"}, {"v", "compact"}, {"r", "reload"}}
	case secChanges:
		groups = [][2]string{{"/", "filter"}, {"v", "compact"}, {"r", "reload"}}
	case secQuery:
		groups = [][2]string{{"↵", "edit"}, {"ctrl+s", "run"}, {"tab", "mode"}, {"H", "recent"}}
		if m.queryWhyReady() {
			groups = [][2]string{{"↵", "edit"}, {"ctrl+s", "run"}, {"tab", "mode"}, {"w", "why"}, {"H", "recent"}}
		}
		if m.focus == shell.FocusSidebar { // tab and ctrl+s act in the panel only
			groups = [][2]string{{"↵", "edit"}, {"H", "recent"}}
			if m.queryWhyReady() {
				groups = [][2]string{{"↵", "edit"}, {"w", "why"}, {"H", "recent"}}
			}
		}
	case secAssertions:
		groups = [][2]string{{"↵", "run"}, {"w", "why"}, {"t", "run all"}, {"a", "add"}, {"e", "edit"}, {"d", "delete"}, {"/", "filter"}, {"r", "reload"}, {"v", strings.TrimPrefix(m.compactHint(), "v ")}}
		if len(m.assertions) == 0 {
			groups = [][2]string{{"a", "add"}}
		}
	case secAPILogs:
		groups = [][2]string{{"tab", "section"}, {"J/K", "scroll"}}
		if m.apiLogTabIsBody() && m.apiLogDetailDrawn() {
			groups = append(groups, [2]string{"v", "raw/pretty"})
		}
		groups = append(groups, [2]string{"x", "clear"})
		if m.focus == shell.FocusSidebar { // tab and J/K act in the panel only
			groups = [][2]string{{"↵", "open"}, {"x", "clear"}}
		}
	case secTestResults:
		groups = [][2]string{{"↵", m.wbEnterLabel()}, {"t", "run"}, {"T", "run file"}, {"a", "add"}, {"e", "edit"}, {"d", "delete"}, {"v", strings.TrimPrefix(m.wbVerboseFooterHint(), "v ")}, {"c", strings.TrimPrefix(m.wbCoverageFooterHint(), "c ")}}
	}
	switch {
	case m.focus != shell.FocusPanel:
	case m.detailShown() && m.section == secProfiles:
		groups = [][2]string{{"↑↓", "move"}, {"↵", "switch"}, {"a", "add"}, {"e", "edit"}, {"d", "delete"}}
	case m.detailShown() && m.section == secStores:
		groups = [][2]string{{"↑↓", "move"}, {"↵", "open"}, {"a", "add"}, {"d", "delete"}}
	case m.detailShown() && m.section == secAPILogs:
		groups = append([][2]string{{"↑↓", "entry"}}, groups...)
	case m.detailShown():
		groups = [][2]string{{"↑↓", "move"}}
	case m.narrowList() && m.section == secAPILogs:
		groups = append([][2]string{{"tab", "detail"}}, groups[2:]...) // J/K scroll has nothing to scroll yet
	case m.narrowList():
		groups = append([][2]string{{"tab", "detail"}}, groups...)
	}
	if m.focus == shell.FocusSidebar {
		// Enter from the tabs descends into the panel; it does not run the
		// panel's own action, so every section says "open" (Tuple Queries
		// starts editing).
		hasEnter := false
		for i, g := range groups {
			if g[0] == "↵" {
				hasEnter = true
				if m.section != secQuery {
					groups[i][1] = "open"
				}
			}
		}
		if !hasEnter {
			groups = append([][2]string{{"↵", "open"}}, groups...)
		}
	}
	acts = make([]shell.Action, 0, len(groups))
	for _, g := range groups {
		// From the sidebar a key that would act on an unselected row does
		// nothing, so it is not advertised there.
		if tok := footerKeyToken(g[0]); m.focus == shell.FocusSidebar && len(tok) == 1 && !m.sidebarReplays(tok) {
			continue
		}
		acts = append(acts, shell.Action{Key: g[0], Label: g[1]})
	}
	// Last, so it is the first to drop at narrow widths.
	if m.focus == shell.FocusSidebar {
		acts = append(acts, shell.Action{Key: "ctrl+k", Label: "palette"})
	}
	return acts, tail
}

// questionIsTyped is whether "?" never reaches the help handler because the
// open form, dialog, editor or picker types or swallows it, so the footer must
// not offer "? help" (nor "? more") there.
func (m Model) questionIsTyped() bool {
	return m.formKind != formNone || m.formErr != "" || m.editorOpen ||
		m.editing || m.modelPicking || m.historyPicking || m.wb.newPromptOpen || m.filterTyping()
}

// modeOwnsKeyboard is whether a sub-mode of the section (the DSL editor, the
// optimizer, the query form, the resolution tree, a picker) is capturing keys,
// so the footer must name its keys and not the section's.
func (m Model) modeOwnsKeyboard() bool {
	switch m.section {
	case secModel:
		return m.editorOpen || m.opt.view != optNone || m.modelPicking
	case secQuery:
		return m.editing || m.showRes || m.historyPicking
	}
	return false
}

// positionText is the status line's right-aligned cursor position.
func (m Model) positionText() string {
	pos := func(l *list.List, noun string, n int) string {
		if l == nil || n == 0 {
			return ""
		}
		if shown, ok := filteredRows(l); ok {
			if shown == 0 {
				return ""
			}
			n = shown
		}
		return fmt.Sprintf("%s %d/%d", noun, l.Model.Index()+1, n)
	}
	switch m.section {
	case secProfiles:
		return pos(m.profilesList, "profile", len(m.profilesList.Model.Items()))
	case secStores:
		return pos(m.storesList, "store", len(m.stores))
	case secTuples:
		return pos(m.tuplesList, "tuple", len(m.tuples))
	case secChanges:
		return pos(m.changesList, "change", len(m.changes))
	case secAssertions:
		return pos(m.assertionsList, "assertion", len(m.assertions))
	case secQuery:
		// The open resolution tree has no fields; the form's position would
		// read as a stale "field 1/4" over it.
		if m.showRes && m.resTree != nil {
			return scrollCue(m.resVP) + plural(resNodeCount(m.resTree), "node")
		}
		if m.qform == nil {
			return ""
		}
		at, n := m.qform.Position()
		return fmt.Sprintf("field %d/%d", at, n)
	case secAPILogs:
		if m.recorder == nil {
			return ""
		}
		if n := m.recorder.Len(); n > 0 {
			return fmt.Sprintf("request %d/%d", min(max(m.apiLogSel, 0), n-1)+1, n)
		}
	case secTestResults:
		if nodes := m.wbVisibleNodes(); len(nodes) > 0 {
			return fmt.Sprintf("row %d/%d", min(max(m.wb.treeSel, 0), len(nodes)-1)+1, len(nodes))
		}
	case secModel:
		// The graph runs off the right edge: say so, in the glyph the mode allows.
		more := ""
		if len(m.graph.Types) > 0 && !m.editorOpen && m.opt.view == optNone {
			more = scrollCue(m.graphVP)
			if m.graphView == 1 { // the cost view is panned, like its footer says
				more = strings.Replace(more, " scroll", " pan", 1)
			}
		}
		for i, t := range m.graph.Types {
			if t.Name == m.graphSel {
				return more + fmt.Sprintf("type %d/%d · %s", i+1, len(m.graph.Types), plural(m.relationCount(), "relation"))
			}
		}
		if n := len(m.graph.Types); n > 0 {
			return more + plural(n, "type") + " · " + plural(m.relationCount(), "relation")
		}
	}
	return ""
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

// formDialogActive reports whether the dialog on screen is the open form
// (none of the overlays that outrank it in dialogContent is showing).
func (m Model) formDialogActive() bool {
	return m.form != nil && m.formKind != formNone && !m.helpOpen && m.formErr == "" &&
		!m.opt.dialog && m.confirm == nil && !m.paletteOpen && !m.wb.newPromptOpen
}

// formFooterHint is the key-hint line a form dialog pins as its last line.
func formFooterHint(kind formKind) string {
	const base = "tab/↑↓ move · enter next · ctrl+s save · esc cancel"
	switch kind {
	case formCreateStore:
		// One field, so enter is the last field's enter and creates.
		return "enter create · esc cancel"
	case formWriteTuple:
		return base
	case formTupleFilter:
		// Nothing is persisted here, so "save" would be misleading.
		return "tab/↑↓ move · enter next · ctrl+s apply · esc cancel"
	case formWriteAssertion:
		return base
	case formAddProfile, formEditProfile:
		return "tab/↑↓ move · enter next · ←→ auth method · ctrl+s save · esc cancel"
	}
	return ""
}

// formHint is formFooterHint, except that in the small regime a hint taking
// more than two rows gives way to the keys that matter, so the form keeps a
// row for its input beside an error. The other keys still work.
func (m Model) formHint() string {
	return m.formHintFor(m.form != nil && m.formKind == formWriteAssertion && m.form.FocusedLabel() == "Expect")
}

// formHintFor is formHint with or without the toggle key, which only the
// Expect field answers to.
func (m Model) formHintFor(toggle bool) string {
	hint := formFooterHint(m.formKind)
	if toggle {
		hint += " · space toggle"
	}
	if hint == "" || m.sh == nil {
		return hint
	}
	if _, h := m.sh.DialogSize(); h <= 3 && m.sh.DialogFooterRows(hint) > 2 {
		verb := "save"
		if strings.Contains(hint, "ctrl+s apply") {
			verb = "apply" // the filter persists nothing
		}
		return "ctrl+s " + verb + " · esc cancel"
	}
	return hint
}

// formHeadRows is the worst-case rows a form dialog draws above its form
// (the tuple filter's subtitle or server-refusal reason).
func formHeadRows(kind formKind) int {
	if kind == formTupleFilter {
		return 4
	}
	return 0
}

// dialogFooter is the key-hint block the shell pins as the last lines of the
// open form dialog, so a short terminal scrolls the fields, never the hint.
func (m Model) dialogFooter() string {
	if m.helpOpen {
		return style.Faint.Render(m.helpFooterText())
	}
	if !m.formDialogActive() {
		return ""
	}
	if h := m.formHint(); h != "" {
		return style.Faint.Render(h)
	}
	return ""
}

// fitForm sizes the open form to the dialog: the budget DialogSize gives,
// less the rows above the form and any extra footer lines.
func (m *Model) fitForm() {
	if m.form == nil {
		return
	}
	w, _ := m.sh.DialogSize()
	m.form.SetWidth(w)
	_, rows := m.formRows()
	m.form.SetHeight(rows)
}

// formRows splits the rows the open form dialog has for content (the budget
// DialogSize gives, less extra footer lines) into the rows above the form and
// the form's own. The form comes first: it keeps two rows (label and input)
// before anything above it does.
func (m Model) formRows() (head, form int) {
	_, h := m.sh.DialogSize()
	extra := 0
	// Sized for the longest hint, so moving onto the toggle never overflows.
	if hint := m.formHintFor(m.formKind == formWriteAssertion); hint != "" {
		extra = m.sh.DialogFooterRows(hint) - 2
	}
	avail := h - extra
	head = min(formHeadRows(m.formKind), max(avail-2, 0))
	return head, max(avail-head, 1)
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
