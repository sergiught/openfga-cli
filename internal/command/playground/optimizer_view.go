package playground

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/optimize"
	"github.com/sergiught/openfga-cli/internal/optimize/bench"
	"github.com/sergiught/openfga-cli/internal/optimize/benchfmt"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// denyRows returns a profile's deny checks, most reads first, then by name,
// without those that read nothing: their rows would be all zeros.
func denyRows(r *bench.Result) []bench.CheckResult {
	if r == nil {
		return nil
	}
	var rows []bench.CheckResult
	for _, c := range r.Checks {
		if !c.Allowed && (c.Before.Reads != 0 || c.Before.Dispatches != 0) {
			rows = append(rows, c)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Before.Reads != rows[j].Before.Reads {
			return rows[i].Before.Reads > rows[j].Before.Reads
		}
		return rows[i].Name < rows[j].Name
	})
	return rows
}

// checkName is a deny check's name for the screen. The benchmark calls a check
// "probe T#rel (T#other)" when it asks about everyone who has other on the
// object rather than about one user; holders is true for those.
func checkName(name string) (_ string, holders bool) {
	if rest, ok := strings.CutPrefix(name, "probe "); ok {
		target, set, ok := strings.Cut(strings.TrimSuffix(rest, ")"), " (")
		if _, other, found := strings.Cut(set, "#"); ok && found {
			return target + " for everyone with " + other, true
		}
	}
	return strings.TrimPrefix(name, "deny "), false
}

// holdersNote explains the rows checkName marks.
const holdersNote = `"for everyone with" rows ask about all holders of one relation on the same object, not about one user.`

// optDoc is an optimizer view before it is cut to its pane: lines that stay
// at the top, lines that scroll, and lines that stay at the foot. What scrolls
// is body, then a table, then after; a table's lines are made only when they
// come into view.
type optDoc struct {
	head, body, after, foot []string

	rows  []int            // for each line of body, the row it selects, or -1
	table []int            // for each line of the table, the row it belongs to
	line  func(int) string // the table's line i
	sel   int              // the selected row
	cur   int              // the line to keep in view, or -1
}

// add puts lines that select nothing under the ones there.
func (d *optDoc) add(lines ...string) {
	for _, l := range lines {
		d.body, d.rows = append(d.body, l), append(d.rows, -1)
	}
}

// addRow puts the line of row i under the ones there.
func (d *optDoc) addRow(l string, i int, selected bool) {
	if selected {
		d.sel, d.cur = i, len(d.body)
	}
	d.body, d.rows = append(d.body, l), append(d.rows, i)
}

// size is how many lines scroll.
func (d optDoc) size() int { return len(d.body) + len(d.table) + len(d.after) }

// at is scrolling line i and the row it selects, or -1.
func (d optDoc) at(i int) (string, int) {
	if i < len(d.body) {
		return d.body[i], d.rows[i]
	}
	if i -= len(d.body); i < len(d.table) {
		return d.line(i), d.table[i]
	}
	return d.after[i-len(d.table)], -1
}

// room is how many lines of the body fit in h.
func (d optDoc) room(h int) int { return max(1, h-len(d.head)-len(d.foot)) }

// start is the first line of the body in view: where it is held, else around
// the selection.
func (d optDoc) start(o optimizer, h int) int {
	top := d.cur - d.room(h)/2
	if o.held {
		top = o.top
	}
	return max(0, min(top, d.size()-d.room(h)))
}

// optDocFor is the active view for a w×h pane.
func (m Model) optDocFor(w, h int) optDoc {
	if m.opt.view == optReview {
		return m.reviewDoc(w)
	}
	msg := ""
	switch {
	case m.opt.running:
		msg = m.spinner.View() + fmt.Sprintf(" benchmarking… (made-up data, %d runs)", benchIterations)
	case m.opt.errNoGraph:
		msg = style.Warn.Render(m.opt.err)
	case m.opt.err != "":
		msg = style.Failure.Render(m.opt.err)
	case m.opt.profile != nil:
		return m.profileDoc(w, h)
	}
	d := optDoc{cur: -1}
	d.add(msg)
	return d
}

// optView is the active view as it is on screen, and its first line in view.
func (m Model) optView() (optDoc, int) {
	w, h := m.contentSize()
	d := m.optDocFor(w, h)
	return d, d.start(m.opt, h)
}

