package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// checkView lists the findings for the document on screen. The host feeds it;
// it computes nothing itself.
type checkView struct {
	s         *Session
	list      *uilist.List
	findings  []mapping.Finding
	model     string
	modelPath string
	missing   []string
	uses      []mapping.RelationUse
	unknown   int // tuples whose type or relation is only known when they run
	width     int // the width the rows were last cut for; 0 before the first View
}

func newCheckView(s *Session) *checkView {
	l := uilist.New()
	l.SetName("check")
	l.HideTitleBar()
	l.SetCompact(true)
	return &checkView{s: s, list: l}
}

// set replaces the rows. model is the model's label ("" when there is none),
// modelPath the model file in use ("" for a store), missing the types the
// mapping writes that the model lacks, uses and unknown what
// mapping.RelationUses says of the model.
func (c *checkView) set(fs []mapping.Finding, model, modelPath string, missing []string,
	uses []mapping.RelationUse, unknown int) {
	c.findings, c.model, c.modelPath, c.missing = fs, model, modelPath, missing
	c.uses, c.unknown = uses, unknown
	c.rebuild()
}

// minMessage is how many columns of its message a row keeps when it is cut.
const minMessage = 20

// rebuild lays the rows out for c.width.
func (c *checkView) rebuild() {
	fs := c.findings
	items := make([]uilist.Item, 0, len(fs))
	for i, f := range fs {
		rule, field := "document", ""
		if f.Rule < 0 && f.Line > 0 {
			rule, field = fmt.Sprintf("line %d:%d", f.Line, f.Column), style.SanitizeTerminal(f.Field)
		} else if f.Rule < 0 && f.Field != "" {
			rule = style.SanitizeTerminal(f.Field)
		}
		if f.Rule >= 0 {
			// The field names the subject of mapper's own messages; the
			// section is all that is left of an evaluation finding's.
			rule = c.ruleName(f.Rule)
			if field = style.SanitizeTerminal(mapping.FieldInRule(f.Field)); field == "" {
				field = f.Section
			}
		}
		msg := style.SanitizeTerminal(f.Message)
		text := fitRow(rule, field, msg, c.width)
		// A failed expression leads its row: after the names it would be cut.
		if say, _, _, ok := expressionFault(f.Message); ok {
			if field != "" {
				rule += icons.ASCII(" › ") + field
			}
			text = say + " — " + rule
		}
		items = append(items, uilist.Item{TitleText: text, Filter: text, ID: fmt.Sprintf("finding-%d", i), Index: i})
	}
	c.list.SetItems(items)
}

// fitRow words a row "rule › field — message". When width is known and the row
// would not fit, the field is cut first, from the middle, then the rule name,
// so that the message keeps at least minMessage columns.
func fitRow(rule, field, msg string, width int) string {
	row := func(r, f string) string {
		if f != "" {
			r += icons.ASCII(" › ") + f
		}
		return r + " — " + msg
	}
	if width <= 0 {
		return row(rule, field)
	}
	// The list keeps three columns: the selection bar, its padding, and one more.
	room := width - 3 - 3 - min(lipgloss.Width(msg), minMessage)
	full := lipgloss.Width(rule)
	if field != "" {
		full += 3 + lipgloss.Width(field)
	}
	if full <= room {
		return row(rule, field)
	}
	if field != "" {
		if fr := room - lipgloss.Width(rule) - 3; fr >= 1 {
			return row(rule, middleCut(field, fr))
		}
		field = "…"
		room -= 4
	}
	return row(middleCut(rule, max(room, 1)), field)
}

// middleCut shortens s to w columns with a middle "…", keeping the longer half
// at the start, where a field's name is.
func middleCut(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	if w <= 1 {
		return "…"
	}
	// Cut by columns, not runes: a wide character takes two. Truncate drops
	// one its cut would split; TruncateLeft keeps it, so it cuts once more.
	head, tail := w/2, (w-1)/2 // head + tail + 1 = w
	sw := lipgloss.Width(s)
	end := ansi.TruncateLeft(s, sw-tail, "")
	for cut := sw - tail + 1; lipgloss.Width(end) > tail; cut++ {
		end = ansi.TruncateLeft(s, cut, "")
	}
	return ansi.Truncate(s, head, "") + "…" + end
}

