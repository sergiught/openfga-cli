package playground

// The panel that explains one relation is opened from its type's card, walked
// with the keys and closed again.

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// relationPanel is the open relation; its type is the selected card's. inside
// says the keys are in the panel, on its at-th row that leads somewhere, and
// back is the relations to return to.
type relationPanel struct {
	open   bool
	rel    string
	inside bool
	at     int
	back   []backStep
}

// backStep is a relation followed from, and the place among its leading rows
// of the one that was followed.
type backStep struct {
	fga.RelationRef
	at int
}

// relationOpen is whether the panel is the Model section's to draw: it stays
// open behind the other sections, and the editor and the optimizer take its place
// for a while.
func (m Model) relationOpen() bool {
	return m.section == secModel && m.rel.open && diagram(m) && len(m.graph.Types) > 0
}

// graphCovered is whether the open relation hides the graph, which a narrow
// window has no room for beside it.
func (m Model) graphCovered() bool { return m.relationOpen() && m.splitNarrow() }

// relationSidePanel explains the open relation in w by h cells. A row that
// leads somewhere is filled to the panel's width, so the pointer lights all of it.
func relationSidePanel(m Model, w, h int) *shell.Panel {
	p, rows := m.relationSheetAt(w)
	if p == nil {
		return nil
	}
	lines := make([]string, len(rows))
	for i, row := range rows {
		lines[i] = row.text
		if row.lead > 0 {
			pad := strings.Repeat(" ", max(0, w-lipgloss.Width(row.text)))
			lines[i] = hit.Mark("do:"+leadID+strconv.Itoa(row.lead-1), row.text+pad)
		}
	}
	p.Body = strings.Join(lines, "\n")
	return p
}

// relationSheetAt is the panel of the open relation, without its body, and the
// rows of that body in w cells; nil when the model has no such relation.
func (m Model) relationSheetAt(w int) (*shell.Panel, []panelRow) {
	e, ok := m.graph.Explain(m.graphSel, m.rel.rel)
	if !ok {
		return nil, nil
	}
	at := -1
	if m.rel.inside {
		at = m.rel.at
	}
	p := &shell.Panel{Title: safeText(e.Type) + "#" + safeText(e.Relation), Head: m.relationTabs(), Foot: m.panelButtons()}
	if m.cli.Config.DefinitionShown() {
		lines, _, _ := m.definitionRows(w)
		rows := make([]panelRow, len(lines))
		for i, l := range lines {
			rows[i].text = l
		}
		return p, rows
	}
	return p, relationRows(e, w, m.sh.PanelRows(p), at)
}

// relationTabs is the names of the panel's two tabs with a line under the open
// one. A press on the other is its key.
func (m Model) relationTabs() string {
	const explanation, definition, gap = "Explanation", "Definition", "   "
	rule := "─"
	if icons.Current() == icons.ModeOff {
		rule = "-"
	}
	line := func(name string) string { return paint(style.Primary, strings.Repeat(rule, len(name))) }
	other := func(name string) string { return hit.Mark("key:d", style.Subtitle.Render(name)) }
	if m.cli.Config.DefinitionShown() {
		return other(explanation) + gap + style.Title.Render(definition) + "\n" +
			strings.Repeat(" ", len(explanation+gap)) + line(definition)
	}
	return style.Title.Render(explanation) + gap + other(definition) + "\n" + line(explanation)
}

// showDefinition turns the panel to its Definition tab, or back to the
// explanation, and remembers which.
func (m *Model) showDefinition(on bool) tea.Cmd {
	if m.cli.Config.DefinitionShown() == on {
		return nil
	}
	m.cli.Config.Definition = "closed"
	if on {
		m.cli.Config.Definition = "open"
		m.rel.inside = false // it has no rows to choose from
	}
	if err := m.saveConfig(); err != nil {
		return m.configSaveErrCmd(err)
	}
	return nil
}

// openDefinition opens the selected card's panel on its Definition tab.
func (m *Model) openDefinition() tea.Cmd {
	cmd := m.openCard(m.graphSel)
	if !m.rel.open {
		return cmd
	}
	return tea.Batch(cmd, m.showDefinition(true))
}

// definitionItem begins the panelItem of the open type's definition. No name in
// a model has a space.
func (m Model) definitionItem() string { return m.graphSel + " definition " }

// revealDefinition scrolls the panel so that the open relation's define line
// shows, and with the first of them the head of the type.
func (m *Model) revealDefinition() {
	p := m.sidePanel()
	if p == nil {
		return
	}
	w, _ := m.panelSize()
	_, first, end := m.definitionRows(w)
	top := first
	if first <= 2 {
		top = 0
	}
	off := max(min(p.Scroll, top), end-m.sh.PanelRows(p))
	m.panelOff = max(0, min(off, first))
}

