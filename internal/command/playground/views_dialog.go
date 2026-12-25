package playground

import (
	"fmt"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

// confirmLead is a confirm dialog's body down to the typed-ID prompt: the
// question and its detail, ending in the blank line before "Type ... to
// confirm:" when the dialog asks for one. A typed-ID confirm carries its
// question in the dialog title (confirmTitle), so its body starts at the detail.
func (m Model) confirmLead(c *confirmAction) string {
	if c.require == "" {
		subject := c.styled
		if subject == "" {
			subject = style.Warn.Render(safeText(c.subject))
		}
		body := style.Value.Render(safeText(c.action)+" ") +
			subject +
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
		{"ctrl+b", "show or hide the sidebar"},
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
		section = [][2]string{{"↑↓", "move"}, {"/", "filter"}, {"↵", "open store"}, {"a / n", "add"}, {"d", "delete"}, {"r", "reload"}, {"y", "copy the store ID"}}
	case secModel:
		section = [][2]string{{"↑↓ k/j", "scroll"}, {"←→ h/l", "pan"}, {"pgup/pgdn b/f/space", "page"}, {"g/G home/end", "top/bottom"}, {"v", "cost view"}, {"tab/shift+tab", "select type"}, {"↵", "expand/collapse"}, {"E", "expand/collapse all"}, {"a", "edges: selected/all lines"}, {"B", "benchmark the model"}, {"o", "review optimizations"}, {"e", "edit DSL"}, {"m", "switch model"}, {"r", "reload"}, {"y", "copy the model ID (in the switcher, the highlighted one)"}}
	case secTuples:
		section = [][2]string{
			{"↑↓", "move"},
			{"/", "filter the loaded rows"},
			{"f", "server filter"},
			{"a", "add"}, {"d", "delete"}, {"c", "check the selected tuple"}, {"r", "reload"}, {"v", "compact view"}, {"y", "copy the tuple"},
		}
	case secChanges:
		section = [][2]string{{"↑↓", "move"}, {"/", "filter"}, {"r", "reload"}, {"v", "compact view"}}
	case secQuery:
		section = [][2]string{{"i / ↵", "edit query"}, {"ctrl+s", "run the query and free the keys (while editing too)"}, {"↵", "while editing: next field; on the last field, run and free the keys"}, {"esc", "stop editing (again: back to sections)"}, {"tab / shift+tab", "next / previous mode; while editing: next / previous field (tab takes a shown completion first)"}, {"[ ]  m", "previous / next mode (not while editing)"}, {"↑ ↓", "move between fields while editing"}, {"→ ctrl+n/p", "accept / cycle suggested type or relation (end of text)"}, {"ctrl+w", "why, while editing"}, {"w", "why: show the check resolution"}, {"a", "save the answer as an assertion"}, {"H", "recent queries"}, {"y", "copy the check's tuple, or all a list found"}, {"p", "resolution tree: full tree / ACL path"}, {"↑↓←→ pgup/pgdn", "resolution tree: scroll"}}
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
	width := 0 // not laid out yet
	if m.sh != nil {
		width, _ = m.sh.WideDialogSize()
	}
	render := func(rows [][2]string) string { return shell.KeyTable(rows, width) }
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
		half := (len(global) + 1) / 2
		left, right := render(global[:half]), render(global[half:])
		if lipgloss.Width(left)+4+lipgloss.Width(right) <= width {
			globalRows = lipgloss.JoinHorizontal(lipgloss.Top, left, "    ", right)
		}
	}
	preamble := style.Faint.Render(icons.ASCII("1–9 sections · ctrl+k commands · esc back · ? close")) + "\n\n"
	if m.sh != nil {
		if _, h := m.sh.WideDialogSize(); h <= 3 {
			preamble = "" // the small layout spends its few rows on the bindings
		}
	}
	body := preamble + style.Faint.Render(strings.ToUpper(sectionNames[m.section])) + "\n" + render(section) + optGroup +
		"\n\n" + style.Faint.Render("GLOBAL") + "\n" + globalRows
	if m.sh != nil {
		body += "\n\n" + m.sh.VersionsHelp()
	}
	return body
}

// helpFooter is the pinned hint line of a help that scrolls; the shell adds its
// " · N more" while there are lines below. The Close button says how to leave.
const helpFooter = "↑↓ pgup/pgdn scroll"

// helpFooterShorter are the footers tried in turn when the long one would
// wrap and cost the overlay a body row at the smallest widths.
var helpFooterShorter = []string{"↑↓ scroll", "↑↓"}

// helpOverflows reports whether the help has more lines than the overlay shows.
func (m Model) helpOverflows() bool {
	_, h := m.sh.DialogRoom(m.dialogButtons(), "", true)
	return len(m.sh.DialogBodyLines(m.helpBody())) > h
}

// helpFooterText is the longest footer that stays on one row inside the
// overlay with the shell's " · 999 more" after it, and "" when nothing is out
// of view.
func (m Model) helpFooterText() string {
	if m.sh == nil {
		return helpFooter
	}
	if !m.helpOverflows() {
		return ""
	}
	w, h := m.sh.WideDialogSize()
	if h > 4 { // only the small regime trades words for a row
		return helpFooter
	}
	const more = len(" · 999 more")
	for _, f := range append([]string{helpFooter}, helpFooterShorter...) {
		if ansi.StringWidth(icons.ASCII(f))+more <= w {
			return f
		}
	}
	return helpFooterShorter[len(helpFooterShorter)-1]
}

// dialogContent returns the title and body for the current modal state, or
// ("", "") when no dialog is open. The shell draws the box.
func (m Model) dialogContent() (string, string) {
	// The form's height follows what is typed and shown, so it is fitted to
	// the box each time it is drawn.
	if m.formDialogActive() {
		m.fitForm()
	}
	switch {
	case m.helpOpen:
		return "Keybindings", m.helpBody()
	case m.formErr != "":
		w, _ := m.sh.DialogSize()
		return "Error", style.Failure.Width(w).Render(safeMultiline(m.formErr))
	case m.opt.dialog:
		return "Write optimized model?", m.writeDialogBody()
	case m.confirm != nil:
		c := m.confirm
		body := m.confirmLead(c)
		if c.require != "" {
			cursor := confirmCursor(c)
			if m.buttonAt(m.dialogButtons()) >= 0 {
				cursor = ""
			}
			body += style.Faint.Render("Type "+safeText(c.require)+" to confirm:") +
				"\n" + style.Value.Render("> "+safeText(c.input)) + cursor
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
			hint := shell.WrapHint(icons.ASCII(pressable("↑↓ · ↵ run · esc")), w)
			list := clipRows(m.paletteList.View(), m.sh.DialogBodyRows(false)-1-strings.Count(hint, "\n")-1)
			return "", prompt + "\n" + list + "\n" + style.Faint.Render(hint)
		}
		return "Command palette", prompt + "\n" + m.paletteList.View() + "\n" + style.Faint.Render(icons.ASCII(pressable("↑↓ choose · ↵ run · esc close")))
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
		body := style.Faint.Render("in "+safeText(m.wb.newPromptDir)+"/") +
			"\n" + style.Value.Render("> "+safeText(m.wb.newPromptInput)) + "\n" + note
		if m.formNote {
			body += "\n" + style.Faint.Render(icons.ASCII(m.outsideNote("")))
		}
		return "New test file", body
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
		w, _ := m.sh.WideDialogSize()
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
		if m.assertEditing != nil {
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
			w, _ := m.sh.DialogSize()
			inner = m.loadingLine("loading models…", w)
		}
		long, short := "↑↓ choose · / filter · enter load · esc cancel", "↑↓ · / · ↵ load · esc"
		if text, _ := m.copyText(); text != "" && !m.modelsList.SettingFilter() {
			short = "↑↓ · / · ↵ load · y · esc"
			// The status row names it too, so it is not worth a second row here.
			all := "↑↓ choose · / filter · enter load · y copy · esc cancel"
			if w, _ := m.sh.DialogSize(); ansi.StringWidth(icons.ASCII(all)) <= w {
				long = all
			}
		}
		// As tall as all the models need, filtered or not, so the box does not
		// move while a filter is typed: the filter's row, then three per model.
		if n := len(m.modelsList.Model.Items()); n > 0 {
			inner = clipRows(inner, 1+3*n)
		}
		return "Switch model", m.pickerBody(inner, long, short)
	case m.section == secQuery && m.historyPicking:
		return "Recent queries", m.pickerBody(m.historyList.View(), "↑↓ choose · / filter · enter rerun · esc cancel", "↑↓ · / · ↵ rerun · esc")
	}
	return "", ""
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
	if m.onFormButton() {
		return m.buttonsHint()
	}
	return m.formHintFor(m.form != nil && m.formKind == formWriteAssertion &&
		(m.form.FocusedLabel() == "Expect" || m.form.FocusedLabel() == contextToggle))
}

func (m Model) onFormButton() bool {
	return m.formDialogActive() && m.buttonAt(m.dialogButtons()) >= 0
}

// buttonsHint names the keys that work with a button focused. It is only read:
// pressing one would send its key to the field instead.
func (m Model) buttonsHint() string {
	if m.sh != nil {
		if _, h := m.formRoom(""); h <= 3 {
			return "←→ · enter · shift+tab"
		}
	}
	return "←→ move · enter press · shift+tab back"
}

// formHintFor is formHint with or without the toggle key, which only the
// Expect field and the context switch answer to.
func (m Model) formHintFor(toggle bool) string {
	hint := buttonHint(formFooterHint(m.formKind))
	if toggle {
		hint += " · space toggle"
	}
	if m.sh == nil {
		return hint
	}
	if _, h := m.formRoom(""); h <= 3 && m.footerRows(hint) > 1 {
		return ""
	}
	return strings.TrimPrefix(hint, " · ")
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
	h := m.formHint()
	// Sized for the longest hint, so the box keeps its height on every field.
	longest := m.longestHint()
	if m.formClipped() {
		at, n := m.form.Position()
		h = strings.TrimSuffix(fieldOf(at, n)+h, " · ")
	}
	if h == "" && longest == "" && !m.formNote {
		return ""
	}
	pad := max(m.footerRows(longest)-m.footerRows(h), 0)
	note := m.outsideNote(h)
	switch {
	case h == "" && !m.formNote:
		note = " " // the row the buttons' hint will take
	case m.onFormButton() && !m.formNote:
		note = h
	}
	return strings.Repeat("\n", pad) + style.Faint.Render(note)
}

// footerRows is the rows hint takes under the open form. The shell's own count
// is of the box last drawn, which may have had the other width.
func (m Model) footerRows(hint string) int {
	w, _ := m.formRoom("")
	return strings.Count(shell.WrapHint(icons.ASCII(hint), w), "\n") + 1
}

// outsideNote is the hint line of a dialog: its pressable keys, or, after a
// press beside it did not close it, a warning that is only read.
func (m Model) outsideNote(hint string) string {
	if m.formNote {
		return "esc discards what you typed"
	}
	return pressable(hint)
}

// fieldOf is the hint's note of which field is focused.
func fieldOf(at, n int) string { return fmt.Sprintf("field %d/%d · ", at, n) }

// longestHint is the longest the open form's hint gets, on any field.
func (m Model) longestHint() string {
	hint := m.formHintFor(m.formKind == formWriteAssertion)
	if m.form != nil && m.formClipped() {
		_, n := m.form.Position()
		hint = strings.TrimSuffix(fieldOf(n, n)+hint, " · ")
	}
	// The buttons' hint counts too, so the box keeps its height on them.
	if b := m.buttonsHint(); m.sh != nil && (hint == "" || m.footerRows(b) > m.footerRows(hint)) {
		hint = b
	}
	if note := m.outsideNote(""); m.formNote && len(note) > len(hint) {
		return note
	}
	return hint
}

// formClipped reports whether the dialog's hint has to say which field is
// focused: the form is taller than the rows it has beside the plain hint. A
// dialog of three rows or fewer says so in its title instead.
func (m Model) formClipped() bool {
	if _, h := m.formRoom(""); h <= 3 {
		return false
	}
	_, n := m.form.Position()
	_, rows := m.splitRows(m.formHintFor(m.formKind == formWriteAssertion))
	return n > 1 && m.form.FullHeight() > rows
}

// fitForm sizes the open form to the dialog, less the rows above the form and
// those of the footer and the buttons.
func (m *Model) fitForm() {
	if m.form == nil {
		return
	}
	w, _ := m.formRoom("")
	m.form.SetWidth(w)
	_, rows := m.formRows()
	m.form.SetHeight(m.form.FitHeight(rows))
}

// formRows splits the rows the open form dialog has for content (the budget
// formRoom gives beside the footer) into the rows above the form and the
// form's own. The form comes first: it keeps two rows (label and input)
// before anything above it does.
func (m Model) formRows() (head, form int) {
	// Sized for the longest hint, so moving onto the toggle never overflows.
	return m.splitRows(m.longestHint())
}

// splitRows is formRows beside the given hint.
func (m Model) splitRows(hint string) (head, form int) {
	_, avail := m.formRoom(hint)
	head = min(formHeadRows(m.formKind), max(avail-2, 0))
	return head, max(avail-head, 1)
}

// hintToken is the key a hint names, "" for one that names none.
func hintToken(hint string) string {
	if rest, ok := strings.CutPrefix(hint, "enter "); ok {
		hint = "↵ " + rest
	}
	return shell.KeyToken(hint)
}

// pressable marks each hint of a dialog footer that names one key.
func pressable(hints string) string {
	parts := strings.Split(hints, " · ")
	for i, p := range parts {
		if tok := hintToken(ansi.Strip(p)); tok != "" {
			parts[i] = hit.Mark("type:"+tok, p)
		}
	}
	return strings.Join(parts, " · ")
}
