package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// Stack is a host's handle on a pile of components: the top one has the
// keyboard, and the ones under it are where closing goes back to.
type Stack struct {
	s     *Session
	items []component
	// gen changes whenever the top does, so a command's result can tell
	// whether the component that issued it is still the one on top.
	gen int
}

// boundMsg is what a command a component returned produced, bound to the
// stack and the generation it was issued in. It reaches that component while
// it is still on top, and nothing else: a list's late filter matches handed
// to the list under it would replace that list's rows.
type boundMsg struct {
	st  *Stack
	gen int
	msg tea.Msg
}

// Toast is a line a component asked the host to show.
type Toast struct {
	Text string
	Err  bool
}

// Outcome is what one Update settled that the host has to act on.
type Outcome struct {
	// Changed reports that a component edited the document.
	Changed bool
	// Toasts are the lines components asked for, in order.
	Toasts []Toast
	// Requests are what components asked of the host, in order, that leave the
	// stack as it is.
	Requests []any
	// Closed reports that the root asked to close. The stack never pops its
	// root: whoever opened the stack decides what closing means.
	Closed bool
	// Result is what the root closed with.
	Result any
}

func newStack(s *Session, root component) *Stack {
	return &Stack{s: s, items: []component{root}}
}

// Update hands msg to the top component, then settles everything posted while
// it ran — including what handling those posts posts in turn — before
// returning, so the next key always reaches the component now on top.
func (st *Stack) Update(msg tea.Msg) (tea.Cmd, Outcome) {
	if b, ok := msg.(boundMsg); ok {
		if b.st != st || b.gen != st.gen {
			return nil, Outcome{} // its component has closed or been covered
		}
		msg = b.msg
	}
	cmd := st.send(msg)
	var out Outcome
	// settle fills out, so it runs before out is read: a return statement
	// leaves the order between the two unspecified.
	settled := st.settle(&out)
	return tea.Batch(cmd, settled), out
}

// Press is a press on a region the top component drew. It settles and returns
// like Update.
func (st *Stack) Press(h hit.Hit) (ClickResult, tea.Cmd, Outcome) {
	res, cmd := pressComponent(st.top(), h)
	cmd = st.bind(cmd) // before settling, which may change the top
	var out Outcome
	settled := st.settle(&out)
	return res, tea.Batch(cmd, settled), out
}

// FilterTyping is whether the top component's filter box is taking input.
func (st *Stack) FilterTyping() bool {
	f, ok := st.top().(filterable)
	return ok && f.filtering()
}

// Typed is whether closing the top component would lose what was typed in it.
func (st *Stack) Typed() bool {
	if t, ok := st.top().(interface{ typed() bool }); ok {
		return t.typed()
	}
	f := formOf(st.top())
	return f != nil && f.Dirty()
}

// Resume tells the top component it is on top again after the host showed
// something over the whole stack, so it re-reads the document. It settles and
// returns like Update.
func (st *Stack) Resume() (tea.Cmd, Outcome) {
	var out Outcome
	cmd := st.send(closedMsg{})
	settled := st.settle(&out)
	return tea.Batch(cmd, settled), out
}

// Init starts the root component's work, such as focusing a text area. A root
// may open its first child here (see ruleFork), so what it posted is settled
// too. A root's Init may only open children: anything else it posts (a change,
// a toast, a request) is dropped with the Outcome.
func (st *Stack) Init() tea.Cmd {
	var cmd tea.Cmd
	if c, ok := st.items[0].(initer); ok {
		cmd = st.bind(c.Init())
	}
	var out Outcome
	return tea.Batch(cmd, st.settle(&out))
}

func (st *Stack) send(msg tea.Msg) tea.Cmd {
	top := len(st.items) - 1
	c, cmd := st.items[top].Update(msg)
	st.items[top] = c
	return st.bind(cmd)
}

// bind wraps cmd so what it produces comes back as a boundMsg for the
// component on top now. Like tagged, it opens a batch and lets quit through.
func (st *Stack) bind(cmd tea.Cmd) tea.Cmd { return bindAt(st, st.gen, cmd) }

func bindAt(st *Stack, gen int, cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		switch msg := cmd().(type) {
		case nil, tea.QuitMsg:
			return msg
		case tea.BatchMsg:
			out := make(tea.BatchMsg, len(msg))
			for i, c := range msg {
				out[i] = bindAt(st, gen, c)
			}
			return out
		default:
			return boundMsg{st: st, gen: gen, msg: msg}
		}
	}
}

