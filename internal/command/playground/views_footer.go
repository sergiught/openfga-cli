package playground

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/list"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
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
		return []string{"↵ confirm", "esc cancel"}
	case m.confirm != nil:
		return []string{"y confirm", "n cancel"}
	case m.pal != nil:
		return []string{"↑↓ choose", "↵ run", "esc close"}
	case m.opt.dialog && m.modelApplying:
		// The write is on its way: esc is disabled and y is a no-op.
		return []string{"↑↓ scroll", "writing…"}
	case m.opt.dialog && (!m.opt.canWrite() || m.opt.subset != nil && !m.writeDialogShows()):
		return []string{"↑↓ scroll", "esc cancel"}
	case m.opt.dialog:
		return []string{"↑↓ scroll", "y write", "esc cancel"}
	case m.sidebarCoversTyping():
		return []string{"↑↓ choose", "↵ open", "esc close"}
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
		if l := m.activeList(); l != nil && l.Model.FilterValue() == "" {
			return []string{"esc cancel"} // ↵ only closes a blank filter
		}
		return []string{"↵ apply", "esc cancel"}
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
		return slices.DeleteFunc([]string{apply, "i insert", "u undo", ": command", shut}, empty)
	case m.section == secTestResults && m.wb.newPromptOpen:
		return []string{"↵ create", "esc cancel"}
	case m.section == secTestResults && m.wb.running && m.focus == shell.FocusPanel:
		// The run isn't independently cancellable; make clear ctrl+c exits the
		// whole playground rather than just the in-flight suite.
		return []string{"running…", "esc back", "ctrl+c quit"}
	case m.section == secModel && m.modelPicking:
		keys := []string{"↑↓ choose", "/ filter", "↵ load"}
		if text, _ := m.copyText(); text != "" {
			keys = append(keys, "y copy")
		}
		return append(keys, "esc cancel")
	case m.section == secQuery && m.historyPicking:
		return []string{"↑↓ choose", "/ filter", "↵ rerun", "esc cancel"}
	case m.section == secQuery && m.editing:
		// Enter advances between fields and only runs on the last one. ctrl+s,
		// which runs from anywhere, is on the Run button.
		keys := []string{"↵ next"}
		if m.enterRuns() {
			keys = []string{"↵ run"}
		} else if run := m.hintOf("ctrl+s"); run != "" && !slices.Contains(m.drawnButtons(), "Run") {
			keys = append([]string{run}, keys...) // first: nothing else says how
		}
		tab := "tab next field"
		if m.qform.HasGhost() {
			tab = "tab complete"
		}
		keys = append(keys, "↑↓ field", tab)
		if m.queryWhyReady() {
			keys = append(keys, "ctrl+w why")
		}
		return append(keys, "esc done")
	case m.section == secQuery && m.showRes:
		return m.actionHints()
	}
	return m.sectionKeys()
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
	switch {
	case m.focus == shell.FocusSidebar && m.modeOwnsKeyboard():
		return []string{"↑↓ move", "↵ open", "1–9 jump", "ctrl+k palette", "q quit"}
	case m.focus == shell.FocusSidebar:
		return append(m.actionHints(), "q quit")
	case m.detailShown():
		return append(m.actionHints(), "esc list")
	case m.panelFocused() && m.section == secModel && m.opt.view != optNone:
		return append(m.actionHints(), "esc list")
	case m.section == secModel && m.opt.view != optNone:
		return m.actionHints() // with its own way back
	case m.section == secModel, m.section == secQuery, m.section == secTestResults, m.section == secAPILogs:
		return append(m.actionHints(), "esc back")
	case m.section == secAssertions && len(m.assertions) == 0:
		return append(m.actionHints(), "esc back")
	}
	return append(m.actionHints(), m.escHint())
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
	lst := m.activeList()
	return lst != nil && lst.SettingFilter()
}

// overlayOpen is whether a modal that swallows every key (help, a confirmation,
// the optimizer's write dialog, the palette) is up, so the footer names its keys.
func (m Model) overlayOpen() bool {
	return m.helpOpen || m.confirm != nil || m.opt.dialog || m.pal != nil
}

// escHint is the footer's way-out hint for a list section: while an applied
// "/" filter narrows the rows, the first esc clears it instead of leaving.
func (m Model) escHint() string {
	if lst := m.activeList(); lst != nil && lst.FilterApplied() {
		return "esc clear filter"
	}
	return "esc back"
}

// queryWhyReady is whether Tuple Queries shows a check result "w" can explain.
func (m Model) queryWhyReady() bool {
	return m.answerShown() && m.result.badge
}

