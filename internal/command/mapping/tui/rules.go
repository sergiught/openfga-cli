package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// RulesRequest is what the rules hub asks of its host: the actions that leave
// the editor. The hub closes with one and stays where it is, for the host to
// come back to.
type RulesRequest int

const (
	// RequestAdd asks for a new rule, which the host's add-rule fork creates.
	RequestAdd RulesRequest = iota
	// RequestModel asks for the model source.
	RequestModel
	// RequestSave asks for the save dialog.
	RequestSave
	// RequestQuit asks to leave: outright with no rules, or by way of saving.
	RequestQuit
	// RequestTests asks for the tests, which the host shows over the hub.
	RequestTests
)

// rulesHub lists the document's rules, each marked with its worst problem.
type rulesHub struct {
	s    *Session
	list *uilist.List
	// last is the rule the cursor was last seen on, which the preview keeps
	// while a filter matches no rule.
	last int
}

func newRulesHub(s *Session) *rulesHub {
	c := &rulesHub{s: s, list: uilist.New()}
	c.list.HideTitleBar()
	c.list.SetName("rules")
	c.sync()
	return c
}

// OpenRules opens the rules hub, the root of the workspace's rule editing.
func OpenRules(s *Session) *Stack { return newStack(s, newRulesHub(s)) }

// ShowRule opens rule i's hub over the rules hub at the root of st, as enter on
// its row would: for a host that has just created the rule. Whatever was open
// over the rules hub closes.
func ShowRule(st *Stack, i int) {
	h, ok := st.items[0].(*rulesHub)
	if !ok {
		return
	}
	st.items = st.items[:1]
	h.list.ResetFilter()
	h.sync()
	h.list.SelectIndex(i)
	st.items = append(st.items, newRuleSpoke(st.s, Focus{Rule: i}))
}

// sync rebuilds the rows from the document. The marks read lint, Check and every
// sample's check together, so a rule whose sample makes no test is marked here
// and not only when the user tries to save.
func (c *rulesHub) sync() {
	var problems []mapping.Problem
	if !c.s.Quiet {
		problems = append(c.s.withFindings(mapping.Lint(c.s.Doc, c.s.Index)), mapping.CheckSamples(c.s.Ctx, c.s.Doc)...)
	}
	items := make([]uilist.Item, 0, len(c.s.Doc.Rules))
	named := true // after their events, every one of them
	for i, r := range c.s.Doc.Rules {
		// Both halves of a row can be auto-filled from the user's own event
		// payload, so both are sanitized before they reach the screen.
		name := ruleName(r)
		mark := icons.I().Check
		if c.s.Quiet && !r.WritesTuples() && len(r.Filters) == 0 {
			mark = "–" // nothing to judge yet
		}
		if p, ok := worstProblem(problems, i); ok {
			mark = ProblemMark(p)
		}
		n := ruleTuples(r)
		event := "no event"
		if r.Sample != nil && r.Sample.Label != "" {
			event = style.SanitizeTerminal(r.Sample.Label)
		}
		named = named && name == event
		items = append(items, uilist.Item{
			Cells:     []string{paintMark(mark), name, strconv.Itoa(n), event},
			TitleText: fmt.Sprintf("%s %s", mark, name),
			DescText:  ruleRowDesc(name, event, mapping.Plural(n, "tuple")),
			Filter:    name + " " + event,
			ID:        fmt.Sprintf("rule-%d", i),
			Index:     i,
		})
	}
	cols := []uilist.Column{
		{Tint: style.Green}, {Title: "Rule"}, {Title: "Tuples", Tint: style.Muted},
		{Title: "Event", Weight: 1, Drop: 1, Tint: style.Muted},
	}
	if named {
		cols = cols[:3] // the events would repeat the names
		cols[1].Weight = 1
	}
	fillTable(c.list, cols, items, 40)
}

// ruleName is a rule's name as the screen shows it.
func ruleName(r mapping.Rule) string {
	if name := style.SanitizeTerminal(r.Name); name != "" {
		return name
	}
	return "(unnamed)"
}

// ruleRowDesc is a hub row's second line. A rule auto-named after its event would
// say the event twice, so the line keeps only the count then.
func ruleRowDesc(name, event, tuples string) string {
	if name == event {
		return tuples
	}
	return fmt.Sprintf("%s · %s", event, tuples)
}

