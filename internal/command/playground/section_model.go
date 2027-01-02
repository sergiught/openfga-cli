package playground

import (
	"charm.land/bubbles/v2/viewport"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/dsl"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
	"github.com/sergiught/openfga-cli/internal/ui/vimedit"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

func modelUI() sectionUI {
	return sectionUI{noun: "model", actions: modelActions, body: modelBody, wheel: modelWheel, press: modelPress, panel: modelPanel, keys: modelKeys}
}

// modelPanel is the optimizer's review, or else the open relation.
func modelPanel(m Model, w, h int) *shell.Panel {
	if m.opt.view == optNone {
		return relationSidePanel(m, w, h)
	}
	return reviewPanel(m, w, h)
}

func modelBody(m Model, w, h int) (body string) {
	if m.editorOpen {
		body = m.editorBody()
	} else if m.storeID == "" {
		body = m.noStoreBody(secModel, "model")
	} else if m.waiting(secModel) && len(m.graph.Types) == 0 {
		body = m.sectionLoadingLine("loading model…", w)
	} else if failed, ok := m.loadFailed(secModel, "model"); ok && len(m.graph.Types) == 0 {
		body = failed
	} else if len(m.graph.Types) == 0 && m.knownNoModel() {
		// "3, then e" leads here: the Write a model button is the next step.
		body = m.emptyState(icons.I().Model, "No authorization model", "This store has no model yet.")
	} else if len(m.graph.Types) == 0 {
		body = m.emptyState(icons.I().Model, "No authorization model", "[e] write one in the DSL editor")
	} else if m.opt.view != optNone {
		body = m.optimizerBody(w, h)
	} else {
		body = hit.Area("scroll:graph", m.graphVP.View())
		if m.graphHeader != "" {
			body = m.graphHeader + "\n\n" + body
		}
	}
	return body
}

func (m Model) editorBody() string {
	w, h := m.contentSize()
	footer := m.cappedFooter(w, h)
	rows := max(1, h-len(footer))
	width := m.editorPaneWidth(rows)
	pane := m.editorPane(width, rows)
	// A short buffer is padded to the viewport so the mode line stays on the
	// bottom row whether or not a diagnostic is showing above it.
	if n := strings.Count(pane, "\n") + 1; n < rows {
		pane += strings.Repeat("\n"+strings.Repeat(" ", width), rows-n)
	}
	pane = hit.Area("scroll:editor", pane)
	if bar := widget.Scrollbar(rows, m.editor.LineCount(), m.editorTop); bar != "" {
		pane = lipgloss.JoinHorizontal(lipgloss.Top, pane, hit.Area("scrollbar:editor", bar))
	}
	return pane + "\n" + strings.Join(footer, "\n")
}

// editorPaneWidth leaves the last column to the scrollbar when the buffer
// does not fit in rows.
func (m Model) editorPaneWidth(rows int) int {
	w, _ := m.contentSize()
	if m.editor.LineCount() > rows {
		w--
	}
	return w
}

// editorFooterLines builds the footer: a wrapped error (a live diagnostic, or
// the apply-time editorErr) followed by the editor's status line. Wrapping to
// w keeps each line within the content width so the shell's per-line
// truncation never clips it.
func (m Model) editorFooterLines(w int) []string {
	status := m.editorStatusLine(w)
	var errMsg string
	diags := m.shownDiags()
	switch {
	case len(diags) > 0:
		d := diags[0]
		errMsg = fmt.Sprintf("error line %d, col %d: %s", d.Line+1, d.Col+1, d.Msg)
		if len(diags) > 1 {
			errMsg += fmt.Sprintf("  (+%d more)", len(diags)-1)
		}
	case m.editorErr != "":
		errMsg = "error: " + m.editorErr
	default:
		return []string{status}
	}
	wrapped := style.Failure.Width(w).Render(style.SanitizeTerminal(errMsg))
	// Only a live diagnostic says where it is.
	if len(diags) > 0 {
		wrapped = hit.Mark("do:editor-error", wrapped)
	}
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

func modelWheel(m Model, h hit.Hit, rows int) (tea.Model, tea.Cmd, bool) {
	kind, _, _ := strings.Cut(h.ID, ":")
	switch {
	case m.editorOpen:
		if h.ID == "scroll:editor" || h.ID == "scrollbar:editor" {
			m.wheelEditor(rows)
		}
	case m.opt.view != optNone && (h.ID == "scroll:opt" || h.ID == "scrollbar:opt"):
		m.scrollOpt(rows)
	case kind == "list" || kind == "scrollbar":
		return m, nil, false
	case h.ID == "scroll:graph":
		return handled(m.scrollGraph(rows))
	default:
		return m, nil, false
	}
	return handled(m, nil)
}

// wheelEditor scrolls the DSL editor. Scrolling moves the cursor, so it waits
// while a command or an operator is half typed and would change its target.
func (m *Model) wheelEditor(rows int) {
	if m.editor.Mode() == vimedit.Command || m.editor.Pending() != "" {
		return
	}
	m.editor.SetViewportHeight(m.editorViewportRows())
	m.editor.SetTop(m.editorTop)
	m.editor.Scroll(rows)
	m.editorTop = m.editor.Top()
}

// panEditor shifts the text of the DSL editor by cols, as far as the longest
// line in view goes. The cursor stays where it is, so the next key may bring
// the text back to it.
func (m *Model) panEditor(cols int) {
	rows := m.editorViewportRows()
	_, textW, left := m.editorCols(m.editorPaneWidth(rows))
	longest := 0
	for i := m.editorTop; i < min(m.editorTop+rows, m.editor.LineCount()); i++ {
		longest = max(longest, len(m.editor.Line(i)))
	}
	if cols > 0 {
		cols = min(cols, max(longest-textW-left, 0))
	}
	m.editorLeft, m.editorPanned = max(left+cols, 0), true
}

// editorCursorShown is whether the cursor is among the columns in view.
func (m Model) editorCursorShown() bool {
	_, textW, left := m.editorCols(m.editorPaneWidth(m.editorViewportRows()))
	cur := m.editor.Cursor()
	line := m.editor.Line(cur.Row)
	used := 1
	for i := left; i < min(cur.Col, len(line)); i++ {
		used += vimedit.CellWidth(line[i])
	}
	return cur.Col >= left && used <= textW
}

// dragEditor scrolls to what row y of the editor's scrollbar stands for.
func (m *Model) dragEditor(y int) {
	m.wheelEditor(widget.ScrollAt(y, m.editorViewportRows(), m.editor.LineCount()) - m.editorTop)
}

// pressEditor puts the DSL editor's cursor on the pressed letter, on the last
// line below the text and at the start of a line in its number.
func (m *Model) pressEditor(h hit.Hit) {
	row := min(m.editorTop+h.Y, m.editor.LineCount()-1)
	// A line is its number, two spaces and then the text, which scrolls
	// sideways to keep the cursor in sight.
	width, col := m.editorPaneWidth(m.editorViewportRows()), 0
	if gutterW, _, _ := m.editorCols(width); h.X >= gutterW+2 {
		col = m.editorColAt(row, h.X, width)
	}
	m.editor.SetCursor(vimedit.Pos{Row: row, Col: col})
}

// modelPress follows the panel row pressed, or goes to the error pressed under
// the editor.
func modelPress(m Model, h hit.Hit) (tea.Model, tea.Cmd, bool) {
	if n, ok := strings.CutPrefix(h.ID, "do:"+leadID); ok && m.relationOpen() {
		leads := m.leads()
		if i, err := strconv.Atoi(n); err == nil && i < len(leads) {
			m.focus = shell.FocusPanel
			cmd := m.followLead(i)
			return handled(m, cmd)
		}
	}
	diags := m.shownDiags()
	if h.ID != "do:editor-error" || len(diags) == 0 {
		return m, nil, false
	}
	m.goToEditorError(diags[0])
	return handled(m, nil)
}

// goToEditorError puts the cursor on an error of the model being edited.
func (m *Model) goToEditorError(d dsl.Diagnostic) {
	m.focus = shell.FocusPanel
	m.editor.SetCursor(vimedit.Pos{Row: d.Line, Col: d.Col})
	m.reflowEditorScroll()
}

// shownDiags is the errors to draw: not the name still being typed, which is
// unknown only because it is not finished.
func (m Model) shownDiags() []dsl.Diagnostic {
	if m.editor.Mode() != vimedit.Insert {
		return m.editorDiags
	}
	cur := m.editor.Cursor()
	return slices.DeleteFunc(slices.Clone(m.editorDiags), func(d dsl.Diagnostic) bool {
		return d.Line == cur.Row && cur.Col > d.Col && cur.Col <= d.Col+d.Word
	})
}

// cardID begins the region ID of a card on the diagram; its number in the
// drawn order follows, and on a relation's row, ":" and the row's place.
const cardID = "do:card:"

// handleRelease ends a drag. A press on a card that never moved opens the
// relation whose row it was; elsewhere on the card it selects it, and on the
// selected one, or with the panel open, opens a relation of it.
func (m Model) handleRelease() (tea.Model, tea.Cmd) {
	d := m.drag
	m.drag = nil
	if d == nil || d.moved {
		return m, nil
	}
	n, ok := strings.CutPrefix(d.card, cardID)
	n, _, _ = strings.Cut(n, ":")
	if i, err := strconv.Atoi(n); ok && err == nil && i < len(m.graphBounds) {
		typ := m.graphBounds[i].Type
		if rel := m.relationAt(m.graphBounds[i], d); rel != "" {
			if m.relationOpen() && typ == m.graphSel && rel == m.rel.rel {
				return m, nil
			}
			cmd := m.openRelation(typ, rel)
			return m, cmd
		}
		switch {
		case typ == m.graphSel:
		case !m.rel.open:
			m.graphSel = typ
			m.graphVP.SetContent(m.renderGraph())
			m.uncoverGraphCard()
			if m.hasRelations(typ) {
				return m, nil
			}
		}
		cmd := m.openCard(typ)
		return m, cmd
	}
	return m, nil
}

// relationAt is the relation whose row of card b was pressed, "" for none.
func (m Model) relationAt(b fga.CardBounds, d *dragState) string {
	area, ok := m.sh.Regions().Area(d.x, d.y)
	if !ok || area.ID != "scroll:graph" {
		return ""
	}
	facts := m.graph.Facts(b.Type)
	if i := b.RelationAt(area.X+d.panX, area.Y+d.panY); i >= 0 && i < len(facts) {
		return facts[i].Name
	}
	return ""
}

// modelActions are the Model section's: the diagram's, the editor's and the
// optimizer's, each behind the mode that takes its key.
func modelActions() []action {
	return []action{
		detailTab,
		{help: [2]string{"↑↓ k/j", "walk the card's relations"}, when: func(m Model) bool { return m.relationOpen() && !m.rel.inside }},
		{help: [2]string{"↑↓ k/j", "choose a row of the panel"}, when: func(m Model) bool { return m.relationOpen() && m.rel.inside }},
		{help: [2]string{"pgup/pgdn b/f/space", "scroll the open relation"}, when: Model.relationOpen},
		graphRows("↑↓ k/j", "scroll", func(m Model) bool { return !m.relationOpen() && graphTall(m.graphVP) }),
		graphRows("←→ h/l", "pan", func(m Model) bool { return !m.relationOpen() && graphWide(m.graphVP) }),
		graphRows("pgup/pgdn b/f/space", "page", func(m Model) bool { return !m.relationOpen() && graphTall(m.graphVP) }),
		graphRows("g/G home/end", "top/bottom", func(m Model) bool { return !m.graphCovered() && graphTall(m.graphVP) }),

		{key: "enter", label: "open", name: "Open a relation", words: "card relation panel", help: [2]string{"↵", "open a relation"}, when: func(m Model) bool {
			return typeSelected(m) && m.hasRelations(m.graphSel) && !m.rel.open
		}},
		{help: [2]string{"→ / ←", "look inside the open relation / back to its card"}, when: func(m Model) bool { return m.relationOpen() && !m.cli.Config.DefinitionShown() }},
		{help: [2]string{"↵", "go where the chosen row leads"}, when: func(m Model) bool { return m.relationOpen() && m.rel.inside }},
		{help: [2]string{"⌫", "back to the relation followed from"}, when: func(m Model) bool { return m.relationOpen() && len(m.rel.back) > 0 }},
		{key: "c", label: "check", title: "Check", name: "Check the open relation", words: "query allowed", quiet: true, at: inPanel, main: true, help: [2]string{"c", "check the open relation"}, when: Model.relationOpen},
		{key: "w", label: "write tuple", title: "Write a tuple", name: "Write a tuple on the open relation", words: "add grant", quiet: true, at: inPanel, help: [2]string{"w", "write a tuple on it"}, when: func(m Model) bool { return m.relationOpen() && m.tupleCanName() }},
		{key: "tab", label: "select type", name: "Select a type", words: "card next", help: [2]string{"tab/shift+tab", "select type"}, panelKey: true, when: func(m Model) bool { return diagram(m) && len(m.graph.Types) > 0 && m.graphSel == "" }},
		{key: "tab", label: "next type", name: "Select the next type", words: "card move", help: [2]string{"tab/shift+tab", "select type"}, panelKey: true, when: typeSelected},
		{key: "/", label: "find", name: "Find a type or relation", words: "search go to card", help: [2]string{"/", "find a type or relation"}, panelKey: true, when: func(m Model) bool { return viewShown(m, 0) }},
		{key: "E", name: "Expand or collapse all types", words: "cards", help: [2]string{"E", "expand/collapse all"}, when: func(m Model) bool { return diagram(m) && len(m.graph.Types) > 0 && !m.rel.open }},
		{key: "a", label: "edges", name: "Show the type's edges", words: "lines relations", quiet: true, help: [2]string{"a", "edges: selected/all lines"}, panelKey: true, when: func(m Model) bool { return typeSelected(m) && !m.graphCovered() }},
		{key: "d", label: "definition", name: "Show the type's definition", words: "relations dsl panel", help: [2]string{"d", "show the type's definition"}, panelKey: true, when: definitionOffered},
		{key: "d", label: "explanation", name: "Explain the relation", words: "definition panel", help: [2]string{"d", "explain the relation"}, panelKey: true, when: func(m Model) bool { return m.relationOpen() && m.cli.Config.DefinitionShown() }},
		{shown: "↑↓←→", label: "pan", panelKey: true, when: func(m Model) bool { return modelScreen(m) && m.graphView == 1 }},
		{key: "e", label: "edit", quiet: true, name: "Edit model DSL", words: "change write", help: [2]string{"e", "edit DSL; :help in it lists its keys"}, at: inTitle, main: true, when: func(m Model) bool { return modelStore(m) && m.modelLoaded && !noModelYet(m) }, anywhere: func(m Model) bool { return hasStore(m) && m.modelLoaded && !noModelYet(m) }},
		{key: "e", label: "write a model", title: "Write a model", name: "Write a model", words: "edit dsl new first", help: [2]string{"e", "write a model; :help in the editor lists its keys"}, at: inTitle, main: true, when: func(m Model) bool { return modelStore(m) && noModelYet(m) }, anywhere: func(m Model) bool { return hasStore(m) && noModelYet(m) }},
		{key: "m", label: "versions", name: "Switch model", words: "version", help: [2]string{"m", "switch model"}, when: modelStore, anywhere: hasStore},
		{key: "o", label: "optimize", name: "Optimize model", words: "rewrite faster", help: [2]string{"o", "review optimizations"}, when: func(m Model) bool { return modelScreen(m) && hasModel(m) }, anywhere: hasModel},
		{key: "v", label: "cost", name: "Cost view", words: "weighted graph heatmap", help: [2]string{"v", "cost view"},
			when:     func(m Model) bool { return viewShown(m, 0) },
			anywhere: func(m Model) bool { return hasStore(m) && m.graphView == 0 }},
		{key: "v", label: "diagram", name: "Diagram view", words: "graph", help: [2]string{"v", "diagram"},
			when:     func(m Model) bool { return viewShown(m, 1) },
			anywhere: func(m Model) bool { return hasStore(m) && m.graphView == 1 }},
		{key: "B", label: "benchmark", name: "Benchmark model", words: "cost speed", quiet: true, help: [2]string{"B", "benchmark the model"}, when: func(m Model) bool { return modelScreen(m) && hasModel(m) }, anywhere: hasModel},
		{key: "r", label: "reload", name: "Reload", words: "refresh", quiet: true, help: [2]string{"r", "reload"}, when: func(m Model) bool { return modelStore(m) && idle(secModel)(m) }},
		{key: "y", label: "copy", name: "Copy the model ID", words: "clipboard yank", quiet: true, help: [2]string{"y", "copy the model ID (in the switcher, the highlighted one)"}, when: func(m Model) bool {
			text, _ := m.copyText()
			return modelScreen(m) && text != ""
		}},

		{key: "ctrl+s", label: "apply", name: "Apply the model", at: inTitle, main: true, on: onTyping, help: [2]string{"ctrl+s / :w", "apply the model"},
			when: func(m Model) bool { return inEditor(m) && m.applyWouldWrite() },
			run:  func(m Model) (tea.Model, tea.Cmd) { return dropTyped(m).applyEditor() }},
		// Its key only leaves a mode first, so the button does the closing.
		{key: "esc", label: "close", name: "Close the editor", at: inTitle, on: onTyping, when: func(m Model) bool { return inEditor(m) && !writingReviewed(m) }, help: [2]string{"esc", "insert → normal mode; in normal mode, close"}, run: func(m Model) (tea.Model, tea.Cmd) { return dropTyped(m).closeEditor(false) }},
		editRows("i a o I A O", "insert"),
		editRows("v V", "visual / visual line"),
		editRows("hjkl w b e 0 $ gg G %", "move (with counts)"),
		editRows("d c y > < + motion", "delete, change, yank, indent"),
		editRows("dd yy p u ctrl+r .", "line ops, put, undo, redo, repeat"),
		editRows("/ ? n N * #", "search"),
		editRows(":%s/a/b/g  :q  :q!", "substitute, close, discard"),
		editRows(":help", "this help"),

		{shown: "↑↓", label: "move", when: func(m Model) bool { return !m.editorOpen && m.opt.view == optReview }, help: [2]string{"↑↓ j/k", "move"}},
		{help: [2]string{"pgup/pgdn g/G home/end", "page / jump"}, when: func(m Model) bool { return reviewing(m) || benching(m) && !m.opt.running }},
		{key: "space", label: "accept", name: "Accept the rewrite", when: func(m Model) bool { return reviewing(m) && m.opt.cursor < len(m.opt.keys) }, help: [2]string{"space", "accept a rewrite"}},
		{key: "a", label: "all", title: "Accept all", name: "Accept all rewrites", words: "done", at: inTitle, when: func(m Model) bool { return reviewing(m) && !allAccepted(m) }, help: [2]string{"a", "accept / clear all"}},
		{key: "a", label: "all", title: "Clear all", name: "Clear all rewrites", words: "accept none", help: [2]string{"a", "accept / clear all"}, at: inTitle, when: func(m Model) bool { return reviewing(m) && allAccepted(m) }},
		{key: "w", label: "write new model", title: "Write", name: "Write the new model", words: "save apply", at: inTitle, main: true, asks: true, when: picked, help: [2]string{"w", "write new model"}},
		{key: "B", label: "benchmark selection", name: "Benchmark the selection", when: picked, help: [2]string{"B", "benchmark the accepted rewrites"}},
		{key: "o", label: "optimize", name: "Review the optimizations", words: "rewrite", when: func(m Model) bool { return benching(m) && hasModel(m) }, help: [2]string{"o", "review optimizations"}},
		{key: "B", label: "re-run", title: "Run again", name: "Run the benchmark again", help: [2]string{"B", "run the benchmark again"}, at: inTitle, main: true, when: func(m Model) bool { return benching(m) && !m.opt.running }},
		{key: "esc", label: "stop", name: "Stop the benchmark", words: "cancel back", help: [2]string{"esc", "stop the benchmark"}, at: inTitle, main: true, when: benchRunning,
			// The button stops at once; the key first leaves a panel in front.
			run: func(m Model) (tea.Model, tea.Cmd) { m.stopBench(); return m, nil }},
		{shown: "↑↓", label: "move", help: [2]string{"↑↓ j/k", "move"}, when: func(m Model) bool { return benching(m) && !m.opt.running }},
		{key: "esc", label: "back to the model", name: "Back to the model", words: "close", when: func(m Model) bool { return !inEditor(m) && m.opt.view != optNone && !benchRunning(m) }, help: [2]string{"esc", "back to the model"}},
	}
}

// editRows is a way of the editor's vim keys, which ? names.
func editRows(keys, words string) action {
	return action{help: [2]string{keys, words}, when: inEditor}
}

// graphRows is a way of moving about the diagram and the cost view, named while
// there is more of it that way.
func graphRows(keys, words string, more func(Model) bool) action {
	return action{help: [2]string{keys, words}, when: func(m Model) bool {
		return modelScreen(m) && len(m.graph.Types) > 0 && more(m)
	}}
}

func graphTall(vp viewport.Model) bool { return vp.TotalLineCount() > vp.Height() }

func graphWide(vp viewport.Model) bool { return scrollCue(vp) != "" }

// noModelYet is a store known to have no model, so there is none to edit.
func noModelYet(m Model) bool { return len(m.graph.Types) == 0 && m.knownNoModel() }

// hasModel is whether there is a model to optimize or benchmark.
func hasModel(m Model) bool { return hasStore(m) && (m.modelDSL != "" || len(m.graph.Types) > 0) }

// modelScreen is the diagram or the cost view, with nothing over it.
func modelScreen(m Model) bool { return !m.editorOpen && !m.modelPicking && m.opt.view == optNone }

func modelStore(m Model) bool { return modelScreen(m) && hasStore(m) }

func diagram(m Model) bool { return modelScreen(m) && m.graphView == 0 }

func typeSelected(m Model) bool { return diagram(m) && len(m.graph.Types) > 0 && m.graphSel != "" }

func inEditor(m Model) bool { return m.editorOpen }

// writingReviewed is whether a reviewed write is out under the editor, which
// answers no key of its own until it lands.
func writingReviewed(m Model) bool { return m.editorOpen && m.modelApplying && m.reviewedWrite }

// viewShown is whether the model is on screen as view: 0 the diagram, 1 the cost.
func viewShown(m Model, view int) bool {
	return modelScreen(m) && m.graphView == view && len(m.graph.Types) > 0
}

// definitionOffered is whether d leads to a type's definition. In the cost view
// it goes back to the diagram for it.
func definitionOffered(m Model) bool {
	if viewShown(m, 1) {
		return true
	}
	return typeSelected(m) && m.hasRelations(m.graphSel) && (!m.relationOpen() || !m.cli.Config.DefinitionShown())
}

// dropTyped ends a command half typed in the editor, so that pressing a button
// leaves none behind to be finished by a later key.
func dropTyped(m Model) Model {
	m.editor.SetCursor(m.editor.Cursor())
	return m
}

func reviewing(m Model) bool { return !m.editorOpen && m.opt.view == optReview && len(m.opt.keys) > 0 }

// benchRunning is a benchmark in flight that can be stopped; the write
// dialog's answer check goes with the dialog.
func benchRunning(m Model) bool {
	return !m.editorOpen && m.opt.view != optNone && m.opt.running && !m.opt.dialog
}

func allAccepted(m Model) bool { return len(m.opt.accepted) == len(m.opt.keys) }

// picked is whether the accepted rewrites change the model: with none there is
// nothing to write or to measure.
func picked(m Model) bool {
	return reviewing(m) && m.opt.subset != nil && len(m.opt.subset.Applied) > 0
}

func benching(m Model) bool { return !m.editorOpen && m.opt.view == optBench }

func modelKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	if cmd, ok := m.handleOptKey(key); ok {
		return handled(m, cmd)
	}
	if m.opt.view != optNone {
		// The bench and review views cover the graph: the keys that would
		// reload, edit, switch, copy, scroll or pan it must not act on
		// what is hidden. (space is review's accept key, handled above; in bench
		// it reaches here.)
		switch key {
		case "e", "m", "r", "y", "d", "left", "right", "h", "l", "b", "f", "space",
			"shift+left", "shift+right", "shift+up", "shift+down":
			return handled(m, nil)
		}
	}
	if m.relationOpen() {
		var cmd tea.Cmd
		switch key {
		case "b":
			key = "pgup"
		case "f", "space":
			key = "pgdown"
		case "g", "G", "home", "end", "shift+up", "shift+down", "shift+left", "shift+right":
			if m.graphCovered() {
				return handled(m, nil)
			}
		}
		switch key {
		case "up", "k", "down", "j":
			delta := 1
			if key == "up" || key == "k" {
				delta = -1
			}
			if m.rel.inside {
				m.chooseLead(delta)
			} else {
				cmd = m.walkRelation(delta)
			}
		case "right", "l":
			switch {
			case m.rel.inside:
			case len(m.leads()) > 0:
				m.enterPanel(0)
			case !m.graphCovered(): // with nowhere to lead, it pans as before
				return graphKeys(m, msg)
			}
		case "left", "h":
			if !m.rel.inside && !m.graphCovered() {
				return graphKeys(m, msg)
			}
			m.rel.inside = false
		case "backspace":
			cmd = m.goBack()
		case "tab":
			cmd = m.walkType(1)
		case "shift+tab":
			cmd = m.walkType(-1)
		case "pgup", "pgdown":
			rows, _ := m.panelScrollKey(key)
			m.scrollPanel(rows)
		case "enter":
			if leads := m.leads(); m.rel.inside && m.rel.at < len(leads) {
				cmd = m.followLead(m.rel.at)
			}
		case "E": // its cards are not on show
		case "c":
			return handled(m.checkRelation())
		case "w":
			if m.tupleCanName() {
				return handled(m.writeOnRelation())
			}
		case "d":
			cmd = m.showDefinition(!m.cli.Config.DefinitionShown())
		default:
			return graphKeys(m, msg)
		}
		return handled(m, cmd)
	}
	return graphKeys(m, msg)
}

// graphKeys are the Model section's keys with no relation open.
func graphKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	switch key {
	case "y":
		return handled(m.copySelected())
	case "B":
		cmd := m.openBench()
		return handled(m, cmd)
	case "e":
		if m.storeID == "" {
			cmd := m.sayNoStore()
			return handled(m, cmd)
		}
		// The editor would keep the text on screen while the version under
		// it changed.
		if m.sectionLoading(secModel) {
			return handled(m, m.wbStatus(toast.Info, "The model is still loading. e edits it once it has."))
		}
		if !m.modelLoaded {
			// The template would read as the store's model, one ctrl+s from
			// replacing it.
			why := "The model could not be read. r tries again."
			if m.loading {
				why = "The model is still loading."
			}
			cmd := m.wbStatus(toast.Info, why)
			return handled(m, cmd)
		}
		m.editorOpen, m.editorPanned = true, false
		kept, waits := m.editorKept[keptKey{m.profile, m.storeID}]
		// An optimizer write sends none of the editor's text.
		writing := m.modelApplying && m.editorApplyRev != 0
		switch {
		case writing: // the text that was sent
			// The editor may still hold text typed after the write and discarded.
			// Unchanged text is left alone, with its cursor and undo.
			if m.editor.Value() != m.editorSent {
				m.editorTop = 0
				m.editor.SetValue(m.editorSent)
			}
			// What is on screen is what is being written, however it got back.
			m.editorErrRev, m.editorApplyRev = m.editor.Revision(), m.editor.Revision()
			m.reflowEditorScroll()
		case waits: // and why it was not applied
			if m.editor.Value() != kept.text {
				m.editorTop = 0
				m.editor.SetValue(kept.text)
			}
			m.editorErr, m.editorErrRev = kept.why, m.editor.Revision()
			delete(m.editorKept, keptKey{m.profile, m.storeID})
			m.reflowEditorScroll()
		case m.modelDSL != "":
			m.editorErr, m.editorTop = "", 0
			m.editor.SetValue(m.modelDSL)
		default:
			m.editorErr, m.editorTop = "", 0
			m.editor.SetValue(modelTemplate)
		}
		m.refreshEditorDiagnostics()
		cmd := m.readAssertions()
		return handled(m, cmd)
	case "m":
		if m.storeID == "" {
			cmd := m.sayNoStore()
			return handled(m, cmd)
		}
		m.modelPicking, m.modelsFailed = true, false
		m.beginLoad()
		// A rapid close/reopen of the picker must not let an older list
		// response (from a previous open) overwrite the model list a newer
		// open already applied.
		m.modelsGen++
		return handled(m, loadModelsCmd(m.reqCtx, m.client, m.storeID, m.modelsGen))
	case "r":
		if m.sectionLoading(secModel) {
			return handled(m, nil)
		}
		if m.storeID != "" {
			m.beginLoad()
			m.modelGen++
			m.markLoading(secModel)
			m.modelReloadGen = m.modelGen
			if m.modelFollows {
				return handled(m, loadModelCmd(m.ctxFor(secModel), m.client, m.storeID, m.modelGen))
			}
			return handled(m, m.startModelCmd())
		}
	case "v":
		if len(m.graph.Types) == 0 {
			return handled(m, nil)
		}
		if m.unwritten() > 0 {
			return handled(m.leaving(func(m Model) (tea.Model, tea.Cmd) {
				nm, cmd, _ := modelKeys(m, msg)
				return nm, cmd
			}))
		}
		m.stopOptimizer()
		m.dropRelation()
		// The type selected on the diagram goes to the cost view and back.
		from := m.graphSel
		if m.graphView == 1 {
			from = m.costFrom
		}
		m.graphView = 1 - m.graphView
		m.staleGraph()
		m.costFrom = from
		if m.graphView == 0 && from != "" {
			m.graphSel = from
		}
		lay := m.showGraph()
		return handled(m, lay)
	case "tab", "shift+tab":
		if m.graphView != 0 || m.opt.view != optNone || len(m.graphBounds) == 0 {
			return handled(m, nil)
		}
		delta := 1
		if key == "shift+tab" {
			delta = -1
		}
		b := m.selectGraphCard(delta)
		if title := b.Y; title >= m.graphVP.YOffset() && title < m.graphVP.YOffset()+m.graphVP.Height() {
			m.uncoverGraphCard()
			return handled(m, nil)
		}
		return handled(m.scrollGraphTo(float64(b.Y)))
	case "enter":
		if m.graphView != 0 || m.opt.view != optNone || m.graphSel == "" || len(m.graph.Types) == 0 {
			return handled(m, nil)
		}
		cmd := m.openCard(m.graphSel)
		return handled(m, cmd)
	case "/":
		if viewShown(m, 0) {
			m.openFind()
			return handled(m, nil)
		}
	case "a":
		if m.graphView != 0 || m.opt.view != optNone || m.graphSel == "" {
			return handled(m, nil)
		}
		m.toggleGraphFocusEdges()
		return handled(m, nil)
	case "E":
		if m.graphView != 0 || m.opt.view != optNone || len(m.graph.Types) == 0 {
			return handled(m, nil)
		}
		m.toggleGraphAll()
		return handled(m, nil)
	case "d":
		if len(m.graph.Types) == 0 {
			return handled(m, nil)
		}
		if m.graphView == 1 { // the panel stands beside the diagram
			nm, back, _ := graphKeys(m, tea.KeyPressMsg{Code: 'v', Text: "v"})
			m = nm.(Model)
			if m.graphView == 1 { // asked about unwritten changes first
				return handled(m, back)
			}
			return handled(m, tea.Batch(back, m.openDefinition()))
		}
		cmd := m.openDefinition()
		return handled(m, cmd)
	case "up", "k", "shift+up":
		return handled(m.scrollGraph(-graphLineStep))
	case "down", "j", "shift+down":
		return handled(m.scrollGraph(graphLineStep))
	case "shift+left", "left", "h":
		return handled(m.panGraph(-graphColStep))
	case "shift+right", "right", "l":
		return handled(m.panGraph(graphColStep))
	case "pgup", "b":
		return handled(m.scrollGraph(-m.graphVP.Height()))
	case "pgdown", "f", "space":
		return handled(m.scrollGraph(m.graphVP.Height()))
	case "home", "g":
		return handled(m.scrollGraphTo(0))
	case "end", "G":
		return handled(m.scrollGraphTo(float64(m.graphMaxOffset())))
	}
	return m, nil, false
}
