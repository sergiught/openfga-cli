package playground

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
)

// graphOffLoop is the most types laid out while the screen waits; a larger
// model is laid out off the main loop.
const graphOffLoop = 40

// doubleClick is how soon a second press on a card makes a pair with the first.
const doubleClick = 500 * time.Millisecond

type cardPress struct {
	typ string
	at  time.Time
}

type shutCardMsg struct{ press cardPress }

// layoutKey is what a layout was made for: one that arrives for anything else
// is dropped.
type layoutKey struct {
	types      *fga.TypeNode
	view, w, h int
	theme      string
	light      bool
}

type graphLaidMsg struct {
	key   layoutKey
	cache *fga.DiagramCache
}

// staleGraph starts the model pane afresh; showGraph lays it out once the
// Model section shows it.
func (m *Model) staleGraph() {
	m.initGraphState()
	m.lastCard = cardPress{}
	m.graphStale = true
	m.graphVP.SetContent(m.renderGraph())
	m.resetGraphScroll()
}

// showGraph lays out a stale graph that is on show: here for a small model, in
// a command for a large one.
func (m *Model) showGraph() tea.Cmd {
	if !m.graphStale || m.section != secModel || m.graphVP.Width() == 0 || len(m.graph.Types) == 0 {
		return nil
	}
	// The placeholder stands under the diagram's legend, whose rows the layout
	// must not count on.
	m.graphVP.SetContent(m.renderGraph())
	if len(m.graph.Types) <= graphOffLoop || m.graph.Holds(m.graphCache, m.graphView == 1, m.graphOpts()) {
		m.layOut()
		return nil
	}
	key := m.layoutKey()
	if m.graphLaying == key {
		return nil
	}
	m.graphLaying = key
	// What the layout takes from the theme is read here, on the loop.
	var lay func() *fga.DiagramCache
	if m.graphView == 1 {
		lay = m.graph.PrepareWeighted()
	} else {
		lay = m.graph.PrepareDiagram(m.graphOpts())
	}
	return func() tea.Msg { return graphLaidMsg{key: key, cache: lay()} }
}

func (m *Model) layoutKey() layoutKey {
	w, _ := m.sh.MainSize()
	return layoutKey{types: &m.graph.Types[0], view: m.graphView, w: w, h: m.graphBodyHeight(), theme: style.Active.Name, light: style.IsLight()}
}

// graphLaid takes a layout made off the loop, unless the model, the view or the
// pane changed meanwhile; showGraph then starts another.
func (m *Model) graphLaid(msg graphLaidMsg) {
	if m.graphLaying == msg.key {
		m.graphLaying = layoutKey{}
	}
	if !m.graphStale || len(m.graph.Types) == 0 || msg.key != m.layoutKey() {
		return
	}
	m.graphCache.Take(msg.cache)
	m.layOut()
}

// layOut draws the stale graph, from the cache when that holds its layout.
func (m *Model) layOut() {
	m.graphStale = false
	body := m.renderGraph()
	m.graphVP.SetContent(body)
	m.openGraph(body)
}
