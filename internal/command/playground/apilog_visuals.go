package playground

import (
	"image/color"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

// latencySpark is the median and the slowest of the answered calls, behind
// bars of the latest of them, oldest first, in at most w cells. It is empty
// when there is no room or nothing to compare.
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
	n := len(ms)
	if n < 2 {
		return ""
	}
	// The figures are of every call, so that a slow one is not missed because
	// its bar no longer fits.
	sorted := slices.Sorted(slices.Values(ms))
	top := sorted[n-1]
	figures := style.Faint.Render("median ") + viz.Fg(style.Fg, millis((sorted[(n-1)/2]+sorted[n/2])/2)) +
		style.Faint.Render("  max ") + viz.Fg(style.Fg, millis(top))
	if lipgloss.Width(figures) > w {
		return ""
	}
	// A handful of bars reads as a stray block, not a chart.
	room := min(w-lipgloss.Width(figures)-2, 40)
	if room < 8 {
		return figures
	}
	var bars strings.Builder
	for _, v := range ms[max(n-room, 0):] {
		share := v / max(top, 0.001)
		bars.WriteString(viz.Fg(style.Blend(style.Accent, style.Orange, share), string([]rune("▁▂▃▄▅▆▇█")[min(int(share*8), 7)])))
	}
	return bars.String() + "  " + figures
}

// millis is a time as it reads everywhere: one decimal under 10ms and from a
// second on, whole milliseconds between.
func millis(v float64) string {
	switch {
	case v < 9.95:
		return strconv.FormatFloat(v, 'f', 1, 64) + "ms"
	case v < 999.5:
		return strconv.Itoa(int(math.Round(v))) + "ms"
	}
	return strconv.FormatFloat(v/1000, 'f', 1, 64) + "s"
}

// maxColorJSON is the largest body that is coloured.
const maxColorJSON = 256 << 10

// jsonTokenRE matches a string (with the colon that makes it a key, or cut off
// at the end of its line), a literal, a number or punctuation.
var jsonTokenRE = regexp.MustCompile(`(?m)("(?:[^"\\\n]|\\.)*(?:"|\\?$))(\s*:)?|\b(?:true|false|null)\b|-?\b\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\b|[{}\[\],:]`)

// colorJSON colours the tokens of s and changes nothing else. s need not be
// valid JSON.
func colorJSON(s string) string {
	// The colour's escapes go around the token as it is: Render would rewrite
	// the tabs inside a string.
	paint := func(c color.Color) func(string) string {
		pre, post, _ := strings.Cut(viz.Fg(c, "x"), "x")
		return func(t string) string { return pre + t + post }
	}
	key, str, lit, punct := paint(style.Keyword), paint(style.Secondary), paint(style.Orange), paint(style.Faintc)
	return jsonTokenRE.ReplaceAllStringFunc(s, func(t string) string {
		switch {
		case t[0] == '"':
			m := jsonTokenRE.FindStringSubmatch(t)
			if m[2] == "" {
				return str(t)
			}
			return key(m[1]) + strings.TrimSuffix(m[2], ":") + punct(":")
		case strings.ContainsRune("{}[],:", rune(t[0])):
			return punct(t)
		}
		return lit(t)
	})
}