// scrollOpt moves the view by rows and leaves the selection where it is.
func (m *Model) scrollOpt(rows int) {
	_, h := m.contentSize()
	d, top := m.optView()
	m.opt.top, m.opt.held = max(0, min(top+rows, d.size()-d.room(h))), true
}

// revealSel lets go of a held view that does not show the selection.
func (m *Model) revealSel() {
	_, h := m.contentSize()
	d, top := m.optView()
	if d.cur < top || d.cur >= top+d.room(h) {
		m.opt.held = false
	}
}

// dragOpt puts the scrollbar's thumb at row y of it.
func (m *Model) dragOpt(y int) {
	_, h := m.contentSize()
	d, _ := m.optView()
	m.opt.top, m.opt.held = widget.ScrollAt(y, d.room(h), d.size()), true
}

// optLines cuts a view to its w×h pane and marks what can be pressed.
func (m Model) optLines(d optDoc, w, h int) []string {
	room, start := d.room(h), d.start(m.opt, h)
	rw := w
	var bar []string
	if d.size() > room {
		rw = max(1, w-2)
		bar = strings.Split(widget.Scrollbar(room, d.size(), start), "\n")
	}
	var out []string
	for _, l := range d.head {
		out = append(out, ansi.Truncate(l, w, "…"))
	}
	for i := start; i < min(d.size(), start+room); i++ {
		l, row := d.at(i)
		l = ansi.Truncate(l, rw, "…")
		pad := strings.Repeat(" ", max(0, rw-lipgloss.Width(l)))
		if row >= 0 && row == d.sel {
			l, pad = m.selFill(l, rw), ""
		}
		if row >= 0 {
			l = hit.Mark("do:opt-row:"+strconv.Itoa(row), l+pad)
			pad = ""
		}
		if bar != nil {
			l += pad + " " + hit.Area("scrollbar:opt", bar[i-start])
		}
		out = append(out, l)
	}
	for _, l := range d.foot {
		out = append(out, ansi.Truncate(l, w, "…"))
	}
	return out
}

// optimizerBody renders the active optimizer view into a w×h pane.
func (m Model) optimizerBody(w, h int) string {
	lines := m.optLines(m.optDocFor(w, h), w, h)
	// Padded, so the wheel works past the end of a line too. By hand: a style
	// with a width would wrap the whole view again on every frame.
	for i, l := range lines {
		lines[i] = l + strings.Repeat(" ", max(0, w-lipgloss.Width(l)))
	}
	return hit.Area("scroll:opt", strings.Join(lines, "\n"))
}

