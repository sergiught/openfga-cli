package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A click on the selected row never puts its details away, and shows them when
// they are hidden.
func TestAPressOnTheSelectedRowShowsItsDetails(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		for sec, row := range map[section]string{secTuples: "row:tuples:0", secChanges: "row:changes:0"} {
			m := seeded(t, sec, size[0], size[1])
			m.compact, m.detailFull = false, false
			m.resize()
			for range 3 {
				m = clickID(t, m, row)
				if m.splitNarrow() && m.detailFull {
					break // the panel is over the list
				}
				require.True(t, m.panelShown(), "%s at %v\n%s", sectionNames[sec], size, seen(m))
			}
			assert.True(t, m.panelShown(), "%s at %v\n%s", sectionNames[sec], size, seen(m))
		}
	}

	m := seeded(t, secTuples, 150, 42)
	m.compact = true
	m.resize()
	m = clickID(t, m, "row:tuples:0")
	assert.True(t, m.panelShown(), "a press on the selected row opens the hidden panel\n%s", seen(m))
}

// A completion offered alone is taken by a press on its line or on the letters
// drawn after what was typed.
func TestALoneCompletionTakesAPress(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		open := func() Model {
			m := playground(t, size[0], size[1])
			m.graph = *dslGraph(t, groupModel)
			m.storeID = "st"
			m = press(t, press(t, press(t, m, "4"), "a"), "tab")
			require.Equal(t, formWriteTuple, m.formKind)
			require.NotNil(t, m.form)
			for _, r := range "vie" {
				m = press(t, m, string(r))
			}
			require.Equal(t, []string{"viewer"}, m.form.Completions())
			return m
		}
		m := open()
		x, y := screenAt(t, m, "viewer · ")
		assert.Equal(t, "viewer", clickAt(m, x+len("viewer · "), y).form.Values()[1], "the line at %v\n%s", size, seen(m))
		m = open()
		x, y = screenAt(t, m, "viewer")
		assert.Equal(t, "viewer", clickAt(m, x+4, y).form.Values()[1], "the ghost at %v\n%s", size, seen(m))
	}
}