// worstProblem is the problem that speaks for rule i: a blocking one if there
// is any, otherwise the first warning.
func worstProblem(ps []mapping.Problem, i int) (mapping.Problem, bool) {
	return worstOf(ps, func(p mapping.Problem) bool { return p.Rule == i })
}

// worstOf is the first blocking problem that is about what is asked for, or its
// first warning.
func worstOf(ps []mapping.Problem, about func(mapping.Problem) bool) (mapping.Problem, bool) {
	var warning *mapping.Problem
	for _, p := range ps {
		if !about(p) {
			continue
		}
		if !p.Warning {
			return p, true
		}
		if warning == nil {
			warning = &p
		}
	}
	if warning == nil {
		return mapping.Problem{}, false
	}
	return *warning, true
}

func (c *rulesHub) Update(msg tea.Msg) (component, tea.Cmd) {
	switch msg := msg.(type) {
	case closedMsg:
		added, landing := msg.result.(RuleAdded)
		landing = landing && c.s.rule(added.Index) != nil
		if landing {
			c.list.ResetFilter()
		}
		c.sync()
		// A rule fork lands on the rule it made, as enter on its row would.
		if landing {
			c.list.SelectIndex(added.Index)
			c.s.post(openMsg{c: newRuleSpoke(c.s, Focus{Rule: added.Index})})
		}
		return c, nil
	case tea.KeyPressMsg:
		return c, c.key(msg)
	}
	return c, c.list.Update(msg)
}

func (c *rulesHub) key(k tea.KeyPressMsg) tea.Cmd {
	if c.list.SettingFilter() {
		return c.list.Update(k)
	}
	switch k.String() {
	case "a":
		if c.s.ReadOnly {
			return nil
		}
		c.s.post(doneMsg{result: RequestAdd})
	case "m":
		c.s.post(doneMsg{result: RequestModel})
	case "esc":
		if clearAppliedFilter(c.list) {
			return nil
		}
		c.s.post(doneMsg{result: RequestQuit})
	case "enter":
		if it, ok := c.list.Selected(); ok {
			c.s.post(openMsg{c: newRuleSpoke(c.s, Focus{Rule: it.Index})})
		}
	case "d":
		if c.s.ReadOnly {
			return nil
		}
		if it, ok := c.list.Selected(); ok && it.Index < len(c.s.Doc.Rules) {
			c.s.post(openMsg{c: newConfirmDelete(c.s, it.Index)})
		}
	case "t":
		// The tests open on the highlighted rule, so the preview keeps it.
		if len(c.s.Doc.Rules) > 0 {
			c.s.post(doneMsg{result: RequestTests})
		}
	default:
		return c.list.Update(k)
	}
	return nil
}

func (c *rulesHub) shownList() *uilist.List { return c.list }

func (c *rulesHub) View(width, height int) string {
	sizeTable(c.list, width, height)
	return listOrEmpty(c.list, width, height, c.s.ReadOnly, "No rules yet.",
		"A rule turns one kind of event into tuples.", "a", "add the first one")
}

// Keys leaves out what an empty hub has nothing to act on: offering open,
// delete or save there sends the user to a dialog whose only content is that
// there was nothing to do. Loading a model is still worth offering.
func (c *rulesHub) Keys() []string { return listKeys(c.list, c.baseKeys()) }

func (c *rulesHub) baseKeys() []string {
	if len(c.s.Doc.Rules) == 0 {
		if c.s.ReadOnly {
			return []string{"m model", "esc quit", "? help"}
		}
		return []string{"a add", "m model", "esc quit", "? help"}
	}
	if c.s.ReadOnly {
		return []string{"↵ open", "/ filter", "m model", "t tests", "esc quit", "? help"}
	}
	return []string{"↵ open", "a add", "d delete", "/ filter", "m model", "t tests", "esc quit", "? help"}
}

func (c *rulesHub) brief() string { return "events into tuples" }

func (c *rulesHub) heading() (string, string) {
	// The empty list says it itself, and once is enough.
	if len(c.s.Doc.Rules) == 0 {
		return "Rules", ""
	}
	return "Rules", "each rule turns one kind of event into tuples"
}

