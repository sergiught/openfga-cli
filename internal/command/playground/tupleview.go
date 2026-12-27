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
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

const (
	// objectTuplesPage is all that is ever read about an object: one request.
	objectTuplesPage = 50
	objectHeading    = "Also on"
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

// tupleSections are a tuple's drawing and what is known about it, apart so the
// panel's buttons can stand between them.
func (m Model) tupleSections(t openfga.Tuple) (drawing, out []string) {
	w := m.kvWidth()
	drawing = strings.Split(viz.Tuple(tupleRef(t.Key), w), "\n")

	if rows := fga.ConditionRows(t.Key.Condition); len(rows) > 0 {
		out = append(strings.Split(m.kvCard(rows), "\n"), "")
	}

	// What is known of the tuple stands above "Also on", which grows when its
	// rows arrive.
	var notes []string
	if !t.Timestamp.IsZero() {
		notes = append(notes, "Written "+localStamp(t.Timestamp))
	}
	typ, _, _ := strings.Cut(t.Key.Object, ":")
	follows, partly := m.graph.BuiltOn(typ, t.Key.Relation)
	notes = append(notes, m.relationNote(t.Key, "also means", follows, false, w)...)
	notes = append(notes, m.relationNote(t.Key, "is only part of", partly, false, w)...)
	notes = append(notes, m.relationNote(t.Key, "here takes away", m.graph.TakesAway(typ, t.Key.Relation), true, w)...)
	for _, n := range notes {
		out = append(out, viz.Fg(style.Faintc, n))
	}
	if len(notes) > 0 {
		out = append(out, "")
	}
	return drawing, append(out, m.otherTupleRows(t.Key, w)...)
}

// changeBody is the Changes detail: what happened and when, above the tuple.
func (m Model) changeBody(c openfga.TupleChange) string {
	w := m.kvWidth()
	mark, word, tint := changeOp(c.Operation)
	out := m.stampLines(viz.Bold(tint, mark+" "+word)+viz.Fg(style.Muted, "  "+ago(m.clock.Now(), c.Timestamp)), c.Timestamp, 0, w)
	out = append(out, "")
	out = append(out, strings.Split(viz.Tuple(tupleRef(c.TupleKey), w), "\n")...)
	if rows := fga.ConditionRows(c.TupleKey.Condition); len(rows) > 0 {
		out = append(out, "")
		out = append(out, strings.Split(m.kvCard(rows), "\n")...)
	}
	return clip(out, w, len(out))
}

func tupleRef(k openfga.TupleKey) viz.TupleRef {
	return viz.TupleRef{User: k.User, Relation: k.Relation, Object: k.Object}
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

// otherTupleRows lists the other tuples on key's object: who, and at the right
// edge which relation.
func (m Model) otherTupleRows(key openfga.TupleKey, w int) []string {
	faint := func(s string) string { return viz.Fg(style.Faintc, s) }
	object := style.CutMiddle(safeText(key.Object), max(w-lipgloss.Width(objectHeading)-1, 1))
	out := []string{ansi.Truncate(faint(objectHeading+" ")+viz.Fg(style.TupleObject, object), w, "…")}
	res := m.objects[key.Object]
	switch {
	case res == nil:
		return append(out, faint("reading…"))
	case res.failed:
		return append(out, faint(unreadable))
	}

	others := slices.DeleteFunc(slices.Clone(res.tuples), func(t openfga.Tuple) bool {
		return t.Key.User == key.User && t.Key.Relation == key.Relation && t.Key.Object == key.Object
	})
	if len(others) == 0 && !res.more {
		return append(out, faint("none"))
	}
	for _, t := range others {
		// Users give way before relations, down to half of the row.
		rel := style.CutMiddle(safeText(t.Key.Relation), w/2)
		user := style.CutMiddle(safeText(t.Key.User), max(w-lipgloss.Width(rel)-2, 1))
		gap := strings.Repeat(" ", max(w-lipgloss.Width(user)-lipgloss.Width(rel), 1))
		out = append(out, m.tupleLink(t.Key, viz.Fg(style.TupleUser, user)+gap+viz.Fg(style.TupleRelation, rel)))
	}
	if res.more {
		out = append(out, faint("and more"))
	}
	return out
}

// relationNote is a sentence on key's relation that ends in rels, over as many
// lines of w cells as it takes. A relation the user holds by a tuple of its own
// selects it: the names are broken into lines first, so that each piece can be
// pressed. With sentence the list reads "a, b and c."; without, "a, b, c".
func (m Model) relationNote(key openfga.TupleKey, says string, rels []string, sentence bool, w int) []string {
	if len(rels) == 0 {
		return nil
	}
	lines := strings.Split(style.WrapID(viz.Fg(style.TupleRelation, safeText(key.Relation))+viz.Fg(style.Faintc, " "+says), w), "\n")
	// add puts word on the last line, or starts one with it.
	add := func(word string) {
		if last := len(lines) - 1; lipgloss.Width(lines[last])+1+lipgloss.Width(word) <= w {
			lines[last] += " " + word
		} else {
			lines = append(lines, word)
		}
	}
	for i, r := range rels {
		if sentence && i > 0 && i == len(rels)-1 {
			add(viz.Fg(style.Faintc, "and"))
		}
		pieces := strings.Split(style.WrapID(safeText(r), w-1), "\n")
		for j, piece := range pieces {
			word := m.tupleLink(openfga.TupleKey{User: key.User, Relation: r, Object: key.Object}, viz.Fg(style.TupleRelation, piece))
			if j == len(pieces)-1 {
				switch {
				case sentence && i == len(rels)-1:
					word += viz.Fg(style.Faintc, ".")
				case i < len(rels)-1 && (!sentence || i < len(rels)-2):
					word += viz.Fg(style.Faintc, ",")
				}
			}
			if j == 0 {
				add(word)
			} else {
				lines = append(lines, word)
			}
		}
	}
	return lines
}

// relTrail joins relations with arrows, the i-th in at(i).
func relTrail(rels []string, at func(int) color.Color) string {
	parts := make([]string, len(rels))
	for i, r := range rels {
		parts[i] = viz.Fg(at(i), safeText(r))
	}
	return strings.Join(parts, style.Faint.Render(" "+icons.Arrow()+" "))
}

// tupleLink is text, which selects k when it is pressed and k is among the loaded
// tuples.
func (m Model) tupleLink(k openfga.TupleKey, text string) string {
	i, ok := m.tupleIndex[tupleRowKey(k)]
	if !ok {
		return text
	}
	return hit.Mark("do:tuple:"+itoa(i), text)
}

func tupleRowKey(k openfga.TupleKey) string { return k.User + " " + k.Relation + " " + k.Object }

type changeAgesDueMsg struct{ at time.Time }

// dated reports whether a store's row spells out an age.
func dated(s openfga.Store) bool { return !s.CreatedAt.IsZero() }

// ageHolds is how long after now ago(now, t) keeps its words.
func ageHolds(now, t time.Time) time.Duration {
	const day, month, year = 24 * time.Hour, 30 * 24 * time.Hour, 365 * 24 * time.Hour
	switch d := now.Sub(t); {
	case d < time.Minute:
		return time.Minute - d
	case d < time.Hour:
		return time.Minute - d%time.Minute
	case d < day:
		return time.Hour - d%time.Hour
	case d < month:
		return day - d%day
	case d < year:
		return min(month-d%month, year-d)
	default:
		return year - d%year
	}
}

// firstAgeChange is when the first of the ages drawn at drawn reads differently.
func firstAgeChange(drawn time.Time, stamps []time.Time) time.Time {
	holds := ageHolds(drawn, stamps[0])
	for _, t := range stamps[1:] {
		holds = min(holds, ageHolds(drawn, t))
	}
	return drawn.Add(holds)
}

// syncChangeAges rebuilds the rows that show ages, of Stores, Changes or
// Tuples, as soon as one of them reads differently, so they agree with the
// panel beside them, and keeps a timer for the next time while they are on
// screen.
func (m *Model) syncChangeAges() tea.Cmd {
	var drawn time.Time
	var stamps []time.Time
	var rebuild func()
	switch m.section {
	case secStores:
		drawn, rebuild = m.storesDrawn, m.refreshStoreRows
		for _, s := range m.stores {
			if dated(s) {
				stamps = append(stamps, s.CreatedAt)
			}
		}
	case secChanges:
		drawn, rebuild = m.changesDrawn, m.populateChanges
		for _, c := range m.changes {
			stamps = append(stamps, c.Timestamp)
		}
	case secTuples:
		// A write still in flight keeps the row it wants selected, and a "/"
		// filter would else go back to its first page.
		drawn, rebuild = m.tuplesDrawn, func() {
			want, at := m.pendingTupleSelect, m.tuplesList.Model.Index()
			m.pendingTupleSelect = ""
			m.populateTuples()
			m.pendingTupleSelect = want
			m.tuplesList.Model.Select(max(min(at, len(m.tuplesList.Model.VisibleItems())-1), 0))
		}
		for _, t := range m.tuples {
			if !t.Timestamp.IsZero() {
				stamps = append(stamps, t.Timestamp)
			}
		}
	}
	if len(stamps) == 0 {
		return nil
	}
	now := m.clock.Now()
	next := firstAgeChange(drawn, stamps)
	if !now.Before(next) {
		rebuild()
		next = firstAgeChange(now, stamps)
	}
	// Rows written together change within moments of each other: once a second
	// is often enough.
	wait := max(next.Sub(now), time.Second)
	at := now.Add(wait)
	if m.changeAgesTicking && !at.Before(m.changeAgesAt) {
		return nil
	}
	m.changeAgesTicking, m.changeAgesAt = true, at
	return tea.Tick(wait, func(time.Time) tea.Msg { return changeAgesDueMsg{at} })
}
