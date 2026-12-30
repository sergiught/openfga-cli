package playground

// The relation panel says what leads to one relation: its cost, what a tuple
// can name, the relations that bring it and what uses it.

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
)

// panelRow is one row of the relation panel. to is where ↵ or a click leads, "" when nowhere: "team#member".
// lead is the place, from 1, of the thing the row is part of among those that
// lead somewhere; to is on the first row of a thing only, lead on all of them.
type panelRow struct {
	text string
	to   string
	lead int
}

// relationSheet is the rows being drawn.
type relationSheet struct {
	typ   string // the type of the explained relation, not said again
	self  string // the explained relation, which leads nowhere from its own panel
	w, at int    // at counts down to the chosen row
	leads int
	rows  []panelRow
}

// relationRows draws an explanation w cells wide. at is the chosen row's place among those with a to, -1 for none. rows is the height there is: Used by shows only what is left.
func relationRows(e fga.Explanation, w, rows, at int) []panelRow {
	s := &relationSheet{typ: e.Type, self: e.Type + "#" + e.Relation, w: w, at: at}
	s.cost(e)
	if len(e.Sources) > 0 {
		s.heading("A tuple can give it to", style.Faintc)
		for _, src := range e.Sources {
			s.source(src)
		}
	}
	if len(e.Steps) > 0 {
		title := "It comes with"
		switch {
		case e.Needs == 2:
			title = "It needs both"
		case e.Needs > 2:
			title = "It needs all of"
		case len(e.Sources) > 0:
			title = "It also comes with"
		}
		s.heading(title, style.Faintc)
		s.tree(e.Steps, "", false)
	}
	if len(e.Never) > 0 {
		s.heading("But never with", style.Amber)
		s.tree(e.Never, "", true)
	}
	s.usedBy(e.UsedBy, rows)
	return s.rows
}

// add appends the lines of one thing: the first leads to to, and all of them
// are filled when it is the chosen one.
func (s *relationSheet) add(to string, lines ...string) {
	chosen, lead := false, 0
	if to == s.self {
		to = ""
	}
	if to != "" {
		chosen = s.at == 0
		s.at--
		s.leads++
		lead = s.leads
	}
	for i, line := range lines {
		line = ansi.Truncate(line, s.w, "…")
		if chosen {
			line = chosenRow(line, s.w)
		}
		row := panelRow{text: line, lead: lead}
		if i == 0 {
			row.to = to
		}
		s.rows = append(s.rows, row)
	}
}

// chosenRow fills a row as a selected one is in every list. Mono has no fill,
// so it reverses the row.
func chosenRow(line string, w int) string {
	if tint := style.SelectionTint(true); tint != nil {
		return style.ReadableRows(line, w, tint)
	}
	return lipgloss.NewStyle().Reverse(true).Render(style.GlassRows(ansi.Strip(line), w))
}

func (s *relationSheet) heading(title string, c color.Color) {
	s.add("", "")
	s.add("", paint(c, title))
}

func paint(c color.Color, text string) string {
	return lipgloss.NewStyle().Foreground(c).Render(text)
}

// beside puts items at the right edge of the row that starts with head. Those
// that do not fit go to rows below that start with under: together when one row
// holds them, else one each.
func (s *relationSheet) beside(head, under string, items ...string) []string {
	const gap = 2
	under = ansi.Truncate(under, s.w/2, "") // a deep tree still leaves room
	room := s.w - lipgloss.Width(under)
	right := func(start, end string) string {
		return start + strings.Repeat(" ", max(1, s.w-lipgloss.Width(start)-lipgloss.Width(end))) + end
	}
	fits := func(end string) bool { return lipgloss.Width(head)+gap+lipgloss.Width(end) <= s.w }
	all := strings.Join(items, paint(style.Faintc, ", "))
	switch {
	case len(items) == 0:
		return []string{head}
	case fits(all):
		return []string{right(head, all)}
	}
	lines := []string{head}
	if lipgloss.Width(all) <= room {
		items = []string{all}
	} else if len(items) > 1 && fits(items[0]) {
		lines[0], items = right(head, items[0]), items[1:]
	}
	for _, item := range items {
		if lipgloss.Width(item) <= room {
			lines = append(lines, right(under, item))
			continue
		}
		// Wrapped pieces read from the left, not from the edge.
		for line := range strings.SplitSeq(style.WrapID(item, room), "\n") {
			lines = append(lines, under+line)
		}
	}
	return lines
}