func (c *checkView) ruleName(i int) string {
	if r := c.s.rule(i); r != nil {
		if name := style.SanitizeTerminal(r.Name); name != "" {
			return name
		}
	}
	return fmt.Sprintf("rule %d", i+1)
}

// checkBadge is the sidebar badge: how many findings, a tick when the file is
// clean against a model, a dash when there is nothing to check against.
func checkBadge(fs []mapping.Finding, hasModel bool) string {
	switch {
	case len(fs) > 0:
		return fmt.Sprintf("%s %d", icons.I().Cross, len(fs))
	case hasModel:
		return icons.I().Check
	}
	return "–"
}

func (c *checkView) Update(msg tea.Msg) (component, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return c, c.list.Update(msg)
	}
	if c.list.SettingFilter() {
		return c, c.list.Update(k)
	}
	switch k.String() {
	case "esc":
		clearAppliedFilter(c.list)
	case "m":
		c.s.post(doneMsg{result: RequestModel})
	case "enter":
		if it, ok := c.list.Selected(); ok && it.Index < len(c.findings) {
			if f := c.findings[it.Index]; f.Rule >= 0 {
				c.s.post(doneMsg{result: Jump{Rule: f.Rule, Section: f.Section, Field: mapping.FieldInRule(f.Field)}})
			}
		}
	default:
		return c, c.list.Update(k)
	}
	return c, nil
}

func (c *checkView) shownList() *uilist.List { return c.list }

func (c *checkView) View(width, height int) string {
	if width != c.width {
		c.width = width
		c.rebuild()
	}
	var block []string
	if len(c.missing) > 0 {
		// Keep the findings at least a few rows; a short pane trims the type
		// list, never the instruction that fixes it.
		limit := max(height-3, 1)
		for shown := len(c.missing); ; shown-- {
			block = strings.Split(lipgloss.NewStyle().Width(width).Render(c.lacks(shown)), "\n")
			if len(block) <= limit || shown == 0 {
				break
			}
		}
		if len(block) > limit {
			block = block[:limit]
		}
	}
	body := height - len(block)
	if len(block) > 0 {
		body-- // a blank line between
	}
	var top string
	if len(c.findings) == 0 {
		verdict := c.empty()
		if lipgloss.Width(verdict) > width {
			verdict = lipgloss.NewStyle().Width(width).Render(verdict) // so its rows are counted
		}
		lines := strings.Split(verdict, "\n")
		lines = append(lines, c.coverage(width, body-len(lines))...)
		top = windowAround(lines, 0, max(body, 1))
	} else {
		c.list.SetSize(width, max(body, 1))
		top = c.list.View()
	}
	if len(block) == 0 {
		return top
	}
	lines := strings.Split(top, "\n")
	if len(lines) > body {
		lines = lines[:max(body, 0)]
	}
	for len(lines) < body {
		lines = append(lines, "")
	}
	return strings.Join(append(append(lines, ""), block...), "\n")
}

// coverage is the rows under the verdict showing which relations the mapping
// writes, at most room of them: whole types only, and none unless the heading,
// the meter and a type fit.
func (c *checkView) coverage(width, room int) []string {
	if c.model == "" || len(c.uses) == 0 {
		return nil
	}
	written := 0
	var types []string
	byType := map[string][]mapping.RelationUse{}
	ticked := map[string]bool{}
	for _, u := range c.uses { // by type, then name
		if byType[u.Type] == nil {
			types = append(types, u.Type)
		}
		byType[u.Type] = append(byType[u.Type], u)
		if u.Written {
			written++
			ticked[u.Type] = true
		}
	}
	// The types the mapping writes come first.
	slices.SortStableFunc(types, func(a, b string) int {
		switch {
		case ticked[a] == ticked[b]:
			return 0
		case ticked[a]:
			return -1
		}
		return 1
	})

	tail := fmt.Sprintf(" %d of %d", written, len(c.uses))
	meter := viz.Meter(float64(written)/float64(len(c.uses)), max(min(width-len(tail), 24), 1), style.Green) + tail
	out := []string{"", style.Subtitle.Render(ansi.Truncate("Relations this mapping writes", width, "…")), meter}
	var last []string
	if c.unknown > 0 {
		text := fmt.Sprintf("%d tuples choose their type or relation when they run", c.unknown)
		if c.unknown == 1 {
			text = "1 tuple chooses its type or relation when it runs"
		}
		for _, l := range wrapLine(text, width) {
			last = append(last, style.Faint.Render(l))
		}
	}
	room -= len(out)
	names := make([]string, len(types))
	nameW := 0
	for i, typ := range types {
		names[i] = ansi.Truncate(style.SanitizeTerminal(typ), max(width/2-2, 1), "…")
		nameW = max(nameW, lipgloss.Width(names[i]))
	}
	rows := make([][]string, len(types))
	for i, typ := range types {
		rows[i] = typeRow(names[i], nameW, byType[typ], width)
	}
	// The count of tuples gives way before the first type does.
	if first := len(rows[0]) + min(len(rows)-1, 1); room-len(last) < first {
		last = nil
	}
	room -= len(last)
	shown := 0
	for used := 0; shown < len(rows); shown++ {
		used += len(rows[shown])
		more := 0
		if shown+1 < len(rows) {
			more = 1
		}
		if used+more > room {
			break
		}
	}
	if shown == 0 {
		return nil
	}
	for _, r := range rows[:shown] {
		out = append(out, r...)
	}
	if more := len(rows) - shown; more > 0 {
		out = append(out, style.Faint.Render(fmt.Sprintf("… %s", mapping.Plural(more, "more type"))))
	}
	return append(out, last...)
}

