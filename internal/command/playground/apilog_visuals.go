package playground

import (
	"math"
	"slices"
	"strconv"
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// latencySpark charts the response times of the latest answered calls, oldest
// first, in at most w cells. It is empty when there is no room or nothing to
// compare.
func latencySpark(entries []apilog.Entry, w int) string {
	if w < 24 {
		return ""
	}
	// A call without an answer is left out: one timeout would flatten the rest.
	var ms []float64
	for _, e := range entries {
		if e.Err == "" && !e.Pending {
			ms = append(ms, float64(e.Elapsed.Microseconds())/1000)
		}
	}
	// Median and max are of the calls drawn, so their width depends on how
	// many there are: draw fewer until both fit.
	for n := min(len(ms), 40); n >= 2; n-- {
		drawn := ms[len(ms)-n:]
		sorted := slices.Sorted(slices.Values(drawn))
		top := sorted[n-1]
		labels := style.Faint.Render("  median ") + viz.Fg(style.Fg, millis((sorted[(n-1)/2]+sorted[n/2])/2)) +
			style.Faint.Render("  max ") + viz.Fg(style.Fg, millis(top))
		if n+lipgloss.Width(labels) > w {
			continue
		}
		var bars strings.Builder
		for _, v := range drawn {
			share := v / max(top, 0.001)
			bars.WriteString(viz.Fg(style.Blend(style.Accent, style.Orange, share), string([]rune("▁▂▃▄▅▆▇█")[min(int(share*8), 7)])))
		}
		return bars.String() + labels
	}
	return ""
}

// millis keeps one decimal under 10ms.
func millis(v float64) string {
	if v < 10 {
		return strings.TrimSuffix(strconv.FormatFloat(v, 'f', 1, 64), ".0") + "ms"
	}
	return strconv.Itoa(int(math.Round(v))) + "ms"
}

// maxColorJSON is the largest body that is coloured.
const maxColorJSON = 256 << 10

// colorJSON colours the tokens of s and changes nothing else.
func colorJSON(s string) string { return viz.JSON(s) }
