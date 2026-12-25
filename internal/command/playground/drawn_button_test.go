package playground

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// A key of Tuple Queries is in the status row unless its button is drawn: a
// short pane has no room for some, or for any.
func TestAKeyIsLeftOutOnlyWhileItsButtonIsDrawn(t *testing.T) {
	for _, w := range []int{150, 85, 60} {
		for h := 9; h <= 20; h++ {
			for _, ctx := range []bool{false, true} {
				m := queryAt(t, w, h, ctx, "user:anne", "viewer", "document:roadmap")
				tm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", ms: 3,
					vals: [3]string{"user:anne", "viewer", "document:roadmap"}})
				m = tm.(Model)
				for _, editing := range []bool{true, false} {
					m.editing = editing
					if !editing {
						m.qform.Blur()
					}
					body, hints := m.queryBody(), m.statusKeys()
					for _, a := range m.actionsAt(inBody) {
						if editing && (a.key != "ctrl+s" || m.enterRuns()) || a.label == "" {
							continue
						}
						id := a.button().ID
						if id == "" {
							id = "key:" + a.key
						}
						assert.True(t, hit.Has(body, id) || slices.Contains(hints, a.hint()),
							"%dx%d context %v editing %v: no button and no %q in %v", w, h, ctx, editing, a.hint(), hints)
					}
				}
			}
		}
	}
}
