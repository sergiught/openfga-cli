package playground

import (
	"maps"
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
	if len(m.graph.Types) <= graphOffLoop {
		m.layOut()
		return nil
	}
	// The placeholder stands under the diagram's legend, whose rows the layout
	// must not count on.
	m.graphVP.SetContent(m.renderGraph())
	key := m.layoutKey()
	if m.graphLaying == key {
		return nil
	}
	m.graphLaying = key
	g, view, opts := m.graph, m.graphView, m.graphOpts()
	opts.Expanded = maps.Clone(opts.Expanded)
	opts.Anim, opts.Mark = nil, nil
	return func() tea.Msg {
		cache := &fga.DiagramCache{}
		if view == 1 {
			g.RenderWeightedCached(cache)
		} else {
			g.RenderDiagramCached(cache, opts)
		}
		return graphLaidMsg{key: key, cache: cache}
	}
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
	*m.graphCache = *msg.cache
	m.layOut()
}

// layOut draws the stale graph, from the cache when that holds its layout.
func (m *Model) layOut() {
	m.graphStale = false
	body := m.renderGraph()
	m.graphVP.SetContent(body)
	m.openGraph(body)
}
