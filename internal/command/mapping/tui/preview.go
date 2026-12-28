package tui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/mapper"
	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// previewMode is which of the pane's two long sections is on show. They take
// turns: both grow, and a fixed split between two growing things starves both.
type previewMode int

const (
	previewDoc previewMode = iota
	previewPayload
)

// Preview is the pane beside the editor: the file being built or the sample's
// payload, over what the sample evaluates to. A host draws it beside its
// stack, not on it, so its keys reach it whatever editor is on top.
type Preview struct {
	s     *Session
	title string // heads the file section: the path the mapping saves to
	at    Focus
	p     mapping.Preview

	// label and payload are the focused sample as the pane shows it, worked
	// out once per Refresh: inside an iterator that means asking mapper.
	label, payload string
	// word names what the payload is of on the switch: "event", or an
	// iterator's alias.
	word string
	// groups is p's output by the rule that produced it, and rest what of it
	// no rule can be named for. Both are empty unless p is clean.
	groups []mapping.RuleOutput
	rest   []language.Tuple

	mode       previewMode
	docOff     int
	payloadOff int
	maxOff     int // how far the section on show scrolls, measured by View
	page       int // the rows that section had at the last View
	// head is the section's name, from the last View; the host draws it on its
	// heading row.
	head         string
	payloadShown string
	ruleShown    int // the rule docOff was last moved to
}

// NewPreview builds the pane. title heads the file section.
func NewPreview(s *Session, title string) *Preview { return &Preview{s: s, title: title} }

// Refresh re-evaluates the document against the sample of the rule at points
// at. Evaluating a mapping-sized document costs microseconds and is capped by
// mapping.EvalTimeout, so a host calls it after every edit.
func (c *Preview) Refresh(at Focus) {
	c.at = at
	var sample map[string]any
	if r := c.s.rule(at.Rule); r != nil && r.Sample != nil {
		sample = r.Sample.Event
	}
	c.p = mapping.Evaluate(c.s.Ctx, c.s.Doc, sample)
	c.groups, c.rest = nil, nil
	if c.p.Evaluated && c.p.OK() {
		c.groups, c.rest = mapping.ByRule(c.s.Ctx, c.s.Doc, sample, c.p)
	}
	c.word, c.label, c.payload = c.samplePayload()
}

// Result is the evaluation the pane is showing.
func (c *Preview) Result() mapping.Preview { return c.p }

// Update takes the pane's own keys: ctrl+t switches section, pgup/pgdn page
// the one on show. Everything else is ignored.
func (c *Preview) Update(msg tea.Msg) (component, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return c, nil
	}
	switch k.String() {
	case "ctrl+t":
		if c.mode == previewPayload {
			c.mode = previewDoc
		} else if c.payload != "" {
			c.mode = previewPayload
		}
	case "pgup", "pgdown":
		n := 1
		if k.String() == "pgup" {
			n = -1
		}
		// A page is one row short of the window, so the line the eye stopped
		// on is still there after the jump.
		c.scroll(n * max(c.page-1, 1))
	}
	return c, nil
}

// scroll moves the section on show by n lines.
func (c *Preview) scroll(n int) {
	off := c.offset()
	*off = min(max(*off+n, 0), c.maxOff)
}

// Keys offers the switch, when there is a section to switch to.
func (c *Preview) Keys() []string {
	if label, ok := c.Switch(); ok {
		return []string{"ctrl+t " + label}
	}
	return nil
}

// Switch is what ctrl+t leads to, in the words the hints use: the file from
// the event or item, that from the file, nothing without a sample.
func (c *Preview) Switch() (string, bool) {
	if c.showsPayload() {
		return "file", true
	}
	if c.payload == "" {
		return "", false
	}
	return c.word, true
}

// showsPayload is whether the payload is on show. The mode is a preference: a
// rule with no sample shows the file whatever the mode says.
func (c *Preview) showsPayload() bool { return c.mode == previewPayload && c.payload != "" }

// offset is the scroll offset of the section on show. The two keep their own,
// so a look at the payload and back does not lose the user's place in the file.
func (c *Preview) offset() *int {
	if c.showsPayload() {
		return &c.payloadOff
	}
	return &c.docOff
}

