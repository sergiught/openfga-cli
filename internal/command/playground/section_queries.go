package playground

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

func queriesUI() sectionUI {
	return sectionUI{noun: "query", actions: queryActions, body: func(m Model, _, _ int) string { return m.queryBody() }, press: queriesPress, wheel: queriesWheel, keys: queriesKeys}
}

// Resolution-view header labels, shared by the header renderer and the click
// hit-test (resHeader) so their rendered widths can never drift apart.
const (
	resToggleFull = "Full tree"
	resTogglePath = "Granting path"
)

// resGap is the number of blank rows between the header and the tree in a pane
// of h rows: one, unless that would leave the tree fewer than three.
func resGap(h int) int {
	if h-2 >= 3 {
		return 1
	}
	return 0
}

// queryStripNarrow is whether the pane is too narrow for every mode tab, so
// the strip shows only the active mode between two cues.
func (m Model) queryStripNarrow() bool {
	total := 0
	for _, name := range queryModes {
		total += lipgloss.Width(widget.Tab(name, false))
	}
	w, _ := m.sh.MainSize()
	return total > w
}

func (m Model) queryBody() string {
	body, _ := m.queryLayout()
	return body
}

// resView is the tree's window. When the tree goes on below it, the last row
// counts the rows from there down instead.
func (m Model) resView() string {
	view := m.resVP.View()
	if m.resVP.AtBottom() {
		return view
	}
	rows := strings.Split(view, "\n")
	more := m.resVP.TotalLineCount() - m.resVP.YOffset() - len(rows) + 1
	rows[len(rows)-1] = style.Faint.Render(ansi.Truncate(strconv.Itoa(more)+" more below", m.resVP.Width(), ""))
	return strings.Join(rows, "\n")
}

// queryLayout draws Tuple Queries, and names the body row its form starts on,
// or -1 when no field is drawn. Clicks are matched against it.
func (m Model) queryLayout() (body string, formTop int) {
	m.answers.buttons, m.answers.noWrite, m.answers.ownRow, m.answers.tries, m.answers.scrolls = false, false, false, false, false
	if m.storeID == "" {
		return m.noStoreBody(secQuery, "stores"), -1
	}

	// Resolution tree takes over the panel when open.
	if m.showRes && m.resTree != nil {
		head := m.resHeader()
		w, h := m.sh.MainSize()
		gap := strings.Repeat("\n", resGap(h))
		// The answer takes the blank row, so the tree keeps all of its own.
		if line := m.noneLine(w); line != "" && gap != "" {
			gap = line + "\n"
		}
		return head + "\n" + gap + hit.Area("scroll:res", m.resView()), -1
	}

	// Every query mode is a tab of one strip; `tab` cycles between them while no
	// field has the keyboard (the keys live in the status bar, not here). The
	// fields carry their own focus accents, so no extra box is drawn around them:
	// the main panel frames the whole section.
	segs := make([]string, len(queryModes))
	for i, name := range queryModes {
		segs[i] = hit.Mark("do:mode:"+strconv.Itoa(i), widget.Tab(name, i == m.qmode))
	}
	onModes := m.onButton(modeRow)
	if onModes {
		segs[m.qmode] = hit.Mark("do:mode:"+strconv.Itoa(m.qmode), onModeRow(queryModes[m.qmode]))
	}
	w, h := m.sh.MainSize()
	if m.wideQuery() {
		return strings.Join(segs, "") + "\n\n" + m.sentenceView(w, h-2), 2
	}
	strip := strings.Join(segs, "")
	if m.queryStripNarrow() {
		// Too narrow for every tab: the active one whole, with cues that more
		// modes sit either side (tab / shift+tab outside the fields, or a click
		// on a cue).
		cue := style.Faint
		prev, next := icons.ASCII("‹"), icons.ASCII("›")
		if onModes {
			prev, next = " ", " " // the tab itself has them then
		}
		strip = hit.Mark("do:mode:prev", cue.Render(prev)) + segs[m.qmode] +
			hit.Mark("do:mode:next", cue.Render(next))
	}
	m.qform.SetSentence(nil, nil)
	// The form's natural height, to tell whether everything fits at once.
	m.qform.SetHeight(1 << 20)
	nat := strings.Count(m.qform.View(), "\n") + 1
	// The form is shared state: leave it at the height this frame uses, not the
	// measuring height. The roomy layout shows it whole; the tight one resets it.
	m.qform.SetHeight(nat)
	rem := h - 1 // the mode strip takes one row
	barRows := 0
	if h >= buttonsMin {
		barRows, rem = 1, rem-1
	}
	onForm := m.result.ofField && m.fieldErrorOn(m.narrowForm(nat, rem))
	// The answer as it would be with the pane to itself, under the summary.
	answer := len(m.answerBody(w, rem-1, onForm))
	if barRows == 1 && answer > 0 && m.writeWraps(w) {
		// The write's own row, so the fields leave it that.
		barRows, rem = 2, rem-1
	}
	gap := m.queryFormGap()
	formRows, collapse := nat, false
	// On the modes the fields are one key away, so they stay as while typing.
	typing := m.editing || onModes
	// While typing, the blank row under the tabs stays whatever the answer
	// does, so the form does not move under the caret.
	blank := nat+1 <= rem
	free := rem
	if typing && blank {
		free--
	}
	switch {
	case answer > 0 && nat+gap+answer <= free:
	case !typing:
		// The answer takes the pane from fields that would cut it.
		collapse = answer > 0 || nat > rem
	case answer > 0:
		// Typing: the fields stay and the answer keeps what they leave.
		if free-answer < min(nat, 5) {
			answer = min(answer, max(1, free-2))
		}
		formRows, gap = min(nat, free-answer), 0
	default:
		formRows = min(nat, rem)
	}

	rows := []string{strip}
	room := rem
	if collapse {
		formTop = -1
		rows = append(rows, hit.Mark("key:i", m.queryFormSummary(w)))
		room--
		// The summary has no note row of its own to stand for the blank.
		gap = 0
		if answer < room {
			gap = 1
		}
	} else {
		formTop = 2
		// The blank row under the tabs is for when everything has room.
		if !blank || !typing && answer > 0 && nat+1+gap+answer > rem {
			formTop = 1
		} else {
			rows = append(rows, "")
			room--
		}
		m.qform.SetHeight(max(formRows, 1))
		rows = append(rows, m.qform.View())
		room -= strings.Count(rows[len(rows)-1], "\n") + 1
		onForm = m.fieldErrorOn(rows[len(rows)-1])
	}
	gap = min(gap, max(room, 0))
	if below := m.answerView(w, room-gap+barRows, onForm); below != "" {
		if gap > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, below)
	}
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

