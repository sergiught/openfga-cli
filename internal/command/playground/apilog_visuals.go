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
