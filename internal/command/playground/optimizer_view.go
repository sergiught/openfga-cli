package playground

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/optimize"
	"github.com/sergiught/openfga-cli/internal/optimize/bench"
	"github.com/sergiught/openfga-cli/internal/optimize/benchfmt"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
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

// optimizerBody renders the active optimizer view into a w×h pane.
func (m Model) optimizerBody(w, h int) string {
	if m.opt.view == optReview {
		return m.reviewBody(w, h)
	}
	var lines []string
	switch {
	case m.opt.running:
		lines = []string{m.spinner.View() + fmt.Sprintf(" benchmarking… (synthesized tuples, %d runs)", benchIterations)}
	case m.opt.errNoGraph:
		lines = []string{style.Warn.Render(m.opt.err)}
	case m.opt.err != "":
		lines = []string{style.Failure.Render(m.opt.err)}
	case m.opt.profile != nil:
		lines = m.profileLines(w, h)
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "…")
	}
	return strings.Join(lines, "\n")
}

func (m Model) profileLines(w, h int) []string {
	r := m.opt.profile
	head := []string{benchfmt.Plural(r.TupleCount, "tuple"), benchfmt.Plural(len(r.Checks), "check")}
	if r.Source != "" {
		head = append([]string{r.Source}, head...)
	}
	if r.Iterations > 0 {
		head = append(head, benchfmt.Plural(r.Iterations, "run"))
	}
	lines := []string{paneHeading(strings.Join(head, " · ")), ""}
	lines = append(lines, benchfmt.Totals(r)...)
	lines = append(lines, "", paneHeading("Most expensive deny checks"))

	foot := []string{style.Faint.Render("in-process, indicative only")}
	if m.opt.safeN > 0 {
		foot = append([]string{style.Success.Render(icons.ASCII("●")) + fmt.Sprintf(" %s available — press o to review",
			benchfmt.Plural(m.opt.safeN, "safe rewrite"))}, foot...)
	}

	rows := denyRows(r)
	if len(rows) == 0 {
		return append(append(lines, style.Faint.Render("  no deny checks")), foot...)
	}
	names := make([]string, len(rows))
	nameW, maxReads := len("CHECK"), int64(1)
	for i, c := range rows {
		names[i] = safeText(strings.TrimPrefix(c.Name, "deny "))
		nameW = max(nameW, lipgloss.Width(names[i]))
		maxReads = max(maxReads, c.Before.Reads)
	}
	nameW = min(nameW, max(10, w/2-8))
	const numW = 6 + 2 + 10 + 2 + 7
	barW := max(0, w-1-nameW-2-numW-2)

	cell := func(name, reads, disp, p50 string) string {
		name = ansi.Truncate(name, nameW, "…")
		return fmt.Sprintf(" %s%s  %6s  %10s  %7s", name, strings.Repeat(" ", nameW-lipgloss.Width(name)), reads, disp, p50)
	}
	lines = append(lines, style.Faint.Render(cell("CHECK", "READS", "DISPATCHES", "P50 ms")))

	// Rows that fit between the header block and the footer; when they do not
	// all fit, two lines are kept for "… N above" / "… N below".
	avail := max(1, h-len(lines)-len(foot))
	if len(rows) > avail {
		avail = max(1, avail-2)
	}
	cur := max(0, min(m.opt.cursor, len(rows)-1))
	start := max(0, min(cur-avail/2, len(rows)-avail))
	end := min(len(rows), start+avail)
	if start > 0 {
		lines = append(lines, style.Faint.Render(fmt.Sprintf("  … %d above", start)))
	}
	for i := start; i < end; i++ {
		c := rows[i]
		l := cell(names[i], fmt.Sprint(c.Before.Reads), benchfmt.Dispatch(c.Before.Dispatches), fmt.Sprintf("%.2f", c.Before.P50Ms))
		if i == cur {
			l = selBar() + strings.TrimPrefix(l, " ")
		}
		if bar := viz.Bar(float64(c.Before.Reads)/float64(maxReads), barW); bar != "" {
			l += "  " + bar
		}
		if i == cur {
			l = m.selFill(l, w)
		}
		lines = append(lines, l)
	}
	if below := len(rows) - end; below > 0 {
		lines = append(lines, style.Faint.Render(fmt.Sprintf("  … %d below", below)))
	}
	return append(lines, foot...)
}