func queriesPress(m Model, h hit.Hit) (tea.Model, tea.Cmd, bool) {
	kind, rest, _ := strings.Cut(h.ID, ":")
	name, arg, _ := strings.Cut(rest, ":")
	switch {
	case (kind == "field" || kind == "fill") && name == "query":
		return handled(m.pressQueryForm(h))
	case kind == "do" && name == "mode":
		m.focus = shell.FocusPanel
		switch arg {
		case "prev":
			m.cycleQueryMode(-1)
		case "next":
			m.cycleQueryMode(1)
		default:
			n, _ := strconv.Atoi(arg)
			m.setQueryMode(n)
		}
	case kind == "do" && name == "path":
		m.setResPathOnly(arg == "acl")
	case kind == "do" && name == "recent":
		n, _ := strconv.Atoi(arg)
		return handled(m.pressRecent(n))
	case kind == "do" && name == "found":
		// The press on the chosen name is enter.
		n, _ := strconv.Atoi(arg)
		if m.walking() && m.result.pick == n+1 {
			return handled(m.askFound())
		}
		return handled(m.choose(n), nil)
	case kind == "do" && name == "try":
		n, _ := strconv.Atoi(arg)
		m.focus = shell.FocusPanel
		return handled(m.askTry(n))
	default:
		return m, nil, false
	}
	return handled(m, nil)
}

// pressQueryForm presses a query field, which starts typing as enter would.
func (m Model) pressQueryForm(h hit.Hit) (tea.Model, tea.Cmd) {
	m.focus = shell.FocusPanel
	var enter tea.Cmd
	if !m.editing || m.qbtn != "" {
		enter = m.enterQueryEdit()
	}
	at, before := m.fieldErrorAt()
	held := m.qform.Values()
	cmd, ok := m.qform.Press(h)
	if !ok {
		return m, enter
	}
	m.noteEdits(held)
	follow, _ := m.syncQueryForm(at, before)
	m.refreshQuerySuggestions()
	return m, tea.Batch(enter, cmd, follow)
}

