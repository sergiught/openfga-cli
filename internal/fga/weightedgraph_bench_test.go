package fga

import "testing"

// BenchmarkCostLines lays out the cost view of large models. The playground does
// that on its main loop for a model of few types, however many lines it has.
func BenchmarkCostLines(b *testing.B) {
	for _, name := range []string{"large", "stress"} {
		g := buildWeightedGraph(fixtureModel(b, name+"_model.fga"))
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				boxes, _, edges := g.toBoxes()
				routeCost(boxes, edges)
			}
		})
	}
}
