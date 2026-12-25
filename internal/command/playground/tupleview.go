package playground

import (
	"context"
	"image/color"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

const (
	// objectTuplesPage is all that is ever read about an object: one request.
	objectTuplesPage = 50
	objectHeading    = "Other tuples on"
)

// objectTuples is what the server holds on one object, as far as one request
// tells.
type objectTuples struct {
	tuples       []openfga.Tuple
	more, failed bool
}

type objectTuplesDueMsg struct {
	object string
	gen    int
}

type objectTuplesLoadedMsg struct {
	object string
	gen    int
	res    *objectTuples
	err    error // set only when the load was cancelled
}

func loadObjectTuplesCmd(ctx context.Context, cl *openfga.Client, storeID, object string, gen int) tea.Cmd {
	return func() tea.Msg {
		page, err := cl.Tuples.Read(ctx, &openfga.ReadRequest{
			TupleKey: &openfga.ReadRequestTupleKey{Object: object},
			PageSize: objectTuplesPage,
		}, openfga.WithStore(storeID))
		msg := objectTuplesLoadedMsg{object: object, gen: gen}
		switch {
		case ctx.Err() != nil:
			msg.err = ctx.Err()
		case err != nil:
			msg.res = &objectTuples{failed: true}
		default:
			msg.res = &objectTuples{tuples: page.Tuples, more: page.ContinuationToken != ""}
		}
		return msg
	}
}

// selectedObject is the object of the tuple whose detail is on screen, if any.
func (m Model) selectedObject() string {
	if m.section != secTuples || m.client == nil || m.storeID == "" || !m.panelShown() {
		return ""
	}
	it, ok := m.tuplesList.Selected()
	if !ok || it.Index < 0 || it.Index >= len(m.tuples) {
		return ""
	}
	return m.tuples[it.Index].Key.Object
}

// syncObjectTuples follows the selection, as syncOverview does for stores: a
// tuple on the same object keeps what is being read.
func (m *Model) syncObjectTuples() tea.Cmd {
	object := m.selectedObject()
	if object == m.objectFor {
		return nil
	}
	m.cancelObjectTuples()
	m.objectFor = object
	if object == "" || m.objects[object] != nil {
		return nil
	}
	gen := m.objectGen
	return tea.Tick(overviewPause, func(time.Time) tea.Msg { return objectTuplesDueMsg{object, gen} })
}

// cancelObjectTuples stops the running load and disowns any pause still
// counting.
func (m *Model) cancelObjectTuples() {
	if m.objectCancel != nil {
		m.objectCancel()
		m.objectCancel = nil
	}
	m.objectFor = ""
	m.objectGen++
}

// dropObjectTuples forgets what was read, so it is read again.
func (m *Model) dropObjectTuples() {
	m.objects = nil
	m.cancelObjectTuples()
}

func (m *Model) startObjectTuplesLoad(msg objectTuplesDueMsg) tea.Cmd {
	if msg.gen != m.objectGen || msg.object != m.selectedObject() {
		return nil // the selection moved on during the pause
	}
	ctx, cancel := context.WithCancel(m.reqCtx)
	m.objectCancel = cancel
	return loadObjectTuplesCmd(ctx, m.client, m.storeID, msg.object, msg.gen)
}

func (m *Model) receiveObjectTuples(msg objectTuplesLoadedMsg) {
	if msg.err != nil || msg.gen != m.objectGen {
		return
	}
	if m.objects == nil {
		m.objects = map[string]*objectTuples{}
	}
	m.objects[msg.object] = msg.res
}

// tupleBody is the Tuples detail: the tuple drawn, what follows from it, and
// the other tuples on its object.
func (m Model) tupleBody(t openfga.Tuple) string {
	w, h := m.detailSize()
	out := append(strings.Split(viz.Tuple(tupleRef(t.Key), w), "\n"), "")

	field := func(k string) string { return viz.Fg(style.Muted, k+strings.Repeat(" ", max(12-len(k), 1))) }
	typ, _, _ := strings.Cut(t.Key.Object, ":")
	if into := m.usedBy(typ, t.Key.Relation); len(into) > 0 {
		out = append(out, field("Used by")+viz.Fg(style.Accent, safeText(strings.Join(into, ", "))))
	}
	if !t.Timestamp.IsZero() {
		out = append(out, m.stampLines(field("Written")+viz.Fg(style.Fg, ago(m.clock.Now(), t.Timestamp)), t.Timestamp, 12, w)...)
	}
	if rows := fga.ConditionRows(t.Key.Condition); len(rows) > 0 {
		out = append(out, "")
		out = append(out, strings.Split(m.kvCard(rows), "\n")...)
	}
	out = append(out, m.otherTupleRows(t.Key, w, h-len(out))...)
	return clip(out, w, h)
}

// changeBody is the Changes detail: what happened and when, above the tuple.
func (m Model) changeBody(c openfga.TupleChange) string {
	w, h := m.detailSize()
	mark, word, tint := changeOp(c.Operation)
	out := m.stampLines(viz.Bold(tint, mark+" "+word)+viz.Fg(style.Muted, "  "+ago(m.clock.Now(), c.Timestamp)), c.Timestamp, 0, w)
	out = append(out, "")
	out = append(out, strings.Split(viz.Tuple(tupleRef(c.TupleKey), w), "\n")...)
	if rows := fga.ConditionRows(c.TupleKey.Condition); len(rows) > 0 {
		out = append(out, "")
		out = append(out, strings.Split(m.kvCard(rows), "\n")...)
	}
	return clip(out, w, h)
}

func tupleRef(k openfga.TupleKey) viz.TupleRef {
	return viz.TupleRef{User: k.User, Relation: k.Relation, Object: k.Object}
}

// detailSize is the room a section's detail has: the panel's width, and no end
// to its rows, since the panel scrolls.
func (m Model) detailSize() (w, h int) {
	return m.kvWidth(), 1 << 30
}

func clip(lines []string, w, h int) string {
	lines = lines[:max(min(len(lines), h), 0)]
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], w, "…")
	}
	return strings.Join(lines, "\n")
}