// Heading is the name of the section the last View drew, and the file/event
// switch under it, "" with no row of it drawn or nothing to switch to.
func (c *Preview) Heading() (string, string) {
	if _, ok := c.Switch(); !ok || c.head == "" {
		return c.head, ""
	}
	onEvent := c.showsPayload()
	file, event := widget.Tab("file", !onEvent), widget.Tab(c.word, onEvent)
	// Only the other half is pressed: a press on this one must not leave it.
	if onEvent {
		file = hit.Mark("key:ctrl+t", file)
	} else {
		event = hit.Mark("key:ctrl+t", event)
	}
	return c.head, file + event + "  " + style.Faint.Render("ctrl+t")
}

// View draws one long section, then the evaluation pinned under it. The
// section's name is not part of it: see Heading.
func (c *Preview) View(w, rows int) string {
	if w < 20 {
		return ""
	}
	eval := c.evaluationLines(w, rows)
	// A different payload starts at the top: an offset carried across would
	// open the next rule's event somewhere in its middle.
	if c.payload != c.payloadShown {
		c.payloadShown, c.payloadOff = c.payload, 0
	}
	section := func(w int) []string {
		if c.showsPayload() {
			return jsonRows(c.payload, w)
		}
		return yamlRows(string(c.p.YAML), w)
	}
	body := section(w)
	n := rows - lipgloss.Height(eval) - 2
	// A section that overflows is drawn narrower, beside its scrollbar.
	cw, overflows := w, n > 0 && len(body) > n
	if overflows {
		cw = w - 2
		body = section(cw)
	}
	if c.at.Rule != c.ruleShown {
		c.ruleShown, c.docOff = c.at.Rule, ruleRow(string(c.p.YAML), c.at.Rule, cw)
	}
	window := c.window(body, n)
	if overflows {
		window = c.withScrollbar(window, w, n, len(body))
	}
	c.head = filepath.Base(c.title)
	if c.showsPayload() {
		c.head = c.label
	}
	if window == "" {
		c.head = "" // no row of it is drawn, so its name would head the evaluation
	}

	var b strings.Builder
	if window != "" {
		b.WriteString(window)
		b.WriteString("\n\n")
	}
	b.WriteString(style.SubLabel("Preview", w, style.Faintc))
	b.WriteString("\n")
	b.WriteString(eval)
	return b.String()
}

// withScrollbar puts the bar of a section of total rows beside its window.
func (c *Preview) withScrollbar(window string, w, n, total int) string {
	bar := strings.Split(widget.Scrollbar(n, total, *c.offset()), "\n")
	lines := strings.Split(window, "\n")
	for i := range lines {
		if i < len(bar) {
			pad := strings.Repeat(" ", max(w-1-lipgloss.Width(lines[i]), 0))
			lines[i] += pad + hit.Area("scrollbar:preview", bar[i])
		}
	}
	return strings.Join(lines, "\n")
}

// dragTo scrolls the section to row y of its scrollbar.
func (c *Preview) dragTo(y int) {
	*c.offset() = widget.ScrollAt(y, c.page, c.maxOff+c.page)
}

// ruleRow is the row rule i starts on in the file drawn w columns wide. The
// first rule's is the top of the file.
func ruleRow(file string, i, w int) int {
	if i == 0 {
		return 0
	}
	row := 0
	for _, line := range strings.Split(file, "\n") {
		// Every rule leads with its name, and anything inside one is deeper.
		if strings.HasPrefix(line, "  - name:") {
			if i == 0 {
				return row
			}
			i--
		}
		row += len(wrapLine(style.SanitizeTerminal(line), w))
	}
	return 0
}

// window is the slice of the section scrolled to. The ceiling and the page are
// recorded here because only the render knows how many rows the section came
// to.
func (c *Preview) window(rows []string, n int) string {
	c.page, c.maxOff = n, 0
	if n < 1 || len(rows) == 0 {
		return ""
	}
	off := c.offset()
	c.maxOff = max(len(rows)-n, 0)
	*off = min(*off, c.maxOff)
	if c.maxOff == 0 {
		return strings.Join(rows, "\n")
	}
	return strings.Join(rows[*off:*off+n], "\n")
}

// samplePayload is the focused rule's sample as indented JSON, the word the
// switch calls it by and the name to head it with: the root the expressions on
// screen are written against.
// Inside an iterator that is the first item under the alias, as mapper itself
// evaluates the source.
func (c *Preview) samplePayload() (word, label, payload string) {
	r := c.s.rule(c.at.Rule)
	if r == nil || r.Sample == nil {
		return "event", "", ""
	}
	word, label = "event", "input payload"
	value := any(r.Sample.Event)
	if c.at.InIter && r.Iterator != nil && r.Iterator.As != "" {
		item, ok := mapping.IteratorItem(c.s.Ctx, *r, r.Sample.Event)
		if !ok {
			return "event", "", ""
		}
		word = style.SanitizeTerminal(r.Iterator.As)
		label, value = r.Iterator.As+" payload", item
	}
	out, _ := json.MarshalIndent(value, "", "  ")
	return word, label, string(out)
}

