package playground

import (
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/optimize/benchfmt"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// unwritten is how many rewrites are accepted in a review and not written; a
// write in flight is writing them.
func (m Model) unwritten() int {
	if m.opt.view != optReview || m.modelApplying {
		return 0
	}
	return len(m.opt.accepted)
}

// leaving does what takes the review off the screen, asking first when that
// would drop accepted rewrites.
func (m Model) leaving(do func(Model) (tea.Model, tea.Cmd)) (tea.Model, tea.Cmd) {
	return m.askDrop("Discard the accepted rewrites?", "Discard", do)
}

const quitToast = "quit-while-writing"

// writeOnItsWay is whether a write other than a model's waits for its answer. A
// model's has a question of its own in quit.
func (m Model) writeOnItsWay() bool {
	return m.tupleMutating || m.assertionsWriting || m.storeCreating || m.storeDeleting || m.leftWrites > 0
}

// leaveWrites is called when what the writes are for is left. They still run, and
// quitting would cut them off.
func (m *Model) leaveWrites(running ...*bool) {
	for _, r := range running {
		if *r {
			m.leftWrites++
			*r = false
		}
	}
}

// writeEnded takes in that a write was answered: the running one, or one that
// was left.
func (m *Model) writeEnded(running *bool, left bool) {
	if left {
		m.leftWrites = max(0, m.leftWrites-1)
	} else {
		*running = false
	}
}

// quit is leaving the program. Every way out comes through here, so that it asks
// first about edits and about a write that is on its way.
func (m Model) quit() (tea.Model, tea.Cmd) {
	if m.writeOnItsWay() && !m.quitWarned {
		m.quitWarned = true
		said := "A write is still on its way."
		// Else the next one asks about what would be lost, unless a question is up.
		if m.confirm != nil || !m.modelEdited() && !m.modelApplying && m.unwritten() == 0 {
			said += " ctrl+c again quits."
		}
		return m, m.toasts.PushKeyed(quitToast, toast.Warn, said)
	}
	if edited := m.modelEdited(); edited || m.modelApplying {
		// Quitting leaves a request that was sent with the server, and ends the
		// copy that was to follow it.
		leaving := "If you quit, it may still be written."
		if m.applyCopies {
			leaving += " The assertions may then not be copied."
		}
		q := &confirmAction{
			title:  "Quit and lose the edits?",
			action: "Quit",
			run:    func(*Model) tea.Cmd { return tea.Quit },
		}
		if edited {
			q.detail, q.edits = m.editsDetail(leaving), true
		} else {
			q.title = "Quit while the model is being written?"
			q.detail, q.writing = "The new version is being written. "+leaving, true
		}
		m.ask(q)
		return m, nil
	}
	return m.askDrop("Quit and lose the accepted rewrites?", "Quit",
		func(m Model) (tea.Model, tea.Cmd) { return m, tea.Quit })
}

func (m Model) askDrop(title, action string, do func(Model) (tea.Model, tea.Cmd)) (tea.Model, tea.Cmd) {
	n := m.unwritten()
	if n == 0 {
		return do(m)
	}
	were := " were"
	if n == 1 {
		were = " was"
	}
	m.ask(&confirmAction{
		title:  title,
		action: action,
		detail: benchfmt.Plural(n, "accepted rewrite") + were + " not written to a new model version.",
		run: func(m *Model) tea.Cmd {
			m.stopOptimizer()
			nm, cmd := do(*m)
			*m = nm.(Model)
			return cmd
		},
	})
	return m, nil
}

// ask puts q on screen. The palette, the help and an error dialog take keys
// before a question does, so they give way to it.
func (m *Model) ask(q *confirmAction) {
	m.closePalette()
	m.helpOpen, m.formErr, m.errScroll = false, "", 0
	m.confirm = q
}
