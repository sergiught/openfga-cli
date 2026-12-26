package tui

import tea "charm.land/bubbletea/v2"

const leaveFormFirst = "esc leaves this form first, and what you typed in it is lost."

// toRoot is a press on the section already open: it goes back to the section's
// list. A form on the way that keeps what is typed as it goes is left as esc
// leaves it; one that would drop it stays, and says how to leave.
func (w *workspace) toRoot(p pane) tea.Cmd {
	st := w.stacks[p]
	var cmds []tea.Cmd
	// Bounded: a form and a box opened over it take an esc or two each.
	for range 6 {
		if st.Depth() == 1 || !st.Typing() {
			break
		}
		switch st.top().(type) {
		case *tupleForm, *triggerForm, *varForm, *filterForm, *iterForm:
		default:
			if st.Typed() {
				return tea.Batch(append(cmds, w.toast(leaveFormFirst, false))...)
			}
		}
		cmd, out := st.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		cmds = append(cmds, w.tag(p, cmd), w.settle(p, out))
	}
	// Leaving a form can put a question, which going on up would drop.
	if _, asking := st.top().(*confirm); !asking {
		cmd, out := st.Root()
		cmds = append(cmds, w.tag(p, cmd), w.settle(p, out))
	}
	w.follow()
	return tea.Batch(cmds...)
}