// typeRow is a type and its relations, the written ones ticked, wrapped
// between relations under the first one. name is padded to nameW, so the
// relations of every type start in one column.
func typeRow(name string, nameW int, uses []mapping.RelationUse, width int) []string {
	head := name + strings.Repeat(" ", nameW-lipgloss.Width(name)+2)
	indent := strings.Repeat(" ", lipgloss.Width(head))
	var rows []string
	row := head
	for i, u := range uses {
		mark := "·"
		if u.Written {
			mark = viz.Fg(style.Green, icons.I().Check)
		}
		item := ansi.Truncate(mark+" "+style.SanitizeTerminal(u.Relation), max(width-len(indent), 1), "…")
		if !u.Written {
			item = style.Faint.Render(item)
		}
		switch {
		case i == 0:
			row += item
		case lipgloss.Width(row)+2+lipgloss.Width(item) <= width:
			row += "  " + item
		default:
			rows = append(rows, row)
			row = indent + item
		}
	}
	return append(rows, row)
}

// lacks words the missing-types block, naming the first shown types.
func (c *checkView) lacks(shown int) string {
	names := make([]string, 0, shown+1)
	for _, m := range c.missing[:shown] {
		names = append(names, style.SanitizeTerminal(m))
	}
	if more := len(c.missing) - shown; more > 0 {
		names = append(names, fmt.Sprintf("… (%d more)", more))
	}
	text := "The model lacks: " + strings.Join(names, ", ") + "."
	if c.modelPath != "" {
		text += " Add them to " + style.SanitizeTerminal(c.modelPath) + ", then push it with 'ofga model write'."
	}
	return text
}

func (c *checkView) empty() string {
	muted := style.Subtitle
	if c.model == "" {
		return muted.Render("– No model: only mapper's checks ran (m to choose one).")
	}
	return style.AllowedBadge.Render(icons.I().Check+" NO PROBLEMS") + "\n" + muted.Render("the mapping can be used\n"+
		"every type and relation it names is in "+style.SanitizeTerminal(c.model))
}

func (c *checkView) Keys() []string {
	keys := []string{"m model"}
	if len(c.findings) > 0 {
		keys = append([]string{"↵ open", "/ filter"}, keys...)
	}
	return listKeys(c.list, append(keys, "esc back"))
}

func (c *checkView) heading() (string, string) {
	if c.model == "" {
		return "Check", "without a model, only the mapping itself is checked"
	}
	return "Check", "against " + style.SanitizeTerminal(c.model)
}

func (c *checkView) count() string { return rowCount(c.list) }

func (c *checkView) help() (string, string) {
	return "Check", "Everything wrong with the mapping as it stands, and the model types it " +
		"writes that the model lacks. With no findings, it also lists the model's relations and ticks " +
		"the ones the mapping writes. ↵ opens the rule a finding belongs to, / filters the findings, " +
		"and m chooses the model they are checked against."
}

func (c *checkView) filtering() bool { return c.list.SettingFilter() }

func (c *checkView) filterApplied() bool { return c.list.FilterApplied() }

func (c *checkView) filterView(w int) string { return c.list.FilterView(w) }