// clipLines fits s into at most h lines of at most w cells each.
func clipLines(s string, w, h int) string {
	lines := strings.Split(ansi.Wrap(s, max(1, w), ""), "\n")
	if len(lines) > h {
		lines = lines[:max(0, h)]
	}
	return strings.Join(lines, "\n")
}

// reviewBody renders the review view: checklist of safe rewrites (with the
// advice below it) beside a detail card, or the selection benchmark.
func (m Model) reviewBody(w, h int) string {
	o := m.opt
	lw := w * 3 / 5 // wider than the default split: rows carry text
	cw := w - lw - detailGutter
	cur := max(0, o.cursor)

	var lines []string
	curLine := -1 // no row to select
	applied := o.appliedKeys()
	switch {
	case len(o.rows) > 0:
		head := fmt.Sprintf("Safe rewrites · %d of %d accepted", len(o.accepted), len(o.rows))
		if n := len(applied); n != len(o.accepted) {
			head += fmt.Sprintf(" (%d apply)", n)
		}
		lines = append(lines, paneHeading(head))
		for i, f := range o.rows {
			f := displayFinding(f)
			box := "[ ]"
			if o.accepted[o.keys[i]] {
				box = "[✓]"
			}
			l := box + " " + f.Type + "#" + f.Relation + " " + f.ID
			dep := o.accepted[o.keys[i]] && !applied[o.keys[i]]
			if dep {
				const suffix = " depends on a rejected rewrite"
				l = ansi.Truncate(l, max(0, lw-lipgloss.Width(suffix)), "…") + suffix
			}
			lines = append(lines, o.reviewRow(l, i == cur, dep))
			if i == cur {
				curLine = len(lines) - 1
			}
		}
	case o.report != nil && o.report.Blocked != "":
		lines = append(lines, strings.Split(ansi.Wrap(style.Warn.Render(o.report.Blocked), max(1, lw), ""), "\n")...)
	case o.report != nil && len(o.advice) == 0 && len(o.gated) == 0:
		lines = append(lines, style.Faint.Render("Nothing to optimize"))
	case o.report != nil && len(o.gated) == 0:
		lines = append(lines, wrapLines(style.Faint.Render("No safe rewrites — nothing to change automatically"), lw)...)
	}
	if len(o.gated) > 0 {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, paneHeading(fmt.Sprintf("Derived, not applied · %d", len(o.gated))))
		for i, g := range o.gated {
			g := displayFinding(g.Finding)
			sel := len(o.rows)+i == cur
			lines = append(lines, o.reviewRow("    "+g.Type+"#"+g.Relation+" "+g.ID+" (not applied)", sel, true))
			if sel {
				curLine = len(lines) - 1
			}
		}
	}
	adv := len(o.rows) + len(o.gated)
	if len(o.advice) > 0 {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, paneHeading(fmt.Sprintf("Worth a look · %d", len(o.advice))))
		lines = append(lines, wrapLines(style.Faint.Render("can't be rewritten safely — select one for details"), lw)...)
		for i, f := range o.advice {
			f := displayFinding(f)
			lines = append(lines, o.reviewRow(f.ID+" "+f.Type+"#"+f.Relation, adv+i == cur, false))
			if adv+i == cur {
				curLine = len(lines) - 1
			}
		}
	}
	// Window the list around the cursor.
	if h < 1 {
		lines = nil
	} else if len(lines) > h {
		start := max(0, min(curLine-h/2, len(lines)-h))
		lines = lines[start : start+h]
		curLine -= start
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, lw, "…")
		if i == curLine {
			lines[i] = m.selFill(l, lw)
		}
	}

	title, card := m.reviewCard(cur)
	m.sh.SetMainDetail(title, lw)
	return masterDetail(strings.Join(lines, "\n"), clipLines(card, cw, h), lw, w, h)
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
