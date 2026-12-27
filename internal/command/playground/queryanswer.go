package playground

import (
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// resDenied reports whether the open tree is of a denied check.
func (m Model) resDenied() bool {
	return m.resTree != nil && !m.resTree.Granted && !m.resTree.NotDenied
}

// noneLine says the answer above the tree of a denied check, whose boxes alone
// do not. It is "" where not every branch was checked, which settles nothing.
func (m Model) noneLine(w int) string {
	if !m.resDenied() || m.resCut {
		return ""
	}
	user, relation := m.result.vals[0], m.result.vals[1]
	say := func(s string) string { return viz.Fg(style.Muted, s) }
	who := viz.Fg(style.TupleUser, safeText(user))
	line := who + say(" is in none of these.")
	switch n := m.resTree; {
	case n.Op == fga.ResExclusion && len(n.Children) == 2 && n.Children[1].Granted &&
		(n.Children[0].Granted || m.denial(m.result).takenAway):
		// The first side does give it, and the second takes it away.
		article, _, _ := strings.Cut(asRelation(relation), relation)
		line = who + say(" would be "+article) + viz.Fg(style.TupleRelation, safeText(relation)) +
			say(", but "+takerName(n.Children[1])+" takes that away.")
	case n.Op == fga.ResExclusion && len(n.Children) == 2 && n.Children[1].Granted && mayGive(n.Children[0], user):
		// The first side lists the user, but a condition may stand in the way.
		taker := takerName(n.Children[1])
		if taker == theRule {
			taker = upperFirst(taker)
		}
		line = say(taker+" keeps ") + viz.Fg(style.TupleRelation, safeText(relation)) + say(" from ") + who + say(".")
	case inSomeBranch(n, user) || listsGroup(n):
		line = say("None of these branches gives ") + who + " " +
			viz.Fg(style.TupleRelation, safeText(relation)) + say(".")
	}
	return ansi.Truncate(line, max(w, 0), "…")
}

// theRule stands for a side of a rule that has no short name.
const theRule = "the rule"

// takerName is the name of the side a "but not" takes away with, as the model
// writes it, or theRule where it has no short one.
func takerName(n *fga.ResNode) string {
	if _, rel, ok := strings.Cut(n.Computed, "#"); ok {
		return safeText(rel)
	}
	if _, tupleset, ok := strings.Cut(n.TTUFrom, "#"); ok && len(n.TTUTo) > 0 {
		_, rel, _ := strings.Cut(n.TTUTo[0], "#")
		return safeText(rel + " from " + tupleset)
	}
	return theRule
}

// inSomeBranch reports whether some part of the tree holds user or lists them,
// which a failing condition or the other side of an "and" can leave them in.
func inSomeBranch(n *fga.ResNode, user string) bool {
	return n.Granted ||
		slices.ContainsFunc(n.Users, func(entry string) bool { return fga.Names(entry, user) }) ||
		slices.ContainsFunc(n.Children, func(c *fga.ResNode) bool { return inSomeBranch(c, user) })
}

// listsGroup reports whether some part of the tree lists a group, whose members
// it does not name.
func listsGroup(n *fga.ResNode) bool {
	return slices.ContainsFunc(n.Users, func(entry string) bool { return strings.Contains(entry, "#") }) ||
		slices.ContainsFunc(n.Children, listsGroup)
}

// mayGive reports whether n gives user the relation, or would if the condition
// of a tuple that names them held.
func mayGive(n *fga.ResNode, user string) bool {
	if n.Granted {
		return true
	}
	may := func(c *fga.ResNode) bool { return mayGive(c, user) }
	switch n.Op {
	case fga.ResUnion:
		return slices.ContainsFunc(n.Children, may)
	case fga.ResIntersection:
		return !slices.ContainsFunc(n.Children, func(c *fga.ResNode) bool { return !may(c) })
	case fga.ResExclusion:
		return len(n.Children) == 2 && may(n.Children[0]) && !n.Children[1].Granted
	}
	// The server judged the relations this one refers to, conditions and all.
	return slices.ContainsFunc(n.Users, func(entry string) bool { return fga.Names(entry, user) })
}

// resHeader builds the resolution-view header line: the checked tuple, the two
// views as tabs and, at the right edge, the way out.
func (m Model) resHeader() string {
	const gap = "   "
	// A denied check has no granting path to offer, so there is nothing to
	// switch between.
	views := ""
	if !m.resDenied() {
		views = gap + hit.Mark("do:path:full", widget.Tab(resToggleFull, !m.resPathOnly)) +
			hit.Mark("do:path:acl", widget.Tab(resTogglePath, m.resPathOnly))
	}
	cross := "×"
	if icons.Current() == icons.ModeOff {
		cross = "x"
	}
	shut := hit.Mark("key:w", style.Faint.Render(" "+cross+" "))
	// The tabs and × are always shown whole, so they can be clicked at any
	// width: the tuple gives way to them and to the note, and then the note to it.
	w, _ := m.sh.MainSize()
	room := max(0, w-lipgloss.Width(views+shut))
	checked, note := tupleParts(m.result.vals[0], m.result.vals[1], m.result.vals[2]), ""
	if m.resCut {
		note = style.Faint.Render(" · partly checked")
	}
	checked = ansi.Truncate(checked, max(1, room-lipgloss.Width(note)), "…")
	left := ansi.Truncate(checked+note, room, "…") + views
	return left + strings.Repeat(" ", max(0, w-lipgloss.Width(left+shut))) + shut
}

// listAnswer is a list result: its chip and time, and what was found or a
// sentence saying nothing was. rows above 0 is how
// many lines there are for it: a longer list ends saying how many it left out,
// and, where copies, that y copies those too. Under the list stand the
// relations that could not be checked, and why. Short names
// stand side by side and a list cut short scrolls from msg.top.
func listAnswer(msg queryResultMsg, w, rows int, copies bool) string {
	meta := style.Faint.Render(itoa(int(msg.ms)) + "ms")
	chip := listChip(msg)
	head := []string{chip + "  " + meta, ""}
	if none := emptyAnswer(msg); none != "" {
		return strings.Join(append(head, lipgloss.Wrap(none, max(w, 1), "")), "\n")
	}
	var tail []string
	if rows != 1 { // one row is the chip's
		// Long reasons give way to the first relations that hold.
		room := rows - 1
		if keep := min(len(msg.lines), 2); keep > 0 {
			room = rows - len(head) - keep
		}
		if rows > 0 {
			room = max(room, 1)
		}
		tail = uncheckedRows(msg, w, room)
	}
	// Where the rows are short the line under the chip goes before the list does.
	if len(tail) > 0 && rows > 0 && rows-1-len(tail) < 2 {
		head = head[:1]
	}
	// Under the chip, so that the count of the rest stays the last row.
	if more := limitRows(msg, w); rows <= 0 || rows-len(head)-len(tail) > len(more) {
		head = slices.Insert(head, 1, more...)
	}
	found, _ := nameRows(msg, w)
	room := rows - len(head) - len(tail)
	var shown []string
	switch {
	case rows > 0 && len(tail) > 0 && room < 1: // the chip has the count
	case rows > 0 && len(found) > room:
		view := max(room-1, 0)
		top := min(max(msg.top, 0), len(found)-view)
		seen := map[int]int{}
		for _, r := range found[top : top+view] {
			shown = append(shown, r.draw())
			seen[r.first] = r.n
		}
		left := len(msg.lines)
		for _, n := range seen {
			left -= n
		}
		if view > 0 {
			// Padded, so that the area is as wide as what it was laid out in.
			for i := range shown {
				shown[i] = padRight(shown[i], w)
			}
			shown = []string{hit.Area("scroll:answer", strings.Join(shown, "\n"))}
		}
		// While a name is chosen y copies that one.
		shown = append(shown, moreNote(left, w, view > 0, copies && msg.pick == 0))
	default:
		for _, r := range found {
			shown = append(shown, r.draw())
		}
	}
	return strings.Join(append(append(head, shown...), tail...), "\n")
}

// listLimit is where an OpenFGA server stops a list unless told otherwise.
const listLimit = 1000

// limitRows says that a list as long as the server's limit may have been cut
// there. A longer one shows the server's limit is not the default. list-relations asks about the model's relations, so it has no limit.
func limitRows(msg queryResultMsg, w int) []string {
	if msg.mode != "list-objects" && msg.mode != "list-users" || len(msg.lines) != listLimit {
		return nil
	}
	rows := strings.Split(lipgloss.Wrap("There may be more: a server stops a list at its limit (1,000 by default)", max(w, 1), ""), "\n")
	for i := range rows {
		rows[i] = style.Warn.Render(rows[i])
	}
	return rows
}

// answerRow is one line of a list answer: which of the found it starts with and
// how many it holds.
// A row is styled only when it is in view: a list can hold thousands.
type answerRow struct {
	draw     func() string
	first, n int
}

// answerGap parts the columns of a list answer.
const answerGap = 3

// nameRows are the rows a list takes in w cells, and how many names stand side
// by side in them.
func nameRows(msg queryResultMsg, w int) (rows []answerRow, cols int) {
	part := style.TupleObject
	switch msg.mode {
	case "list-users":
		part = style.TupleUser
	case "list-relations":
		part = style.TupleRelation
	}
	if rows, cols = answerColumns(msg, part, w); cols > 1 {
		return rows, cols
	}
	rows = nil
	for i, l := range msg.lines {
		typ, public := strings.CutSuffix(l, ":*")
		if !public {
			draw := func() string { return foundItem(i, answerName(msg, i, part), w, msg) }
			rows = append(rows, answerRow{draw: draw, first: i, n: 1})
			continue
		}
		note := style.Faint.Render("any " + safeText(typ) + ", unless the model excludes them")
		for _, r := range strings.Split(lipgloss.Wrap(answerName(msg, i, part)+"  "+note, max(w, 1), ""), "\n") {
			draw := func() string { return foundItem(i, r, w, msg) }
			rows = append(rows, answerRow{draw: draw, first: i, n: 1})
		}
	}
	return rows, 1
}

// answerName is the i-th of the found. The chosen one has the mark of a table's
// row where the others have their bullet.
func answerName(msg queryResultMsg, i int, part color.Color) string {
	mark := style.Bullet()
	if msg.pick == i+1 {
		bar := list.SelectedStyle(!msg.away).GetBorderLeftForeground()
		mark = lipgloss.NewStyle().Foreground(bar).Render(icons.Bar())
	}
	return mark + " " + viz.Fg(part, safeText(msg.lines[i]))
}

// foundItem makes s, drawn for the i-th of the found, pressable, and fills w
// cells of it as a table's row when it is the chosen one.
func foundItem(i int, s string, w int, msg queryResultMsg) string {
	if msg.pick == i+1 {
		s = style.ReadableRows(s, w, style.SelectionTint(!msg.away))
	}
	return hit.Mark("do:found:"+itoa(i), s)
}

// answerColumns lays the found side by side, in reading order. cols is 1 when a
// name is too long for that or says more than a name.
func answerColumns(msg queryResultMsg, part color.Color, w int) (rows []answerRow, cols int) {
	lines := msg.lines
	cell, mark := 0, lipgloss.Width(style.Bullet()+" ")
	for _, l := range lines {
		if strings.HasSuffix(l, ":*") {
			return nil, 1
		}
		cell = max(cell, mark+lipgloss.Width(safeText(l)))
	}
	cols = (w + answerGap) / (cell + answerGap)
	if cols < 2 {
		return nil, 1
	}
	for first := 0; first < len(lines); first += cols {
		n := min(cols, len(lines)-first)
		draw := func() string {
			var b strings.Builder
			for i := first; i < first+n; i++ {
				item := foundItem(i, answerName(msg, i, part), cell, msg)
				if i < first+n-1 {
					item = padRight(item, cell+answerGap)
				}
				b.WriteString(item)
			}
			return b.String()
		}
		rows = append(rows, answerRow{draw: draw, first: first, n: n})
	}
	return rows, cols
}

// moreNote says how much of a list is out of view and, as far as w holds it, how
// to get at it.
func moreNote(n, w int, scrolls, copies bool) string {
	more := icons.ASCII("⋯ ") + itoa(n) + " more"
	if copies {
		if all := more + " · y copies all"; lipgloss.Width(all) <= w {
			more = all
		}
	}
	if scrolls {
		if all := more + " · pgup/pgdn to see"; lipgloss.Width(all) <= w {
			more = all
		}
	}
	return style.Faint.Render(more)
}

// listChip is answerChip, except that nothing found while some could not be
// checked is not a no.
func listChip(msg queryResultMsg) string {
	if len(msg.lines) == 0 && len(msg.unchecked) > 0 {
		return style.Chip(" ? UNSURE ", style.OnAccent, style.Amber)
	}
	return answerChip(msg)
}

// uncheckedRows are the lines under a list that name what could not be checked
// and say why, at most rows of them when rows is above 0. The reason stays when
// there is not room for both.
func uncheckedRows(msg queryResultMsg, w, rows int) []string {
	if len(msg.unchecked) == 0 {
		return nil
	}
	names := make([]string, len(msg.unchecked))
	for i, n := range msg.unchecked {
		names[i] = viz.Fg(style.TupleRelation, safeText(n))
	}
	wrap := func(s string) []string { return strings.Split(lipgloss.Wrap(s, max(w, 1), ""), "\n") }
	named := wrap("Not checked: " + strings.Join(names, ", "))
	why := wrap(msg.note)
	for i := range why {
		why[i] = style.Warn.Render(why[i])
	}
	switch {
	case rows <= 0 || len(named)+len(why) <= rows:
		return append(named, why...)
	case len(why) > rows:
		why = why[:rows]
		why[rows-1] = ansi.Truncate(why[rows-1], max(w-1, 0), "") + style.Warn.Render(icons.ASCII("…"))
	}
	return why
}

// histParts is a recorded query as the user, relation and object of a
// question, with "?" where a list query asked.
func histParts(h histEntry) (user, relation, object string) {
	user, relation, object = queryParts(h.mode, h.vals)
	switch h.mode {
	case "list-objects":
		if t, ok := askedType(object); ok {
			object = t
		}
	case "list-users":
		if t, ok := askedType(user); ok {
			user = t
		}
	case "list-relations":
		relation = "?"
	}
	return user, relation, object
}

// whoAsks is the words a list-users question starts with: "who", or which of a
// type that is not plain users.
func whoAsks(userType string) string {
	if userType == "user" {
		return "who"
	}
	return "which " + userType
}

// histNotation renders a recorded query as "user relation object" in plain text,
// and a list-users one as the question it was.
func histNotation(h histEntry) string {
	if h.mode == "list-users" {
		return ansi.Strip(histRow(h))
	}
	user, relation, object := histParts(h)
	return user + " " + relation + " " + object
}

// histRow is histNotation as Recent draws it, each part in its colour.
func histRow(h histEntry) string {
	if h.mode == "list-users" {
		userType, relation, object := queryParts(h.mode, h.vals)
		return viz.Fg(style.TupleUser, safeText(whoAsks(userType))) + viz.Fg(style.Muted, " is ") +
			viz.Fg(style.TupleRelation, safeText(relation)) + viz.Fg(style.Muted, " of ") +
			viz.Fg(style.TupleObject, safeText(object))
	}
	return tupleParts(histParts(h))
}

// answerCache keeps the last list laid out: thousands of names take
// milliseconds, and the screen is redrawn far more often than they change.
type answerCache struct {
	seq int // the last number given to a result
	// buttons says the last frame drew "Why" and "Save assertion".
	buttons bool
	// noWrite says that frame had no room for "Write tuple", ownRow that it
	// drew it under the others.
	noWrite, ownRow bool
	// scrolls says the last frame drew a list that runs off.
	scrolls bool
	// tries says the last frame drew the offered questions.
	tries bool
	key   listKey
	out   string
	// The last denied check's reason, kept for the same cause.
	denialKey denialKey
	denial    denial
}

// listKey is the answer, by its number, and what else its drawing depends on.
type listKey struct {
	seq, w, rows, top      int
	pick                   int
	away, copies           bool
	note                   string
	muted, faint, user, on color.Color
	glyphs                 string
}

func (c *answerCache) list(msg queryResultMsg, w, rows int, copies bool) string {
	key := listKey{
		seq: msg.seq, w: w, rows: rows, top: msg.top, copies: copies,
		pick: msg.pick, away: msg.away,
		note:  msg.note,
		muted: style.Muted, faint: style.Faintc, user: style.TupleUser, on: style.OnAccent,
		glyphs: icons.ASCII("⋯") + style.Bullet(),
	}
	if c.out == "" || c.key != key {
		c.key, c.out = key, listAnswer(msg, w, rows, copies)
	}
	c.scrolls = c.scrolls || hit.HasArea(c.out, "scroll:answer")
	return c.out
}

// setResult replaces the stored result. Each gets its own number, which the
// list cache goes by, so nothing else assigns it.
func (m *Model) setResult(r queryResultMsg) {
	m.answers.seq++
	r.seq = m.answers.seq
	m.result = r
}

// answerView is what stands under the question, w cells wide and at most rows
// high: the query's progress, its error or answer, and then the recent questions
// in the rows that leaves. onForm is that the fields already say the error.
func (m Model) answerView(w, rows int, onForm bool) string {
	bar := m.answerBar(m.runRow(), w, rows, onForm)
	body := rows
	if bar != "" {
		body -= lipgloss.Height(bar)
	}
	out := m.answerBody(w, body, onForm)
	if bar != "" {
		out = out[:min(len(out), max(body, 0))]
		if len(out) > 0 && len(out) < body {
			out = append(out, "")
		}
		out = append(out, strings.Split(bar, "\n")...)
	}
	gap := 0
	if len(out) > 0 {
		gap = 1
		if rows-len(out)-3 >= min(len(m.history), 5) {
			gap = 2
		}
	}
	if recent := m.recentRows(w, rows-len(out)-gap); len(recent) > 0 {
		out = append(out, make([]string, gap)...)
		out = append(out, recent...)
	}
	return clip(out, w, rows)
}

// answerBody is answerView without the recent questions, and before it is cut
// to rows: how tall the answer would like to be.
func (m Model) answerBody(w, rows int, onForm bool) []string {
	var out []string
	// An explained assertion's question is not the fields', so it is said.
	if said := m.questionSentence(); said != "" && rows > 2 {
		out = []string{ansi.Truncate(said, w, "…"), ""}
		rows -= len(out)
	}
	var s string
	switch r := m.result; {
	case m.queryPendingGen != 0:
		s = m.sectionLoadingLine("asking…", w)
	case m.answersDropped && !m.hasResult:
		s = droppedAnswerNote(w)
	case !m.resultShown() && m.knownNoModel():
		s = style.Faint.Width(w).Render(m.noModelAdvice())
	case !m.resultShown() || onForm:
	case r.err != nil:
		s = style.Failure.Width(w).Render(m.answerError(r))
		if r.mode != "" && !r.ofField { // it was sent, and failed
			s = style.Chip(" ! FAILED ", style.OnAccent, style.Amber) + "\n" + s
		}
	case r.badge:
		s = m.checkCard(w, rows)
	default:
		r = m.worded(r)
		r.away = m.focus != shell.FocusPanel
		s = m.answers.list(r, w, rows, m.queryCopies())
	}
	if s == "" {
		return out
	}
	return append(out, strings.Split(s, "\n")...)
}

func (m Model) recentRows(w, rows int) []string {
	if len(m.history) == 0 {
		return m.tryRows(w, rows)
	}
	if len(m.history) == 0 || rows < 2 {
		return nil
	}
	view := min(len(m.history), rows-1)
	top := min(max(m.recentTop, 0), len(m.history)-view)
	var markW, userW, relationW, objectW int
	for _, h := range m.history {
		markW = max(markW, lipgloss.Width(h.mark()))
		if h.mode == "list-users" {
			continue // a sentence, outside the columns
		}
		user, relation, object := histParts(h)
		userW = max(userW, lipgloss.Width(safeText(user)))
		relationW = max(relationW, lipgloss.Width(safeText(relation)))
		objectW = max(objectW, lipgloss.Width(safeText(object)))
	}
	// Wider apart where there is room; no columns where the names need it all.
	gap := 6
	for gap > 1 && markW+userW+relationW+objectW+2*gap+3 > w {
		gap--
	}
	columns := markW+userW+relationW+objectW+2*gap+3 <= w
	asked := m.askedRecently()
	lines := make([]string, view)
	for i := range lines {
		h := m.history[top+i]
		mark := h.mark()
		line := " " + strings.Repeat(" ", markW-lipgloss.Width(mark)) + mark + " "
		if user, relation, object := histParts(h); columns && h.mode != "list-users" {
			line += " " +
				padRight(viz.Fg(style.TupleUser, safeText(user)), userW+gap) +
				padRight(viz.Fg(style.TupleRelation, safeText(relation)), relationW+gap) +
				viz.Fg(style.TupleObject, safeText(object))
		} else {
			if columns {
				line += " " // under the columns' start
			}
			line += histRow(h)
		}
		line = padRight(ansi.Truncate(line, w, "…"), w)
		if top+i == asked {
			line = style.TintRows(line, w, style.BgPanel)
		}
		lines[i] = hit.Mark("do:recent:"+itoa(top+i), line)
	}
	label := "Recent"
	if left := len(m.history) - view; left > 0 {
		label += "  " + icons.ASCII("⋯ ") + itoa(left) + " more · pgup/pgdn to see"
	}
	m.answers.scrolls = m.answers.scrolls || len(m.history) > view
	area := hit.Area("scroll:recent", strings.Join(lines, "\n"))
	return append([]string{style.SubLabel(label, w, style.Faintc)}, strings.Split(area, "\n")...)
}

// askedRecently is the recent question whose answer is on screen, or -1.
func (m Model) askedRecently() int {
	if !m.resultShown() {
		return -1
	}
	r := m.result
	return slices.IndexFunc(m.history, func(h histEntry) bool {
		return h.mode == r.mode && h.vals == r.vals && sameContext(h.qctx, r.qctx)
	})
}

// pressRecent asks a recent question again.
func (m Model) pressRecent(n int) (tea.Model, tea.Cmd) {
	if n < 0 || n >= len(m.history) {
		return m, nil
	}
	h := m.history[n]
	m.focus = shell.FocusPanel
	return m.rerunHistory(h)
}

// answerKey scrolls the list answer, or else the recent questions, for a key that
// moves along a list, and reports whether there was something to scroll.
func (m Model) answerKey(key string) (Model, bool) {
	// Letters are text here, also the ones that scroll elsewhere.
	switch key {
	case "g", "j", "k", "G":
		return m, false
	}
	for _, id := range []string{"scroll:answer", "scroll:recent"} {
		if r, ok := m.sh.Regions().Find(id); ok {
			rows, ok := scrollKey(key, r.H)
			if ok {
				m = m.wheelAnswer(id, rows)
			}
			return m, ok
		}
	}
	return m, false
}

// wheelAnswer scrolls the list answer or the recent questions, by what the last
// frame had room for.
func (m Model) wheelAnswer(id string, rows int) Model {
	r, ok := m.sh.Regions().Find(id)
	if !ok {
		return m
	}
	clamp := func(top, total int) int { return min(max(top+rows, 0), max(total-r.H, 0)) }
	if id == "scroll:recent" {
		m.recentTop = clamp(m.recentTop, len(m.history))
		return m
	}
	drawn, _ := nameRows(m.result, r.W)
	total := len(drawn)
	m.result.top = clamp(m.result.top, total)
	return m
}