// profileDoc is the benchmark: its totals over a table of the deny checks.
func (m Model) profileDoc(w, h int) optDoc {
	r := m.opt.profile
	head := []string{benchfmt.Plural(r.TupleCount, "tuple"), benchfmt.Plural(len(r.Checks), "check")}
	if r.Source != "" {
		head = append([]string{benchfmt.SourceLabel(r.Source)}, head...)
	}
	if r.Iterations > 0 {
		head = append(head, benchfmt.Plural(r.Iterations, "run"))
	}
	d := optDoc{cur: -1, head: []string{paneHeading(strings.Join(head, " · ")), ""}}
	d.head = append(d.head, benchfmt.ScreenTotals(r, w)...)
	d.head = append(d.head, "", paneHeading("Most expensive denied checks"))

	d.foot = []string{style.Faint.Render("in-process, indicative only")}
	if m.opt.safeN > 0 {
		d.foot = append([]string{style.Success.Render(icons.ASCII("●")) + fmt.Sprintf(" %s available, ",
			benchfmt.Plural(m.opt.safeN, "safe rewrite")) + hit.Mark("key:o", "o reviews them")}, d.foot...)
	}

	rows := denyRows(r)
	// The checks left out of the table are counted, so none goes missing.
	quiet := -len(rows)
	for _, c := range r.Checks {
		if !c.Allowed {
			quiet++
		}
	}
	nothing := func(more string) string {
		verb := "read"
		if quiet == 1 {
			verb = "reads"
		}
		return style.Faint.Render("  " + benchfmt.Plural(quiet, more+"check") + " " + verb + " nothing")
	}
	if len(rows) == 0 {
		msg := style.Faint.Render("  no denied checks")
		if quiet > 0 {
			msg = nothing("")
		}
		d.add(msg)
		return d
	}
	names, widths := make([]string, len(rows)), make([]int, len(rows))
	nameW, maxReads := len("CHECK"), int64(1)
	var note []string
	for i, c := range rows {
		name, holders := checkName(c.Name)
		if holders && note == nil {
			note = strings.Split(style.Faint.Render(lipgloss.Wrap(holdersNote, max(1, w-4), "")), "\n")
		}
		names[i] = safeText(name)
		widths[i] = lipgloss.Width(names[i])
		nameW = max(nameW, widths[i])
		maxReads = max(maxReads, c.Before.Reads)
	}

	// The note goes above the table where that leaves room to read the rows,
	// and after them otherwise.
	below := note
	if note != nil && h-len(d.head)-1-len(note)-len(d.foot) >= 6 {
		d.head = slices.Insert(d.head, len(d.head)-1, append(note, "")...)
		below = nil
	}

	// A short pane gives up its blank lines before its rows.
	if h-len(d.head)-1-len(d.foot) < 3 {
		d.head = slices.DeleteFunc(d.head, func(l string) bool { return l == "" })
	}
	// With no room for rows between them, only the column headings stay, and
	// the totals and the footer follow the rows.
	short := h-len(d.head)-1-len(d.foot) < 3
	room := h - len(d.head) - 1 - len(d.foot)
	if short {
		room = h - 1
	}

	type col struct {
		title string
		w     int
		of    func(bench.Metrics) string
	}
	all := []col{
		{"READS", 6, func(b bench.Metrics) string { return fmt.Sprint(b.Reads) }},
		{"SUB-CHECKS", 10, func(b bench.Metrics) string { return benchfmt.Dispatch(b.Dispatches) }},
		{"P50 ms", 7, func(b bench.Metrics) string { return fmt.Sprintf("%.2f", b.P50Ms) }},
	}
	// A name too long for what the columns leave gets a line of its own above
	// its numbers. A column goes only when hardly any name would fit beside it.
	var cols []col
	var table []int
	var tw, numW, fitW int
	layout := func(width int) {
		tw, cols, numW = width, slices.Clone(all), 0
		for _, c := range cols {
			numW += 2 + c.w
		}
		for _, drop := range []string{"SUB-CHECKS", "P50 ms"} {
			if tw-2-numW < min(nameW, 12) {
				i := slices.IndexFunc(cols, func(c col) bool { return c.title == drop })
				numW -= 2 + cols[i].w
				cols = slices.Delete(cols, i, i+1)
			}
		}
		fitW = max(1, tw-2-numW)
		table = make([]int, 0, len(rows))
		for i := range rows {
			if widths[i] > fitW {
				table = append(table, i)
			}
			table = append(table, i)
		}
	}
	layout(w)
	if short || len(table) > room {
		layout(w - 2) // the scrollbar's
	}
	nameW = len("CHECK")
	for _, n := range widths {
		if n <= fitW {
			nameW = max(nameW, n)
		}
	}
	nameW = min(nameW, fitW)
	barW := max(0, tw-2-nameW-numW-2)

	numbers := func(value func(col) string) (l string) {
		for _, c := range cols {
			l += fmt.Sprintf("  %*s", c.w, value(c))
		}
		return l
	}
	pad := func(name string) string {
		return name + strings.Repeat(" ", max(0, nameW-lipgloss.Width(name)))
	}
	title := style.TableHeader.Render("  " + pad("CHECK") + numbers(func(c col) string { return c.title }))
	foot := d.foot
	switch {
	case !short:
		d.head = append(d.head, title)
	case h >= 3:
		d.after = append(d.head, foot...)
		d.head, d.foot = []string{title}, nil
	default:
		d.add(title)
		d.after = append(d.head, foot...)
		d.head, d.foot = nil, nil
	}
	if quiet > 0 {
		d.after = append(d.after, nothing("more "))
	}
	d.after = append(d.after, below...)

	cur := max(0, min(m.opt.cursor, len(rows)-1))
	d.table, d.sel = table, cur
	for i, row := range table {
		if row == cur {
			d.cur = len(d.body) + i // the last of its lines
		}
	}
	d.line = func(k int) string {
		i := table[k]
		lead := "  "
		if i == cur {
			lead = selBar() + " "
		}
		if k+1 < len(table) && table[k+1] == i {
			return lead + names[i]
		}
		name := pad(names[i])
		if k > 0 && table[k-1] == i {
			name = pad("")
		}
		c := rows[i]
		l := lead + name + numbers(func(col col) string { return col.of(c.Before) })
		if bar := viz.Bar(float64(c.Before.Reads)/float64(maxReads), barW); bar != "" {
			l += "  " + bar
		}
		return l
	}
	return d
}

