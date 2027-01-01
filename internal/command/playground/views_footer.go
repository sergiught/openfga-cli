package playground

import (
	"fmt"
	"slices"
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/ui/list"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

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
		return []string{"↵ " + strings.ToLower(m.confirm.verb()), "esc cancel"}
	case m.confirm != nil:
		return []string{"y " + strings.ToLower(m.confirm.verb()), "esc cancel"}
	case m.shownReview() != nil && !m.review.latest:
		var keys []string
		if m.review.unread {
			keys = append(keys, "r try again")
		}
		if !m.review.reading {
			keys = append(keys, "y apply")
		}
		if m.review.fit > 0 {
			keys = append(keys, "c toggle copy")
		}
		return append(keys, "esc cancel")
	case m.shownReview() != nil && m.review.fit > 0:
		return []string{"↵ apply", "c toggle copy", "esc back"}
	case m.shownReview() != nil:
		return []string{"↵ apply", "esc back"}
	case m.pal != nil && m.pal.find:
		return []string{"↑↓ choose", "↵ open", "esc close"}
	case m.pal != nil:
		return []string{"↑↓ choose", "↵ run", "esc close"}
	case m.opt.dialog && m.modelApplying:
		// The write is on its way: esc is disabled and y is a no-op.
		return []string{"↑↓ scroll", "writing…"}
	case m.opt.dialog && (!m.opt.canWrite() || m.opt.subset != nil && !m.writeDialogShows()):
		return []string{"↑↓ scroll", "esc cancel"}
	case m.opt.dialog && m.opt.carry != nil && m.opt.carry.fit > 0:
		keys := []string{"↑↓ scroll", "y write", "c toggle copy", "esc cancel"}
		// A narrow row drops hints from their end; two columns lie between
		// them, with a margin of one.
		if lipgloss.Width(strings.Join(keys, "  "))+2 > m.width {
			keys[2] = "c copy"
		}
		return keys
	case m.opt.dialog:
		return []string{"↑↓ scroll", "y write", "esc cancel"}
	case m.sidebarCoversTyping():
		return []string{"↑↓ choose", "↵ open", "esc close"}
	case m.formDialogActive():
		return m.formHints()
	case m.filterTyping() && (m.section == secModel && m.modelPicking || m.section == secQuery && m.historyPicking):
		// A picker takes the row on enter, filter or not.
		if _, ok := m.activeList().Selected(); !ok {
			return []string{"esc cancel"}
		}
		return []string{m.pickerEnter(), "esc cancel"}
	case m.filterTyping():
		// Every other key types a letter, "?" included.
		if l := m.activeList(); l != nil && (l.Model.FilterValue() == "" || l.NoHit() && (m.section != secTuples || !m.cutFindMissed())) {
			return []string{"esc cancel"} // ↵ only closes it: nothing to apply
		}
		return []string{"↵ apply", "esc cancel"}
	case m.section == secModel && writingReviewed(m):
		return []string{"writing…"}
	case m.section == secModel && m.editorOpen:
		apply, shut := m.hintOf("ctrl+s"), m.hintOf("esc")
		switch m.editor.Mode() {
		case vimedit.Insert:
			return slices.DeleteFunc([]string{apply, "esc normal mode"}, empty)
		case vimedit.Command:
			return []string{"↵ run", "esc cancel"}
		case vimedit.Visual, vimedit.VisualLine:
			return []string{"d delete", "y yank", "c change", "esc normal mode"}
		}
		// Said as a sentence, for whoever esc took by surprise.
		if m.editor.Pending() != "" {
			shut = "esc cancel"
		}
		keys := slices.DeleteFunc([]string{"NORMAL: i to type", "u undo", apply, shut}, empty)
		// A narrow row drops hints from their end, and apply is worth more
		// than undo. The hints are two columns apart, with a margin of one.
		if apply != "" && lipgloss.Width(strings.Join(keys, "  "))+2 > m.width {
			keys[1], keys[2] = keys[2], keys[1]
		}
		return keys
	case m.section == secTestResults && m.wb.newPromptOpen:
		return []string{"↵ create", "esc cancel"}
	case m.section == secTestResults && m.wb.running && m.focus == shell.FocusPanel:
		// The run isn't independently cancellable; make clear ctrl+c exits the
		// whole playground rather than just the in-flight suite.
		return []string{"running…", "esc back", "ctrl+c quit"}
	case m.section == secModel && m.modelPicking:
		keys := []string{"↑↓ choose", "/ filter", m.pickerEnter()}
		if text, _ := m.copyText(); text != "" {
			keys = append(keys, "y copy")
		}
		return append(keys, pickerEsc(m.modelsList))
	case m.section == secQuery && m.historyPicking:
		return []string{"↑↓ choose", "/ filter", m.pickerEnter(), pickerEsc(m.historyList)}
	case m.walking():
		return []string{"↑↓←→ choose", "↵ why this one", "y copy", "esc back"}
	case m.section == secQuery && m.tryAt > 0 && len(m.tryQuestions()) > 0 && m.editing:
		return []string{"↑↓ choose", "↵ ask", "esc done"}
	case m.section == secQuery && m.tryAt > 0 && len(m.tryQuestions()) > 0 && m.focus == shell.FocusPanel:
		return []string{"↑↓ choose", "↵ ask", "? help"}
	case m.section == secQuery && m.onButton(modeRow) && !m.showRes:
		return []string{"←→ mode", "↵ edit", "esc done", "1–9 sections"}
	case m.section == secQuery && m.focus == shell.FocusPanel && m.qbtn != "" && !m.showRes:
		return []string{"↵ press", "tab next", "esc done", "1–9 sections"}
	case m.section == secQuery && m.editing:
		keys := []string{"↵ next"}
		if m.enterRuns() {
			keys = []string{"↵ run"}
		}
		tab := "tab next field"
		if m.qform.HasGhost() {
			tab = "tab complete"
		}
		// The letters are text in a field, so up is the way to the modes.
		if m.caretDrawn() && m.qform.FocusedIndex() == m.firstField() {
			keys = append(keys, "↑ mode")
		}
		keys = append(keys, tab)
		if m.onLastField() && m.listShown() {
			keys = append(keys, "↓ choose")
		}
		// The keys of the answer: on the context switch they act at once.
		why, save, write := "ctrl+w why", saveHint, writeHint
		if !m.caretDrawn() {
			why, save, write = "w why", "a save assertion", writeKeyHint
			if m.queryWhyReady() {
				// Ahead of what a narrow row can do without.
				keys = slices.Insert(keys, len(keys)-1, why)
			}
			keys = append(keys, "space toggle", "1–9 sections")
		}
		if m.caretDrawn() && m.untouched() {
			// A narrow row drops hints from its end, and the digits are worth
			// more there than the way to the modes or tab.
			at := len(keys)
			if m.width < 80 {
				at = 1
			}
			keys = append(slices.Insert(keys, at, "1–9 sections"), "? help")
		}
		if m.caretDrawn() && m.queryWhyReady() {
			keys = append(keys, why)
		}
		if !m.answers.buttons && slices.ContainsFunc(m.checkButtons(), func(b widget.Button) bool { return b.ID == "do:action:"+saveAction }) {
			keys = append(keys, save)
		}
		if m.writeUndrawn() {
			keys = slices.Insert(keys, 0, write)
		}
		if m.answers.tries {
			keys = append(keys, tryHint)
		}
		if m.answerHasRequest() {
			keys = append(keys, "ctrl+o request")
		}
		return append(keys, "esc done")
	case m.section == secQuery && m.showRes && m.focus == shell.FocusPanel:
		return m.actionHints()
	case m.section == secQuery && m.focus == shell.FocusPanel && m.answers != nil && m.answers.tries:
		return append([]string{tryHint}, m.sectionKeys()...)
	case m.section == secQuery && m.focus == shell.FocusPanel && m.writeUndrawn():
		rest := slices.DeleteFunc(m.sectionKeys(), func(k string) bool { return k == writeKeyHint })
		// After edit and why. A narrow row has no room for those and the write,
		// so there the write goes first.
		at := 2
		if m.width < 60 {
			at = 0
		}
		return m.capHints(slices.Insert(rest, min(at, len(rest)), writeKeyHint))
	case m.section == secQuery && m.focus == shell.FocusPanel && m.listShown():
		return m.capHints(append([]string{"↓ choose"}, m.sectionKeys()...))
	case m.section == secQuery && m.focus == shell.FocusPanel && m.walk != nil:
		keys := slices.DeleteFunc(m.sectionKeys(), func(k string) bool { return strings.HasPrefix(k, "esc ") })
		return m.capHints(append(keys, "esc back"))
	}
	return m.capHints(m.sectionKeys())
}