// stampLines follows head with the wall-clock time, on a line of its own when
// the two do not fit side by side.
func (m Model) stampLines(head string, t time.Time, indent, w int) []string {
	stamp := style.Faint.Render(localStamp(t))
	if lipgloss.Width(head)+2+lipgloss.Width(stamp) <= w {
		return []string{head + "  " + stamp}
	}
	return []string{head, strings.Repeat(" ", indent) + stamp}
}

// otherTupleRows lists the other tuples on key's object in room lines, in the
// order the drawing has them, or nothing when not even one row fits.
func (m Model) otherTupleRows(key openfga.TupleKey, w, room int) []string {
	out := []string{"", paneHeading(objectHeading)}
	object := viz.Bold(style.TupleObject, ansi.Truncate(safeText(key.Object), max(w, 1), "…"))
	if len(objectHeading)+1+lipgloss.Width(object) <= w {
		out[1] += " " + object
	} else {
		out = append(out, object)
	}
	out = append(out, "")
	room -= len(out)
	if room < 1 {
		return nil
	}
	res := m.objects[key.Object]
	switch {
	case res == nil:
		return append(out, style.Faint.Render("reading…"))
	case res.failed:
		return append(out, style.Faint.Render(unreadable))
	}

	others := slices.DeleteFunc(slices.Clone(res.tuples), func(t openfga.Tuple) bool {
		return t.Key.User == key.User && t.Key.Relation == key.Relation && t.Key.Object == key.Object
	})
	if len(others) > 0 {
		room-- // the names over the rows
	}
	shown, tail := len(others), ""
	if res.more || shown > room {
		shown = min(shown, max(room-1, 0))
		tail = "and more"
		if !res.more {
			tail = "and " + itoa(len(others)-shown) + " more"
		}
		if shown == 0 && len(others) > 0 {
			return nil
		}
	} else if shown == 0 {
		return append(out, style.Faint.Render("none"))
	}

	const userName, relName, gap = "User", "Relation", 3
	userW, relW := len(userName), len(relName)
	for _, t := range others[:shown] {
		userW = max(userW, lipgloss.Width(safeText(t.Key.User)))
		relW = max(relW, lipgloss.Width(safeText(t.Key.Relation)))
	}
	userW = min(userW, max(w-gap-relW, w/2-gap, 1)) // users give way before relations
	row := func(user, rel string, userColor, relColor color.Color) string {
		user = ansi.Truncate(user, userW, "…")
		return viz.Fg(userColor, user) + strings.Repeat(" ", userW-lipgloss.Width(user)+gap) + viz.Fg(relColor, rel)
	}
	if shown > 0 {
		out = append(out, row(userName, relName, style.Muted, style.Muted))
	}
	for _, t := range others[:shown] {
		out = append(out, row(safeText(t.Key.User), safeText(t.Key.Relation), style.TupleUser, style.TupleRelation))
	}
	if tail != "" {
		out = append(out, style.Faint.Render(tail))
	}
	return out
}

// usedBy lists the relations of typ that are computed from rel, nearest
// first.
func (m Model) usedBy(typ, rel string) []string {
	var rels []fga.Relation
	for _, t := range m.graph.Types {
		if t.Name == typ {
			rels = t.Relations
		}
	}
	seen, queue := map[string]bool{rel: true}, []string{rel}
	for i := 0; i < len(queue); i++ {
		for _, r := range rels {
			for _, e := range r.Edges {
				if e.Kind == "computed" && e.Label == queue[i] && !seen[r.Name] {
					seen[r.Name] = true
					queue = append(queue, r.Name)
				}
			}
		}
	}
	return queue[1:]
}

// relTrail joins relations with arrows, the i-th in at(i).
func relTrail(rels []string, at func(int) color.Color) string {
	parts := make([]string, len(rels))
	for i, r := range rels {
		parts[i] = viz.Fg(at(i), safeText(r))
	}
	return strings.Join(parts, style.Faint.Render(" "+icons.Arrow()+" "))
}

type changeAgesDueMsg struct{}

// dated reports whether a store's row spells out an age.
func dated(s openfga.Store) bool { return !s.CreatedAt.IsZero() }

// syncChangeAges rebuilds the Changes or Stores rows once their ages are a
// minute old, and keeps one timer running while they are on screen.
func (m *Model) syncChangeAges() tea.Cmd {
	drawn, rebuild := m.changesDrawn, m.populateChanges
	switch {
	case m.section == secStores && slices.ContainsFunc(m.stores, dated):
		drawn, rebuild = m.storesDrawn, m.refreshStoreRows
	case m.section != secChanges || len(m.changes) == 0:
		return nil
	}
	age := m.clock.Now().Sub(drawn)
	if age >= time.Minute {
		rebuild()
		age = 0
	}
	if m.changeAgesTicking {
		return nil
	}
	m.changeAgesTicking = true
	return tea.Tick(time.Minute-age, func(time.Time) tea.Msg { return changeAgesDueMsg{} })
}
