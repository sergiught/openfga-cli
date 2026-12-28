package playground

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/optimize/bench"
	"github.com/sergiught/openfga-cli/internal/optimize/benchfmt"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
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
	m, _ := optModel(t, referenceDSL(t)).Update(key("B")) // still running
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
	require.Contains(t, seen(m), "organization#can_view:")
	m = wheelID(t, m, "scroll:opt", 1)
	assert.Zero(t, m.opt.cursor)
	assert.NotContains(t, seen(m), "organization#can_view:")
	assert.Contains(t, seen(m), "0 of 4 accepted", "the count stays")

	// A press where the view was put leaves it there.
	before := m.opt.top
	m = clickID(t, m, "do:opt-accept:3")
	assert.Equal(t, before, m.opt.top)

	// Space brings the rewrite it changes into view.
	m = wheelID(t, m, "scroll:opt", 10)
	require.NotContains(t, seen(m), "document#viewer: Everyone")
	m = feed(t, m, key("space"))
	assert.Contains(t, seen(m), "document#viewer: Everyone")
}

func TestReviewCheckMarkWithGlyphsOff(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	m := sized(t, review(t, referenceDSL(t)).(Model), 80, 24)
	m = feed(t, m, key("space"))
	assert.Contains(t, seen(m), "[+] ")
	assert.NotContains(t, seen(m), "✓]")
}

func TestBenchmarkTable(t *testing.T) {
	const long = "probe organization#member (organization#repo_admin)"
	result := benchChecks(3)
	result.Checks[2].Name = "deny " + long
	m := benched(t, 150, 42, 0)
	m.opt.profile = result
	for _, tc := range []struct {
		w, h  int
		cols  []string
		wraps bool // the long name is over its numbers
	}{
		{150, 42, []string{"READS", "SUB-CHECKS", "P50 ms"}, false},
		{100, 30, []string{"READS", "SUB-CHECKS", "P50 ms"}, false},
		{80, 24, []string{"READS", "SUB-CHECKS", "P50 ms"}, true},
		{60, 16, []string{"READS", "SUB-CHECKS", "P50 ms"}, true},
		{40, 10, []string{"READS", "P50 ms"}, true},
	} {
		m = sized(t, m, tc.w, tc.h)
		lines := strings.Split(seen(m), "\n")
		// end is the line with s and the column s ends at.
		end := func(s string) (int, int) {
			for n, l := range lines {
				if i := strings.Index(l, s); i >= 0 {
					return n, ansi.StringWidth(l[:i+len(s)])
				}
			}
			return -1, -1
		}
		row, _ := end("relation_00")
		require.GreaterOrEqual(t, row, 0, "%d: the name is whole\n%s", tc.w, seen(m))
		values := map[string]string{"READS": "1000", "SUB-CHECKS": "3.0", "P50 ms": "1.50"}
		if tc.w == 150 || tc.h > 10 {
			for _, c := range []string{"READS", "SUB-CHECKS", "P50 ms"} {
				head, at := end(c)
				if !slices.Contains(tc.cols, c) {
					assert.Equal(t, -1, head, "%d: %s goes", tc.w, c)
					continue
				}
				v := values[c]
				if c == "SUB-CHECKS" {
					v = benchfmt.Dispatch(3)
				}
				i := strings.Index(lines[row], v)
				require.GreaterOrEqual(t, i, 0, "%d: %s\n%s", tc.w, c, seen(m))
				assert.Equal(t, at, ansi.StringWidth(lines[row][:i+len(v)]), "%d: %s ends under its heading", tc.w, c)
			}
		}

		if tc.h > 10 {
			name, _ := end("probe organization#member")
			num, _ := end("998")
			if tc.wraps {
				assert.Equal(t, name+1, num, "%d\n%s", tc.w, seen(m))
			} else {
				assert.Equal(t, name, num, "%d\n%s", tc.w, seen(m))
			}
			// Either line of the row presses it, and both are the selection.
			seen(m)
			g, ok := m.sh.Regions().Find("do:opt-row:2")
			require.True(t, ok, tc.w)
			assert.Equal(t, 1+num-name, g.H, tc.w)
			for dy := range g.H {
				m.guard = hit.Repeat{}
				p := pressAt(t, m, g.X+10, g.Y+dy)
				assert.Equal(t, 2, p.opt.cursor, tc.w)
				bars := 0
				for _, l := range strings.Split(seen(p), "\n")[g.Y : g.Y+g.H] {
					bars += strings.Count(ansi.Cut(l, g.X, g.X+g.W), "▎")
				}
				assert.Equal(t, g.H, bars, "%d\n%s", tc.w, seen(p))
			}
		}

		m = clickID(t, m, "do:opt-row:1")
		assert.Equal(t, 1, m.opt.cursor, tc.w)
		m = feed(t, m, key("up"))
	}
}

func TestBenchmarkLaysOutOnlyTheRowsInView(t *testing.T) {
	allocs := func(n int) float64 {
		m := benched(t, 150, 42, n)
		return testing.AllocsPerRun(5, func() { m.optimizerBody(120, 30) })
	}
	// Each name is still measured, for the width of its column.
	assert.Less(t, allocs(2000), allocs(117)+3*(2000-117))
}

