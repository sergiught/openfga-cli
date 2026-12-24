package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
)

// deletion is the last delete, while it can still be taken back. Any other
// change to the document forgets it, so put and index stay exact.
type deletion struct {
	kind, name string
	at         Focus // the rule or iterator a tuple, filter or variable was in
	index      int
	put        func() // puts a copy of the item back at index
}

// undoHint is the footer's offer while there is something to undo.
const undoHint = "u undo"

// toastNameWidth keeps a long rule or test name from filling the screen.
const toastNameWidth = 32

// what is the deleted item's kind, with its name when it has one to show.
func (d *deletion) what() string {
	name := strings.Join(strings.Fields(style.SanitizeTerminal(d.name)), " ")
	if name == "" {
		return d.kind
	}
	return d.kind + " " + ansi.Truncate(name, toastNameWidth, "…")
}

func (d *deletion) deletedToast() string { return "deleted " + d.what() + icons.ASCII(" · "+undoHint) }

// restorer is a list that items are deleted from. restored is the list and the
// row's ID when d was deleted from it, nil when it was not.
type restorer interface {
	restored(d *deletion) (*uilist.List, string)
}

func (c *rulesHub) restored(d *deletion) (*uilist.List, string) {
	if d.kind != "rule" {
		return nil, ""
	}
	return c.list, fmt.Sprintf("rule-%d", d.index)
}

func (c *testList) restored(d *deletion) (*uilist.List, string) {
	if d.kind != "test" {
		return nil, ""
	}
	return c.list, testID(d.index, true)
}

func (c *tupleList) restored(d *deletion) (*uilist.List, string) {
	if d.kind != "tuple" || d.at != c.at {
		return nil, ""
	}
	return c.list, fmt.Sprintf("tuple-%d", d.index)
}

func (c *filterList) restored(d *deletion) (*uilist.List, string) {
	if d.kind != "filter" || d.at != c.at {
		return nil, ""
	}
	return c.list, fmt.Sprintf("filter-%d", d.index)
}

func (c *varList) restored(d *deletion) (*uilist.List, string) {
	if d.kind != "variable" || d.at != c.at {
		return nil, ""
	}
	return c.list, fmt.Sprintf("var-%d", d.index)
}

// ruleBound is a component of the Rules pane that holds its rule by number.
type ruleBound interface{ boundTo() *Focus }

func (c *eventPick) boundTo() *Focus   { return &c.at }
func (c *filterList) boundTo() *Focus  { return &c.at }
func (c *filterForm) boundTo() *Focus  { return &c.at }
func (c *iterHub) boundTo() *Focus     { return &c.at }
func (c *iterForm) boundTo() *Focus    { return &c.at }
func (c *pathPicker) boundTo() *Focus  { return &c.at }
func (c *ruleSpoke) boundTo() *Focus   { return &c.at }
func (c *actionPick) boundTo() *Focus  { return &c.at }
func (c *triggerForm) boundTo() *Focus { return &c.at }
func (c *tupleList) boundTo() *Focus   { return &c.at }
func (c *varList) boundTo() *Focus     { return &c.at }
func (c *varForm) boundTo() *Focus     { return &c.at }

// makeRoom moves c past the item about to be put back, if it holds a later one.
// Only what was opened over the list since the delete can: an editor that takes
// no u itself, or a form under a path picker, which takes no text.
func (d *deletion) makeRoom(p pane, c component) {
	var n *int
	switch c := c.(type) {
	case *testEditor:
		if d.kind == "test" {
			n = &c.idx
		}
	case *filterForm:
		if d.kind == "filter" && c.at == d.at {
			n = &c.idx
		}
	case *varForm:
		if d.kind == "variable" && c.at == d.at {
			n = &c.idx
		}
	}
	if b, ok := c.(ruleBound); ok && d.kind == "rule" && p == paneRules {
		n = &b.boundTo().Rule
	}
	if n != nil && *n >= d.index {
		*n++
	}
}

// undoable reports whether u undoes a delete now. A field or a filter keeps u
// for itself, and nothing changes behind a dialog, an overlay or the "too
// small" screen.
func (w *workspace) undoable() bool {
	return w.sess.undo != nil && !w.sess.ReadOnly && w.overlay == nil && !w.tooSmall() &&
		!w.typing() && !w.stacks[w.active].Dialog()
}

// undo takes back the last delete.
func (w *workspace) undo() tea.Cmd {
	d := w.sess.undo
	w.sess.undo = nil
	for p, st := range w.stacks {
		// A question left open in another pane is about rows that now move.
		if _, ok := st.top().(*confirmDelete); ok {
			st.items = st.items[:len(st.items)-1]
			st.gen++
		}
		for _, c := range st.items[1:] {
			d.makeRoom(pane(p), c)
		}
	}
	d.put()
	cmds := []tea.Cmd{w.changed(), w.toast("restored "+d.what(), false)}
	if !w.paneHidden() {
		st := w.stacks[w.active]
		cmd, out := st.Resume()
		cmds = append(cmds, w.finish(w.active, cmd, out))
		if r, ok := st.top().(restorer); ok {
			if l, id := r.restored(d); l != nil {
				l.SelectID(id) // a filter that hides it keeps the cursor where it was
			}
		}
		w.follow()
	}
	return tea.Batch(cmds...)
}
