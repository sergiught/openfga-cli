package playground

import (
	"cmp"
	"context"
	"image/color"
	"math"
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
	// overviewPause is how long a store stays selected before it is read, so
	// scrolling through the list costs no requests.
	overviewPause = 200 * time.Millisecond
	overviewBars  = 450 * time.Millisecond

	// With the one model read these bound an overview to 17 requests.
	overviewTuplePages    = tuplesDisplayCap/tuplesPageSize + 1
	overviewChangesKeep   = 100
	overviewChangesBudget = 15

	overviewMaxRows = 10
	unreadable      = "could not be read"
)

type typeCount struct {
	name string
	n    int
}

// storeOverview is what the Stores screen shows about a store. A part that
// could not be read is flagged and the rest still shows.
type storeOverview struct {
	types, relations int
	modelErr         bool
	tuples           int  // at most tuplesDisplayCap
	capped           bool // more than tuplesDisplayCap exist
	tuplesErr        bool
	byType           []typeCount // of tuples, or of changes when capped; most first, then by name
	feed             changeFeed
	changesErr       bool
}

type overviewDueMsg struct {
	storeID string
	seq     int
}

type overviewLoadedMsg struct {
	storeID string
	ov      *storeOverview
	err     error           // set only when the load was cancelled
	ctx     context.Context // the load's, to drop a result cancelled after it was sent
}

// loadOverviewCmd reads a store's latest model, its first tuples and its latest
// changes, one request at a time.
func loadOverviewCmd(ctx context.Context, cl *openfga.Client, storeID string, now time.Time) tea.Cmd {
	return func() tea.Msg {
		ov := &storeOverview{}
		counts := map[string]int{}

		// Listing one model, unlike ReadLatest, tells no model from a failure.
		var graph fga.Graph
		models, err := cl.AuthorizationModels.List(ctx, &openfga.ListModelsOptions{PageSize: 1}, openfga.WithStore(storeID))
		switch {
		case err != nil:
			ov.modelErr = true
		case len(models.AuthorizationModels) > 0:
			graph = fga.ParseModel(&models.AuthorizationModels[0])
		}
		ov.types = len(graph.Types)
		for _, t := range graph.Types {
			ov.relations += len(t.Relations)
		}

		if ctx.Err() == nil {
			readOverviewTuples(ctx, cl, storeID, ov, counts)
		}
		if ctx.Err() == nil {
			ov.feed, err = readLatestChanges(ctx, storeChangesReader(cl, storeID), now, overviewChangesKeep, overviewChangesBudget)
			ov.changesErr = err != nil
		}
		if err := ctx.Err(); err != nil {
			return overviewLoadedMsg{storeID: storeID, err: err}
		}

		switch {
		case ov.tuplesErr:
			clear(counts)
		case ov.capped:
			// A share of the first tuples would mislead; count what changed.
			clear(counts)
			if ov.feed.kind != feedOldest {
				for _, ch := range ov.feed.changes {
					counts[objectType(ch.TupleKey.Object)]++
				}
			}
		default:
			// A type that could hold tuples and holds none is worth seeing.
			for _, t := range graph.Types {
				if len(t.Relations) > 0 {
					counts[t.Name] += 0
				}
			}
		}
		ov.byType = byCount(counts)
		return overviewLoadedMsg{storeID: storeID, ov: ov, ctx: ctx}
	}
}

// readOverviewTuples counts up to tuplesDisplayCap tuples. It pages by hand so
// that a server sending short pages cannot raise the number of requests.
func readOverviewTuples(ctx context.Context, cl *openfga.Client, storeID string, ov *storeOverview, counts map[string]int) {
	req := &openfga.ReadRequest{PageSize: tuplesPageSize}
	for range overviewTuplePages {
		page, err := cl.Tuples.Read(ctx, req, openfga.WithStore(storeID))
		if err != nil {
			ov.tuplesErr = true
			return
		}
		for _, t := range page.Tuples {
			if ov.tuples == tuplesDisplayCap {
				ov.capped = true
				return
			}
			ov.tuples++
			counts[objectType(t.Key.Object)]++
		}
		if page.ContinuationToken == "" {
			return
		}
		req.ContinuationToken = page.ContinuationToken
	}
	ov.capped = true // more pages than we are willing to read
}

func objectType(object string) string {
	typ, _, _ := strings.Cut(object, ":")
	return typ
}

