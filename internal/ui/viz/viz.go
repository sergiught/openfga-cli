// Package viz draws the small graphics the terminal UI shares: meters, bars,
// big numbers and tuple diagrams. Every colour comes from style.
package viz

import (
	"image/color"
	"math"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
)

// Fg draws s in c.
func Fg(c color.Color, s string) string { return lipgloss.NewStyle().Foreground(c).Render(s) }

// Bold draws s in bold c.
func Bold(c color.Color, s string) string {
	return lipgloss.NewStyle().Bold(true).Foreground(c).Render(s)
}

// Spread puts left at the start and right flush at w. When both do not fit,
// right is dropped.
func Spread(left, right string, w int) string {
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return ansi.Truncate(left, w, "…")
	}
	return left + strings.Repeat(" ", gap) + right
}

// GradAt is the brand gradient's colour at t in 0..1.
func GradAt(t float64) color.Color {
	a, b, ok := style.GradientEnds()
	if !ok {
		return style.Primary
	}
	return style.Blend(a, b, min(max(t, 0), 1))
}

// cellsFor is how many of w cells frac fills: any share at all shows.
func cellsFor(frac float64, w int) int {
	n := int(math.Round(min(max(frac, 0), 1) * float64(w)))
	if frac > 0 {
		n = max(n, 1)
	}
	return max(min(n, w), 0)
}

// mono reports whether the theme has no colour.
func mono() bool { return style.Active.Name == "mono" }

// Meter is a w-cell line filled in c up to frac. A share short of the whole
// never looks complete. Without colour the rest is a thinner line.
func Meter(frac float64, w int, c color.Color) string {
	on := cellsFor(frac, w)
	if frac < 1 && on == w && w > 1 {
		on--
	}
	rest := "━"
	if mono() {
		rest = "─"
	}
	return Fg(c, strings.Repeat("━", on)) + Fg(style.Subtle, strings.Repeat(rest, max(w-on, 0)))
}

// Bar is a bar of frac of w cells coloured along the brand gradient.
// Three-quarter blocks leave air between neighbouring bars.
func Bar(frac float64, w int) string {
	var b strings.Builder
	for i := range cellsFor(frac, w) {
		b.WriteString(Fg(GradAt(float64(i)/float64(max(w-1, 1))), "▆"))
	}
	return b.String()
}

var bigDigits = map[rune][3]string{
	'0': {"█▀█", "█ █", "▀▀▀"}, '1': {"▀█ ", " █ ", "▀▀▀"}, '2': {"▀▀█", "█▀▀", "▀▀▀"},
	'3': {"▀▀█", "▀▀█", "▀▀▀"}, '4': {"█ █", "▀▀█", "  ▀"}, '5': {"█▀▀", "▀▀█", "▀▀▀"},
	'6': {"█▀▀", "█▀█", "▀▀▀"}, '7': {"▀▀█", "  █", "  ▀"}, '8': {"█▀█", "█▀█", "▀▀▀"},
	'9': {"█▀█", "▀▀█", "▀▀▀"}, '+': {"   ", "▀█▀", "   "},
}

// BigNumber draws the digits and '+' of s three rows tall.
func BigNumber(s string, c color.Color) []string {
	rows := make([]string, 3)
	for i, r := range s {
		for j := range rows {
			if i > 0 {
				rows[j] += " "
			}
			rows[j] += bigDigits[r][j]
		}
	}
	for j := range rows {
		rows[j] = Bold(c, rows[j])
	}
	return rows
}
