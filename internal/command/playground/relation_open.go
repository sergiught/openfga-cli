package playground

// The panel that explains one relation is opened from its type's card, walked
// with the keys and closed again.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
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
	back   []fga.RelationRef //nolint:unused // nothing leads to another relation yet
}

// relationOpen is whether the panel is the Model section's to draw: it stays
// open behind the other sections, and the editor and the optimizer take its place
// for a while.
func (m Model) relationOpen() bool {
	return m.section == secModel && m.rel.open && diagram(m) && len(m.graph.Types) > 0
}

// relationSidePanel explains the open relation in w by h cells.
func relationSidePanel(m Model, w, h int) *shell.Panel {
	e, ok := m.graph.Explain(m.graphSel, m.rel.rel)
	if !ok {
		return nil
	}
	at := -1
	if m.rel.inside {
		at = m.rel.at
	}
	p := &shell.Panel{Title: safeText(e.Type) + "#" + safeText(e.Relation), Foot: m.panelButtons()}
	var lines []string
	for _, row := range relationRows(e, w, m.sh.PanelRows(p), at) {
		lines = append(lines, row.text)
	}
	p.Body = strings.Join(lines, "\n")
	return p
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
	m.setQueryMode(queryModeIndex("check"))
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

// openCard is ↵ or a click on a card: the panel on its first relation, or, on the
// selected card, on the one that the definition took the place of. A type
// without relations says so.
func (m *Model) openCard(typ string) tea.Cmd {
	facts := m.graph.Facts(typ)
	if len(facts) == 0 {
		m.status = safeText(typ) + " has no relations."
		return m.toasts.PushKeyed(toast.Named, toast.Info, m.status)
	}
	i := 0
	if typ == m.graphSel {
		i = max(0, factAt(facts, m.rel.rel))
	}
	return m.openRelation(typ, facts[i].Name)
}

// openRelation selects typ's card and explains rel beside the graph. The
// definition would be a second panel, so it closes.
func (m *Model) openRelation(typ, rel string) tea.Cmd {
	var save tea.Cmd
	if m.cli.Config.DefinitionShown() {
		m.cli.Config.Definition = "closed"
		if err := m.saveConfig(); err != nil {
			save = m.configSaveErrCmd(err)
		}
	}
	m.graphSel, m.rel = typ, relationPanel{open: true, rel: rel}
	m.graphVP.SetWidth(m.graphWidth())
	m.graphVP.SetContent(m.renderGraph())
	m.keepWalkedInView()
	return tea.Batch(save, m.showGraph())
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
