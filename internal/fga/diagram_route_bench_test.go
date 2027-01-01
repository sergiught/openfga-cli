package fga

import "testing"

// BenchmarkLines draws a large model afresh, and steps from one relation to the
// next with everything laid out already.
func BenchmarkLines(b *testing.B) {
	for _, m := range []struct {
		name  string
		graph Graph
	}{{"large", ParseModel(largeModel(b))}, {"stress", ParseModel(stressModel(b))}} {
		rest := DiagramOptions{Width: 138, ViewportHeight: 34, Selected: mostFedType(m.graph)}
		open := rest
		open.Expanded = ExpandAll(m.graph)
		b.Run(m.name+"/rest", func(b *testing.B) {
			for b.Loop() {
				m.graph.RenderDiagramWith(rest)
			}
		})
		b.Run(m.name+"/open", func(b *testing.B) {
			for b.Loop() {
				m.graph.RenderDiagramWith(open)
			}
		})
		b.Run(m.name+"/walk", func(b *testing.B) {
			facts := m.graph.Facts(rest.Selected)
			cache := &DiagramCache{}
			opts := rest
			opts.Plain = true
			m.graph.RenderDiagramCached(cache, opts)
			i := 0
			for b.Loop() {
				opts.Walked = facts[i%len(facts)].Name
				m.graph.RenderDiagramCached(cache, opts)
				i++
			}
		})
	}
}
