package playground

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// confirmLead is a confirm dialog's body down to the typed-ID prompt: what the
// question in the title is about and what follows from a yes, ending in the
// blank line before "Type ... to confirm:" when the dialog asks for one.
func (m Model) confirmLead(c *confirmAction) string {
	var lines []string
	switch {
	case c.styled != "":
		lines = append(lines, c.styled)
	case c.subject != "":
		lines = append(lines, viz.Fg(style.TupleObject, safeText(c.subject)))
	}
	if c.detail != "" {
		lines = append(lines, viz.Fg(style.Muted, safeMultiline(c.detail)))
	}
	body := strings.Join(lines, "\n")
	if c.require != "" && body != "" {
		body += "\n\n"
	}
	return body
}

// shortTypedConfirm is a typed-ID confirm in a window too short for all of it:
// what would be deleted, then the input, then what follows from a yes. The
// input's ghost text is the ID, so the prompt names it only once something else
// has been typed.
func (m Model) shortTypedConfirm(c *confirmAction, input string) string {
	prompt, mistyped := "Type this to confirm:", !strings.HasPrefix(c.require, c.input)
	if mistyped {
		prompt = "ID: " + safeText(c.require) // one row, as the input is
	} else if m.buttonAt(m.dialogButtons()) >= 0 {
		// A lit button takes the cursor away, not the text to type.
		input += field.PlaceholderStyle().Render(safeText(strings.TrimPrefix(c.require, c.input)))
	}
	lead := *c
	lead.require, lead.detail = "", ""
	lines := []string{style.Faint.Render(prompt), input}
	if mistyped { // the prompt is longer now, and would push the name away
		lines[0], lines[1] = lines[1], lines[0]
	}
	if head := m.confirmLead(&lead); head != "" {
		lines = append([]string{head}, lines...)
	}
	if c.detail != "" {
		lines = append(lines, viz.Fg(style.Muted, safeMultiline(c.detail)))
	}
	return strings.Join(lines, "\n")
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
// A typed-ID confirm opens at its top; once something is typed, and until the
// user scrolls, the input row stays on screen even when the box has a single
// body row.
func (m Model) dialogScrollOffset() int {
	switch {
	case m.formErr != "":
		return m.errScroll
	case m.opt.dialog && m.confirm == nil:
		return 0
	case m.confirm != nil:
		c := m.confirm
		// Before anything is typed, what would be deleted comes first: a short
		// window must not open past it, on the input.
		if c.require != "" && !c.typed && !c.scrolled {
			return 0
		}
		if c.require != "" && !c.scrolled {
			// The input row is last in view: with room for two rows the
			// prompt shows above it, with one the input alone shows progress.
			w, _ := m.sh.DialogSize()
			_, body := m.dialogContent()
			total := strings.Count(ansi.Wrap(body, w, ""), "\n") + 1
			bodyRows := total - m.sh.DialogMaxScroll(body)
			input := 0
			for i, row := range strings.Split(ansi.Wrap(body, w, ""), "\n") {
				if strings.HasPrefix(ansi.Strip(row), "> ") {
					input = i
				}
			}
			return max(0, input-(bodyRows-1))
		}
		return c.scroll
	case m.shownReview() != nil:
		return m.review.scroll
	}
	return 0
}

// helpRows are the keys that work where the person is: those of the view in
// front, then those that work from anywhere.
func (m Model) helpRows() (front, global [][2]string) {
	// The editor takes the keys wherever they were.
	sidebar := m.focus == shell.FocusSidebar && !inEditor(m)
	switch {
	case m.editorOpen: // every other key is the editor's
		global = [][2]string{{"ctrl+l", "redraw the screen"}, {"ctrl+g", "change the icons"}, {"ctrl+c", "quit"}}
	default:
		global = [][2]string{{"1–9", "jump to a section"}}
		if sidebar {
			global = append(global, [2]string{"↑↓ / j k", "move between sections"},
				[2]string{"↵ / l / →", "open the section"}, [2]string{"q", "quit (from sections)"})
		} else {
			global = append(global, [2]string{"esc / q", "clear the filter, then go back"})
		}
		global = append(global, [2]string{"ctrl+k", "command palette"})
		if !sidebar && hasRows(m) {
			global = append(global, [2]string{"ctrl+d/u", "half a page in a list"})
		}
		global = append(global, [2]string{"ctrl+b", "show or hide the sidebar"}, [2]string{"ctrl+l", "redraw the screen"},
			[2]string{"ctrl+g", "change the icons"}, [2]string{"?", "toggle this help"}, [2]string{"ctrl+c", "quit"})
	}
	for _, a := range actionsOf(m.section) {
		if a.help[1] == "" || !m.applies(a) {
			continue
		}
		// Under the sidebar only what the footer would name works, and GLOBAL
		// has enter. A way to move has no key of its own, so none is named.
		if sidebar && (a.key == "enter" || !m.sidebarActs(a)) {
			continue
		}
		// The detail's "tab" is only named where it opens one.
		if a.name == detailTab.name && !m.narrowList() {
			continue
		}
		front = append(front, [2]string{a.help[0], strings.ReplaceAll(a.help[1], "→", icons.Arrow())})
	}
	// A list of next to nothing says where the rest of the keys are.
	if sidebar && len(front) <= 1 {
		front = append([][2]string{{"↵", "open the section for its keys"}}, front...)
	}
	return front, global
}

// helpBody renders the ? overlay, keys first, as it is them a person opens it
// for: those of the view, those that work from anywhere, then what the view is
// for and what the words mean.
func (m Model) helpBody() string {
	front, global := m.helpRows()
	width := 0 // not laid out yet
	if m.sh != nil {
		width, _ = m.sh.WideDialogSize()
	}
	idea := m.helpIdea()
	if width > 0 {
		idea = lipgloss.NewStyle().Width(width).Render(idea)
	}
	shared := helpColumns(front, global)
	frontCols, globalCols := shared, shared
	// Where the shared widths leave no room for two columns, each group goes by
	// its own, so as not to lose its second one to the other's long keys and
	// descriptions. The first key width stays shared.
	if _, _, two := columnDescs(shared, width); !two {
		frontCols, globalCols = helpColumns(front), helpColumns(global)
		frontCols[0].key, globalCols[0].key = shared[0].key, shared[0].key
	}
	body := style.Faint.Render(m.helpTitle())
	if len(front) > 0 {
		body += "\n" + keyColumns(front, frontCols, width)
	}
	body += "\n\n" + style.Faint.Render("GLOBAL") + "\n" + keyColumns(global, globalCols, width) +
		"\n\n" + style.Faint.Render("ABOUT") + "\n" + idea +
		"\n\n" + shell.MouseHelp() +
		"\n\n" + style.Faint.Render("WORDS") + "\n" + shell.KeyTable(helpWords, width) + "\n" + helpMore
	if m.sh != nil {
		body += "\n\n" + m.sh.VersionsHelp()
	}
	return body
}

// helpColumnMin is the narrowest a description is folded to for the sake of a
// second column.
const helpColumnMin = 29

// columnGap is the space between the two columns of keys.
const columnGap = 4

// columnDescs is how wide the two columns' descriptions are drawn in width,
// and whether both stay readable side by side.
func columnDescs(cols [2]columnWidth, width int) (l, r int, two bool) {
	ld, rd := cols[0].desc, cols[1].desc
	// What the descriptions share, the two cells after each key taken off.
	room := width - columnGap - cols[0].key - cols[1].key - 4
	l, r = ld, rd
	switch {
	case ld+rd <= room:
	case rd <= room/2:
		l = room - rd
	case ld <= room/2:
		r = room - ld
	default:
		l, r = room/2, room-room/2
	}
	return l, r, l >= min(ld, helpColumnMin) && r >= min(rd, helpColumnMin)
}

// keyColumns lays rows out in two columns where the descriptions of both stay
// readable in width, and in one where they would not. cols are the widths the
// group goes by; the help's groups share them where they can, so that their
// columns start in the same places.
func keyColumns(rows [][2]string, cols [2]columnWidth, width int) string {
	left, right := halves(rows)
	lk, rk := cols[0].key, cols[1].key
	l, r, two := columnDescs(cols, width)
	if !two {
		return shell.KeyTable(padKeys(rows, max(lk, rk)), width)
	}
	if len(right) == 0 {
		return shell.KeyTable(padKeys(rows, lk), width)
	}
	table := shell.KeyTable(padKeys(left, lk), lk+2+l)
	return lipgloss.JoinHorizontal(lipgloss.Top,
		lipgloss.NewStyle().Width(lk+2+l).Render(table), strings.Repeat(" ", columnGap),
		shell.KeyTable(padKeys(right, rk), rk+2+r))
}

// columnWidth is the widest key and the widest description of one column.
type columnWidth struct{ key, desc int }

// helpColumns measures the left and the right column over all the groups.
func helpColumns(groups ...[][2]string) (cols [2]columnWidth) {
	for _, rows := range groups {
		left, right := halves(rows)
		for i, half := range [][][2]string{left, right} {
			for _, r := range half {
				cols[i].key = max(cols[i].key, lipgloss.Width(icons.ASCII(r[0])))
				cols[i].desc = max(cols[i].desc, lipgloss.Width(icons.ASCII(r[1])))
			}
		}
	}
	return cols
}

// halves splits rows into the two columns, the left one the longer.
func halves(rows [][2]string) (left, right [][2]string) {
	n := (len(rows) + 1) / 2
	return rows[:n], rows[n:]
}

// padKeys widens every key to w cells, which is where its description starts.
func padKeys(rows [][2]string, w int) [][2]string {
	out := make([][2]string, len(rows))
	for i, r := range rows {
		key := icons.ASCII(r[0])
		out[i] = [2]string{key + strings.Repeat(" ", max(0, w-lipgloss.Width(key))), r[1]}
	}
	return out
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
	// A question that comes up while the palette is being typed in waits for it.
	if m.pal != nil {
		return "", ""
	}
	// The form's height follows what is typed and shown, so it is fitted to
	// the box each time it is drawn.
	if m.formDialogActive() {
		m.fitForm()
	}
	switch {
	case m.helpOpen:
		return "Help", m.helpBody()
	case m.formErr != "":
		w, _ := m.sh.DialogSize()
		return "Error", style.Failure.Width(w).Render(safeMultiline(m.formErr))
	case m.opt.dialog && m.confirm == nil: // ctrl+c asks in front of it
		return "Write optimized model?", m.writeDialogBody()
	case m.confirm != nil:
		c := m.confirm
		body := m.confirmLead(c)
		if c.require != "" {
			cursor := confirmCursor(c)
			if m.buttonAt(m.dialogButtons()) >= 0 {
				cursor = ""
			}
			w, _ := m.sh.DialogSize()
			// One row: a longer text shows its end.
			shown := safeText(c.input)
			if over := ansi.StringWidth(shown) - (w - 3); over > 0 {
				shown = ansi.TruncateLeft(shown, over+1, "…")
			}
			input := style.Value.Render("> "+shown) + cursor
			full := body + style.Faint.Render("Type "+safeText(c.require)+" to confirm:") + "\n" + input
			_, rows := m.sh.DialogRoom(m.dialogButtons(), m.dialogFooter(), false)
			if strings.Count(ansi.Wrap(full, w, ""), "\n") < rows {
				return c.title, full
			}
			return c.title, m.shortTypedConfirm(c, input)
		}
		return c.title, body
	case m.shownReview() != nil:
		_, room := m.sh.DialogRoom(m.dialogButtons(), "", true)
		title := "Apply this model?"
		if m.review.older() {
			title = "Write an older model as the newest?"
		}
		return title, m.review.body(room < 8)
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
		// The text is the workbench's; the form only draws it as the others do.
		file := field.NewForm(field.New("File", "documents.test.yaml"))
		file.SetWidth(dw)
		file.SetValues([]string{safeText(m.wb.newPromptInput)})
		file.Init() // focus, with the caret at the end
		body := style.Faint.Render("in "+safeText(m.wb.newPromptDir)+"/") +
			"\n" + strings.TrimRight(file.View(), "\n") + "\n" + note
		return "New test file", body
	case m.formKind == formCreateStore:
		return "Create a store", m.form.View()
	case m.formKind == formWriteTuple:
		return "Write a tuple", m.form.View() + m.asksLine()
	case m.formKind == formTupleFilter:
		_, _, example := modelExamples(m.graph)
		kind := typeOf(example) + ":"
		subtitle := "Object needed: " + kind + "x,\nor " + kind + " with a user.\nThe server filters. Empty all fields to see everything."
		if m.tupleFilters.draft != m.tupleFilters.wanted {
			subtitle = "The server refused this filter:\n" + safeText(m.tupleFilters.reason)
			if !m.tupleFilters.answered {
				subtitle = "The last read never reached the server.\nctrl+s tries again."
			}
		}
		// Clamp the subtitle to the rows fitForm budgets for it, so a long
		// server reason can't push the pinned footer off-screen.
		w, _ := m.sh.WideDialogSize()
		sub := strings.Split(ansi.Wrap(subtitle, w, ""), "\n")
		head, _ := m.formRows()
		if head == 0 { // no room above the form at this size
			return "Filter the tuples", m.form.View()
		}
		gap := "\n\n" // a blank row keeps the sentence off the first label
		if head < 2 || m.short() {
			gap = "\n"
		} else {
			head--
		}
		if len(sub) > head {
			sub = sub[:head]
			sub[len(sub)-1] = ansi.Truncate(sub[len(sub)-1], max(w-1, 1), "") + "…"
		}
		return "Filter the tuples", style.Faint.Render(strings.Join(sub, "\n")) + gap + m.form.View()
	case m.formKind == formWriteAssertion:
		title := "Add an assertion"
		if m.assertEditing != nil && !m.assertAsNew {
			title = "Edit the assertion"
		}
		sub := m.saveAssertionHead()
		if sub == nil {
			return title, m.form.View()
		}
		title = "Save as an assertion"
		head, _ := m.formRows()
		if head == 0 { // no room above the form at this size
			return title, m.form.View()
		}
		gap := "\n\n"
		if head <= len(sub) {
			gap = "\n"
			if len(sub) > head {
				sub = sub[:head]
				w, _ := m.sh.WideDialogSize()
				sub[head-1] = ansi.Truncate(sub[head-1], max(w-1, 1), "") + "…"
			}
		}
		return title, style.Faint.Render(strings.Join(sub, "\n")) + gap + m.form.View()
	case m.formKind == formAddProfile:
		return "Add a profile", m.form.View()
	case m.formKind == formEditProfile:
		return "Edit the profile", m.form.View()
	case m.section == secModel && m.modelPicking:
		inner := m.modelsList.View()
		if m.loading && len(m.models) == 0 {
			w, _ := m.sh.DialogSize()
			inner = m.loadingLine("loading models…", w)
		} else if m.modelsFailed && len(m.models) == 0 {
			inner = style.Faint.Render("Could not load the versions. Close this and press m to try again.")
		}
		// As tall as all the models need, filtered or not, so the box does not
		// move while a filter is typed: the filter's row, then two per model.
		if n := len(m.modelsList.Model.Items()); n > 0 {
			inner = clipRows(inner, 1+2*n)
		}
		title := "Switch model"
		if m.modelsCapped && len(m.models) > 0 {
			title += " · the newest " + itoa(modelsDisplayCap)
		}
		body := m.pickerBody(inner)
		if m.versionNoteRoom() > 0 && len(m.models) > 0 {
			body += "\n\n" + m.versionNote()
		}
		return title, body
	case m.section == secQuery && m.historyPicking:
		return "Recent queries", m.pickerBody(m.historyList.View())
	}
	return "", ""
}

// formDialogActive reports whether the dialog on screen is the open form
// (none of the overlays that outrank it in dialogContent is showing).
func (m Model) formDialogActive() bool {
	return m.form != nil && m.formKind != formNone && !m.helpOpen && m.formErr == "" &&
		!m.opt.dialog && m.confirm == nil && m.shownReview() == nil && m.pal == nil && !m.wb.newPromptOpen
}

func (m Model) onFormButton() bool {
	return m.formDialogActive() && m.buttonAt(m.dialogButtons()) >= 0
}

// formHeadRows is the worst-case rows a form dialog draws above its form
// (the tuple filter's subtitle or server-refusal reason).
func formHeadRows(kind formKind) int {
	if kind == formTupleFilter {
		return 4
	}
	return 0
}

// dialogFooter is the line beside the open dialog's buttons: how to scroll the
// help, or, after a press beside a form did not close it, what does. The keys
// are in the status row.
func (m Model) dialogFooter() string {
	switch {
	case m.helpOpen:
		return style.Faint.Render(m.helpFooterText())
	case m.formNote && (m.formDialogActive() || m.dialogID().kind == "file"):
		return viz.Fg(style.Amber, "esc discards what you typed")
	}
	return ""
}

// formClipped reports whether the dialog's title has to say which field is
// focused: the form is taller than the rows it has.
func (m Model) formClipped() bool {
	_, n := m.form.Position()
	_, rows := m.formRows()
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
	m.form.SetShort(m.short())
	m.form.CountHidden()
	_, rows := m.formRows()
	m.form.SetHeight(m.form.FitHeight(rows))
}

// formRows splits the rows the open form dialog has for content into the rows
// above the form and the form's own. The form comes first: it keeps two rows
// (label and input) before anything above it does.
func (m Model) formRows() (head, form int) {
	_, avail := m.formRoom(m.dialogFooter())
	want := formHeadRows(m.formKind)
	if said := m.saveAssertionHead(); said != nil {
		want = len(said) + 1 // and a blank row
	}
	if m.short() && want > 0 {
		want-- // no blank row over the form
	}
	head = min(want, max(avail-2, 0))
	return head, max(avail-head, 1)
}

// short reports a window with no rows to spare for the blank ones inside a form
// dialog.
func (m Model) short() bool { return m.height < 24 }

// asksLine is the row under the write form that reads out the tuple as it is
// typed, "" when the form needs the rows.
func (m Model) asksLine() string {
	w, _ := m.formRoom("")
	blank := "\n" // the row between the form and the sentence
	if m.short() {
		blank = ""
	}
	if _, rows := m.formRows(); m.form.FullHeight()+len(blank)+1 > rows {
		return ""
	}
	vals := m.form.Values()
	return blank + "\n" + viz.TupleAsk(viz.TupleRef{User: vals[0], Relation: vals[1], Object: vals[2]}, w) + blank
}