// wrap puts text after lead. What does not fit goes to rows below that start
// with under.
func (s *relationSheet) wrap(lead, under, text string) []string {
	if lipgloss.Width(lead)+lipgloss.Width(text) <= s.w {
		return []string{lead + text}
	}
	under = ansi.Truncate(under, s.w/2, "") // as in beside
	room := s.w - max(lipgloss.Width(lead), lipgloss.Width(under))
	var lines []string
	for piece := range strings.SplitSeq(style.WrapID(text, room), "\n") {
		lines = append(lines, lead+piece)
		lead = under
	}
	return lines
}

// cost is the first row: what the relation costs, and why when that grows.
func (s *relationSheet) cost(e fga.Explanation) {
	mark, c := fga.Relation{Weight: e.Weight, Recursive: e.Recursive}.CostMark()
	words := "cheap, 1 lookup"
	switch mark {
	case '∞':
		words = "grows with your data"
	case '●':
		words = fmt.Sprintf("costly, %d lookups in a row", e.Weight)
	case '◉':
		words = fmt.Sprintf("moderate, %d lookups in a row", e.Weight)
	}
	head := paint(c, string(mark)) + " " + paint(style.Muted, words)
	if mark != '∞' || e.Cause == "" {
		s.add("", head)
		return
	}
	s.add(e.Cause, s.beside(head, "", paint(style.Faintc, safeText(e.Cause))+" "+paint(style.Amber, "↻"))...)
}

// sourceName is what a tuple can name, in green or, for everyone, amber.
func sourceName(src fga.Source, green color.Color) string {
	name := safeText(src.Type)
	switch {
	case src.Everyone:
		return paint(style.Amber, "every "+name)
	case src.Relation != "":
		name += "#" + safeText(src.Relation)
	}
	return paint(green, name)
}

func condition(src fga.Source) string {
	if src.Condition == "" {
		return ""
	}
	return paint(style.Violet, "if ") + paint(style.Fg, safeText(src.Condition))
}

// sourceTo is the relation a source names, "" for a type.
func sourceTo(src fga.Source) string {
	if src.Relation == "" {
		return ""
	}
	return src.Type + "#" + src.Relation
}

// source is one row of what a tuple can name on the relation itself.
func (s *relationSheet) source(src fga.Source) {
	lines := s.wrap(paint(style.Green, "← "), "  ", sourceName(src, style.Green))
	last := len(lines) - 1 // of the name
	if cond := condition(src); cond != "" {
		if lipgloss.Width(lines[last])+1+lipgloss.Width(cond) <= s.w {
			lines[last] += " " + cond
		} else {
			lines = append(lines, s.wrap("  ", "  ", cond)...)
		}
	}
	if src.Everyone {
		all := paint(style.Faintc, safeText(src.Type)+":*")
		lines = slices.Replace(lines, last, last+1, s.beside(lines[last], "", all)...)
	}
	s.add(sourceTo(src), lines...)
}

// tree draws steps under pre. What is taken away has no = or ⇡ of its own.
func (s *relationSheet) tree(steps []fga.Step, pre string, never bool) {
	for i, step := range steps {
		branch, under := "├ ", "│ "
		if i == len(steps)-1 {
			branch, under = "└ ", "  "
		}
		below := pre + under + "  "
		if len(step.Kids) > 0 {
			below = pre + under + "│ "
		}
		s.step(step, paint(style.Subtle, pre+branch), paint(style.Subtle, below), never)
		s.tree(step.Kids, pre+under, false)
	}
}

