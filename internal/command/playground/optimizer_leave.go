package playground

import (
	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/optimize/benchfmt"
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

// quit is leaving the program.
func (m Model) quit() (tea.Model, tea.Cmd) {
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
	// These take keys before a question does, so they give way to it.
	m.pal, m.helpOpen = nil, false
	m.confirm = &confirmAction{
		title:  title,
		action: action,
		detail: benchfmt.Plural(n, "accepted rewrite") + were + " not written to a new model version.",
		run: func(m *Model) tea.Cmd {
			m.stopOptimizer()
			nm, cmd := do(*m)
			*m = nm.(Model)
			return cmd
		},
	}
	return m, nil
}
