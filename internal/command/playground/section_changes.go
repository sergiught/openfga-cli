package playground

import (
	"image/color"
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
		detailTab,
		moveRows("↑↓", "move"),
		filterRows("filter"),
	}, compactToggle(hasStore), []action{
		{key: "r", label: "reload", name: "Reload", words: "refresh", help: [2]string{"r", "reload"}, when: func(m Model) bool { return hasStore(m) && idle(secChanges)(m) }},
	})
}

func changesBody(m Model, w, _ int) (body string) {
	switch {
	case m.loading && m.storeID != "" && len(m.changes) == 0:
		body = m.loadingLine("loading changes…", w)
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
)

// tupleColumns is a table of a tuple between a first column and a last one.
// Room runs out in this order: the first one's words (short), then the last
// column, which the list drops by its Drop, and only then the names.
func tupleColumns(users, relations, objects, width int, first, last uilist.Column) (cols []uilist.Column, short bool) {
	name := func(title string, w int, tint color.Color) uilist.Column {
		return uilist.Column{Title: title, Min: max(w, len(title)), Weight: 1, Tint: tint}
	}
	cols = []uilist.Column{
		first,
		name("User", users, style.TupleUser),
		name("Relation", relations, style.TupleRelation),
		name("Object", objects, style.TupleObject),
		last,
	}
	// Two cells between columns, and the row's own bar and scrollbar.
	need := tableRowPad + 2*(len(cols)-1)
	for _, c := range cols {
		need += c.Min
	}
	if need > width {
		cols[0].Title, cols[0].Min, short = "", 1, true
	}
	return cols, short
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
		uilist.Column{Title: "When", Min: len("just now"), Drop: 1})

	if short {
		cols[0].Min = lipgloss.Width("－") // wider than one cell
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
		return m.noStoreBody()
	}
	if body, ok := m.loadFailed(secChanges, "changes"); ok {
		return body
	}
	return m.emptyState(icons.I().Change, "No changes yet", "Changes appear as tuples are written")
}

func changesKeys(m Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := msg.String()
	if key == "v" {
		return handled(m.toggleCompact())
	}
	switch key {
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