// selectedForOverview is the store whose overview is on screen, if any.
func (m Model) selectedForOverview() string {
	if m.section != secStores || m.client == nil || !m.panelShown() {
		return ""
	}
	it, ok := m.storesList.Selected()
	if !ok || it.Index < 0 || it.Index >= len(m.stores) {
		return ""
	}
	return m.stores[it.Index].ID
}

// syncOverview follows the selection: it cancels the load of a store left
// behind and starts the pause before reading the one now shown.
func (m *Model) syncOverview() tea.Cmd {
	id := m.selectedForOverview()
	if id == m.overviewFor {
		return nil
	}
	m.cancelOverview()
	m.overviewFor = id
	switch {
	case id == "":
		return nil
	case m.overviews[id] != nil:
		return m.clock.Play("bars", overviewBars)
	}
	seq := m.overviewSeq
	return tea.Tick(overviewPause, func(time.Time) tea.Msg { return overviewDueMsg{id, seq} })
}

// cancelOverview stops the running load and disowns any pause still counting.
func (m *Model) cancelOverview() {
	if m.overviewCancel != nil {
		m.overviewCancel()
		m.overviewCancel = nil
	}
	m.overviewFor = ""
	m.overviewSeq++
}

// dropOverview forgets what was read about a store, so it is read again.
func (m *Model) dropOverview(storeID string) {
	delete(m.overviews, storeID)
	if m.overviewFor == storeID {
		m.cancelOverview()
	}
}

func (m *Model) dropOverviews() {
	m.overviews = nil
	m.cancelOverview()
}