func queriesWheel(m Model, h hit.Hit, rows int) (tea.Model, tea.Cmd, bool) {
	switch kind, _, _ := strings.Cut(h.ID, ":"); {
	case kind == "list" || kind == "scrollbar":
		return m, nil, false
	case h.ID == "scroll:answer" || h.ID == "scroll:recent":
		return handled(m.wheelAnswer(h.ID, rows), nil)
	case m.showRes:
		m.resVP.SetYOffset(m.resVP.YOffset() + rows)
	default:
		m.qform.Wheel(rows)
	}
	return handled(m, nil)
}

// runAction names the action behind the Run button.
const runAction = "Run the query"

// whyAction and saveAction are what can be done with a check's answer.
const (
	whyAction  = "Why it was answered this way"
	saveAction = "Save as assertion"
)

// queryFormWithStore is the form with something to ask: with no store the pane
// says only why there is none.
func queryFormWithStore(m Model) bool { return queryForm(m) && hasStore(m) }

// queryActions are Tuple Queries': the form's own, and those of the resolution
// tree while it is open.
func queryActions() []action {
	return []action{
		{key: "enter", label: "edit", name: "Edit the query", words: "type input", help: [2]string{"i / ↵", "edit query"}, when: queryFormWithStore},
		// A row for each of queryModes.
		{name: "Run a check", words: "query new check", when: hasStore, anywhere: hasStore, run: runMode(0)},
		{name: "List objects", words: "query new list-objects", when: hasStore, anywhere: hasStore, run: runMode(1)},
		{name: "List users", words: "query new list-users", when: hasStore, anywhere: hasStore, run: runMode(2)},
		{name: "List relations", words: "query new list-relations", when: hasStore, anywhere: hasStore, run: runMode(3)},
		{key: "ctrl+s", label: "run", name: runAction, words: "submit", help: [2]string{"ctrl+s", "run the query"}, quiet: true, when: queryForm, run: runQuery},
		formRows("↵", "while editing: run once every field is filled in, else next field"),
		{help: [2]string{"↓", "choose a name in a list answer, then ↵ for why"}, when: Model.listShown},
		formRows("esc", "leave the fields, so letters are commands (again: back)"),
		formRows("letters", "text in a field, else commands; 1-9 ? [ ] in an empty one too"),
		formRows("letters", "no command, or backspace: types; after an answer, a new question"),
		formRows("tab / shift+tab", "move through fields and buttons (tab takes a completion)"),
		formRows("↑ ↓", "move between fields while editing; ↓ goes to shown Try questions"),
		formRows("↑", "while editing, on the first field: the modes, where ←→ change them"),
		formRows("ctrl+u", "empty the field, while editing"),
		{help: [2]string{"↑↓ pgup/pgdn home/end", "scroll a long answer or the recent queries (pgup/pgdn while editing too)"}, when: func(m Model) bool {
			return queryForm(m) && m.answers != nil && m.answers.scrolls && !m.listShown()
		}},
		// The arrows and home/end choose a name there.
		{help: [2]string{"pgup/pgdn", "scroll a long answer, while editing too"}, when: func(m Model) bool { return m.answers != nil && m.answers.scrolls && m.listShown() }},
		{help: [2]string{"→ ctrl+n/p", "accept / cycle suggested type or relation (end of text)"}, when: func(m Model) bool { return queryForm(m) && len(m.graph.Types) > 0 }},
		formRows("ctrl+w", "why, while editing"),
		{key: "w", label: "why", name: whyAction, words: "explain tree", help: [2]string{"w", "why it was answered this way"}, run: onAnswer("w"), when: func(m Model) bool { return queryForm(m) && m.queryWhyReady() }},
		{key: "t", label: "write tuple", name: writeAction, title: "Write tuple", words: "add allow fix grant", help: [2]string{"t", "write the tuple that would allow a denied check"}, run: Model.writeOffered, when: func(m Model) bool { return queryForm(m) && m.offeredTuple() != nil }},
		{key: "a", label: "save assertion", run: onAnswer("a"), name: saveAction, words: "add expect", help: [2]string{"a", "save the check as an assertion: opens a form with the answer filled in"}, when: func(m Model) bool {
			return queryForm(m) && m.queryWhyReady() && m.qmode == 0 && !m.assertionsWriting && m.queryPendingGen == 0
		}},
		{key: "y", label: "copy", name: "Copy the answer", words: "clipboard yank", help: [2]string{"y", "copy the check's tuple, or all a list found"}, run: onAnswer("y"), when: func(m Model) bool {
			text, _ := m.copyText()
			return queryForm(m) && text != ""
		}},
		{key: "H", label: "recent", name: "Recent queries", words: "history", help: [2]string{"H", "recent queries"}, when: queryFormWithStore, anywhere: hasStore},
		{key: "ctrl+o", label: "request", name: "Open the answer's request", words: "api log http curl", help: [2]string{"ctrl+o", "open the answer's request in API Logs"}, run: openAnswerRequest, when: func(m Model) bool { return queryForm(m) && m.answerHasRequest() }},
		{key: "m", label: "mode", name: "Next query mode", words: "check expand list", help: [2]string{"[ ]  m", "previous / next query mode (not while editing)"}, panelKey: true, when: queryFormWithStore},
		{shown: "↑↓←→", label: "scroll", help: [2]string{"↑↓←→ pgup/pgdn", "scroll"}, when: func(m Model) bool { return treeOpen(m) && (graphTall(m.resVP) || graphWide(m.resVP)) }},
		{key: "w", label: "close", name: "Close the tree", quiet: true, help: [2]string{"w", "close the tree"}, run: onAnswer("w"), when: treeOpen},
		{key: "p", label: "granting path", name: "Show the granting path only", help: [2]string{"p", "full tree / granting path"}, run: onAnswer("p"), when: func(m Model) bool { return treeOpen(m) && !m.resDenied() && !m.resPathOnly }},
		{key: "p", label: "full tree", name: "Show the full tree", help: [2]string{"p", "full tree / granting path"}, run: onAnswer("p"), when: func(m Model) bool { return treeOpen(m) && !m.resDenied() && m.resPathOnly }},
		{key: "esc", label: "close", help: [2]string{"esc", "close the tree"}, when: treeOpen},
	}
}

