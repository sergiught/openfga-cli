package playground

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

func queriesUI() sectionUI {
	return sectionUI{noun: "query", actions: queryActions, body: func(m Model, _, _ int) string { return m.queryBody() }, press: queriesPress, wheel: queriesWheel, keys: queriesKeys}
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
	w, _ := m.sh.MainSize()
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
	w, _ := m.sh.MainSize()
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
		_, h := m.sh.MainSize()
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
	w, h := m.sh.MainSize()
	if m.wideQuery() {
		// The first tab starts where the sentence does.
		return strings.Join(segs, queryModeGap) + "\n\n" + m.sentenceView(w, h-2), 2
	}
	strip := queryModeIndent + strings.Join(segs, queryModeGap)
	if m.queryStripNarrow() {
		// Too narrow for every tab: the active one whole, with cues that more
		// modes sit either side (tab / shift+tab outside the fields, or a click
		// on a cue).
		cue := style.Faint
		strip = hit.Mark("do:mode:prev", cue.Render(icons.ASCII("‹"))) + segs[m.qmode] +
			hit.Mark("do:mode:next", cue.Render(icons.ASCII("›")))
	}
	m.qform.SetSentence(nil, nil)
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
	w, h := m.sh.MainSize()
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

func queriesPress(m Model, h hit.Hit) (tea.Model, tea.Cmd, bool) {
	kind, rest, _ := strings.Cut(h.ID, ":")
	name, arg, _ := strings.Cut(rest, ":")
	switch {
	case (kind == "field" || kind == "fill") && name == "query":
		return handled(m.pressQueryForm(h))
	case kind == "do" && name == "mode":
		switch arg {
		case "prev":
			m.cycleQueryMode(-1)
		case "next":
			m.cycleQueryMode(1)
		default:
			n, _ := strconv.Atoi(arg)
			m.setQueryMode(n)
		}
	case kind == "do" && name == "recent":
		n, err := strconv.Atoi(arg)
		if err != nil || n >= len(m.history) {
			return handled(m, nil)
		}
		m.editing = false
		m.qform.Blur()
		return handled(m.rerunHistory(m.history[n]))
	case kind == "do" && name == "path":
		m.setResPathOnly(arg == "acl")
	default:
		return m, nil, false
	}
	return handled(m, nil)
}

// pressQueryForm presses a query field, which starts typing as enter would.
func (m Model) pressQueryForm(h hit.Hit) (tea.Model, tea.Cmd) {
	m.focus = shell.FocusPanel
	var enter tea.Cmd
	if !m.editing {
		enter = m.enterQueryEdit()
	}
	at, before := m.fieldErrorAt()
	cmd, ok := m.qform.Press(h)
	if !ok {
		return m, enter
	}
	follow, _ := m.syncQueryForm(at, before)
	m.refreshQuerySuggestions()
	return m, tea.Batch(enter, cmd, follow)
}

func queriesWheel(m Model, h hit.Hit, rows int) (tea.Model, tea.Cmd, bool) {
	switch kind, _, _ := strings.Cut(h.ID, ":"); {
	case kind == "list" || kind == "scrollbar":
		return m, nil, false
	case m.showRes:
		m.resVP.SetYOffset(m.resVP.YOffset() + rows)
	default:
		m.qform.Wheel(rows)
	}
	return handled(m, nil)
}

// queryActions are Tuple Queries': the form's own, and those of the resolution
// tree while it is open.
func queryActions() []action {
	return []action{
		{key: "enter", label: "edit", name: "Edit the query", words: "type input", help: [2]string{"i / ↵", "edit query"}, when: queryForm},
		{name: "Run a check", words: "query new", when: hasStore, anywhere: hasStore, run: runACheck},
		{key: "ctrl+s", label: "run", name: "Run the query", words: "submit", help: [2]string{"ctrl+s", "run the query and free the keys (while editing too)"}, panelKey: true, when: queryForm},
		moveRows("↵", "while editing: next field; on the last field, run and free the keys"),
		moveRows("esc", "stop editing (again: back to sections)"),
		{key: "tab", label: "mode", name: "Next query mode", words: "check expand list", help: [2]string{"tab / shift+tab", "next / previous mode; while editing: next / previous field (tab takes a shown completion first)"}, panelKey: true, when: queryForm},
		moveRows("[ ]  m", "previous / next mode (not while editing)"),
		moveRows("↑ ↓", "move between fields while editing"),
		moveRows("→ ctrl+n/p", "accept / cycle suggested type or relation (end of text)"),
		moveRows("ctrl+w", "why, while editing"),
		{key: "w", label: "why", name: "Why: show the resolution", words: "explain tree", help: [2]string{"w", "why: show the check resolution"}, when: func(m Model) bool { return queryForm(m) && m.queryWhyReady() }},
		{key: "a", label: "assert", name: "Save as assertion", words: "add expect", help: [2]string{"a", "save the answer as an assertion"}, when: func(m Model) bool {
			return queryForm(m) && m.queryWhyReady() && m.qmode == 0 && !m.assertionsWriting && m.queryPendingGen == 0
		}},
		{key: "H", label: "recent", name: "Recent queries", words: "history", help: [2]string{"H", "recent queries"}, when: queryForm, anywhere: hasStore},
		{key: "y", label: "copy", name: "Copy the answer", words: "clipboard yank", help: [2]string{"y", "copy the check's tuple, or all a list found"}, at: inPanel, panelKey: true, when: func(m Model) bool {
			text, _ := m.copyText()
			return queryForm(m) && text != ""
		}},
		{shown: "↑↓←→", label: "scroll", help: [2]string{"↑↓←→ pgup/pgdn", "resolution tree: scroll"}, when: treeOpen},
		{key: "p", label: "ACL path", name: "Show the ACL path only", help: [2]string{"p", "resolution tree: full tree / ACL path"}, when: func(m Model) bool { return treeOpen(m) && !m.resPathOnly }},
		{key: "p", label: "full tree", name: "Show the full tree", when: func(m Model) bool { return treeOpen(m) && m.resPathOnly }},
		{key: "w", label: "close", when: treeOpen}, // "esc" is the palette's row
		{key: "esc", label: "close", name: "Close the tree", when: treeOpen},
	}
}

func queryForm(m Model) bool { return !m.showRes }

func treeOpen(m Model) bool { return m.showRes }

// runACheck opens the check form for typing.
func runACheck(m Model) (tea.Model, tea.Cmd) {
	nm, cmd := inSection(m, secQuery, "")
	mm, ok := nm.(Model)
	if !ok {
		return nm, cmd
	}
	if mm.qmode != 0 {
		mm.setQueryMode(0)
	}
	return mm, tea.Batch(cmd, mm.enterQueryEdit())
}

func queriesKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	// While the resolution tree is open it captures navigation.
	if m.showRes {
		switch key {
		case "w":
			m.closeRes()
		case "p":
			m.setResPathOnly(!m.resPathOnly)
		case "left", "h":
			m.resVP.ScrollLeft(4)
		case "right", "l":
			m.resVP.ScrollRight(4)
		default:
			var cmd tea.Cmd
			m.resVP, cmd = m.resVP.Update(msg)
			return handled(m, cmd)
		}
		return handled(m, nil)
	}
	switch key {
	case "i", "enter":
		// Hoisted: enterQueryEdit mutates m through a pointer (editing, and
		// status on the no-store path), and Go leaves a plain read of m
		// unordered against that call — see TUI-F8. Same below.
		cmd := m.enterQueryEdit()
		return handled(m, cmd)
	case "ctrl+s":
		// Run from normal mode: enter the form and submit it through the
		// form's own path, so empty or invalid fields show the same error.
		edit := m.enterQueryEdit()
		if !m.editing {
			return handled(m, nil)
		}
		nm, cmd := m.handleQueryForm(msg)
		if mm, ok := nm.(Model); ok {
			mm.refreshQuerySuggestions()
			nm = mm
		}
		return handled(nm, tea.Batch(edit, cmd))
	case "m", "]", "tab":
		// Browse modes without entering the form.
		m.cycleQueryMode(1)
	case "[", "shift+tab":
		m.cycleQueryMode(-1)
	case "w":
		// Show why: the Check resolution tree for the last check.
		if m.queryWhyReady() {
			m.beginLoad()
			// Asking again about an assertion keeps it on screen.
			m.resFromAssert = m.explaining()
			why := m.startWhy(m.modelID, m.result.vals[0], m.result.vals[1], m.result.vals[2], m.result.qctx)
			return handled(m, why)
		}
		m.status = m.whyRefusal("w")
		return handled(m, m.toasts.Push(toast.Info, m.status))
	case "a":
		return handled(m.saveAsAssertion())
	case "y":
		return handled(m.copySelected())
	case "H":
		if len(m.history) == 0 {
			m.status = "no recent queries yet"
			return handled(m, m.toasts.Push(toast.Info, m.status))
		}
		m.populateHistory()
		m.historyPicking = true
		return handled(m, nil)
	default:
		return m, nil, false
	}
	return handled(m, nil)
}

// saveAsAssertion saves the check on screen as an assertion of the model it ran
// with, expecting the answer it was just given.
func (m Model) saveAsAssertion() (tea.Model, tea.Cmd) {
	var refusal string
	switch {
	case m.qmode != 0:
		refusal = "only a check can be saved as an assertion"
	case m.queryPendingGen != 0:
		refusal = "the query is still running"
	case !m.queryWhyReady():
		refusal = "run a check first"
	case m.assertionsWriting:
		refusal = "assertion write already in progress"
	}
	if refusal != "" {
		m.status = refusal
		return m, m.toasts.Push(toast.Info, m.status)
	}
	r := m.result
	a := openfga.Assertion{
		TupleKey:         openfga.CheckRequestTupleKey{User: r.vals[0], Relation: r.vals[1], Object: r.vals[2]},
		Expectation:      r.ok,
		ContextualTuples: r.qctx.contextual,
		Context:          r.qctx.context,
	}
	m.beginLoad()
	m.assertionsWriting = true
	m.assertionWriteGen++
	m.mutationStatus = "saving assertion…"
	m.status = m.mutationStatus
	return m, saveAssertionCmd(m.ctx, m.client, m.mutationOrigin(m.storeID, r.modelID, m.assertionWriteGen), a)
}
