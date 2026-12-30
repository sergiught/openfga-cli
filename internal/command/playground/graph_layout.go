package playground

import (
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

// The most types laid out while the screen waits, and in the cost view, which
// has a card for each, relations. A larger model is laid out off the main loop.
const (
	graphOffLoop = 40
	costOffLoop  = 60
)

// largeModel is whether the view on show is laid out off the main loop.
func (m Model) largeModel() bool {
	relations := 0
	for _, t := range m.graph.Types {
		relations += len(t.Relations)
	}
	return len(m.graph.Types) > graphOffLoop || m.graphView == 1 && relations > costOffLoop
}

// A layout wanted for longer than graphNoteAfter is said to be under way, in
// the note keyed graphNote.
const (
	graphNoteAfter = 150 * time.Millisecond
	graphNote      = "graph-layout"
)

type graphWaitMsg struct{ n int }

// noteLayoutWait keeps the note on a layout up for as long as one is wanted.
// It returns the pause before the note, when a wait has just begun.
func (m *Model) noteLayoutWait() tea.Cmd {
	wanted := m.section == secModel && m.graphWant != nil && !m.graphStale && len(m.graph.Types) > 0
	if wanted == m.graphAwaited {
		return nil
	}
	m.graphAwaited = wanted
	if !wanted {
		m.toasts.Drop(graphNote)
		return nil
	}
	m.graphWaits++
	n := m.graphWaits
	return tea.Tick(graphNoteAfter, func(time.Time) tea.Msg { return graphWaitMsg{n} })
}

// noteLayout puts up the note on the wait that is still on.
func (m *Model) noteLayout(msg graphWaitMsg) {
	if m.graphAwaited && msg.n == m.graphWaits {
		// The command that would expire the note is left unrun: it goes when
		// the layout is no longer wanted.
		m.toasts.PushKeyed(graphNote, toast.Info, "Laying out the graph…")
	}
}

// layoutKey is what a layout was made for: one that arrives for anything else
// is dropped.
type layoutKey struct {
	types      *fga.TypeNode
	view, w, h int
	theme      string
	light      bool
	// The panel is open: the cards say less.
	plain bool
	// The open cards, and the type whose lines alone are drawn.
	open, focus string
}

type graphLaidMsg struct {
	key   layoutKey
	cache *fga.DiagramCache
}

// staleGraph starts the model pane afresh; showGraph lays it out once the
// Model section shows it.
func (m *Model) staleGraph() {
	m.initGraphState()
	m.graphStale = true
	m.graphVP.SetContent(m.renderGraph())
	m.resetGraphScroll()
}

// showGraph lays out a graph on show that has no layout for what it should
// look like: here for a small model, in a command for a large one.
func (m *Model) showGraph() tea.Cmd {
	note := m.noteLayoutWait()
	if m.section != secModel || m.graphVP.Width() == 0 || len(m.graph.Types) == 0 {
		return nil
	}
	if !m.graphStale {
		// renderGraph drew a large model's old layout and left word of the one
		// it wants.
		if m.graphWant == nil {
			return nil
		}
		return tea.Batch(m.layoutCmd(*m.graphWant), note)
	}
	// The placeholder stands under the diagram's legend, whose rows the layout
	// must not count on.
	m.graphVP.SetContent(m.renderGraph())
	if !m.largeModel() || m.graph.Holds(m.graphCache, m.graphView == 1, m.graphOpts()) {
		m.layOut()
		return nil
	}
	return m.layoutCmd(m.graphOpts())
}

// layoutCmd makes the layout for opts, one at a time for a model: while one is
// out nothing is started, and what is wanted when it is back is made then.
func (m *Model) layoutCmd(opts fga.DiagramOptions) tea.Cmd {
	key := m.layoutKey(opts)
	if m.graphLaying.types == key.types {
		return nil
	}
	m.graphLaying = key
	// What the layout takes from the theme is read here, on the loop.
	var lay func() *fga.DiagramCache
	if m.graphView == 1 {
		lay = m.graph.PrepareWeighted(opts.From)
	} else {
		lay = m.graph.PrepareDiagram(opts)
	}
	return func() tea.Msg { return graphLaidMsg{key: key, cache: lay()} }
}

func (m *Model) layoutKey(opts fga.DiagramOptions) layoutKey {
	key := layoutKey{types: &m.graph.Types[0], view: m.graphView, theme: style.Active.Name, light: style.IsLight()}
	if m.graphView == 1 {
		// The cost view is laid out the same in any pane and for any type.
		return key
	}
	key.w, key.h, key.plain = opts.Width, opts.ViewportHeight, opts.Plain
	var open strings.Builder
	for _, t := range m.graph.Types {
		if opts.Expanded[t.Name] {
			open.WriteString(t.Name + " ")
		}
	}
	key.open = open.String()
	if opts.FocusEdges {
		key.focus = opts.Selected
	}
	return key
}

// graphLaid takes a layout made off the loop, unless what it was made for has
// been left meanwhile; showGraph then starts another.
func (m *Model) graphLaid(msg graphLaidMsg) {
	if m.graphLaying == msg.key {
		m.graphLaying = layoutKey{}
	}
	if len(m.graph.Types) == 0 {
		return
	}
	switch {
	case m.graphStale:
		if msg.key != m.layoutKey(m.graphOpts()) {
			return
		}
		m.graphCache.Take(msg.cache)
		m.layOut()
	case m.graphWant != nil:
		if msg.key != m.layoutKey(*m.graphWant) {
			return
		}
		m.graphCache.Take(msg.cache)
		// An E still owes its move, unless the person has moved since.
		if m.graphReveal == m.graphPlace() {
			m.graphVP.SetContent(m.renderGraph())
			m.graphVP.SetXOffset(m.graphVP.XOffset())
			m.revealAfterAll()
			return
		}
		// So does an opened card.
		widened := m.graphWidened == m.graphPlace()
		m.graphWidened = graphPlace{}
		m.landGraph()
		if b, ok := m.cardBounds(m.graphSel); ok && widened {
			m.revealGraphColumns(b)
		}
	}
}

// landGraph puts a layout made off the loop in the place of the old picture,
// and leaves the person where they are: a scroll in flight goes on, and a pan
// stays. The view moves only as far as the selected card did.
func (m *Model) landGraph() {
	moving := m.clock.Moving("graph")
	at, to := float64(m.graphVP.YOffset()), float64(m.graphVP.YOffset())
	if moving {
		at, to = m.clock.Value("graph"), m.graphTarget
	}
	old, had := m.cardBounds(m.graphSel)
	head := m.graphHeaderHeight()
	// The screen row the card has once the view is where it is going.
	row := head + old.Y - int(math.Round(to))
	body := m.renderGraph()
	b, ok := m.cardBounds(m.graphSel)
	if had && ok {
		m.graphTop = row - (b.Y - m.graphLead())
		m.graphHeld = true
		body = m.renderGraph()
		b, _ = m.cardBounds(m.graphSel)
	}
	x := m.graphVP.XOffset()
	m.graphVP.SetContent(body)
	if !had || !ok {
		m.graphVP.SetXOffset(x)
		return
	}
	m.graphVP.SetXOffset(x + b.X - old.X)
	d := float64(m.graphHeaderHeight() + b.Y - head - old.Y)
	// A legend that grew must not come down over a title that was in view.
	keep := func(was, now float64) float64 {
		if math.Round(was) <= float64(old.Y) {
			now = min(now, float64(b.Y))
		}
		return m.clampGraphRow(now)
	}
	at0, to0 := at, to
	at, to = keep(at, at+d), keep(to, to+d)
	m.graphTarget = to
	m.graphVP.SetYOffset(int(math.Round(at)))
	if !moving || at != at0 || to != to0 {
		m.clock.Jump("graph", at)
		if moving {
			// The frames that carried the scroll so far carry it on.
			m.clock.SetTarget("graph", to)
		}
	}
}

// clampGraphRow keeps a scroll row on the diagram.
func (m *Model) clampGraphRow(y float64) float64 {
	return min(max(0, y), float64(m.graphMaxOffset()))
}

// layOut draws the stale graph, from the cache when that holds its layout.
func (m *Model) layOut() {
	m.graphStale = false
	body := m.renderGraph()
	m.graphVP.SetContent(body)
	m.openGraph(body)
}
