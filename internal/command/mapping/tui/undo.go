package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
)

// deletion is the last delete, or edit of an expected tuple, while it can still be taken back. Any other
// change to the document forgets it, so put and index stay exact.
type deletion struct {
	kind, name string
	at         Focus // the rule or iterator a tuple, filter or variable was in
	index      int
	test       int    // the test an expected tuple is of
	edited     bool   // the item was changed in place, not removed
	put        func() // puts a copy of the item back at index
}

// expectedTuple is the kind of an edited expected tuple.
const expectedTuple = "expected tuple"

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

func (d *deletion) deletedToast() string {
	did := "deleted "
	if d.edited {
		did = "changed "
	}
	return did + d.what() + icons.ASCII(" · "+undoHint)
}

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

// holdsDeleted is whether d was deleted from, or changed in, what c shows. An
// iterator and an expected tuple are not rows of a list: they have the
// iterator's own screen and the test's.
func holdsDeleted(c component, d *deletion) bool {
	switch h := c.(type) {
	case *iterHub:
		return d.kind == "iterator" && d.at == h.at
	case *testEditor:
		return d.kind == expectedTuple && d.test == h.idx
	}
	r, ok := c.(restorer)
	if !ok {
		return false
	}
	l, _ := r.restored(d)
	return l != nil
}

// undoKey keys the delete's toast, so that it can be taken down.
const undoKey = "undo"

// listIn is where in st the screen d was deleted from is, -1 when it is not
// there.
func (d *deletion) listIn(st *Stack) int {
	return slices.IndexFunc(st.items, func(c component) bool { return holdsDeleted(c, d) })
}

func isForm(c component) bool {
	t, ok := c.(typer)
	return ok && t.typing()
}

// undoable reports whether u undoes a delete now. A field or a filter keeps u
// for itself, and nothing changes behind a dialog, an overlay or the "too
// small" screen. Undo closes what is over the list, so it waits while that
// holds a form: its values would be lost, or bring back what was undone.
func (w *workspace) undoable() bool {
	if w.sess.undo == nil || w.sess.ReadOnly || w.overlay != nil || w.tooSmall() ||
		w.typing() || w.stacks[w.active].Dialog() {
		return false
	}
	for _, st := range w.stacks {
		if i := w.sess.undo.listIn(st); i >= 0 && slices.ContainsFunc(st.items[i+1:], isForm) {
			return false
		}
	}
	return true
}

// forgetUndo drops the last delete and the toast that offers to undo it.
func (w *workspace) forgetUndo() {
	w.sess.undo = nil
	w.toasts.Drop(undoKey)
}

// undo takes back the last delete. It goes back to the list first: what was
// opened over it holds rows by number, and the numbers are about to move.
func (w *workspace) undo() tea.Cmd {
	d := w.sess.undo
	w.forgetUndo()
	for _, st := range w.stacks {
		if i := d.listIn(st); i >= 0 && i < len(st.items)-1 {
			st.items = st.items[:i+1]
			st.gen++
		}
	}
	d.put()
	cmds := []tea.Cmd{w.changed(), w.done("restored " + d.what())}
	for p, st := range w.stacks {
		i := d.listIn(st)
		if i < 0 && (pane(p) != w.active || w.paneHidden()) {
			continue
		}
		cmd, out := st.Resume()
		cmds = append(cmds, w.finish(pane(p), cmd, out))
		if i < 0 {
			continue
		}
		if r, ok := st.items[i].(restorer); ok {
			// A filter that hides the row keeps the cursor where it was.
			l, id := r.restored(d)
			l.SelectID(id)
		}
	}
	w.follow()
	return tea.Batch(cmds...)
}
