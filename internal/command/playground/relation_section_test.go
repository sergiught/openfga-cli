package playground

// An open relation belongs to the Model section: elsewhere the panel, its keys
// and the footer are that section's own.

import (
	"testing"

	openfga "github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func TestAnOpenRelationStaysInTheModelSection(t *testing.T) {
	for _, size := range [][2]int{{141, 38}, {80, 24}} {
		m := press(t, githubOpen(t, size[0], size[1]), "enter")
		require.True(t, m.relationOpen())
		m = feed(t, m, tuplesLoadedMsg{gen: m.tuplesGen, tuples: []openfga.Tuple{
			{Key: openfga.TupleKey{User: "user:zed", Relation: "reader", Object: "repo:one"}},
		}})
		m = keys(t, m, "4")
		require.Equal(t, secTuples, m.section)

		assert.False(t, m.relationOpen(), "%v", size)
		assert.Contains(t, seen(m), "user:zed", "%v: the list", size)
		assert.NotContains(t, seen(m), "esc close", "%v", size)

		in := keys(t, m, "tab")
		if size[0] == 80 {
			assert.True(t, in.detailShown(), "tab opens the tuple's detail")
		} else {
			assert.True(t, in.panelFocused(), "tab moves into the Tuples panel")
		}
		out := keys(t, in, "esc")
		assert.False(t, out.detailShown(), "%v", size)
		assert.False(t, out.panelFocused(), "%v", size)
		assert.Equal(t, shell.FocusSidebar, keys(t, m, "esc").focus, "%v: esc", size)

		back := keys(t, out, "3")
		assert.True(t, back.relationOpen(), "%v: open again", size)
		assert.Contains(t, seen(back), "repo#owner ╱", "%v", size)
	}
}