// reviewDoc is the review view: the checklist of safe rewrites with the advice
// below it. The panel holds the row's detail or the selection benchmark.
func (m Model) reviewDoc(lw int) optDoc {
	o := m.opt
	cur := max(0, o.cursor)
	d := optDoc{cur: -1}
	applied := o.appliedKeys()
	switch {
	case len(o.rows) > 0:
		head := fmt.Sprintf("Safe rewrites · %d of %d accepted", len(o.accepted), len(o.rows))
		if n := len(applied); n != len(o.accepted) {
			head += fmt.Sprintf(" (%d apply)", n)
		}
		d.head = []string{paneHeading(head)}
		for i, f := range o.rows {
			f := displayFinding(f)
			box := "[ ]"
			if o.accepted[o.keys[i]] {
				box = "[" + icons.I().Check + "]"
			}
			// The mark and the cell beside it are the thing to press.
			box = hit.Mark("do:opt-accept:"+strconv.Itoa(i), box+" ")
			tail := ""
			dep := o.accepted[o.keys[i]] && !applied[o.keys[i]]
			if dep {
				tail = "depends on a rejected rewrite"
			}
			d.addFinding(i, box, f, tail, i == cur, dep, lw)
		}
	case o.report != nil && o.report.Blocked != "":
		d.add(strings.Split(lipgloss.Wrap(style.Warn.Render(o.report.Blocked), max(1, lw), ""), "\n")...)
	case o.report != nil && len(o.advice) == 0 && len(o.gated) == 0:
		d.add(style.Faint.Render("Nothing to optimize"))
	case o.report != nil && len(o.gated) == 0:
		d.add(wrapLines(style.Faint.Render("No safe rewrites, nothing to change automatically"), lw)...)
	}
	if len(o.gated) > 0 {
		if len(d.body) > 0 {
			d.add("")
		}
		d.add(paneHeading(fmt.Sprintf("Derived, not applied · %d", len(o.gated))))
		for i, g := range o.gated {
			g := displayFinding(g.Finding)
			n := len(o.rows) + i
			d.addFinding(n, "    ", g, "(not applied)", n == cur, true, lw)
		}
	}
	adv := len(o.rows) + len(o.gated)
	if len(o.advice) > 0 {
		if len(d.body) > 0 {
			d.add("")
		}
		d.add(paneHeading(fmt.Sprintf("Worth a look · %d", len(o.advice))))
		d.add(wrapLines(style.Faint.Render("can't be rewritten safely, select one for details"), lw)...)
		for i, f := range o.advice {
			d.addFinding(adv+i, "", displayFinding(f), "", adv+i == cur, false, lw)
		}
	}

	// With no panel beside it, what a run says would be a tab away.
	if m.splitNarrow() && (o.running || o.err != "") {
		_, card := m.reviewCard(cur, lw)
		d.head = append(d.head, wrapLines(card, lw)...)
	}
	return d
}

func reviewPanel(m Model, w, _ int) *shell.Panel {
	title, card := m.reviewCard(max(0, m.opt.cursor), w)
	// Wrapped as prose first: a comma or colon at the edge would otherwise push
	// a line past the panel, which cuts it off.
	return textPanel(title, strings.Join(wrapLines(card, w), "\n"), w)
}

// selBar is the accent bar that marks the selected row, the same bar the
// shared list and the API Logs rows use.
func selBar() string {
	return lipgloss.NewStyle().Foreground(style.Primary).Render(icons.Bar())
}

// selFill cuts the selected row to w columns and fills them with the tint a
// selected row has in every list.
func (m Model) selFill(row string, w int) string {
	return style.ReadableRows(ansi.Truncate(row, w, "…"), w, style.SelectionTint(m.focus == shell.FocusPanel))
}

// findingTitle is a finding in one sentence.
func findingTitle(f optimize.Finding) string {
	if f.Title != "" {
		return f.Title
	}
	return f.Reason
}

