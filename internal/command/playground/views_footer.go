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
		keys := []string{"↑↓ choose", "/ filter", "↵ load"}
		if text, _ := m.copyText(); text != "" {
			keys = append(keys, "y copy")
		}
		return append(keys, "esc cancel")
	case m.section == secQuery && m.historyPicking:
		return []string{"↑↓ choose", "/ filter", "↵ rerun", "esc cancel"}
	case m.section == secQuery && m.editing:
		// Enter advances between fields and only runs on the last one; ctrl+s
		// runs from anywhere. The key that runs leads: at the narrowest widths
		// only the first action survives, and "how do I run it" outranks "how
		// do I move".
		keys := []string{"ctrl+s run", "↵ next"}
		if m.enterRuns() {
			keys = []string{"↵ run", "ctrl+s run"}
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
		other := "p ACL path"
		if m.resPathOnly {
			other = "p full tree"
		}
		return []string{"↑↓←→ scroll", other, "w close", "esc close"}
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
			if len(m.opt.keys) == 0 {
				return []string{"↑↓ move", "esc back to graph"} // no rewrite to accept or write
			}
			return []string{"↑↓ move", "space accept", "a all", "w write new model", "B benchmark selection", "esc back to graph"}
		}
		if m.opt.view == optBench {
			return []string{"o optimize", "B re-run", "↑↓ move", "esc back to graph"}
		}
		hints := []string{"↑↓ scroll", "←→ pan", m.graphViewHint()}
		if m.graphView == 0 && len(m.graph.Types) > 0 {
			hints = append(hints, "tab select", "↵ "+m.graphEnterLabel())
			if m.graphSel != "" {
				hints = append(hints, "a edges")
			}
		}
		if m.storeID == "" {
			return append(hints, "o optimize", "esc back") // the other keys answer "select a store first"
		}
		return append(hints, "B benchmark · o optimize", "e edit DSL", "m switch", "r reload", "esc back")
	case secTuples:
		if m.storeID == "" {
			return []string{"↑↓ move", "/ filter", m.escHint()}
		}
		if m.width < 120 {
			// The count on the other side of the footer is worth more than the
			// compact-view hint, which the ? overlay also carries.
			return []string{"↑↓ move", "/ filter", "f server filter", "a add", "d del", "r reload", m.escHint()}
		}
		return []string{"↑↓ move", "/ filter", "f server filter", "a add", "d delete", "r reload", "c check", m.compactHint(), m.escHint()}
	case secChanges:
		if m.storeID == "" {
			return []string{"↑↓ move", "/ filter", m.escHint()}
		}
		return []string{"↑↓ move", "/ filter", "r reload", m.compactHint(), m.escHint()}
	case secQuery:
		keys := []string{"i/↵ edit", "ctrl+s run", "tab mode"}
		if m.queryWhyReady() {
			keys = append(keys, "w why", "a assert")
		}
		return append(keys, "H recent", "esc back")
	case secAssertions:
		if !m.assertionsLoaded {
			return []string{"r reload", "esc back"}
		}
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
	if len(m.wb.files) == 0 {
		if m.wb.workspace == nil {
			return []string{"esc back"}
		}
		return []string{"a new", "esc back"}
	}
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
		return plural(m.recorder.Len(), "request")
	case secTestResults:
		return plural(m.testCount(), "test") + " in " + plural(len(m.wb.files), "file")
	}
	return ""
}

