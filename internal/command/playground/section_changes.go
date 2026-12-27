package playground

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

func changesUI() sectionUI {
	return sectionUI{noun: "change", actions: changeActions, body: changesBody, panel: changesPanel, keys: changesKeys}
}

func changeActions() []action {
	return slices.Concat([]action{
		listRows("↑↓", "move"),
	}, detailRow(), []action{
		// The same names as in Tuples: "this" is the change on screen.
		{key: "c", label: "check", name: "Check this tuple", words: "query test", help: [2]string{"c", "check the selected change's tuple"}, on: onSelected, at: inPanel, main: true, panelKey: true, when: hasStore},
		{key: "y", label: "copy", quiet: true, name: "Copy the tuple", words: "clipboard yank", help: [2]string{"y", "copy the tuple"}, on: onSelected, at: inPanel},
		filterRows("filter"),
	}, compactToggle(hasStore), []action{
		{key: "r", label: "reload", quiet: true, name: "Reload", words: "refresh", help: [2]string{"r", "reload"}, when: func(m Model) bool { return hasStore(m) && idle(secChanges)(m) }},
	})
}

func changesBody(m Model, w, _ int) (body string) {
	switch {
	// A read that has failed says so, whatever else is still being loaded.
	case m.waiting(secChanges) && (m.loadErr[secChanges] == nil || m.sectionLoading(secChanges)) &&
		m.storeID != "" && len(m.changes) == 0:
		body = m.sectionLoadingLine("loading changes…", w)
	case len(m.changes) == 0:
		body = m.changeEmptyBody()
	default:
		body = m.changesList.View()
	}
	return body
}

func changesPanel(m Model, w, _ int) *shell.Panel {
	title, card := m.changePreview()
	return textPanel(title, card, w)
}

const (
	tableMinWidth = 58 // a narrower list has two-line rows
	tableRowPad   = 3  // the selection bar, its space and the scrollbar
	narrowRowPad  = 5  // as tableRowPad, and the margin a two-line row keeps
	tableGap      = 2  // the blank cells between two columns of a table
	rowEdges      = 2  // the row's bar and the scrollbar's blank
	listRowPad    = 2  // the padding the list keeps after a table's last column
)

// tupleColumns is a table of a tuple between a first column and a last one.
// Room runs out in this order: the first one's words (short), then the last
// column, which the list drops by its Drop, and only then the names.
func tupleColumns(users, relations, objects, width int, first, last uilist.Column) (cols []uilist.Column, short bool) {
	names := nameColumns([3]int{users, relations, objects})
	cols = append(append([]uilist.Column{first}, names...), last)
	// The gaps between columns, and the row's own bar and scrollbar.
	need := tableRowPad + tableGap*(len(cols)-1)
	for _, c := range cols {
		need += c.Min
	}
	if need > width {
		cols[0].Title, cols[0].Min, short = "", 1, true
	}
	return cols, short
}

// nameFloor is how narrow a long name gets before only the other one gives way.
const nameFloor = 12

// shareCut takes over cells from the two names, each by how much it has to
// spare, so that neither is cut while the other stays whole.
func shareCut(a, b *uilist.Column, over int) {
	spareA, spareB := max(a.Min-nameFloor, 0), max(b.Min-nameFloor, 0)
	if over = min(over, spareA+spareB); over <= 0 {
		return
	}
	fromA := over * spareA / (spareA + spareB)
	a.Min -= fromA
	b.Min -= over - fromA
}

// shapeList fills l as a table, or as two-line rows where it is too narrow for
// one, keeping the selected row.
func shapeList(l *uilist.List, cols []uilist.Column, width int, compact bool, items []uilist.Item) {
	at := l.Model.Index()
	l.SetCompact(compact)
	l.SetColumns(cols)
	l.SetTwoLine(width < tableMinWidth)
	l.SetItems(items)
	// SetItems keeps only the place within the page under a "/" filter.
	l.Model.Select(max(min(at, len(l.Model.VisibleItems())-1), 0))
}

// selectedChange is the tuple of the highlighted row of Changes, if there is one.
func (m Model) selectedChange() (openfga.TupleKey, bool) {
	if it, ok := m.changesList.Selected(); ok && it.Index < len(m.changes) {
		return m.changes[it.Index].TupleKey, true
	}
	return openfga.TupleKey{}, false
}

// changeAt is where the change under the cursor stands in changes, or -1.
func (m Model) changeAt(changes []openfga.TupleChange) int {
	it, ok := m.changesList.Selected()
	if !ok || it.Index >= len(m.changes) {
		return -1
	}
	was := m.changes[it.Index]
	return slices.IndexFunc(changes, func(c openfga.TupleChange) bool {
		return c.Operation == was.Operation && c.Timestamp.Equal(was.Timestamp) &&
			fga.FormatTuple(c.TupleKey) == fga.FormatTuple(was.TupleKey)
	})
}