// diagLocation prefixes a diagnostic with its line, or with nothing when mapper
// could not place it: "line 0" is a place no file has.
func diagLocation(d mapper.Diagnostic) string {
	if d.Position.StartLine < 1 {
		return ""
	}
	return fmt.Sprintf("line %d: ", d.Position.StartLine)
}

// evaluationLines is what the sample evaluates to, in w columns. rows is the
// whole pane's height, which decides whether the tuples can be drawn.
func (c *Preview) evaluationLines(w, rows int) string {
	// An empty document's only diagnostic is that it has no rules yet, which
	// is the thing the screen beside it is inviting the user to fix. A blank
	// mapping has done nothing wrong yet either.
	if len(c.s.Doc.Rules) == 0 || c.s.Quiet {
		return style.Faint.Render(wrapText("tuples appear here as you add rules", w))
	}
	var out []string
	guided, asked := false, false
	for _, d := range c.p.Diagnostics {
		if say := c.s.held(d.Field, d.Message); say != "" {
			if !asked {
				out = append(out, style.Subtitle.Render(wrapText(say, w)))
			}
			asked = true
			continue
		}
		if c.isGuidedDiagnostic(d) {
			if !guided {
				out = append(out, style.Subtitle.Render(wrapText(newRuleGuidance, w)))
			}
			guided = true
			continue
		}
		if say, code, column, ok := expressionFault(d.Message); ok {
			if d.Field != "" {
				say = d.Field + ": " + say
			}
			out = append(out, style.Failure.Render(wrapText(style.SanitizeTerminal(Glyph(icons.I().Cross, say)), w)))
			// Two in, under the words and past the mark.
			out = append(out, "  "+strings.ReplaceAll(pointedAt(code, column, w-2), "\n", "\n  "))
			continue
		}
		line := Glyph(icons.I().Cross, diagLocation(d)+d.Message)
		if d.Field != "" {
			line = Glyph(icons.I().Cross, diagLocation(d)+d.Field+": "+d.Message)
		}
		out = append(out, style.Failure.Render(wrapText(sanitizeKeepingLines(line), w)))
	}
	if c.p.EvalErr != nil {
		out = append(out, style.Failure.Render(
			wrapText(sanitizeKeepingLines(Glyph(icons.I().Cross, c.p.EvalErr.Error())), w)))
	}
	head := len(out)
	if line := c.unmatchedLine(w); line != "" {
		out = append(out, style.Faint.Render(line))
	}
	// Gated on the sample having run cleanly: "0 of 40" over a compile error
	// would read as a measurement rather than as the absence of one, and a
	// sample mapper fails produces no tuples, whatever it built before failing.
	// Over budget is the one failure the line itself explains.
	if c.p.Evaluated && (c.p.OK() || c.p.OverBudget) {
		out = append(out, budgetLine(c.p, w))
	}
	with := func(form goodForm) (string, bool) {
		tuples, ok := c.outputRows(w, form)
		if !ok {
			return "", false
		}
		return strings.Join(slices.Concat(out[:head], tuples, out[head:]), "\n"), true
	}
	if len(out)+len(c.p.Tuples)+len(c.p.Filters) == 0 {
		return style.Faint.Render("no sample event yet")
	}
	// The drawings take at most half the pane, counting the section's header,
	// so the file above them stays readable.
	if s, ok := with(drawnTuple); ok && lipgloss.Height(s)+1 <= rows/2 {
		return s
	}
	s, ok := with(listedTuple)
	if !ok {
		s, _ = with(textTuple)
	}
	return s
}

