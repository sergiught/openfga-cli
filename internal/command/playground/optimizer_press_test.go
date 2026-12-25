package playground

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/optimize/bench"
)

// benchChecks is a finished benchmark of n deny checks, the first the costliest.
func benchChecks(n int) *bench.Result {
	r := &bench.Result{}
	for i := range n {
		var c bench.CheckResult
		c.Name = fmt.Sprintf("deny document#relation_%02d", i)
		c.Before.Reads, c.Before.Dispatches, c.Before.P50Ms = int64(1000-i), 3, 1.5
		r.Checks = append(r.Checks, c)
	}
	return r
}

// benched is the benchmark view over n deny checks in a w by h window.
func benched(t *testing.T, w, h, n int) Model {
	t.Helper()
	m, _ := shiftB(t, optModel(t, referenceDSL(t)), false)
	mm := sized(t, m.(Model), w, h)
	mm.handleOptBench(optBenchMsg{origin: mm.mutationOrigin(mm.storeID, mm.modelID, mm.opt.gen), kind: optKindProfile, result: benchChecks(n)})
	return mm
}

func TestReviewPressesCheckMarksAndRows(t *testing.T) {
	m := review(t, referenceDSL(t)).(Model)
	for _, size := range [][2]int{{150, 42}, {80, 24}, {60, 16}} {
		m = sized(t, m, size[0], size[1])
		m = clickID(t, m, "do:opt-accept:1")
		assert.Contains(t, seen(m), "1 of 4 accepted", size)
		assert.Equal(t, 1, m.opt.cursor, size)
		m = clickID(t, m, "do:opt-accept:1")
		assert.Contains(t, seen(m), "0 of 4 accepted", size)

		// Beside the mark's cells the press only selects.
		seen(m)
		mark, ok := m.sh.Regions().Find("do:opt-accept:0")
		require.True(t, ok, size)
		assert.Equal(t, 4, mark.W, "the mark and the cell beside it")
		m = pressAt(t, m, mark.X+mark.W+3, mark.Y)
		assert.Equal(t, 0, m.opt.cursor, size)
		assert.Contains(t, seen(m), "0 of 4 accepted", size)
	}
}

func TestReviewTitleButtons(t *testing.T) {
	m := sized(t, review(t, referenceDSL(t)).(Model), 150, 42)
	seen(m)
	_, ok := m.sh.Regions().Find("key:w")
	assert.False(t, ok, "nothing accepted, nothing to write")

	m = clickID(t, m, "key:a")
	out := seen(m)
	assert.Contains(t, out, "4 of 4 accepted")
	assert.Contains(t, out, "Clear all")
	assert.Contains(t, out, "Write")
	asked := clickID(t, m, "key:w")
	assert.True(t, asked.opt.dialog, "Write asks first")

	m = clickID(t, m, "key:a")
	assert.Contains(t, seen(m), "0 of 4 accepted")
	assert.Contains(t, seen(m), "Accept all")
}

func TestOptimizerWheelAndScrollbarLeaveTheSelection(t *testing.T) {
	m := benched(t, 80, 24, 40)
	require.Contains(t, seen(m), "relation_00")

	m = wheelID(t, m, "scroll:opt", 2)
	assert.Zero(t, m.opt.cursor)
	assert.NotContains(t, seen(m), "relation_00")
	assert.Contains(t, seen(m), "relation_06")

	seen(m)
	bar, ok := m.sh.Regions().Find("scrollbar:opt")
	require.True(t, ok)
	m = feed(t, m, tea.MouseClickMsg{X: bar.X, Y: bar.Y, Button: tea.MouseLeft})
	m = feed(t, m, tea.MouseMotionMsg{X: bar.X, Y: bar.Y + 40, Button: tea.MouseLeft})
	m = feed(t, m, tea.MouseReleaseMsg{X: bar.X, Y: bar.Y + 40, Button: tea.MouseLeft})
	assert.Contains(t, seen(m), "relation_39")
	assert.Zero(t, m.opt.cursor)

	// The next arrow brings the selection back into view.
	m = feed(t, m, key("up"))
	assert.Contains(t, seen(m), "relation_00")
}

func TestReviewWheelLeavesTheSelection(t *testing.T) {
	m := sized(t, review(t, referenceDSL(t)).(Model), 60, 12)
	m = wheelID(t, m, "scroll:opt", 1)
	assert.Zero(t, m.opt.cursor)
	assert.NotContains(t, seen(m), "Safe rewrites")
}

func TestBenchmarkTable(t *testing.T) {
	m := benched(t, 150, 42, 3)
	for _, size := range [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}, {40, 10}} {
		m = sized(t, m, size[0], size[1])
		lines := strings.Split(seen(m), "\n")
		at := func(s string) (string, int) {
			for _, l := range lines {
				if i := strings.Index(l, s); i >= 0 {
					return l, ansi.StringWidth(l[:i+len(s)])
				}
			}
			return "", -1
		}
		row, _ := at("relation_00")
		require.NotEmpty(t, row, "%v: the name is whole\n%s", size, seen(m))
		_, head := at("READS")
		_, num := at("1000")
		assert.Equal(t, head, num, "%v: the numbers end under their heading", size)

		m = clickID(t, m, "do:opt-row:1")
		assert.Equal(t, 1, m.opt.cursor, size)
		m = feed(t, m, key("up"))
	}
}

func TestBenchmarkRunAgainKeepsTheSelection(t *testing.T) {
	m := benched(t, 150, 42, 5)
	m = feed(t, m, key("down"))
	m = feed(t, m, key("down"))
	m = clickID(t, m, "key:B")
	require.True(t, m.opt.running)
	assert.NotContains(t, seen(m), "Run again")
	assert.Contains(t, seen(m), "Stop")
	m = feed(t, m, key("down"))
	m.handleOptBench(optBenchMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.opt.gen), kind: optKindProfile, result: benchChecks(5)})
	assert.Equal(t, 2, m.opt.cursor)
	assert.Contains(t, seen(m), "Run again")

	m = clickID(t, m, "key:B")
	m = clickID(t, m, "key:esc")
	assert.False(t, m.opt.running)
	assert.Equal(t, optNone, m.opt.view)
}

// A narrow window shows a finished run over the list; a movement key that has
// no other row to go to leaves it there.
func TestNarrowSelectionBenchmarkStaysUntilTheRowChanges(t *testing.T) {
	m := sized(t, review(t, referenceDSL(t)).(Model), 80, 24)
	m = feed(t, m, key("a"))
	nm, msgs := shiftB(t, m, true)
	require.Len(t, msgs, 1)
	m = nm.(Model)
	require.NotNil(t, m.opt.selBench)
	for _, k := range []string{"up", "k"} { // the first row has none above
		m = feed(t, m, key(k))
		assert.NotNil(t, m.opt.selBench, k)
	}
	m.opt.cursor = len(m.opt.rows) + len(m.opt.gated) + len(m.opt.advice) - 1
	for _, k := range []string{"down", "j"} {
		m = feed(t, m, key(k))
		assert.NotNil(t, m.opt.selBench, k)
	}
	m = feed(t, m, key("up"))
	assert.Nil(t, m.opt.selBench)
}
