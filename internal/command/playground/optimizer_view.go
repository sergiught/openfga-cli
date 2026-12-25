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

// denyRows returns a profile's deny checks, most reads first, then by name.
func denyRows(r *bench.Result) []bench.CheckResult {
	if r == nil {
		return nil
	}
	var rows []bench.CheckResult
	for _, c := range r.Checks {
		if !c.Allowed {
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

// optDoc is an optimizer view before it is cut to its pane: lines that stay
// at the top, lines that scroll, and lines that stay at the foot.
type optDoc struct {
	head, body, foot []string
	rows             []int // for each line of body, the row it selects, or -1
	cur              int   // the line of body with the selection, or -1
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
		d.cur = len(d.body)
	}
	d.body, d.rows = append(d.body, l), append(d.rows, i)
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
	return max(0, min(top, len(d.body)-d.room(h)))
}

// optDocFor is the active view for a w×h pane.
func (m Model) optDocFor(w, h int) optDoc {
	if m.opt.view == optReview {
		return m.reviewDoc(w)
	}
	msg := ""
	switch {
	case m.opt.running:
		msg = m.spinner.View() + fmt.Sprintf(" benchmarking… (synthesized tuples, %d runs)", benchIterations)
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
	m.opt.top, m.opt.held = max(0, min(top+rows, len(d.body)-d.room(h))), true
}

// dragOpt puts the scrollbar's thumb at row y of it.
func (m *Model) dragOpt(y int) {
	_, h := m.contentSize()
	d, _ := m.optView()
	m.opt.top, m.opt.held = widget.ScrollAt(y, d.room(h), len(d.body)), true
}

// optLines cuts a view to its w×h pane and marks what can be pressed.
func (m Model) optLines(d optDoc, w, h int) []string {
	room, start := d.room(h), d.start(m.opt, h)
	rw := w
	var bar []string
	if len(d.body) > room {
		rw = max(1, w-2)
		bar = strings.Split(widget.Scrollbar(room, len(d.body), start), "\n")
	}
	var out []string
	for _, l := range d.head {
		out = append(out, ansi.Truncate(l, w, "…"))
	}
	for i := start; i < min(len(d.body), start+room); i++ {
		l := ansi.Truncate(d.body[i], rw, "…")
		pad := strings.Repeat(" ", max(0, rw-lipgloss.Width(l)))
		if i == d.cur {
			l, pad = m.selFill(l, rw), ""
		}
		if d.rows[i] >= 0 {
			l = hit.Mark("do:opt-row:"+strconv.Itoa(d.rows[i]), l+pad)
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
	body := strings.Join(m.optLines(m.optDocFor(w, h), w, h), "\n")
	// Padded, so the wheel works past the end of a line too.
	return hit.Area("scroll:opt", lipgloss.NewStyle().Width(w).Render(body))
}

func (m Model) profileLines(w, h int) []string {
	return m.optLines(m.profileDoc(w, h), w, h)
}

// profileDoc is the benchmark: its totals over a table of the deny checks.
func (m Model) profileDoc(w, h int) optDoc {
	r := m.opt.profile
	head := []string{benchfmt.Plural(r.TupleCount, "tuple"), benchfmt.Plural(len(r.Checks), "check")}
	if r.Source != "" {
		head = append([]string{r.Source}, head...)
	}
	if r.Iterations > 0 {
		head = append(head, benchfmt.Plural(r.Iterations, "run"))
	}
	d := optDoc{cur: -1, head: []string{paneHeading(strings.Join(head, " · ")), ""}}
	d.head = append(d.head, benchfmt.Totals(r)...)
	d.head = append(d.head, "", paneHeading("Most expensive deny checks"))

	d.foot = []string{style.Faint.Render("in-process, indicative only")}
	if m.opt.safeN > 0 {
		d.foot = append([]string{style.Success.Render(icons.ASCII("●")) + fmt.Sprintf(" %s available — ",
			benchfmt.Plural(m.opt.safeN, "safe rewrite")) + hit.Mark("key:o", "press o to review")}, d.foot...)
	}

	rows := denyRows(r)
	if len(rows) == 0 {
		d.add(style.Faint.Render("  no deny checks"))
		return d
	}
	names := make([]string, len(rows))
	nameW, maxReads := len("CHECK"), int64(1)
	for i, c := range rows {
		names[i] = safeText(strings.TrimPrefix(c.Name, "deny "))
		nameW = max(nameW, lipgloss.Width(names[i]))
		maxReads = max(maxReads, c.Before.Reads)
	}

	// A short pane gives up its blank lines before its rows.
	if h-len(d.head)-1-len(d.foot) < 3 {
		d.head = slices.DeleteFunc(d.head, func(l string) bool { return l == "" })
	}
	// With no room for rows between them, the totals and the footer scroll too.
	short := h-len(d.head)-1-len(d.foot) < 3
	tw := w
	if short || len(rows) > h-len(d.head)-1-len(d.foot) {
		tw -= 2 // the scrollbar's
	}

	// A column goes before a name is cut: dispatches first, then the time.
	type col struct {
		title string
		w     int
		of    func(bench.Metrics) string
	}
	cols := []col{
		{"READS", 6, func(b bench.Metrics) string { return fmt.Sprint(b.Reads) }},
		{"DISPATCHES", 10, func(b bench.Metrics) string { return benchfmt.Dispatch(b.Dispatches) }},
		{"P50 ms", 7, func(b bench.Metrics) string { return fmt.Sprintf("%.2f", b.P50Ms) }},
	}
	numW := func() (n int) {
		for _, c := range cols {
			n += 2 + c.w
		}
		return n
	}
	for _, drop := range []string{"DISPATCHES", "P50 ms"} {
		if 2+nameW+numW() > tw {
			cols = slices.DeleteFunc(cols, func(c col) bool { return c.title == drop })
		}
	}
	nameW = min(nameW, max(1, tw-2-numW()))
	barW := max(0, tw-2-nameW-numW()-2)

	line := func(lead, name string, value func(col) string) string {
		name = ansi.Truncate(name, nameW, "…")
		l := lead + name + strings.Repeat(" ", max(0, nameW-lipgloss.Width(name)))
		for _, c := range cols {
			l += fmt.Sprintf("  %*s", c.w, value(c))
		}
		return l
	}
	d.head = append(d.head, style.TableHeader.Render(line("  ", "CHECK", func(c col) string { return c.title })))
	foot := d.foot
	if short { // foot is put back under the rows
		d.add(d.head...)
		d.head, d.foot = nil, nil
	}

	cur := max(0, min(m.opt.cursor, len(rows)-1))
	for i, c := range rows {
		lead := "  "
		if i == cur {
			lead = selBar() + " "
		}
		l := line(lead, names[i], func(col col) string { return col.of(c.Before) })
		if bar := viz.Bar(float64(c.Before.Reads)/float64(maxReads), barW); bar != "" {
			l += "  " + bar
		}
		d.addRow(l, i, i == cur)
	}
	if short {
		d.add(foot...)
	}
	return d
}

// reviewBody renders the review view: checklist of safe rewrites (with the
// advice below it); the panel holds the row's detail or the selection
// benchmark.
func (m Model) reviewBody(w, h int) string {
	return strings.Join(m.optLines(m.reviewDoc(w), w, h), "\n")
}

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
		d.add(paneHeading(head))
		for i, f := range o.rows {
			f := displayFinding(f)
			box := "[ ]"
			if o.accepted[o.keys[i]] {
				box = icons.ASCII("[✓]")
			}
			// The mark and the cell beside it are the thing to press.
			box = hit.Mark("do:opt-accept:"+strconv.Itoa(i), box+" ")
			l := box + f.Type + "#" + f.Relation + " " + f.ID
			dep := o.accepted[o.keys[i]] && !applied[o.keys[i]]
			if dep {
				const suffix = " depends on a rejected rewrite"
				// The gutter and the scrollbar take their cells too.
				l = ansi.Truncate(l, max(0, lw-4-lipgloss.Width(suffix)), "…") + suffix
			}
			d.addRow(o.reviewRow(l, i == cur, dep), i, i == cur)
		}
	case o.report != nil && o.report.Blocked != "":
		d.add(strings.Split(ansi.Wrap(style.Warn.Render(o.report.Blocked), max(1, lw), ""), "\n")...)
	case o.report != nil && len(o.advice) == 0 && len(o.gated) == 0:
		d.add(style.Faint.Render("Nothing to optimize"))
	case o.report != nil && len(o.gated) == 0:
		d.add(wrapLines(style.Faint.Render("No safe rewrites — nothing to change automatically"), lw)...)
	}
	if len(o.gated) > 0 {
		if len(d.body) > 0 {
			d.add("")
		}
		d.add(paneHeading(fmt.Sprintf("Derived, not applied · %d", len(o.gated))))
		for i, g := range o.gated {
			g := displayFinding(g.Finding)
			n := len(o.rows) + i
			d.addRow(o.reviewRow("    "+g.Type+"#"+g.Relation+" "+g.ID+" (not applied)", n == cur, true), n, n == cur)
		}
	}
	adv := len(o.rows) + len(o.gated)
	if len(o.advice) > 0 {
		if len(d.body) > 0 {
			d.add("")
		}
		d.add(paneHeading(fmt.Sprintf("Worth a look · %d", len(o.advice))))
		d.add(wrapLines(style.Faint.Render("can't be rewritten safely — select one for details"), lw)...)
		for i, f := range o.advice {
			f := displayFinding(f)
			d.addRow(o.reviewRow(f.ID+" "+f.Type+"#"+f.Relation, adv+i == cur, false), adv+i, adv+i == cur)
		}
	}

	// With no panel beside it, what a run says would be a tab away.
	if m.splitNarrow() && (o.running || o.err != "") {
		_, card := m.reviewCard(cur)
		d.head = wrapLines(card, lw)
	}
	return d
}

func reviewPanel(m Model, w, _ int) *shell.Panel {
	title, card := m.reviewCard(max(0, m.opt.cursor))
	return textPanel(title, card, w)
}

// selBar is the accent bar that marks the selected row, the same thick bar the
// shared list and the API Logs rows use.
func selBar() string {
	return lipgloss.NewStyle().Foreground(style.Primary).Render("┃")
}

// selFill cuts the selected row to w columns and fills them with the tint a
// selected row has in every list.
func (m Model) selFill(row string, w int) string {
	return style.TintRows(ansi.Truncate(row, w, "…"), w, style.SelectionTint(m.focus == shell.FocusPanel))
}

// reviewRow draws one review line behind a two-column gutter that carries the
// selection bar, so the text does not shift when the cursor moves.
func (o optimizer) reviewRow(s string, selected, dim bool) string {
	if dim {
		s = style.Faint.Render(s)
	}
	if selected {
		return selBar() + " " + s
	}
	return "  " + s
}

// wrapLines wraps s to width w and splits it into lines.
func wrapLines(s string, w int) []string {
	return strings.Split(ansi.Wrap(s, max(1, w), ""), "\n")
}

// adviceNames are the short names shown in an advice card's title.
var adviceNames = map[string]string{
	"C1": "recursion under and/but not",
	"C2": "exclusion",
	"T1": "recursive relation",
	"T2": "wide union",
}

// reviewCard returns the right pane's title and body for the row at cur.
func (m Model) reviewCard(cur int) (string, string) {
	o := m.opt
	switch {
	case o.running:
		return "", m.spinner.View() + fmt.Sprintf(" benchmarking selection… (%d runs)", benchIterations)
	case o.errNoGraph:
		return "", style.Warn.Render(o.err)
	case o.err != "":
		return "", style.Failure.Render(o.err)
	case o.selBench != nil:
		lines := benchfmt.Summary(o.selBench)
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
	default:
		return "", ""
	}
	f = displayFinding(f)
	title := f.ID + " " + f.Type + "#" + f.Relation
	if gated {
		title += " (not applied)"
		return title, strings.Join([]string{
			style.Warn.Render("Not applied: " + o.gated[cur-len(o.rows)].Gate), "",
			style.Failure.Render("- " + f.Before), style.Success.Render("+ " + f.After), "", f.Reason,
		}, "\n")
	}
	if cur >= len(o.rows) {
		title = f.Type + "#" + f.Relation + " · " + f.ID
		if n := adviceNames[f.ID]; n != "" {
			title += " · " + n
		}
	}
	var b []string
	if cur < len(o.rows) {
		for _, l := range strings.Split(f.Before, "\n") {
			b = append(b, style.Failure.Render("- "+l))
		}
		for _, l := range strings.Split(f.After, "\n") {
			b = append(b, style.Success.Render("+ "+l))
		}
		b = append(b, "", f.Reason, "", paneHeading("why it's safe"), f.Proof)
		return title, strings.Join(b, "\n")
	}
	b = append(b, f.Reason)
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
	return m.sh.DialogRoom(writeButtons(), "", true)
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
	head = []string{style.Value.Render(fmt.Sprintf("%s · new model version on %s", benchfmt.Plural(n, "rewrite"), safeText(store))), ""}
	wrap := func(s string) {
		head = append(head, strings.Split(ansi.Wrap(s, max(1, w), ""), "\n")...)
	}
	switch {
	case o.running:
		head = append(head, m.spinner.View()+" checking answers…")
	case o.err != "":
		wrap(style.Failure.Render(o.err))
	case o.writeNoGraph != "":
		wrap(style.Warn.Render(noGraphMsg(o.writeNoGraph) + " — rewrites are proven safe by the rules but not double-checked against answers"))
	case o.writeBench != nil && len(o.writeBench.Mismatches) > 0:
		ms := o.writeBench.Mismatches
		head = append(head, style.Failure.Render(benchfmt.Plural(len(ms), "answer")+" changed — not writing"))
		for _, mm := range ms[:min(5, len(ms))] {
			head = append(head, ansi.Truncate(safeText(fmt.Sprintf("  %s: %s %s %s", mm.Name, mm.User, mm.Relation, mm.Object)), w, "…"))
		}
		head = append(head, style.Faint.Render("please report this as a bug"))
	case o.writeBench != nil:
		for _, l := range benchfmt.Totals(o.writeBench) {
			head = append(head, icons.ASCII(l))
		}
		for _, l := range benchfmt.Unexercised(o.writeBench) {
			wrap(l)
		}
	}
	if o.writeBench != nil && len(o.writeBench.Unstable) > 0 && !o.running {
		head = append(head, style.Faint.Render(benchfmt.Plural(len(o.writeBench.Unstable), "unstable answer")+" differ between runs (engine nondeterminism, not blocking)"))
	}
	if !m.modelIsLatest {
		wrap(style.Warn.Render("! You are viewing an older model version. Writing makes the optimized copy the latest and drops changes made in " + m.newerVersions() + "."))
	}
	if o.writeErr != "" {
		wrap(style.Failure.Render("write failed: " + o.writeErr))
	}
	foot = style.Faint.Render(icons.ASCII("↑↓ pgup/pgdn scroll"))
	if m.modelApplying {
		head = append(head, m.spinner.View()+" writing optimized model…")
		foot = style.Faint.Render("writing… (esc disabled)")
	}
	if len(head)+1+strings.Count(ansi.Wrap(foot, max(1, w), ""), "\n")+1 >= h && !m.modelApplying && o.canWrite() {
		head, foot = append([]string{style.Warn.Render("too small to show the changes")}, head...), ""
	}
	// The footer wraps like a shell footer, so `esc cancel` stays readable at
	// 40 columns, and the rows under the diff are budgeted for it.
	foot = ansi.Wrap(foot, max(1, w), "")
	return head, foot, max(0, h-len(head)-1-strings.Count(foot, "\n")-1)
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
	if keep := max(h-(strings.Count(foot, "\n")+1), 1); len(lines) > keep {
		lines = lines[:keep]
	}
	lines = append(lines, strings.Split(foot, "\n")...)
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
	f.Reason, f.Proof = safeText(f.Reason), safeText(f.Proof)
	if len(f.Weights) > 0 {
		w := make(map[string]int, len(f.Weights))
		for k, v := range f.Weights {
			w[safeText(k)] = v
		}
		f.Weights = w
	}
	return f
}