func queryForm(m Model) bool { return !m.showRes }

// formRows is a way of the query's fields and answer, which ? names.
func formRows(keys, words string) action {
	return action{help: [2]string{keys, words}, when: queryForm}
}

func treeOpen(m Model) bool { return m.showRes }

// onAnswer is a button's press of key on the answer or the tree. It leaves the
// field being typed in first, so that the key is not typed into it.
func onAnswer(key string) func(Model) (tea.Model, tea.Cmd) {
	return func(m Model) (tea.Model, tea.Cmd) {
		before := m
		m.focus = shell.FocusPanel
		m.leaveFields()
		nm, cmd, _ := queriesKeys(m, keyMsg(key))
		return keepTyping(before, nm, cmd)
	}
}

// runQuery asks what the fields hold, from any side of them.
func runQuery(m Model) (tea.Model, tea.Cmd) {
	m.focus = shell.FocusPanel
	var edit tea.Cmd
	if !m.editing {
		if edit = m.enterQueryEdit(); !m.editing {
			return m, edit
		}
	}
	nm, cmd := m.handleQueryForm(keyMsg("ctrl+s"))
	if mm, ok := nm.(Model); ok {
		mm.refreshQuerySuggestions()
		nm = mm
	}
	return nm, tea.Batch(edit, cmd)
}

// runButton is the query's Run button, which waits while a query is running.
func (m Model) runButton() widget.Button {
	id := "do:action:" + runAction
	return widget.Button{ID: id, Label: "Run", Main: true, Disabled: m.queryPendingGen != 0, Focused: m.onButton(id)}
}

// buttonsMin is the rows the section needs before it gives one to Run; a
// shorter one has them all for the answer.
const buttonsMin = 8

// runRow is Run in a row of its own under the stacked fields, or "" where it
// ends the sentence or there is no room.
func (m Model) runRow() string {
	if _, h := m.sh.MainSize(); h < buttonsMin || m.wideQuery() {
		return ""
	}
	return m.runButton().View()
}

// runMode opens the form of queryModes[mode] for typing.
func runMode(mode int) func(Model) (tea.Model, tea.Cmd) {
	return func(m Model) (tea.Model, tea.Cmd) {
		if m.unwritten() > 0 { // ask before any of it: Cancel must leave all as it was
			return m.leaving(runMode(mode))
		}
		nm, cmd := inSection(m, secQuery, "")
		mm, ok := nm.(Model)
		if !ok {
			return nm, cmd
		}
		if mm.qmode != mode {
			mm.setQueryMode(mode)
		}
		return mm, tea.Batch(cmd, mm.enterQueryEdit())
	}
}

// answerHasRequest is whether the answer or error shown came from a request.
func (m Model) answerHasRequest() bool { return m.resultShown() && m.result.logged }