// selectChange puts the cursor on the change at i, if a filter leaves it in view.
func (m *Model) selectChange(i int) {
	for row, v := range m.changesList.Model.VisibleItems() {
		if it, ok := v.(uilist.Item); ok && it.Index == i {
			m.changesList.Model.Select(row)
		}
	}
}

func (m *Model) populateChanges() {
	m.changesDrawn = m.clock.Now()
	now := m.changesDrawn
	lw := m.changesList.Model.Width()
	users, relations, objects := 0, 0, 0
	for _, c := range m.changes {
		users = max(users, lipgloss.Width(safeText(c.TupleKey.User)))
		relations = max(relations, lipgloss.Width(safeText(c.TupleKey.Relation)))
		objects = max(objects, lipgloss.Width(m.changeObject(c.TupleKey)))
	}
	cols, short := tupleColumns(users, relations, objects, lw,
		uilist.Column{Title: "Change", Min: lipgloss.Width("－ deleted")},
		uilist.Column{Title: "When", Min: len("just now"), Drop: 1, Tint: style.Faintc})

	if short {
		cols[0].Min = lipgloss.Width("－") // wider than one cell
	}
	// Where the age cannot stay, it goes here rather than in the list, which
	// else keeps no free cell after Object: beside the panel it would run into it.
	names := cols[0].Min + cols[1].Min + cols[2].Min + cols[3].Min + 3*tableGap
	if names+tableGap+cols[4].Min > lw-rowEdges {
		room := lw - rowEdges
		// Beside the panel the names give up the list's padding too: the list
		// keeps those extra cells only when the names fit with them.
		if m.panelShown() && !m.splitNarrow() {
			room -= listRowPad
		}
		cols = cols[:4]
		shareCut(&cols[1], &cols[3], names-room)
	}

	items := make([]uilist.Item, len(m.changes))
	for i, ch := range m.changes {
		mark, word, tint := changeOp(ch.Operation)
		user, relation, object := safeText(ch.TupleKey.User), safeText(ch.TupleKey.Relation), safeText(ch.TupleKey.Object)
		when := ago(now, ch.Timestamp)
		state := mark + " " + word
		cell := state
		if short {
			cell = mark
		}
		it := uilist.Item{
			TitleText: user, Filter: safeText(fga.FormatTuple(ch.TupleKey)), Index: i,
			Cells: []string{viz.Bold(tint, cell), user, relation, m.changeObject(ch.TupleKey), when},
		}
		// The row under the user: the age goes first when it is short, then the
		// state is down to its sign.
		rest := relation + " " + icons.Arrow() + " " + object
		age := "  " + when
		if m.compact {
			// One-line rows spell the time out.
			rest, age = it.Filter, localStamp(ch.Timestamp)+"  "
		}
		room := lw - narrowRowPad - 2 - lipgloss.Width(rest)
		if lipgloss.Width(state+age) > room {
			age = ""
			if lipgloss.Width(state) > room {
				state = mark
			}
		}
		it.DescText = viz.Bold(tint, state) + "  " + rest + style.Faint.Render(age)
		if m.compact {
			// Plain: the "/" match highlight would tear colour codes apart.
			it.TitleText, it.DescText = age+state+"  "+rest, ""
		}
		items[i] = it
	}
	shapeList(m.changesList, cols, lw, m.compact, items)
}

// changeObject is the object cell. A compact row is all there is of a tuple with
// the panel hidden, so it names the condition there.
func (m Model) changeObject(k openfga.TupleKey) string {
	object := safeText(k.Object)
	if m.compact && k.Condition != nil && k.Condition.Name != "" {
		object += " [" + safeText(k.Condition.Name) + "]"
	}
	return object
}

func (m Model) changeEmptyBody() string {
	if m.storeID == "" {
		return m.noStoreBody(secChanges, "changes")
	}
	if body, ok := m.loadFailed(secChanges, "changes"); ok {
		return body
	}
	if !m.changesLoaded {
		return m.sectionLoadingLine("loading changes…", m.changesList.Model.Width())
	}
	if m.knownNoModel() {
		return m.noModelBody(icons.I().Change, "No changes yet")
	}
	return m.emptyState(icons.I().Change, "No changes yet", "Changes appear as tuples are written")
}

func changesKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	if key == "v" {
		return handled(m.toggleCompact())
	}
	switch key {
	case "y":
		return handled(m.copySelected())
	case "c":
		if m.storeID == "" {
			cmd := m.sayNoStore()
			return handled(m, cmd)
		}
		if k, ok := m.selectedChange(); ok {
			return handled(m.checkTuple(k))
		}
		return handled(m, nil)
	case "r":
		if m.sectionLoading(secChanges) {
			return handled(m, nil)
		}
		if m.storeID != "" {
			m.beginLoad()
			m.changesGen++
			cmd := m.loadChanges()
			return handled(m, cmd)
		}
	}
	return m, nil, false
}