// relationPage is relationSheetAt at the width the panel has.
func (m Model) relationPage() (*shell.Panel, []panelRow) {
	w, _ := m.panelSize()
	return m.relationSheetAt(w)
}

// leadID begins the region ID of a panel row that leads somewhere; its place
// among them follows.
const leadID = "lead:"

// leads is where the open relation's panel leads, in the order of its rows.
func (m Model) leads() []string {
	_, rows := m.relationPage()
	var out []string
	for _, row := range rows {
		if row.to != "" {
			out = append(out, row.to)
		}
	}
	return out
}

// enterPanel puts the keys on the at-th row that leads somewhere, or on the
// last one there is. With none there is nothing to choose, so they stay on the
// card.
func (m *Model) enterPanel(at int) {
	n := len(m.leads())
	m.rel.inside, m.rel.at = n > 0, max(0, min(at, n-1))
	m.revealLead()
}

// chooseLead moves to the row delta leading rows away, stopping at the ends.
func (m *Model) chooseLead(delta int) {
	m.rel.at = max(0, min(m.rel.at+delta, len(m.leads())-1))
	m.revealLead()
}

// revealLead scrolls the panel so that the chosen row shows, with the heading
// over it where there is one. The first and the last bring along what stands
// before and after them, which the arrows could not otherwise reach.
func (m *Model) revealLead() {
	// The panel is another relation's until Update has seen it: without this it
	// would go back to its top.
	m.followPanelItem()
	p := m.sidePanel()
	if p == nil || !m.rel.inside {
		return
	}
	_, rows := m.relationPage()
	first, last, leads := -1, -1, 0
	for i, row := range rows {
		if row.lead == m.rel.at+1 {
			if first < 0 {
				first = i
			}
			last = i
		}
		leads = max(leads, row.lead)
	}
	if first < 0 {
		return
	}
	top, end := max(0, first-2), last
	if m.rel.at == 0 {
		top = 0
	}
	if m.rel.at == leads-1 {
		end = len(rows) - 1
	}
	off := max(min(p.Scroll, top), end-m.sh.PanelRows(p)+1)
	m.panelOff = max(0, min(off, first, m.sh.PanelMaxScroll(p)))
}

// followLead is ↵ or a click on the at-th row that leads somewhere: that
// relation, with the one left behind to come back to. The keys stay where they
// were.
func (m *Model) followLead(at int) tea.Cmd {
	typ, rel, ok := strings.Cut(m.leads()[at], "#")
	if !ok || factAt(m.graph.Facts(typ), rel) < 0 {
		return nil
	}
	back := append(slices.Clone(m.rel.back), backStep{fga.RelationRef{Type: m.graphSel, Relation: m.rel.rel}, at})
	inside := m.rel.inside
	cmd := m.openRelation(typ, rel)
	m.rel.back = back
	if inside {
		m.enterPanel(0)
	}
	return cmd
}

// goBack is ⌫: the relation followed from, on the row that led away.
func (m *Model) goBack() tea.Cmd {
	n := len(m.rel.back)
	if n == 0 {
		return nil
	}
	to, back := m.rel.back[n-1], m.rel.back[:n-1]
	inside := m.rel.inside
	cmd := m.openRelation(to.Type, to.Relation)
	m.rel.back = back
	if inside {
		m.enterPanel(to.at)
	}
	return cmd
}

// tupleCanName is whether a tuple can be written on the open relation.
func (m Model) tupleCanName() bool {
	facts := m.graph.Facts(m.graphSel)
	i := factAt(facts, m.rel.rel)
	return i >= 0 && facts[i].Assigned
}

// checkRelation is c: Tuple Queries in Check with the open relation and its
// object type filled in, nothing asked yet, and esc back to the model.
func (m Model) checkRelation() (tea.Model, tea.Cmd) {
	typ, rel := m.graphSel, m.rel.rel
	nm, enter := m.gotoSection(secQuery)
	m = nm.(Model)
	m.checkedFrom, m.focus = secModel, shell.FocusPanel
	m.askPlainly("check")
	m.rebuildQueryForm()
	m.qform.SetValues([]string{"", rel, typ + ":"})
	m.qform.FocusIndex(m.firstField()) // the user, which is left to type
	edit := m.enterQueryEdit()
	return m, tea.Batch(enter, edit)
}

// writeOnRelation is w: the tuple form with the same two filled in.
func (m Model) writeOnRelation() (tea.Model, tea.Cmd) {
	return m.enterWriteTuple(openfga.TupleKey{Relation: m.rel.rel, Object: m.graphSel + ":"})
}