// addFinding puts the lines of review row i: its relation and what was found,
// wrapped under mark, then the muted tail. A two-column gutter carries the
// selection bar, so the text does not shift when the cursor moves.
func (d *optDoc) addFinding(i int, mark string, f optimize.Finding, tail string, selected, dim bool, lw int) {
	hang := max(2, lipgloss.Width(mark))
	// The gutter and the scrollbar take their cells.
	w := max(1, lw-4-hang)
	// A sentence that starts with the relation's name continues the row's own,
	// so that it is named once.
	says := findingTitle(f)
	if rest, ok := strings.CutPrefix(says, "`"+f.Relation+"` "); ok {
		says = " " + rest
	} else {
		says = ": " + says
	}
	text, code := lipgloss.NewStyle(), style.Key
	switch {
	case dim:
		text, code = style.Faint, style.Faint
	case selected:
		text, code = text.Foreground(style.Primary).Bold(true), code.Bold(true)
	}
	lines := strings.Split(lipgloss.Wrap(text.Render(f.Type+"#"+f.Relation)+codeWords(says, text, code), w, ""), "\n")
	if tail != "" {
		if last := len(lines) - 1; lipgloss.Width(lines[last])+1+lipgloss.Width(tail) <= w {
			lines[last] += " "
		} else {
			lines = append(lines, "")
		}
	}
	for n, l := range lines {
		if n == len(lines)-1 {
			l += style.Faint.Render(tail)
		}
		lead := "  "
		if selected {
			lead = selBar() + " "
		}
		if n == 0 {
			l = mark + l
		} else {
			l = strings.Repeat(" ", hang) + l
		}
		d.addRow(lead+l, i, selected)
	}
}

// codeWords renders s in the text style, and what stands between backticks in
// the code style, without the backticks.
func codeWords(s string, text, code lipgloss.Style) string {
	parts := strings.Split(s, "`")
	for i, p := range parts {
		if i%2 == 1 {
			parts[i] = code.Render(p)
		} else {
			parts[i] = text.Render(p)
		}
	}
	return strings.Join(parts, "")
}

// wrapLines wraps s to width w and splits it into lines.
func wrapLines(s string, w int) []string {
	return strings.Split(lipgloss.Wrap(s, max(1, w), ""), "\n")
}

// reviewCard returns the right pane's title and body for the row at cur, in a
// pane w columns wide.
func (m Model) reviewCard(cur, w int) (string, string) {
	o := m.opt
	switch {
	case o.running:
		return "", m.spinner.View() + fmt.Sprintf(" benchmarking selection… (%d runs)", benchIterations)
	case o.errNoGraph:
		return "", style.Warn.Render(o.err)
	case o.err != "":
		return "", style.Failure.Render(o.err)
	case o.selBench != nil:
		lines := benchfmt.ScreenSummary(o.selBench, w)
		// benchfmt styles its heading for the plain CLI; a pane has its own.
		lines[0] = paneHeading(ansi.Strip(lines[0]))
		return "Selection benchmark", strings.Join(lines, "\n")
	}
	var f optimize.Finding
	adv := len(o.rows) + len(o.gated)
	gated := cur >= len(o.rows) && cur < adv
	switch {
	case cur < len(o.rows):
		f = o.rows[cur]
	case gated:
		f = o.gated[cur-len(o.rows)].Finding
	case cur-adv < len(o.advice):
		f = o.advice[cur-adv]
	case o.report != nil && o.report.Blocked == "" && adv+len(o.advice) == 0:
		return "Optimize", style.Faint.Render("The rules found nothing to change in this model.")
	default:
		return "", ""
	}
	f = displayFinding(f)
	title := f.Type + "#" + f.Relation
	says := codeWords(findingTitle(f), style.Value, style.Key)
	plain := lipgloss.NewStyle()
	if gated {
		title += " (not applied)"
		return title, strings.Join([]string{
			style.Warn.Render("Not applied: " + o.gated[cur-len(o.rows)].Gate), "",
			says, "", style.Failure.Render("- " + f.Before), style.Success.Render("+ " + f.After),
		}, "\n")
	}
	b := []string{says, ""}
	if cur < len(o.rows) {
		for _, l := range strings.Split(f.Before, "\n") {
			b = append(b, style.Failure.Render("- "+l))
		}
		for _, l := range strings.Split(f.After, "\n") {
			b = append(b, style.Success.Render("+ "+l))
		}
		b = append(b, "", paneHeading("why it's safe"), codeWords(f.Proof, plain, style.Key))
		return title, strings.Join(b, "\n")
	}
	b = append(b, paneHeading("why it costs"), codeWords(f.Reason, plain, style.Key))
	if len(f.Weights) > 0 {
		keys := make([]string, 0, len(f.Weights))
		for k := range f.Weights {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			v := fmt.Sprint(f.Weights[k])
			if f.Weights[k] == -1 {
				v = "∞"
			}
			parts[i] = k + ": " + v
		}
		b = append(b, "", paneHeading("cost per user type (∞ = grows with your data)"), strings.Join(parts, ", "))
	}
	return title, strings.Join(b, "\n")
}

