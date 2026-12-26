package tui

import (
	"fmt"
	"reflect"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// tuplesAt is the slice a tuple editor at at is bound to: a rule's own tuples,
// or its iterator's. nil when there is no rule, or no iterator to hold them.
func tuplesAt(s *Session, at Focus) *[]mapping.Tuple {
	r := s.rule(at.Rule)
	if r == nil {
		return nil
	}
	if at.InIter {
		if r.Iterator == nil {
			return nil
		}
		return &r.Iterator.Tuples
	}
	return &r.Tuples
}

// paintArrow is "relation → object" in the two parts' colours.
func paintArrow(relation, object string) string {
	return paintPart(style.TupleRelation, relation) + " " + viz.Fg(style.Faintc, icons.Arrow()) + " " +
		paintPart(style.TupleObject, object)
}

// tupleList lists a rule's tuples, or its iterator's.
type tupleList struct {
	s    *Session
	at   Focus
	list *uilist.List

	added bool // the form over the list holds a new tuple
}

func newTupleList(s *Session, at Focus) *tupleList {
	c := &tupleList{s: s, at: at, list: uilist.New()}
	c.list.HideTitleBar()
	c.list.SetName("tuples")
	c.list.SetRowLines(3) // who, what on, and what the rule does with it
	c.sync()
	return c
}

// sync rebuilds the rows from the document. SetItems re-applies an active
// filter to the new rows.
func (c *tupleList) sync() {
	ts := tuplesAt(c.s, c.at)
	if ts == nil {
		c.list.SetItems(nil)
		return
	}
	// A tuple with no action of its own takes the rule's, as mapper applies it.
	inherited := "write"
	if r := c.s.rule(c.at.Rule); r != nil && r.Action != "" {
		inherited = r.Action
	}
	items := make([]uilist.Item, 0, len(*ts))
	for i, t := range *ts {
		action := t.Action
		if action == "" {
			action = inherited
		}
		// Templates come from the file or the user's event payloads.
		clean := style.SanitizeTerminal
		title, titleColor := clean(t.User), style.TupleUser
		if title == "" {
			title, titleColor = "(no user)", nil
		}
		items = append(items, uilist.Item{
			Cells:      []string{title, clean(t.Relation), clean(t.Object), clean(action)},
			TitleText:  title,
			TitleColor: titleColor,
			DescText:   paintArrow(t.Relation, t.Object) + "\n" + clean(action),
			Filter:     clean(fmt.Sprintf("%s %s %s", t.User, t.Relation, t.Object)),
			ID:         fmt.Sprintf("tuple-%d", i),
			Index:      i,
		})
	}
	fillTable(c.list, []uilist.Column{
		{Title: "User", Weight: 1},
		{Title: "Relation", Weight: 1, Tint: style.Muted, Lit: style.TupleRelation},
		{Title: "Object", Weight: 1, Tint: style.TupleObject, Bold: true},
		{Title: "Action", Drop: 1, Tint: style.Faintc},
	}, items, 40)
}

func (c *tupleList) Update(msg tea.Msg) (component, tea.Cmd) {
	switch msg := msg.(type) {
	case closedMsg:
		if ts := tuplesAt(c.s, c.at); c.added && ts != nil {
			dropUntouched(c.s, ts, mapping.Tuple{})
		}
		c.added, c.s.fresh = false, nil
		c.sync()
		return c, nil
	case tea.KeyPressMsg:
		return c, c.key(msg)
	}
	return c, c.list.Update(msg)
}

// dropUntouched takes back the last of items when it is still as it was added:
// the user opened a new one and left without typing.
func dropUntouched[T any](s *Session, items *[]T, blank T) {
	if n := len(*items); n > 0 && reflect.DeepEqual((*items)[n-1], blank) {
		*items = (*items)[:n-1]
		s.post(docChangedMsg{})
	}
}

func (c *tupleList) key(k tea.KeyPressMsg) tea.Cmd {
	if c.list.SettingFilter() {
		cmd := c.list.Update(k)
		c.list.ResyncFilter() // A2: enter and d act on the rows the user sees
		return cmd
	}
	ts := tuplesAt(c.s, c.at)
	switch k.String() {
	case "a":
		if ts != nil {
			*ts = append(*ts, mapping.Tuple{})
			c.sync()
			c.s.post(docChangedMsg{})
			c.added = true
			startFresh(c.s, c.at, "tuples", "Type a user, a relation and an object.", func() []mapping.Tuple {
				if ts := tuplesAt(c.s, c.at); ts != nil {
					return *ts
				}
				return nil
			}, len(*ts)-1)
			c.open(len(*ts) - 1)
		}
		return nil
	case "enter":
		if it, ok := c.list.Selected(); ok {
			c.open(it.Index)
		}
		return nil
	case "d":
		if it, ok := c.list.Selected(); ok && ts != nil && it.Index < len(*ts) {
			t := (*ts)[it.Index]
			c.s.post(openMsg{c: &confirmDelete{
				s: c.s, kind: "tuple", tuple: &t, at: c.at, index: it.Index,
				drop: func() func() { return dropAt(ts, it.Index) },
			}})
		}
		return nil
	case "esc":
		if clearAppliedFilter(c.list) {
			return nil
		}
		c.s.post(doneMsg{})
		return nil
	}
	return c.list.Update(k)
}

func (c *tupleList) open(i int) {
	if f := newTupleForm(c.s, c.at, i); f != nil {
		c.s.post(openMsg{c: f})
	}
}

func (c *tupleList) shownList() *uilist.List { return c.list }

func (c *tupleList) View(width, height int) string {
	if ts := tuplesAt(c.s, c.at); ts == nil || len(*ts) == 0 {
		return emptyState(width, height, "No tuples yet.", "A tuple says who has which relation to what.", "a", "add one")
	}
	sizeTable(c.list, width, height)
	return c.list.View()
}

func (c *tupleList) Keys() []string {
	if len(c.list.Model.Items()) == 0 {
		return []string{"a add", "esc back", "? help"}
	}
	return listKeys(c.list, []string{"↵ edit", "a add", "d delete", "esc back", "? help"})
}

// heading tells the rule's own tuples from the iterator's: the two lists are
// otherwise drawn identically.
func (c *tupleList) heading() (string, string) {
	if !c.at.InIter {
		return "Tuples", "The relationships this rule writes or deletes"
	}
	sub := "Written once for each item in the list"
	if r := c.s.rule(c.at.Rule); r != nil && r.Iterator != nil && r.Iterator.Source != "" {
		sub = "Written once for each item in " + style.SanitizeTerminal(r.Iterator.Source)
	}
	return "Iterator tuples", sub
}

func (c *tupleList) count() string { return rowCount(c.list) }

func (c *tupleList) focus() Focus    { return c.at }
func (c *tupleList) filtering() bool { return c.list.SettingFilter() }

func (c *tupleList) filterView(w int) string { return c.list.FilterView(w) }

func (c *tupleList) filterApplied() bool { return c.list.FilterApplied() }

func (c *tupleList) help() (string, string) {
	return "Tuples", "A tuple is one relationship: a user, a relation and an object. " +
		"Wrap an expression in {{ }} to read from the event.\n\n" +
		"  user:alice        member  organization:acme\n" +
		"  group:eng#member  viewer  document:roadmap\n" +
		"    everyone in the group\n" +
		"  user:*            viewer  document:handbook\n" +
		"    every user\n\n" +
		"The relation can be a template too, such as {{ grant.role }}. A tuple's own when skips " +
		"just that tuple, and action delete removes the tuple instead of writing it. A field " +
		"missing from the event fails the whole event; the rule's ? help lists the fallbacks."
}