// capHints keeps the footer under an answer to six hints, "? help" being one.
// The recent questions and the request are left to "?" and the palette, then,
// where it is still too many, editing.
func (m Model) capHints(keys []string) []string {
	if m.section != secQuery || !m.answerShown() {
		return keys
	}
	keys = slices.DeleteFunc(keys, func(k string) bool { return k == "H recent" || k == "ctrl+o request" })
	for _, spare := range []string{"↵ edit", "↵ open"} {
		if len(keys) <= 5 {
			break
		}
		keys = slices.DeleteFunc(keys, func(k string) bool { return k == spare })
	}
	return keys
}

// pickerEnter names what enter does in the open picker.
func (m Model) pickerEnter() string {
	switch {
	case m.section == secQuery:
		return "↵ rerun"
	case m.pickedOpenVersion():
		return "↵ close"
	}
	return "↵ load"
}

// pickerEsc names what esc does in a picker: it takes a filter off first.
func pickerEsc(l *list.List) string {
	if l.FilterApplied() {
		return "esc clear filter"
	}
	return "esc cancel"
}

// formHints are the keys of the open form, those of the focused field included.
func (m Model) formHints() []string {
	if m.onFormButton() {
		return []string{"↵ press", "tab next", "esc cancel"}
	}
	keys := []string{"ctrl+s save", "tab next"}
	switch m.formKind {
	case formCreateStore: // its one field's enter submits
		return []string{"↵ create", "esc cancel"}
	case formTupleFilter: // nothing is saved here
		keys[0] = "ctrl+s apply"
	}
	switch m.form.FocusedLabel() {
	case "Expect", contextToggle:
		keys = append(keys, "space toggle")
	case authMethod:
		keys = append(keys, "←→ sign-in")
	}
	return append(keys, "esc cancel")
}

