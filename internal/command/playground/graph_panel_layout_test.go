package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/fga"
)

// A layout made before the panel opened has the other cards, so it is dropped.
func TestALayoutForTheOtherPanelStateIsNotTaken(t *testing.T) {
	m := largeModel(t)
	opts := m.graphOpts()
	closed := msgFor(m, opts)

	opts.Plain = true
	m.graphWant = &opts
	n := m.graphCache.Layouts()
	m.graphLaid(closed)
	assert.Equal(t, n, m.graphCache.Layouts())
}

// msgFor is the arrival of the layout made for opts.
func msgFor(m Model, opts fga.DiagramOptions) graphLaidMsg {
	return graphLaidMsg{key: m.layoutKey(opts), cache: m.graph.PrepareDiagram(opts)()}
}