// writeDialogSize is the dialog's interior. In the small regime the shell
// gives the box every row its gaps would take, so the dialog spends them on
// content instead of leaving them blank under the box.
func (m Model) writeDialogSize() (int, int) {
	return m.sh.DialogRoom(m.writeButtons(), "", true)
}

// writeDialogShows reports whether a row of the changes is on screen: nothing
// is written unseen.
func (m Model) writeDialogShows() bool {
	_, _, diffH := m.writeDialogLayout()
	return diffH > 0
}

// writeDialogLayout builds the write dialog's fixed lines above the diff and
// its footer, plus how many diff lines fit between them.
func (m Model) writeDialogLayout() (head []string, foot string, diffH int) {
	o := m.opt
	w, h := m.writeDialogSize()
	store := m.currentStoreName()
	if store == "" {
		store = m.storeID
	}
	n := len(o.subset.Applied)
	short := m.writeDialogShort()
	head = []string{style.Value.Render(fmt.Sprintf("%s · new model version on %s", benchfmt.Plural(n, "rewrite"), safeText(store)))}
	if !short {
		head = append(head, "")
	}
	wrap := func(s string) {
		head = append(head, strings.Split(lipgloss.Wrap(s, max(1, w), ""), "\n")...)
	}
	switch {
	case o.running:
		head = append(head, m.spinner.View()+" checking answers…")
	case o.err != "":
		wrap(style.Failure.Render(o.err))
	case o.writeNoGraph != "":
		wrap(style.Warn.Render("These changes are safe by the rules. Answers were not compared."))
	case o.writeBench != nil && len(o.writeBench.Mismatches) > 0:
		ms := o.writeBench.Mismatches
		head = append(head, style.Failure.Render(benchfmt.Plural(len(ms), "answer")+" changed, not writing"))
		for _, mm := range ms[:min(5, len(ms))] {
			head = append(head, ansi.Truncate(safeText(fmt.Sprintf("  %s: %s %s %s", mm.Name, mm.User, mm.Relation, mm.Object)), w, "…"))
		}
		head = append(head, style.Faint.Render("please report this as a bug"))
	case o.writeBench != nil:
		for _, l := range benchfmt.ScreenTotals(o.writeBench, w) {
			wrap(icons.ASCII(l))
		}
		for _, l := range benchfmt.Unexercised(o.writeBench) {
			wrap(l)
		}
	}
	if o.writeBench != nil && len(o.writeBench.Unstable) > 0 && !o.running {
		wrap(style.Faint.Render(benchfmt.UnstableNote))
	}
	if !m.modelIsLatest {
		wrap(style.Warn.Render("! You are viewing an older model version. Writing makes the optimized copy the latest and drops changes made in " + m.newerVersions() + "."))
	}
	if o.writeErr != "" {
		wrap(style.Failure.Render("write failed: " + o.writeErr))
	}
	// A short window leaves the scroll keys to the status row, where there are
	// changes to make room for.
	if !short || !o.canWrite() {
		foot = style.Faint.Render(icons.ASCII("↑↓ pgup/pgdn scroll"))
	}
	if m.modelApplying {
		head = append(head, m.spinner.View()+" writing optimized model…")
		foot = style.Faint.Render("writing… (esc disabled)")
	}
	if len(head)+1+footRows(ansi.Wrap(foot, max(1, w), "")) >= h && !m.modelApplying && o.canWrite() {
		head, foot = append([]string{style.Warn.Render("too small to show the changes")}, head...), ""
	}
	// The footer wraps like a shell footer, so `esc cancel` stays readable at
	// 40 columns, and the rows under the diff are budgeted for it.
	foot = lipgloss.Wrap(foot, max(1, w), "")
	return head, foot, max(0, h-len(head)-1-footRows(foot))
}