func empty(s string) bool { return s == "" }

// hintOf is the status row's hint for the section's action on key.
func (m Model) hintOf(key string) string {
	for _, a := range m.actions() {
		if a.key == key {
			return a.hint()
		}
	}
	return ""
}

// sectionKeys are the hints of a section at rest: its actions, and the way out.
func (m Model) sectionKeys() []string {
	keys := m.restKeys()
	if m.outage && m.section != secTestResults && !m.sectionLoading(m.section) {
		keys = append([]string{"r try again"}, keys...)
	}
	if m.shownRows() > 0 && m.escStops() {
		stop := "esc stop"
		// A narrow row has no room for waitNote, so the key says what it stops.
		if m.width < 60 && m.waitNote() != "" {
			stop += " waiting"
		}
		keys = append([]string{stop}, keys...)
	}
	return keys
}

func (m Model) restKeys() []string {
	switch {
	case m.focus == shell.FocusSidebar && m.modeOwnsKeyboard():
		return []string{"↑↓ move", "↵ open", "1–9 jump", "q quit"}
	case m.focus == shell.FocusSidebar:
		keys := append(m.actionHints(), "q quit")
		// Opening a question already there leaves the keys free.
		if i := slices.Index(keys, "↵ edit"); i >= 0 && m.section == secQuery && !m.freshQuestion() {
			keys[i] = "↵ open"
		}
		return keys
	case m.requestShown():
		keys := slices.DeleteFunc(m.actionHints(), func(h string) bool { return strings.HasPrefix(h, "esc ") })
		return append(keys, "esc back")
	case m.relationOpen():
		// The keys that walk the card, or the panel; its buttons name their own.
		var back []string
		if len(m.rel.back) > 0 {
			back = []string{"⌫ back"}
		}
		if m.rel.inside {
			keys := append([]string{"↑↓ choose", "↵ go there", "← back to the card"}, back...)
			return append(keys, "esc close")
		}
		keys := []string{"↑↓ relation"}
		if len(m.leads()) > 0 {
			keys = append(keys, "→ look inside")
		}
		keys = append(append(keys, back...), "tab next type", m.hintOf("d"), m.hintOf("/"))
		keys = append(keys, m.panelHints()...)
		return append(keys, "esc close")
	case m.detailShown():
		return append(m.actionHints(), "esc list")
	case m.panelFocused():
		// esc goes back to the list first, whatever else it does here.
		keys := slices.DeleteFunc(m.actionHints(), func(h string) bool { return strings.HasPrefix(h, "esc ") })
		return append(keys, "esc list")
	case m.section == secModel && m.opt.view != optNone:
		return m.actionHints() // with its own way back
	}
	// While a filter narrows the rows, the first esc clears it.
	if lst := m.activeList(); lst != nil && lst.FilterApplied() {
		return append(m.actionHints(), "esc clear filter")
	}
	return m.actionHints()
}

// profileIsFixed is whether the selected profile is the one made for this
// session from flags, which cannot be edited or deleted.
func (m Model) profileIsFixed() bool {
	it, ok := m.profilesList.Selected()
	return ok && m.ephemeralProfile != "" && it.ID == m.ephemeralProfile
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
	if m.section == secAPILogs && m.apiLogFiltering {
		return true
	}
	lst := m.activeList()
	return lst != nil && lst.SettingFilter()
}

// overlayOpen is whether a modal that swallows every key (help, a confirmation,
// the optimizer's write dialog, the palette) is up, so the footer names its keys.
func (m Model) overlayOpen() bool {
	return m.helpOpen || m.confirm != nil || m.shownReview() != nil || m.opt.dialog || m.pal != nil
}

// queryWhyReady is whether Tuple Queries shows a check result "w" can explain.
func (m Model) queryWhyReady() bool {
	return m.answerShown() && m.result.badge
}