func (c *rulesHub) count() string { return rowCount(c.list) }

func (c *rulesHub) help() (string, string) {
	return "Rules", "A rule is one kind of event and the tuples it produces. " +
		"Rules are tried in order; every rule whose `when` matches runs.\n\n" +
		"  when: input.type == \"organization.member.added\"\n\n" +
		"/ filters the rules by name or event. t shows the tests a save writes, run against the rules as they are, and adds your own."
}

// focus is the highlighted rule: the preview follows the cursor. A filter that
// matches nothing highlights no row, and the preview stays where it was rather
// than jumping to the first rule.
func (c *rulesHub) focus() Focus {
	if it, ok := c.list.Selected(); ok {
		c.last = it.Index
	}
	return Focus{Rule: c.last}
}

func (c *rulesHub) filtering() bool { return c.list.SettingFilter() }

func (c *rulesHub) filterView(w int) string { return c.list.FilterView(w) }

func (c *rulesHub) filterApplied() bool { return c.list.FilterApplied() }

// confirmDelete asks before something the user wrote is deleted.
type confirmDelete struct {
	s       *Session
	kind    string
	subject string         // what the item is called on screen; a tuple has its parts instead
	name    string         // a rule's or a test's
	at      Focus          // the rule or iterator a tuple, filter or variable is in
	index   int            // the item's place in its list
	tuple   *mapping.Tuple // a tuple or a filter: its parts take their colours
	drop    func() func()  // removes the item and returns what puts it back
}

// newConfirmDelete asks before rule i is deleted.
func newConfirmDelete(s *Session, i int) *confirmDelete {
	name := ""
	if r := s.rule(i); r != nil {
		name = r.Name
	}
	return &confirmDelete{s: s, kind: "rule", name: name, index: i, subject: cmp.Or(name, "(unnamed)"),
		drop: func() func() { return dropAt(&s.Doc.Rules, i) }}
}

// dropAt removes item i, if there is one, and returns what puts it back. It
// keeps a copy of the item: slices.Delete writes into the list's own array.
func dropAt[T any](items *[]T, i int) func() {
	if i < 0 || i >= len(*items) {
		return nil
	}
	item := (*items)[i]
	*items = slices.Delete(*items, i, i+1)
	return func() { *items = slices.Insert(*items, i, item) }
}

func (c *confirmDelete) Update(msg tea.Msg) (component, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return c, nil
	}
	switch k.String() {
	case "y":
		if put := c.drop(); put != nil {
			d := &deletion{kind: c.kind, name: c.name, at: c.at, index: c.index, put: put}
			c.s.post(deletedMsg{d})
			c.s.post(toastMsg{text: d.deletedToast()})
		}
		c.s.post(doneMsg{})
	case "n", "esc", "enter":
		// enter cancels until the focus is moved: every screen trains it
		// as "go on", so going on out of habit would destroy what the user
		// wrote. Only y deletes on its own.
		c.s.post(doneMsg{})
	}
	return c, nil
}

func (c *confirmDelete) View(width, height int) string {
	clean := style.SanitizeTerminal
	subject := viz.Bold(style.Fg, clean(c.subject))
	if t := c.tuple; t != nil {
		subject = viz.Bold(style.TupleUser, clean(t.User)) + "  " + viz.Bold(style.TupleRelation, clean(t.Relation)) +
			"  " + viz.Bold(style.TupleObject, clean(t.Object))
	}
	return wrapped(subject+"\n\n"+viz.Fg(style.Muted, "The file itself changes when you save."), width, height)
}

func (c *confirmDelete) Keys() []string { return []string{"y delete", "esc cancel"} }

func (c *confirmDelete) heading() (string, string) { return "Delete this " + c.kind + "?", "" }

func (c *confirmDelete) isDialog() {}

// ruleTuples counts a rule's own tuples and its iterator's together, one per
// template. It is a floor rather than a total, since an iterator writes its
// tuples once per item.
func ruleTuples(r mapping.Rule) int {
	n := len(r.Tuples)
	if r.Iterator != nil {
		n += len(r.Iterator.Tuples)
	}
	return n
}
