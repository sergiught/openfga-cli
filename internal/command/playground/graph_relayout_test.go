package playground

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
)

// largeModel is a 100-type model on show, its first layout landed.
func largeModel(t *testing.T) Model {
	t.Helper()
	m := loadedModel(t, chainGraph(100, "t"))
	m, laid := pressForLayout(t, m, "3")
	require.NotNil(t, laid)
	return feed(t, m, laid)
}

// A layout of a large model takes a second, so no key may make one on the
// loop: it is counted as Take counts it, without a clock.
func TestALargeModelIsNeverLaidOutAgainOnTheLoop(t *testing.T) {
	for _, k := range []string{"enter", "a", "E", "tab"} {
		m := largeModel(t)
		if k == "E" {
			require.True(t, m.graphFocusEdges)
		}
		n := m.graphCache.Layouts()
		m, laid := pressForLayout(t, m, k)
		assert.Equal(t, n, m.graphCache.Layouts(), "%s laid the model out on the loop", k)
		require.NotNil(t, laid, "%s: no command lays the model out", k)
		assert.Contains(t, seen(m), "Laying out the graph…", "%s says nothing", k)
		assert.Contains(t, seen(m), "t00", "%s took the old picture away", k)
		m = feed(t, m, laid)
		assert.Equal(t, n+1, m.graphCache.Layouts(), "%s", k)
		assert.Nil(t, m.graphWant, "%s: the layout that landed was not taken", k)
	}
}

func TestAThemeChangeDoesNotLayALargeModelOutOnTheLoop(t *testing.T) {
	theme, moving := style.Active.Name, motion.Enabled()
	t.Cleanup(func() {
		style.SetTheme(theme)
		motion.Enable(moving)
	})
	for view := range 2 {
		m := largeModel(t)
		if view == 1 {
			var laid any
			m, laid = pressForLayout(t, m, "v")
			m = feed(t, m, laid)
		}
		n := m.graphCache.Layouts()
		require.True(t, m.applyTheme("dracula"))
		assert.Equal(t, n, m.graphCache.Layouts(), "view %d", view)
		lay := m.showGraph()
		require.NotNil(t, lay, "view %d", view)
		m = feed(t, m, layoutIn(lay))
		assert.Equal(t, n+1, m.graphCache.Layouts(), "view %d", view)
		require.True(t, m.applyTheme(theme))
	}
}

// Keys keep working while a layout is out, and one for a state since left is
// never shown.
func TestASecondPressBeforeTheLayoutLandedWins(t *testing.T) {
	m := largeModel(t)
	before := m.graphVP.View()
	m, opened := pressForLayout(t, m, "enter")
	require.NotNil(t, opened)
	m, back := pressForLayout(t, m, "enter")
	assert.Nil(t, back, "the shut card's layout is still held")
	n := m.graphCache.Layouts()
	m = feed(t, m, opened)
	assert.Equal(t, n, m.graphCache.Layouts(), "a state already left was shown")
	assert.Equal(t, before, m.graphVP.View())
}