func (m *Model) startOverviewLoad(msg overviewDueMsg) tea.Cmd {
	if msg.seq != m.overviewSeq || msg.storeID != m.selectedForOverview() {
		return nil // the selection moved on during the pause
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.overviewCancel = cancel
	return loadOverviewCmd(ctx, m.client, msg.storeID, m.clock.Now())
}

func (m *Model) receiveOverview(msg overviewLoadedMsg) tea.Cmd {
	if msg.err != nil || (msg.ctx != nil && msg.ctx.Err() != nil) {
		return nil
	}
	if m.overviews == nil {
		m.overviews = map[string]*storeOverview{}
	}
	m.overviews[msg.storeID] = msg.ov
	if msg.storeID != m.overviewFor {
		return nil
	}
	return m.clock.Play("bars", overviewBars)
}

// storeOverviewBody lays the selected store's overview out in the detail card,
// cut to the card's width.
func (m Model) storeOverviewBody(s openfga.Store) string {
	w := m.kvWidth()

	var out []string
	if s.ID == m.storeID {
		out = append(out, inUseLine())
	}
	out = append(out, style.Faint.Render(safeText(s.ID)))
	if !s.CreatedAt.IsZero() {
		created := style.Faint.Render("created " + ago(m.clock.Now(), s.CreatedAt))
		if at := len(out) - 1; lipgloss.Width(out[at])+lipgloss.Width(created) < w {
			out[at] = viz.Spread(out[at], created, w)
		} else {
			out = append(out, created)
		}
	}
	if s.ID == m.storeID && m.knownNoModel() {
		out = append(out, "")
		out = append(out, strings.Split(style.Faint.Render(ansi.Wordwrap(noModelAdvice, w, "")), "\n")...)
	}
	out = append(out, "")

	if ov := m.overviews[s.ID]; ov == nil {
		out = append(out, style.Faint.Render("reading store…"))
	} else {
		if s.ID == m.storeID {
			ov = m.countedAsListed(ov)
		}
		grown := m.clock.Progress("bars")
		out = append(out, overviewTiles(ov, grown, w)...)
		if ov.capped {
			read := "only the first " + itoa(ov.tuples) + " tuples were read"
			out = append(out, strings.Split(style.Faint.Render(ansi.Wordwrap(read, w, "")), "\n")...)
			out = append(out, "")
		}
		out = append(out, overviewBarRows(ov, grown, w)...)
		out = append(out, m.overviewChangeRows(ov, w)...)
	}

	for i := range out {
		out[i] = ansi.Truncate(out[i], w, "…")
	}
	return strings.Join(out, "\n")
}

// countedAsListed is the open store's overview counting the tuples the list
// holds, so that the card and the sidebar beside it give one number.
func (m Model) countedAsListed(ov *storeOverview) *storeOverview {
	if !m.tuplesLoaded || m.tupleFilters.applied.Active() || m.tuplesCapped && ov.capped {
		return ov
	}
	out := *ov
	out.tuples, out.capped, out.tuplesErr, out.byType = len(m.tuples), m.tuplesCapped, false, nil
	if out.capped {
		return &out // a share of the first tuples would mislead
	}
	counts := map[string]int{}
	for _, t := range ov.byType {
		counts[t.name] = 0
	}
	for _, t := range m.tuples {
		counts[objectType(t.Key.Object)]++
	}
	out.byType = byCount(counts)
	return &out
}

// byCount orders counts by type: most first, then by name.
func byCount(counts map[string]int) []typeCount {
	var out []typeCount
	for name, n := range counts {
		out = append(out, typeCount{name, n})
	}
	slices.SortFunc(out, func(a, b typeCount) int {
		return cmp.Or(cmp.Compare(b.n, a.n), cmp.Compare(a.name, b.name))
	})
	return out
}

// overviewTiles are the three big numbers, or one line each when the card is
// too narrow for them.
func overviewTiles(ov *storeOverview, grown float64, w int) []string {
	grow := func(n int) string { return itoa(int(math.Round(grown * float64(n)))) }
	plus := ""
	if ov.capped {
		plus = "+"
	}
	tiles := []struct {
		now, final, label string
		failed            bool
	}{
		{grow(ov.types), itoa(ov.types), "types", ov.modelErr},
		{grow(ov.relations), itoa(ov.relations), "relations", ov.modelErr},
		{grow(ov.tuples) + plus, itoa(ov.tuples) + plus, "tuples", ov.tuplesErr},
	}

	// Judged on the final numbers, so the layout holds still while they grow.
	// Equal thirds where each number fits one, else each as wide as it needs.
	widths, used, thirds := make([]int, len(tiles)), 0, true
	for i, t := range tiles {
		widths[i] = len(t.label)
		if !t.failed {
			widths[i] = max(widths[i], lipgloss.Width(viz.BigNumber(t.final, style.Fg)[0]))
		}
		used += widths[i]
		thirds = thirds && widths[i] < w/3
	}
	spare := w - used
	big := spare >= len(tiles)-1
	for i := range widths {
		switch {
		case thirds:
			widths[i] = w / 3
		case big:
			widths[i] += spare / (len(tiles) - 1)
		}
	}

	rows := make([]string, 4)
	if !big {
		rows = rows[:0]
		for _, t := range tiles {
			value := viz.Bold(style.Fg, t.now)
			if t.failed {
				value = style.Faint.Render(unreadable)
			}
			rows = append(rows, viz.Fg(style.Muted, t.label)+" "+value)
		}
		return append(rows, "")
	}
	for i, t := range tiles {
		var cell []string
		if t.failed {
			faint := strings.Split(ansi.Wrap(unreadable, max(widths[i]-1, 1), ""), "\n")
			for j := range 3 {
				line := ""
				if j < len(faint) {
					line = style.Faint.Render(faint[j])
				}
				cell = append(cell, line)
			}
		} else {
			cell = viz.BigNumber(t.now, viz.GradAt(float64(i)/2))
		}
		cell = append(cell, viz.Fg(style.Muted, t.label))
		for j := range rows {
			rows[j] += cell[j]
			if i < len(tiles)-1 {
				rows[j] += strings.Repeat(" ", max(widths[i]-lipgloss.Width(cell[j]), 0))
			}
		}
	}
	return append(rows, "")
}

// overviewBarRows are the bars by object type, under a heading that says what
// they count.
func overviewBarRows(ov *storeOverview, grown float64, w int) []string {
	heading := "Tuples by object type"
	if ov.capped {
		heading = "Latest changes by object type"
		if ov.feed.kind == feedRecent {
			heading = "Recent changes by object type"
		}
	}
	out := []string{paneHeading(heading), ""}
	switch {
	case ov.tuplesErr, ov.capped && ov.changesErr: // capped bars count changes
		return append(out, style.Faint.Render(unreadable), "")
	case len(ov.byType) == 0:
		return nil
	}

	// The largest only: a big model would push what follows out of sight.
	largest := ov.byType[:min(len(ov.byType), overviewMaxRows)]
	nameW, top := 0, 1
	for _, t := range largest {
		nameW, top = max(nameW, lipgloss.Width(safeText(t.name))), max(top, t.n)
	}
	nameW = min(nameW, w/2)
	barW := max(w-nameW-len(itoa(top))-3, 1)
	for _, t := range largest {
		name := ansi.Truncate(safeText(t.name), nameW, "…")
		name += strings.Repeat(" ", max(nameW-lipgloss.Width(name), 0))
		bar := viz.Bar(grown*float64(t.n)/float64(top), barW)
		if t.n == 0 {
			bar = viz.Fg(style.Subtle, "▏")
		}
		out = append(out, viz.Fg(style.Fg, name)+"  "+bar+" "+viz.Fg(style.Muted, itoa(t.n)))
	}
	if more := len(ov.byType) - len(largest); more > 0 {
		out = append(out, style.Faint.Render("and "+itoa(more)+" more"))
	}
	return append(out, "")
}

// overviewChangeRows are the newest changes.
func (m Model) overviewChangeRows(ov *storeOverview, w int) []string {
	heading := "Recent changes"
	if ov.feed.kind == feedOldest {
		heading = "First changes"
	}
	out := []string{paneHeading(heading), ""}
	switch {
	case ov.changesErr:
		return append(out, style.Faint.Render(unreadable))
	case len(ov.feed.changes) == 0:
		return append(out, style.Faint.Render("none yet"))
	}
	now := m.clock.Now()
	shown := ov.feed.changes[:min(len(ov.feed.changes), overviewMaxRows)]
	// One form for all of them: where one does not fit on a line, each takes two.
	split := slices.ContainsFunc(shown, func(ch openfga.TupleChange) bool {
		return len(changeLines(ch, ago(now, ch.Timestamp), w, false)) > 1
	})
	for _, ch := range shown {
		out = append(out, changeLines(ch, ago(now, ch.Timestamp), w, split)...)
	}
	return out
}

// changeLines draws one change on one line where it fits whole, unless split is
// set, else the user over the relation and object, so that no name is cut.
func changeLines(ch openfga.TupleChange, when string, w int, split bool) []string {
	mark, _, c := changeOp(ch.Operation)
	head := viz.Bold(c, mark) + " " + viz.Fg(style.TupleUser, safeText(ch.TupleKey.User))
	rest := viz.Fg(style.TupleRelation, safeText(ch.TupleKey.Relation)) + " " +
		viz.Fg(style.TupleObject, safeText(ch.TupleKey.Object))
	age := style.Faint.Render(when)
	fits := func(line string) bool { return lipgloss.Width(line)+1+lipgloss.Width(age) <= w }

	if one := head + " " + rest; !split && fits(one) {
		return []string{viz.Spread(one, age, w)}
	}
	var out []string
	if fits(head) {
		out, age = []string{viz.Spread(head, age, w)}, ""
	} else {
		out = strings.Split(style.WrapID(head, w), "\n")
	}
	indent := strings.Repeat(" ", lipgloss.Width(mark)+1)
	for _, l := range strings.Split(style.WrapID(rest, max(w-len(indent), 1)), "\n") {
		out = append(out, indent+l)
	}
	// An age that found no room beside the user takes it beside the rest, or
	// else a line of its own.
	switch {
	case age == "":
	case fits(out[len(out)-1]):
		out[len(out)-1] = viz.Spread(out[len(out)-1], age, w)
	default:
		out = append(out, viz.Spread("", age, w))
	}
	return out
}

// ago is how long before now t was, in the largest whole unit.
func ago(now, t time.Time) string {
	const day = 24 * time.Hour
	switch d := now.Sub(t); {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return itoa(int(d/time.Minute)) + "m ago"
	case d < day:
		return itoa(int(d/time.Hour)) + "h ago"
	case d < 30*day:
		return itoa(int(d/day)) + "d ago"
	case d < 365*day:
		return itoa(min(int(d/(30*day)), 11)) + "mo ago"
	default:
		return itoa(int(d/(365*day))) + "y ago"
	}
}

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
	case d < 11*month:
		return month - d%month
	case d < year:
		// "11mo ago" stands until the year is out.
		return year - d
	default:
		return year - d%year
	}
}

// changeOp is how a change's operation is marked, worded and coloured.
func changeOp(op string) (mark, word string, c color.Color) {
	mark, word, c = "＋", "written", style.Green
	if op == "TUPLE_OPERATION_DELETE" {
		mark, word, c = "－", "deleted", style.Red
	}
	if icons.Current() == icons.ModeOff {
		mark = "+"
		if word == "deleted" {
			mark = "-"
		}
	}
	return mark, word, c
}