// plainCount reports whether sectionStatus only repeats the count the sidebar
// and the footer already show.
func (m Model) plainCount() bool {
	if m.mutationStatus != "" {
		return false
	}
	switch m.section {
	case secStores, secAssertions, secAPILogs:
		return true
	case secTuples:
		return m.tuplesCapped || !m.tupleFilters.applied.Active() // at the cap the title says so
	case secChanges:
		return m.changesKind == feedExact
	}
	return false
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
		if m.storeID == "" {
			tail = [][2]string{{"o", "optimize"}} // the rest answer "select a store first"
		}
		switch {
		case m.graphView == 1 && m.focus == shell.FocusPanel:
			groups = append([][2]string{{"v", "diagram"}, {"↑↓←→", "pan"}}, tail...)
		case m.graphView == 1:
			groups = append([][2]string{{"v", "diagram"}}, tail...)
		case m.focus == shell.FocusSidebar:
			groups = append([][2]string{{"↵", "open"}, {"v", "cost view"}}, tail...) // from the tabs enter descends into the panel
		case len(m.graph.Types) == 0:
			groups = append([][2]string{{"v", "cost view"}}, tail...) // no card to select
		case m.graphSel == "":
			// Nothing is selected, so enter and "a" have no card to act on.
			groups = append([][2]string{{"tab", "select"}, {"v", "cost view"}}, tail...)
		default:
			groups = append([][2]string{{"↵", m.graphEnterLabel()}, {"a", "edges"}, {"v", "cost view"}}, tail...)
		}
	case secTuples:
		groups = [][2]string{{"a", "add"}, {"d", "delete"}, {"/", "filter"}, {"f", "server filter"}, {"v", "compact"}, {"r", "reload"}}
		if m.storeID == "" {
			groups = [][2]string{{"/", "filter"}} // nothing to act on until a store is selected
		}
	case secChanges:
		groups = [][2]string{{"/", "filter"}, {"v", "compact"}, {"r", "reload"}}
		if m.storeID == "" {
			groups = [][2]string{{"/", "filter"}}
		}
	case secQuery:
		groups = [][2]string{{"↵", "edit"}, {"ctrl+s", "run"}, {"tab", "mode"}, {"H", "recent"}}
		if m.queryWhyReady() {
			groups = [][2]string{{"↵", "edit"}, {"ctrl+s", "run"}, {"tab", "mode"}, {"w", "why"}, {"a", "assert"}, {"H", "recent"}}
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
			if !m.assertionsLoaded {
				groups = [][2]string{{"r", "reload"}}
			}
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
		if len(m.wb.files) == 0 {
			groups = nil
			if m.wb.workspace != nil {
				groups = [][2]string{{"a", "add"}}
			}
		}
	}
	switch {
	case m.focus != shell.FocusPanel:
	case m.detailShown() && m.section == secProfiles:
		groups = [][2]string{{"↑↓", "move"}, {"↵", "switch"}, {"a", "add"}, {"e", "edit"}, {"d", "delete"}}
	case m.detailShown() && m.section == secStores:
		groups = [][2]string{{"↑↓", "move"}, {"↵", "open"}, {"a", "add"}, {"d", "delete"}}
	case m.detailShown() && m.section == secAPILogs:
		groups = append([][2]string{{"↑↓", "entry"}}, groups...)
	case m.detailShown() && m.section == secTuples && m.storeID != "":
		groups = [][2]string{{"↑↓", "move"}, {"c", "check"}}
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
	// Last of the section's keys, so it drops before them at narrow widths.
	if _, ok := m.selectedTuple(); ok && m.section == secTuples && m.focus == shell.FocusPanel && m.storeID != "" && !m.detailShown() {
		groups = append(groups, [2]string{"c", "check"})
	}
	fixed := m.section == secProfiles && m.profileIsFixed()
	acts = make([]shell.Action, 0, len(groups))
	for _, g := range groups {
		if fixed && (g[0] == "e" || g[0] == "d") {
			continue
		}
		// From the sidebar a key that would act on an unselected row does
		// nothing, so it is not advertised there.
		if tok := footerKeyToken(g[0]); m.focus == shell.FocusSidebar && len(tok) == 1 && !m.sidebarReplays(tok) {
			continue
		}
		acts = append(acts, shell.Action{Key: g[0], Label: g[1]})
	}
	// After the section's own keys, so it drops before them at narrow widths.
	if m.focus == shell.FocusSidebar {
		acts = append(acts, shell.Action{Key: "ctrl+k", Label: "palette"})
	}
	// After all of them, so that it never pushes another one out.
	if text, _ := m.copyText(); text != "" && (m.section != secQuery || m.focus == shell.FocusPanel) {
		acts = append(acts, shell.Action{Key: "y", Label: "copy"})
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
		if nodes := m.wbVisibleNodes(); len(nodes) > 0 {
			// Before a run the tree lists files alone.
			noun := "file"
			if slices.ContainsFunc(nodes, func(n wbNode) bool { return n.kind == wbNodeTest }) {
				noun = "row"
			}
			return fmt.Sprintf("%s %d/%d", noun, min(max(m.wb.treeSel, 0), len(nodes)-1)+1, len(nodes))
		}
	case secModel:
		// Benchmark and the optimize review cover the diagram.
		if m.opt.view != optNone {
			return ""
		}
		// The graph runs off the right edge: say so, in the glyph the mode allows.
		more := ""
		if len(m.graph.Types) > 0 && !m.editorOpen {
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