// step draws one step after its branch of the tree, with under before any row
// it needs below.
func (s *relationSheet) step(step fga.Step, branch, under string, never bool) {
	// What a tuple can name, a step's own colour of green being quieter than
	// that of the relation's.
	green := style.Blend(style.Green, style.BgPanel, 0.25)
	var sources []string
	for _, src := range step.Sources {
		name := sourceName(src, green)
		if cond := condition(src); cond != "" {
			name += " " + cond
		}
		sources = append(sources, name)
	}

	var head []string
	var to string
	split := false           // the sources take a row each, so no row of theirs is all of them
	var items, rest []string // rest are whole rows that follow
	switch {
	case step.Relation != "":
		lead := branch
		if !never {
			if step.From != "" {
				lead += paint(style.Amber, "⇡ ")
			} else {
				lead += paint(style.Cyan, "= ")
			}
		}
		name := safeText(step.Relation)
		if step.Qualified {
			name = safeText(step.Type) + "#" + name
		}
		head = s.wrap(lead, under, paint(style.Primary, name))
		if step.From != "" {
			from := paint(style.Violet, "from ") + paint(style.Fg, safeText(step.From))
			if last := len(head) - 1; lipgloss.Width(head[last])+1+lipgloss.Width(from) <= s.w {
				head[last] += " " + from
			} else {
				head = append(head, s.wrap(under, under, from)...)
			}
		}
		to, items = step.Type+"#"+step.Relation, sources
		switch {
		case step.Again:
			items = []string{paint(style.Faintc, "and so on up")}
		case step.Above:
			items = []string{paint(style.Faintc, "as above")}
		case step.Needs > 0:
			items = []string{needsWords(step.Needs)}
		}
	case len(sources) > 0: // the rule's own tuple, inside a group
		lead := branch + paint(green, "← ")
		all := strings.Join(sources, paint(style.Faintc, ", "))
		// One row for them all, unless one of several is a relation to follow.
		followed := len(sources) > 1 && slices.ContainsFunc(step.Sources, func(src fga.Source) bool { return src.Relation != "" })
		if !followed && lipgloss.Width(lead)+lipgloss.Width(all) <= s.w {
			head = []string{lead + all}
			if len(step.Sources) == 1 {
				to = sourceTo(step.Sources[0])
			}
			break
		}
		split = len(sources) > 1
		for i, source := range sources { // one to a row, under the name
			if i > 0 {
				s.add(to, head...)
				lead = under
			}
			head, to = s.wrap(lead, under, source), sourceTo(step.Sources[i])
		}
	default:
		head = []string{branch + needsWords(step.Needs)}
	}

	if step.Except != "" {
		text := "except " + safeText(step.Except)
		if last := len(head) - 1; !split && lipgloss.Width(head[last])+1+lipgloss.Width(text) <= s.w {
			head[last] += " " + paint(style.Amber, text)
		} else {
			for line := range strings.SplitSeq(style.WrapID(text, max(s.w/2, s.w-lipgloss.Width(under))), "\n") {
				rest = append(rest, under+paint(style.Amber, line))
			}
		}
	}
	last := len(head) - 1
	s.add(to, slices.Concat(head[:last], s.beside(head[last], under, items...), rest)...)
}

// needsWords is what a group of steps asks for.
func needsWords(n int) string {
	switch {
	case n == 2:
		return paint(style.Violet, "needs both")
	case n > 2:
		return paint(style.Violet, fmt.Sprintf("needs all %d", n))
	}
	return paint(style.Faintc, "any of these")
}

// usedBy lists the relations built on this one in the rows that are left, the
// last of them saying how many more there are. With none left it takes two, which
// the panel scrolls to.
func (s *relationSheet) usedBy(users []fga.RelationRef, height int) {
	if len(users) == 0 {
		return
	}
	room := max(2, height-len(s.rows)-2) // less the blank row and the heading
	s.heading("Used by", style.Faintc)
	shown := users
	if len(users) > room {
		shown = users[:room-1]
	}
	for _, u := range shown {
		name := safeText(u.Relation)
		if u.Type != s.typ {
			name = safeText(u.Type) + "#" + name
		}
		s.add(u.Type+"#"+u.Relation, "  "+paint(style.Primary, style.CutMiddle(name, s.w-2)))
	}
	if more := len(users) - len(shown); more > 0 {
		s.add("", paint(style.Faintc, fmt.Sprintf("  %d more", more)))
	}
}