// whyRefusal says why the why key did nothing.
func (m Model) whyRefusal(key string) string {
	if m.queryPendingGen != 0 {
		return "the query is still running"
	}
	return "run a check first (" + key + " shows why)"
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

// selectedTypeIndex is the selected card's place in the order tab walks, the
// cards as drawn, or in the model's order before anything is drawn. It is -1
// when nothing is selected.
func (m Model) selectedTypeIndex() int {
	// The last diagram's bounds outlive a model that is gone.
	if len(m.graph.Types) == 0 {
		return -1
	}
	if len(m.graphBounds) > 0 {
		return slices.IndexFunc(m.graphBounds, func(b fga.CardBounds) bool { return b.Type == m.graphSel })
	}
	return slices.IndexFunc(m.graph.Types, func(t fga.TypeNode) bool { return t.Name == m.graphSel })
}

// graphEnterLabel says what enter does to the selected card.
func (m Model) graphEnterLabel() string {
	if m.graphExpanded[m.graphSel] {
		return "collapse"
	}
	return "expand"
}

// sectionStatus is the footer's left-hand message: a count of the current
// section's items. Profiles, Model and Tuple Queries have nothing to count and
// show no message. Transient feedback (errors, successes) rides on toasts, and
// the spinner marks in-flight loads.
func (m Model) sectionStatus() string {
	if m.mutationStatus != "" {
		return m.mutationStatus
	}
	// A count of none says as much as an empty body about a list never read.
	rows := map[section]int{secStores: len(m.stores), secTuples: len(m.tuples), secChanges: len(m.changes), secAssertions: len(m.assertions)}
	loaded := map[section]bool{secStores: m.storesLoaded, secTuples: m.tuplesLoaded, secChanges: m.changesLoaded, secAssertions: m.assertionsLoaded}
	if n, list := rows[m.section]; list && n == 0 && (m.loadErr[m.section] != nil || !loaded[m.section]) {
		return ""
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
		n := len(m.changes)
		shown, filtered := filteredRows(m.changesList)
		switch m.changesKind {
		case feedLatest:
			if filtered {
				return fmt.Sprintf("%d of latest %s", shown, plural(n, "change"))
			}
			return fmt.Sprintf("latest %d of %d+ changes", n, changesDisplayCap)
		case feedRecent:
			if filtered {
				return fmt.Sprintf("%d of %s", shown, plural(n, "recent change"))
			}
			return fmt.Sprintf("%s of %d+ (newer ones may exist)", plural(n, "recent change"), changesDisplayCap)
		case feedOldest:
			if filtered {
				return fmt.Sprintf("%d of first %s", shown, plural(n, "change"))
			}
			return fmt.Sprintf("first %s (more exist)", plural(n, "change"))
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
		return m.apiLogCount()
	case secTestResults:
		return plural(m.testCount(), "test") + " in " + plural(len(m.wb.files), "file")
	}
	return ""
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
			if m.resNodes == 0 {
				return strings.TrimSuffix(scrollCue(m.resVP), " · ")
			}
			return scrollCue(m.resVP) + plural(m.resNodes, "node")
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
		// An unbuttoned coverage key needs the room.
		if nodes := m.wbVisibleNodes(); len(nodes) > 0 && !m.coverageUnbuttoned() {
			// Before a run the tree lists files alone.
			noun := "file"
			if slices.ContainsFunc(nodes, func(n wbNode) bool { return n.kind == wbNodeTest }) {
				noun = "row"
			}
			return fmt.Sprintf("%s %d/%d", noun, min(max(m.wb.treeSel, 0), len(nodes)-1)+1, len(nodes))
		}
	case secModel:
		// Benchmark and the optimize review cover the diagram.
		if m.opt.view != optNone || m.editorOpen { // the editor counts its own
			return ""
		}
		// The graph runs off the right edge: say so, in the glyph the mode allows.
		more := ""
		if len(m.graph.Types) > 0 {
			more = scrollCue(m.graphVP)
			if m.graphView == 1 { // the cost view is panned, like its footer says
				more = strings.Replace(more, " scroll", " pan", 1)
			}
		}
		if i := m.selectedTypeIndex(); i >= 0 {
			return more + fmt.Sprintf("type %d/%d · %s", i+1, len(m.graph.Types), plural(m.relationCount(), "relation"))
		}
		if n := len(m.graph.Types); n > 0 {
			return more + plural(n, "type") + " · " + plural(m.relationCount(), "relation")
		}
	}
	return ""
}
