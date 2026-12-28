package playground

import (
	"fmt"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
)

// BenchmarkRedraw is the cost of one frame in a large window.
func BenchmarkRedraw(b *testing.B) {
	tuples := make([]openfga.Tuple, 500)
	for i := range tuples {
		tuples[i].Key = openfga.TupleKey{User: fmt.Sprintf("user:person-%d", i), Relation: "viewer", Object: fmt.Sprintf("document:roadmap-%d", i/3)}
	}
	for _, c := range []struct {
		name string
		keys []string
	}{
		{"tuples", []string{"4"}},
		{"model", []string{"3"}},
		{"dialog", []string{"4", "a"}},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.Setenv("OPENFGA_CONFIG", filepath.Join(b.TempDir(), "config.toml"))
			m := newTestModel()
			for _, msg := range []tea.Msg{tea.WindowSizeMsg{Width: 200, Height: 60}, tuplesLoadedMsg{tuples: tuples}} {
				m, _ = m.Update(msg)
			}
			for _, k := range c.keys {
				m, _ = m.Update(key(k))
			}
			b.ReportAllocs()
			for b.Loop() {
				_ = m.View()
			}
		})
	}
}