func BenchmarkOptimizerBody(b *testing.B) {
	for _, n := range []int{117, 2000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			m := newTestModel().(Model)
			m.opt.view, m.opt.profile = optBench, benchChecks(n)
			b.ReportAllocs()
			for b.Loop() {
				m.optimizerBody(120, 30)
			}
		})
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

}

// Stopping a second run keeps the first result; a first run has nothing to
// keep and leaves the view.
func TestBenchmarkStop(t *testing.T) {
	t.Parallel()
	for _, press := range []bool{false, true} {
		m := benched(t, 150, 42, 5)
		m = feed(t, m, key("down"))
		nm, msgs := shiftB(t, m, false)
		m = nm.(Model)
		loads := m.pendingLoads
		if press {
			m = clickID(t, m, "do:action:Stop the benchmark")
		} else {
			m = feed(t, m, key("esc"))
		}
		assert.False(t, m.opt.running, press)
		assert.Equal(t, loads-1, m.pendingLoads, press)
		assert.Equal(t, optBench, m.opt.view, press)
		assert.Equal(t, 1, m.opt.cursor, press)
		assert.Contains(t, seen(m), "relation_00", press)
		for _, msg := range msgs {
			m = feed(t, m, msg)
		}
		assert.Equal(t, loads-1, m.pendingLoads, press)
		assert.Contains(t, seen(m), "relation_00", press)
		m = feed(t, m, key("esc"))
		assert.Equal(t, optNone, m.opt.view, press)
	}

	m, _ := optModel(t, referenceDSL(t)).Update(key("B")) // still running
	assert.Equal(t, optNone, feed(t, m.(Model), key("esc")).opt.view)
}

func TestReviewStopsTheSelectionBenchmark(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		for _, press := range []bool{false, true} {
			m := sized(t, review(t, referenceDSL(t)).(Model), size[0], size[1])
			m = feed(t, m, key("a"))
			nm, msgs := shiftB(t, m, false)
			m = nm.(Model)
			require.True(t, m.opt.running)
			assert.Contains(t, seen(m), "Stop")
			assert.NotContains(t, seen(m), "back to the model")
			loads := m.pendingLoads
			if press {
				m = clickID(t, m, "do:action:Stop the benchmark")
			} else {
				m = feed(t, m, key("esc"))
			}
			assert.False(t, m.opt.running, size)
			assert.Equal(t, loads-1, m.pendingLoads, size)
			assert.Equal(t, optReview, m.opt.view, size)
			assert.Len(t, m.opt.accepted, 4, size)
			assert.NotContains(t, seen(m), "Stop", size)
			for _, msg := range msgs {
				m = feed(t, m, msg)
			}
			assert.Nil(t, m.opt.selBench, size)
			assert.Equal(t, loads-1, m.pendingLoads, size)
			m = feed(t, m, key("esc"))
			m = feed(t, m, key("y")) // the accepted rewrites are asked about
			assert.Equal(t, optNone, m.opt.view, size)
		}
	}
}

// A narrow window shows a finished run over the list; a movement key that has
// no other row to go to leaves it there.
func TestNarrowSelectionBenchmarkStaysUntilTheRowChanges(t *testing.T) {
	t.Parallel()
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

// esc goes from the front: the panel, then the run, then the view, and the
// status row names only that one. The Stop button stops the run from anywhere.
func TestBenchmarkEscOrder(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		running := func() Model {
			m := sized(t, review(t, referenceDSL(t)).(Model), size[0], size[1])
			m = feed(t, m, key("a"))
			nm, _ := m.Update(key("B")) // still running
			m = feed(t, nm.(Model), key("tab"))
			require.True(t, m.panelFocused() || m.detailShown(), size)
			return m
		}
		status := func(m Model) string {
			lines := strings.Split(seen(m), "\n")
			return lines[len(lines)-1]
		}

		m := running()
		assert.Contains(t, status(m), "esc list", size)
		assert.NotContains(t, status(m), "esc stop", size)
		m = feed(t, m, key("esc"))
		assert.False(t, m.panelFocused() || m.detailShown(), size)
		assert.True(t, m.opt.running, size)
		assert.Contains(t, status(m), "esc stop", size)
		assert.NotContains(t, status(m), "esc list", size)
		m = feed(t, m, key("esc"))
		assert.False(t, m.opt.running, size)
		assert.Equal(t, optReview, m.opt.view, size)
		assert.Contains(t, status(m), "esc back to the model", size)
		m = feed(t, m, key("esc"))
		m = feed(t, m, key("y")) // the accepted rewrites are asked about
		assert.Equal(t, optNone, m.opt.view, size)

		m = clickID(t, running(), "do:action:Stop the benchmark")
		assert.False(t, m.opt.running, size)
		assert.Equal(t, optReview, m.opt.view, size)
	}
}

func TestBenchmarkKeysReachTheFooter(t *testing.T) {
	t.Parallel()
	for _, keys := range [][]string{{"end"}, {"G"}, {"pgdown", "pgdown", "pgdown", "pgdown"}, {"down", "down", "down", "down", "down"}} {
		m := benched(t, 40, 10, 5)
		require.NotContains(t, seen(m), "indicative only")
		for _, k := range keys {
			m = feed(t, m, key(k))
		}
		assert.Contains(t, seen(m), "indicative only", keys)
		assert.Equal(t, 4, m.opt.cursor, keys)
		m = feed(t, m, key("up"))
		assert.Contains(t, seen(m), "relation_03", keys)
	}
}