// footRows is the rows a write dialog's footer takes, none without one.
func footRows(foot string) int {
	if foot == "" {
		return 0
	}
	return strings.Count(foot, "\n") + 1
}

// writeDialogShort is whether the write dialog has no rows to spare for blank
// lines, or for a sentence each about the assertions.
func (m Model) writeDialogShort() bool {
	_, h := m.writeDialogSize()
	return h < 12
}

// newerVersions describes how many model versions are newer than the one
// being viewed (m.models is newest first).
func (m Model) newerVersions() string {
	for i, md := range m.models {
		if md.ID == m.modelID {
			if i > 0 {
				return benchfmt.Plural(i, "newer version")
			}
			break
		}
	}
	return "newer versions"
}

// wrappedDialogBody hard-wraps the dialog body to the dialog width and colours
// it; the continuation of a "- "/"+ " line is indented two cells so a pair
// stays readable.
func (m Model) wrappedDialogBody() []string {
	w, _ := m.sh.WideDialogSize()
	var out []string
	// First in what scrolls, so that a small window still has room for the
	// changes.
	if r := m.opt.carry; r != nil {
		lines, short := r.assertionLines(), m.writeDialogShort()
		if short && len(lines) > 0 {
			lines = []string{r.assertionRow()}
		}
		ww, _ := m.writeDialogSize()
		for _, l := range lines {
			out = append(out, strings.Split(lipgloss.Wrap(l, max(1, ww), ""), "\n")...)
		}
		if !short && len(lines) > 0 {
			out = append(out, "")
		}
	}
	for _, l := range m.opt.dialogDiff {
		pair := strings.HasPrefix(l, "- ") || strings.HasPrefix(l, "+ ")
		render := func(s string) string { return s }
		sty := func(f func(...string) string) { render = func(s string) string { return f(s) } }
		switch {
		case strings.HasPrefix(l, "+"):
			sty(style.Success.Render)
		case strings.HasPrefix(l, "-"):
			sty(style.Failure.Render)
		case strings.HasPrefix(l, "@@"):
			sty(style.Faint.Render)
		}
		if !pair {
			for _, seg := range strings.Split(ansi.Hardwrap(l, max(1, w), true), "\n") {
				out = append(out, render(seg))
			}
			continue
		}
		segs := strings.Split(ansi.Hardwrap(l[2:], max(1, w-2), true), "\n")
		for i, seg := range segs {
			prefix := "  "
			if i == 0 {
				prefix = l[:2]
			}
			out = append(out, render(prefix+seg))
		}
	}
	return out
}

// writeDialogBody renders the write dialog.
func (m Model) writeDialogBody() string {
	w, h := m.writeDialogSize()
	head, foot, diffH := m.writeDialogLayout()
	lines := append([]string{}, head...)
	lines = append(lines, "")
	d := m.wrappedDialogBody()
	start := max(0, min(m.opt.dialogScroll, len(d)-diffH))
	lines = append(lines, d[start:min(len(d), start+diffH)]...)
	// At least one content row stays above the footer however tall it wraps.
	if keep := max(h-footRows(foot), 1); len(lines) > keep {
		lines = lines[:keep]
	}
	if foot != "" {
		lines = append(lines, strings.Split(foot, "\n")...)
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "…")
	}
	return strings.Join(lines, "\n")
}

// displayFinding returns a copy of f with its model-derived text sanitized
// for the terminal. The stored finding keeps raw values, since accept and
// reject match on them.
func displayFinding(f optimize.Finding) optimize.Finding {
	f.Type, f.Relation = safeText(f.Type), safeText(f.Relation)
	f.Before, f.After = safeMultiline(f.Before), safeMultiline(f.After)
	f.Reason, f.Proof, f.Title = safeText(f.Reason), safeText(f.Proof), safeText(f.Title)
	if len(f.Weights) > 0 {
		w := make(map[string]int, len(f.Weights))
		for k, v := range f.Weights {
			w[safeText(k)] = v
		}
		f.Weights = w
	}
	return f
}