// whyRefusal says why the why key did nothing.
func (m Model) whyRefusal(key string) string {
	if m.queryPendingGen != 0 {
		return "The query is still running."
	}
	return "Run a check first (" + key + " shows why)."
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

// sectionStatus is the count beside the section's title, or what a write that is
// under way is doing. Tuple Queries has nothing to count.
func (m Model) sectionStatus() string {
	if m.mutationStatus != "" {
		return safeText(m.mutationStatus)
	}
	// A count of none says as much as an empty body about a list never read.
	rows := map[section]int{secStores: len(m.stores), secTuples: len(m.tuples), secChanges: len(m.changes), secAssertions: len(m.assertions)}
	loaded := map[section]bool{secStores: m.storesLoaded, secTuples: m.tuplesLoaded, secChanges: m.changesLoaded, secAssertions: m.assertionsLoaded}
	if n, list := rows[m.section]; list && n == 0 && (m.loadErr[m.section] != nil || !loaded[m.section]) {
		return ""
	}
	switch m.section {
	case secProfiles:
		return countRows(m.profilesList, len(m.profilesList.Model.Items()))
	case secStores:
		return countRows(m.storesList, len(m.stores))
	case secModel:
		return m.modelCount()
	case secTuples:
		if m.tuplesCapped {
			if shown, ok := filteredRows(m.tuplesList); ok {
				return fmt.Sprintf("%d of %d+", shown, len(m.tuples))
			}
			return itoa(len(m.tuples)) + "+"
		}
		return countRows(m.tuplesList, len(m.tuples))
	case secChanges:
		n := len(m.changes)
		shown, filtered := filteredRows(m.changesList)
		switch m.changesKind {
		case feedLatest:
			if filtered {
				return fmt.Sprintf("%d of latest %d", shown, n)
			}
			return fmt.Sprintf("latest %d of %d+", n, changesDisplayCap)
		case feedRecent:
			if filtered {
				return fmt.Sprintf("%d of %d recent", shown, n)
			}
			return fmt.Sprintf("%d recent of %d+ (newer ones may exist)", n, changesDisplayCap)
		case feedOldest:
			if filtered {
				return fmt.Sprintf("%d of first %d", shown, n)
			}
			return fmt.Sprintf("first %d of %d+", n, changesDisplayCap)
		}
		return countRows(m.changesList, n)
	case secAssertions:
		return countRows(m.assertionsList, len(m.assertions))
	case secAPILogs:
		if m.recorder == nil {
			return "0"
		}
		return m.apiLogCount()
	case secTestResults:
		// With no folder open there is nothing to count.
		if m.wb.workspace == nil {
			return ""
		}
		return plural(len(m.wb.files), "file") + " · " + plural(m.testCount(), "test")
	}
	return ""
}

// modelCount is how many types and relations the loaded model has.
func (m Model) modelCount() string {
	if len(m.graph.Types) == 0 {
		return ""
	}
	relations := 0
	for _, t := range m.graph.Types {
		relations += len(t.Relations)
	}
	return plural(len(m.graph.Types), "type") + " · " + plural(relations, "relation")
}

// headingCount is the count drawn beside the title.
func (m Model) headingCount() string {
	return m.sectionStatus()
}

// footerActions is the footer's action list and its right-hand tail (the exit
// hint and "? help").
func (m Model) footerActions() ([]shell.Action, []string) {
	keys := m.statusKeys()
	// "?" does nothing inside an overlay or while text is typed.
	if !m.overlayOpen() && !m.questionIsTyped() {
		keys = append(keys, "? help")
	}
	return shell.SplitKeys(keys)
}

// questionIsTyped is whether "?" never reaches the help handler because the
// open form, dialog, editor or picker types or swallows it, so the footer must
// not offer "? help" (nor "? more") there.
func (m Model) questionIsTyped() bool {
	return m.formKind != formNone || m.formErr != "" || m.editorOpen ||
		m.editing && !m.untouched() && (m.section != secQuery || m.caretDrawn()) || m.modelPicking || m.historyPicking || m.wb.newPromptOpen || m.filterTyping()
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

// positionText says which way the rest of a tree or a diagram lies that runs off
// the pane. A list has its scrollbar for that.
func (m Model) positionText() string {
	switch {
	case m.section == secQuery && m.showRes && m.resTree != nil:
		return scrollCue(m.resVP)
	// In a narrow window an open relation hides the diagram.
	case m.section == secModel && len(m.graph.Types) > 0 && m.opt.view == optNone && !m.editorOpen && (!m.relationOpen() || !m.splitNarrow()):
		cue := scrollCue(m.graphVP)
		if m.graphView == 1 { // the cost view is panned, like its footer says
			cue = strings.Replace(cue, " scroll", " pan", 1)
		}
		return cue
	}
	return ""
}