// outputRows is what the sample produced in one form: under each rule that
// produced any, its name, its own tuples, then each filter operation's lines
// with the tuples it keeps or writes. A preview that is not clean can't be
// split, and is one list in that order.
func (c *Preview) outputRows(w int, form goodForm) ([]string, bool) {
	var out []string
	add := func(ts []language.Tuple) bool {
		rows, ok := c.tupleRows(w, ts, form)
		out = append(out, rows...)
		return ok
	}
	filtered := func(ops []mapper.TupleFilterOperation) bool {
		for _, op := range ops {
			for _, f := range op.Filters {
				out = append(out, lipgloss.NewStyle().Foreground(style.Primary).Render(
					wrapText(style.SanitizeTerminal(Glyph(icons.I().Change,
						fmt.Sprintf("%-6s %s", f.Action, filterSummary(f)))), w)))
			}
			if !add(op.Tuples) {
				return false
			}
		}
		return true
	}
	if c.groups == nil {
		return out, add(c.p.Tuples) && filtered(c.p.Filters)
	}
	name := func(i int) string { return style.SanitizeTerminal(c.s.Doc.Rules[i].Name) }
	for _, g := range c.groups {
		out = append(out, style.Subtitle.Bold(true).Render(ansi.Truncate(name(g.Rule), w, icons.ASCII("…"))))
		for i, t := range g.Tuples {
			if !add([]language.Tuple{t}) {
				return nil, false
			}
			if len(g.Also[i]) == 0 {
				continue
			}
			names := make([]string, len(g.Also[i]))
			for j, r := range g.Also[i] {
				names[j] = name(r)
			}
			out = append(out, style.Faint.Render(wrapText("also from "+strings.Join(names, ", "), w)))
		}
		if !filtered(g.Filters) {
			return nil, false
		}
	}
	return out, add(c.rest)
}

// unmatchedLine counts the rules whose when left the sample out, on one row
// with as many of their names as fit, or is "" when every rule matched.
func (c *Preview) unmatchedLine(w int) string {
	var names []string
	for _, r := range c.p.Rules {
		if r.Status == "skipped" {
			names = append(names, style.SanitizeTerminal(r.Name))
		}
	}
	if len(names) == 0 {
		return ""
	}
	count := icons.ASCII("– ") + mapping.Plural(len(names), "rule") + " did not match"
	for n := len(names); n > 0; n-- {
		line := count + ": " + strings.Join(names[:n], ", ")
		if n < len(names) {
			line += icons.ASCII(", …")
		}
		if lipgloss.Width(line) <= w {
			return line
		}
	}
	return ansi.Truncate(count, w, icons.ASCII("…"))
}

// goodForm is one way to show a good tuple in w columns, and whether it could
// without cutting anything.
type goodForm func(t language.Tuple, w int) (string, bool)

