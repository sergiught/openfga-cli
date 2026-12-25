package playground

import (
	"cmp"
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
	resHeaderSep  = " " // between the two tabs
)

// resGap is the number of blank rows between the header and the tree in a pane
// of h rows: one, unless that would leave the tree fewer than three.
func resGap(h int) int {
	if h-2 >= 3 {
		return 1
	}
	return 0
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
		w, _ := m.sh.MainSize()
		bar, _ := m.bodyButtons(w)
		tree := head + "\n" + strings.Repeat("\n", resGap(h)) + hit.Area("scroll:res", m.resVP.View())
		if bar != "" {
			tree += "\n" + bar
		}
		return tree, -1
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
	barRows := 0
	if h >= buttonsMin {
		barRows, rem = 1, rem-1
	}
	onForm := m.result.ofField && m.fieldErrorOn(m.narrowForm(nat, rem))
	// The answer as it would be with the pane to itself, under the summary.
	answer := len(m.answerBody(w, rem-1, onForm))
	gap := m.queryFormGap()
	formRows, collapse := nat, false
	// While typing, the blank row under the tabs stays whatever the answer
	// does, so the form does not move under the caret.
	blank := nat+1 <= rem
	free := rem
	if m.editing && blank {
		free--
	}
	switch {
	case answer > 0 && nat+gap+answer <= free:
	case !m.editing:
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
		if !blank || !m.editing && answer > 0 && nat+1+gap+answer > rem {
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
	case h.ID == "scroll:answer" || h.ID == "scroll:recent":
		return handled(m.wheelAnswer(h.ID, rows), nil)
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
		{key: "ctrl+s", label: "run", name: "Run the query", words: "submit", help: [2]string{"ctrl+s", "run the query and free the keys (while editing too)"}, at: inBody, main: true, panelKey: true, when: queryForm, run: runQuery},
		moveRows("↵", "while editing: next field; on the last field, run and free the keys"),
		moveRows("esc", "stop editing (again: back to sections)"),
		{key: "tab", label: "mode", name: "Next query mode", words: "check expand list", help: [2]string{"tab / shift+tab", "next / previous mode; while editing: next / previous field (tab takes a shown completion first)"}, panelKey: true, when: queryForm},
		moveRows("[ ]  m", "previous / next mode (not while editing)"),
		moveRows("↑ ↓", "move between fields while editing"),
		moveRows("→ ctrl+n/p", "accept / cycle suggested type or relation (end of text)"),
		moveRows("ctrl+w", "why, while editing"),
		{key: "w", label: "why", name: "Why: show the resolution", words: "explain tree", help: [2]string{"w", "why: show the check resolution"}, at: inBody, run: onAnswer("w"), when: func(m Model) bool { return queryForm(m) && m.queryWhyReady() }},
		{key: "a", label: "assert", title: "Save assertion", at: inBody, run: onAnswer("a"), name: "Save as assertion", words: "add expect", help: [2]string{"a", "save the answer as an assertion"}, when: func(m Model) bool {
			return queryForm(m) && m.queryWhyReady() && m.qmode == 0 && !m.assertionsWriting && m.queryPendingGen == 0
		}},
		{key: "H", label: "recent", name: "Recent queries", words: "history", help: [2]string{"H", "recent queries"}, when: queryForm, anywhere: hasStore},
		{key: "y", label: "copy", name: "Copy the answer", words: "clipboard yank", help: [2]string{"y", "copy the check's tuple, or all a list found"}, at: inBody, run: onAnswer("y"), panelKey: true, when: func(m Model) bool {
			text, _ := m.copyText()
			return queryForm(m) && text != ""
		}},
		{shown: "↑↓←→", label: "scroll", help: [2]string{"↑↓←→ pgup/pgdn", "resolution tree: scroll"}, when: treeOpen},
		{key: "w", label: "close", name: "Close the tree", at: inBody, run: onAnswer("w"), when: treeOpen},
		{key: "p", label: "granting path", name: "Show the granting path only", help: [2]string{"p", "resolution tree: full tree / granting path"}, at: inBody, run: onAnswer("p"), when: func(m Model) bool { return treeOpen(m) && !m.resPathOnly }},
		{key: "p", label: "full tree", name: "Show the full tree", at: inBody, run: onAnswer("p"), when: func(m Model) bool { return treeOpen(m) && m.resPathOnly }},
		{key: "esc", label: "close", when: treeOpen},
	}
}

func queryForm(m Model) bool { return !m.showRes }

func treeOpen(m Model) bool { return m.showRes }

// onAnswer is a button's press of key on the answer or the tree. It leaves the
// field being typed in first, so that the key is not typed into it.
func onAnswer(key string) func(Model) (tea.Model, tea.Cmd) {
	return func(m Model) (tea.Model, tea.Cmd) {
		m.focus = shell.FocusPanel
		m.editing = false
		m.qform.Blur()
		nm, cmd, _ := queriesKeys(m, keyMsg(key))
		return nm, cmd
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

// runButton is the query's Run button, which says so while a query is running.
func (m Model) runButton(a action) widget.Button {
	if m.queryPendingGen != 0 {
		return widget.Button{Label: icons.ASCII("Running…"), Disabled: true}
	}
	return a.button()
}

// buttonsMin is the rows the section needs before it gives one to buttons; a
// shorter one has them all for the answer, and the status row names the keys.
const buttonsMin = 8

// bodyButtons are the actions with a button in the section's body, in a row w
// cells wide: what does not fit drops from the end. The sentence has Run after
// it, so the row under the answer leaves it out.
func (m Model) bodyButtons(w int) (row string, shown []string) {
	if _, h := m.sh.MainSize(); h < buttonsMin {
		return "", nil
	}
	var bs []widget.Button
	for _, a := range m.actionsAt(inBody) {
		b := a.button()
		if a.key == "ctrl+s" {
			if !m.showRes && m.wideQuery() {
				shown = append(shown, a.name)
				continue
			}
			b = m.runButton(a)
		}
		next := widget.ButtonRow(append(bs, b), 1<<20)
		if lipgloss.Width(next) > w {
			break
		}
		bs, row, shown = append(bs, b), next, append(shown, a.name)
	}
	return row, shown
}

// drawnButtons are the body actions whose button is on the screen: a short pane
// cuts rows off.
func (m Model) drawnButtons() []string {
	if m.section != secQuery || m.storeID == "" {
		return nil
	}
	body := m.queryBody()
	var drawn []string
	for _, a := range m.actionsAt(inBody) {
		b := a.button()
		if hit.Has(body, cmp.Or(b.ID, "key:"+a.key)) || a.key == "ctrl+s" && m.queryPendingGen != 0 {
			drawn = append(drawn, a.name)
		}
	}
	return drawn
}

// runAfterSentence is the Run button that ends the sentence.
func (m Model) runAfterSentence() string {
	for _, a := range m.actionsAt(inBody) {
		if a.key == "ctrl+s" {
			return "  " + m.runButton(a).View()
		}
	}
	return ""
}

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