func (st *Stack) settle(out *Outcome) tea.Cmd {
	var cmds []tea.Cmd
	for len(st.s.posted) > 0 {
		msg := st.s.posted[0]
		st.s.posted = st.s.posted[1:]
		switch m := msg.(type) {
		case docChangedMsg:
			out.Changed, st.s.undo = true, nil
		case deletedMsg:
			out.Changed, st.s.undo = true, m.d
		case toastMsg:
			out.Toasts = append(out.Toasts, Toast{Text: m.text, Err: m.err})
		case requestMsg:
			out.Requests = append(out.Requests, m.what)
		case openMsg:
			cmds = append(cmds, st.push(m.c))
		case doneMsg:
			if len(st.items) == 1 {
				out.Closed, out.Result = true, m.result
				continue
			}
			st.items = st.items[:len(st.items)-1]
			st.gen++
			cmds = append(cmds, st.send(closedMsg(m)))
		}
	}
	return tea.Batch(cmds...)
}

// Root closes all but the root, unless the top holds text being typed, and
// returns like Update.
func (st *Stack) Root() (tea.Cmd, Outcome) {
	if len(st.items) == 1 || st.Typing() {
		return nil, Outcome{}
	}
	st.items = st.items[:1]
	st.gen++
	return st.Resume()
}

// push opens c on top of the stack from outside, as an openMsg posted from
// inside would, and returns c's Init when it has one.
func (st *Stack) push(c component) tea.Cmd {
	st.items = append(st.items, c)
	st.gen++
	if i, ok := c.(initer); ok {
		return st.bind(i.Init())
	}
	return nil
}

func (st *Stack) top() component { return st.items[len(st.items)-1] }

// Depth is how many components are open.
func (st *Stack) Depth() int { return len(st.items) }

// View renders the top component.
func (st *Stack) View(width, height int) string { return st.top().View(width, height) }

// Keys is the top component's hints.
func (st *Stack) Keys() []string { return st.top().Keys() }

// Heading is the top component's title and subtitle.
func (st *Stack) Heading() (title, subtitle string) {
	if h, ok := st.top().(headed); ok {
		return h.heading()
	}
	return "", ""
}

// Titles names every open component, bottom first, for a breadcrumb.
func (st *Stack) Titles() []string {
	out := make([]string, 0, len(st.items))
	for _, c := range st.items {
		if h, ok := c.(headed); ok {
			// A component with no title of its own, like the fork under its
			// children, is not a hop.
			if title, _ := h.heading(); title != "" {
				out = append(out, title)
			}
		}
	}
	return out
}

// Help is the top component's ? overlay, when it has one.
func (st *Stack) Help() (title, body string, ok bool) {
	if h, ok := st.top().(helped); ok {
		title, body = h.help()
		return title, body, true
	}
	return "", "", false
}

// Filtering reports whether the top component's list filter is taking input.
func (st *Stack) Filtering() bool {
	f, ok := st.top().(filterable)
	return ok && f.filtering()
}

// FilterApplied reports whether the top component is a list with a filter kept,
// where esc clears the filter before it goes back.
func (st *Stack) FilterApplied() bool {
	f, ok := st.top().(filterApplied)
	return ok && f.filterApplied()
}

// Filter draws the top list's filter in at most w cells, "" while none is
// typed; nil when the top component has no list to filter.
func (st *Stack) Filter() func(w int) string {
	if l := listOf(st.top()); l != nil && len(l.Model.Items()) == 0 {
		return nil // / does nothing on an empty list
	}
	if l, ok := st.top().(filterViewer); ok {
		return l.filterView
	}
	return nil
}

// Typing reports whether the top component takes text: a form, a paste box, a
// typed path, or a list whose filter is being set. The host's single-key
// bindings must reach it instead.
func (st *Stack) Typing() bool {
	if t, ok := st.top().(typer); ok && t.typing() {
		return true
	}
	return st.Filtering()
}

// Dialog reports whether the top component is a dialog.
func (st *Stack) Dialog() bool {
	_, ok := st.top().(dialog)
	return ok
}

// Focus is the rule the top component edits, when it edits one.
func (st *Stack) Focus() (Focus, bool) {
	if f, ok := st.top().(focused); ok {
		return f.focus(), true
	}
	return Focus{}, false
}

// holdsNewRule says the stack has an add-rule fork with input in it: an event
// picked, or text in the paste box above the fork. Dropping it would lose
// that. A paste box with no fork below it is ctrl+e on a rule that exists.
func (st *Stack) holdsNewRule() bool {
	fork := false
	for _, c := range st.items {
		switch c := c.(type) {
		case *ruleFork:
			if c.inRecipe {
				return true
			}
			fork = true
		case *eventPaste:
			if fork && c.area.Value() != "" {
				return true
			}
		}
	}
	return false
}

// holdsPaste says some paste box in the stack has text in it. Dropping the
// stack would lose what was typed, whether or not a rule is being added.
func (st *Stack) holdsPaste() bool {
	for _, c := range st.items {
		switch p := c.(type) {
		case *eventPaste:
			if p.area.Value() != "" {
				return true
			}
		case *applyPaste:
			if p.area.Value() != "" {
				return true
			}
		}
	}
	return false
}