// factAt is where rel stands among the facts of its type, -1 when not there.
func factAt(facts []fga.Fact, rel string) int {
	return slices.IndexFunc(facts, func(f fga.Fact) bool { return f.Name == rel })
}

// openCard is ↵ or a click on a card: the panel on its first relation. A type
// without relations says so.
func (m *Model) openCard(typ string) tea.Cmd {
	// The card of the open relation: there is nothing to open, and nowhere the
	// way back should be forgotten.
	if m.relationOpen() && typ == m.graphSel {
		return nil
	}
	facts := m.graph.Facts(typ)
	if len(facts) == 0 {
		m.status = safeText(typ) + " has no relations."
		return m.toasts.PushKeyed(toast.Named, toast.Info, m.status)
	}
	return m.openRelation(typ, facts[0].Name)
}

// openRelation selects typ's card and explains rel beside the graph. The one
// already open stays as it is, with its way back.
func (m *Model) openRelation(typ, rel string) tea.Cmd {
	if m.rel.open && typ == m.graphSel && rel == m.rel.rel {
		return nil
	}
	m.graphSel, m.rel = typ, relationPanel{open: true, rel: rel}
	m.graphVP.SetWidth(m.graphWidth())
	m.graphVP.SetContent(m.renderGraph())
	m.keepWalkedInView()
	return m.showGraph()
}

// closeRelation gives the graph its width and its full cards back.
func (m *Model) closeRelation() tea.Cmd {
	m.rel = relationPanel{}
	m.graphVP.SetWidth(m.graphWidth())
	m.graphVP.SetContent(m.renderGraph())
	// The wider pane may have less to pan over.
	m.graphVP.SetXOffset(m.graphVP.XOffset())
	m.revealSelectedGraphCard()
	return m.showGraph()
}

// walkRelation moves to the relation delta rows down the card, stopping at its ends.
func (m *Model) walkRelation(delta int) tea.Cmd {
	facts := m.graph.Facts(m.graphSel)
	i := min(max(factAt(facts, m.rel.rel)+delta, 0), len(facts)-1)
	return m.openRelation(m.graphSel, facts[i].Name)
}

// walkType opens the first relation of the next card that has one.
func (m *Model) walkType(delta int) tea.Cmd {
	n := len(m.graphBounds)
	i := slices.IndexFunc(m.graphBounds, func(b fga.CardBounds) bool { return b.Type == m.graphSel })
	for range n {
		i = (i + delta + n) % n
		if typ := m.graphBounds[i].Type; m.hasRelations(typ) {
			return m.openRelation(typ, m.graph.Facts(typ)[0].Name)
		}
	}
	return nil
}

// keepRelation takes the panel over to a new model: it stays open where typ
// still has the relation.
func (m *Model) keepRelation(typ string) {
	if factAt(m.graph.Facts(typ), m.rel.rel) < 0 {
		m.dropRelation()
		return
	}
	m.graphSel = typ
	m.rel.back = slices.DeleteFunc(m.rel.back, func(r backStep) bool { return factAt(m.graph.Facts(r.Type), r.Relation) < 0 })
	if m.rel.inside {
		m.enterPanel(m.rel.at)
	}
}

// dropRelation closes the panel of a relation that is gone with its model.
func (m *Model) dropRelation() {
	m.rel = relationPanel{}
	if m.graphVP.Width() > 0 {
		m.graphVP.SetWidth(m.graphWidth())
	}
}

// graphWidth is the diagram's width: the main pane's, less the relation panel
// when that stands beside it. Over it, the graph keeps its width.
func (m *Model) graphWidth() int {
	if m.rel.open && !m.splitNarrow() {
		m.sh.SetPanel(&shell.Panel{})
		w, _ := m.sh.ListSize()
		return w
	}
	w, _ := m.sh.MainSize()
	return w
}

// keepWalkedInView scrolls so that the open relation's row shows on its card,
// and all of the card where it fits.
func (m *Model) keepWalkedInView() {
	b, ok := m.cardBounds(m.graphSel)
	if !ok || !m.rel.open {
		return
	}
	m.revealGraphColumns(b)
	row := b.RowY(factAt(m.graph.Facts(m.graphSel), m.rel.rel))
	top, rows := m.graphVP.YOffset(), m.graphVP.Height()
	switch {
	case b.H <= rows:
		top = max(b.Y+b.H-rows, min(top, b.Y))
	case row-b.Y < rows: // the row shows with the card's name
		top = b.Y
	default:
		top = max(row-rows+1, min(top, row))
	}
	m.snapGraphTo(top)
}