// openAnswerRequest shows, in API Logs, the request that was last sent for the
// answer on screen.
func openAnswerRequest(m Model) (tea.Model, tea.Cmd) {
	if !m.answerHasRequest() || m.recorder == nil {
		return m, nil
	}
	tag := m.result.gen
	all := m.recorder.All()
	i := len(all) - 1
	for i >= 0 && all[i].Tag != tag {
		i--
	}
	if i < 0 {
		return m, m.wbStatus(toast.Warn, "that request is no longer in the log")
	}
	m.editing = false
	m.qform.Blur()
	back := &queryBack{from: m.checkedFrom, walk: m.walk}
	nm, cmd := inSection(m, secAPILogs, "")
	m, ok := nm.(Model)
	if !ok {
		return nm, cmd
	}
	if m.section == secAPILogs {
		m.queryBack = back
	}
	m.apiLogFilter, m.apiLogFiltering, m.apiLogShut = "", false, false
	m.selectAPILog(slices.Index(apiLogIDs(m.apiLogEntries()), all[i].ID))
	m.apiLogTab, m.apiLogHeld = apiLogTabReqBody, true
	if m.splitNarrow() {
		m.openPanel()
	}
	return m, cmd
}

func queriesKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	if key == "ctrl+o" && !m.showRes {
		nm, cmd := openAnswerRequest(m)
		return handled(nm, cmd)
	}
	// While the resolution tree is open it captures navigation.
	if m.showRes {
		switch key {
		case "w":
			m.closeRes()
		case "p":
			if !m.resDenied() {
				m.setResPathOnly(!m.resPathOnly)
			}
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
	if nm, cmd, ok := m.walkKey(key); ok {
		return nm, cmd, true
	}
	if nm, cmd, ok := m.tryKey(key); ok && m.focus == shell.FocusPanel {
		return handled(nm, cmd)
	}
	if key == "t" && m.focus == shell.FocusPanel && m.offeredTuple() != nil {
		return handled(m.writeOffered())
	}
	switch key {
	case "i", "enter":
		// To the field a refusal is about, after an answer the one that is
		// changed next, else the one last used.
		if r := m.result; r.ofField && m.resultShown() && r.field < len(m.qform.Values()) {
			m.qform.FocusIndex(r.field)
		} else if m.answerShown() {
			m.focusAsked()
		}
		// Hoisted: enterQueryEdit mutates m through a pointer (editing, and
		// status on the no-store path), and Go leaves a plain read of m
		// unordered against that call — see TUI-F8. Same below.
		cmd := m.enterQueryEdit()
		return handled(m, cmd)
	case "backspace":
		if m.focus == shell.FocusPanel {
			return handled(m.typeInField(msg))
		}
	case "ctrl+s":
		// Run through the form's own path, so empty or invalid fields show the
		// same error.
		return handled(runQuery(m))
	case "tab", "shift+tab":
		// To the answer's first button, or else into the first field, and back
		// into the last one.
		field := m.firstField()
		if key == "shift+tab" {
			field = len(m.qform.Values()) - 1
		} else if stops := m.queryStops(); m.answers.buttons {
			if i := slices.IndexFunc(stops, func(b widget.Button) bool { return b.ID != "do:action:"+runAction }); i >= 0 {
				m.qbtn = stops[i].ID
				return handled(m, nil)
			}
		}
		cmd := m.enterQueryEdit()
		if !m.editing {
			return handled(m, cmd)
		}
		return handled(m, tea.Batch(cmd, m.qform.FocusIndex(field)))
	case "m", "]":
		// Browse modes without entering the form.
		m.cycleQueryMode(1)
	case "[":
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
		if mm, ok := m.answerKey(key); ok {
			return handled(mm, nil)
		}
		if typedLetter(msg) && m.focus == shell.FocusPanel {
			return handled(m.typeInField(msg))
		}
		return m, nil, false
	}
	return handled(m, nil)
}

// saveAsAssertion offers to save the check on screen as an assertion of the
// model it ran with.
func (m Model) saveAsAssertion() (tea.Model, tea.Cmd) {
	var refusal string
	switch {
	case m.qmode != 0:
		refusal = "Only a check can be saved as an assertion."
	case m.queryPendingGen != 0:
		refusal = "The query is still running."
	case !m.queryWhyReady():
		refusal = "Run a check first."
	case m.assertionsWriting:
		refusal = "An assertion is still being saved. Wait for it to finish."
	}
	if refusal != "" {
		m.status = refusal
		return m, m.toasts.Push(toast.Info, m.status)
	}
	return m.openSaveAssertion()
}