// tupleRows is ts in one form, in their order. It is false when a tuple does
// not fit that form, so that they never mix.
func (c *Preview) tupleRows(w int, ts []language.Tuple, form goodForm) ([]string, bool) {
	var out []string
	for _, t := range ts {
		// A tuple FGA would refuse is not a good one, however cleanly it
		// evaluated, and reads as text with its reason in every form.
		if err := mapping.CheckTuple(t); err != nil {
			out = append(out, style.Failure.Render(wrapText(style.SanitizeTerminal(
				Glyph(icons.I().Cross, tupleLineText(t)+" — "+err.Error())), w)))
			continue
		}
		s, ok := form(t, w)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func actionOf(t language.Tuple) string {
	if t.Action == "" {
		return "write"
	}
	return string(t.Action)
}

func tupleLineText(t language.Tuple) string {
	// An evaluated tuple is built from the user's own event payload.
	return fmt.Sprintf("%-6s %s  %s  %s", actionOf(t), t.User, t.Relation, t.Object)
}

// withCondition is s followed by t's condition, when it has one.
func withCondition(s string, t language.Tuple) string {
	if cond := mapping.ConditionText(t, style.SanitizeTerminal); cond != "" {
		return s + "  " + cond
	}
	return s
}

func tupleRef(t language.Tuple) viz.TupleRef {
	return viz.TupleRef{User: t.User, Relation: t.Relation, Object: t.Object}
}

// actionStyle is green for a write and red for a delete.
func actionStyle(t language.Tuple) lipgloss.Style {
	if t.Action == language.ActionDelete {
		return style.Failure
	}
	return style.Success
}

func drawnTuple(t language.Tuple, w int) (string, bool) {
	card := viz.Tuple(tupleRef(t), w)
	// viz cuts what does not fit. An id may carry a … of its own, so a cut is
	// one more of them than the ids have, or a part of an id gone missing.
	shown, ids := ansi.Strip(card), style.SanitizeTerminal(t.User+t.Relation+t.Object)
	if strings.Count(shown, "…") > strings.Count(ids, "…") {
		return "", false
	}
	for _, part := range strings.FieldsFunc(t.User+":"+t.Object, func(r rune) bool { return r == ':' || r == '#' }) {
		if !strings.Contains(shown, style.SanitizeTerminal(part)) {
			return "", false
		}
	}
	head := withCondition(Glyph(icons.I().Check, actionOf(t)), t)
	return actionStyle(t).Render(wrapText(style.SanitizeTerminal(head), w)) + "\n" + card, true
}

func listedTuple(t language.Tuple, w int) (string, bool) {
	line := actionStyle(t).Render(Glyph(icons.I().Check, fmt.Sprintf("%-6s ", actionOf(t)))) +
		viz.TupleLine(tupleRef(t), math.MaxInt32)
	if cond := withCondition("", t); cond != "" {
		line += actionStyle(t).Render(cond)
	}
	return line, lipgloss.Width(line) <= w
}

func textTuple(t language.Tuple, w int) (string, bool) {
	line := actionStyle(t).Render(Glyph(icons.I().Check, fmt.Sprintf("%-6s", actionOf(t)))) +
		" " + paintPart(style.TupleUser, t.User) + "  " + paintPart(style.TupleRelation, t.Relation) +
		"  " + paintPart(style.TupleObject, t.Object)
	if cond := withCondition("", t); cond != "" {
		line += actionStyle(t).Render(cond)
	}
	return wrapText(line, w), true
}

// paintPart draws one part of a tuple in that part's colour.
func paintPart(c color.Color, s string) string { return viz.Fg(c, style.SanitizeTerminal(s)) }

// paintTuple colours the parts of t where line spells them out, "user relation
// object" and already sanitized. What surrounds them is drawn in around, when
// it is not nil.
func paintTuple(line string, t language.Tuple, around color.Color) string {
	clean := style.SanitizeTerminal
	before, after, ok := strings.Cut(line, clean(t.User)+" "+clean(t.Relation)+" "+clean(t.Object))
	paint := func(s string) string {
		if around == nil || s == "" {
			return s
		}
		return viz.Fg(around, s)
	}
	if !ok {
		return paint(line)
	}
	// The indent stays bare: wrapLine hangs a long line under it.
	text := strings.TrimLeft(before, " ")
	return before[:len(before)-len(text)] + paint(text) + paintPart(style.TupleUser, t.User) + " " +
		paintPart(style.TupleRelation, t.Relation) + " " + paintPart(style.TupleObject, t.Object) + paint(after)
}

// isGuidedDiagnostic reports whether d is mapper's "must contain at least one
// tuple" about a rule that is still new, which the pane words as guidance.
func (c *Preview) isGuidedDiagnostic(d mapper.Diagnostic) bool {
	if d.Message != "must contain at least one tuple" {
		return false
	}
	for i := range c.s.Doc.Rules {
		r := &c.s.Doc.Rules[i]
		ref := fmt.Sprintf("rules[%d].", i)
		if r.Name != "" {
			ref = fmt.Sprintf("rules[%q].", r.Name)
		}
		if isGuided(r) && strings.HasPrefix(d.Field, ref) {
			return true
		}
	}
	return false
}

// budgetLine is the sample's tuple count against mapper's per-event cap. Over
// the cap mapper fails the whole event and reports no tuples at all, so the
// count cannot say it; OverBudget does, and the line turns red. The cap is
// mapper's default, which every ofga command uses; a service running the
// mapping can configure its own.
func budgetLine(p mapping.Preview, w int) string {
	if p.OverBudget {
		return lipgloss.NewStyle().Foreground(style.Red).Render(wrapText(fmt.Sprintf(
			"More than %d tuples. The whole event fails.", mapping.MaxTuples), w))
	}
	return lipgloss.NewStyle().Foreground(style.Faintc).Render(wrapText(fmt.Sprintf(
		"%s, of at most %d per event", mapping.Plural(p.TupleCount(), "tuple"), mapping.MaxTuples), w))
}

func filterSummary(f language.TupleFilter) string {
	var parts []string
	for _, p := range [][2]string{{"user", f.User}, {"relation", f.Relation}, {"object", f.Object}} {
		if p[1] != "" {
			parts = append(parts, p[0]+"="+p[1])
		}
	}
	return strings.Join(parts, " ")
}

// sanitizeKeepingLines strips terminal controls per line, so mapper's
// multi-line errors keep the caret art pointing at the offending column.
func sanitizeKeepingLines(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = style.SanitizeTerminal(lines[i])
	}
	return strings.Join(lines, "\n")
}
