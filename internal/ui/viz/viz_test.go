package viz

import (
	"image/color"
	"regexp"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
)

func TestMeterNeverRoundsToEmptyOrFull(t *testing.T) {
	// The filled and the empty part are told apart by their colour.
	for _, tc := range []struct {
		frac   float64
		filled int
	}{{0, 0}, {0.001, 1}, {0.5, 5}, {0.999, 9}, {1, 10}} {
		want := Fg(style.Green, strings.Repeat("━", tc.filled)) +
			Fg(style.Subtle, strings.Repeat("━", 10-tc.filled))
		if got := Meter(tc.frac, 10, style.Green); got != want {
			t.Errorf("Meter(%v) = %q, want %d filled", tc.frac, got, tc.filled)
		}
	}
}

func useMono(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { style.Apply(theme.Default()) })
	style.Apply(theme.Mono())
}

func TestMeterShowsItsShareWithoutColour(t *testing.T) {
	useMono(t)
	for _, tc := range []struct {
		frac   float64
		filled int
	}{{0, 0}, {0.001, 1}, {0.5, 5}, {0.999, 9}, {1, 10}} {
		want := strings.Repeat("━", tc.filled) + strings.Repeat("─", 10-tc.filled)
		if got := Meter(tc.frac, 10, style.Green); got != want {
			t.Errorf("Meter(%v) = %q, want %q", tc.frac, got, want)
		}
	}
}

func TestNothingIsColouredUnderMono(t *testing.T) {
	useMono(t)
	tint := lipgloss.Color("#ff0000")
	out := []string{
		Fg(style.Green, "x"), Bold(style.Fg, "x"), Spread("a", "b", 10), Fg(GradAt(0.5), "x"),
		Meter(0.5, 10, style.Green), Bar(0.5, 10), strings.Join(BigNumber("12+", style.Primary), "\n"),
	}
	for _, c := range []color.Color{nil, tint} {
		out = append(out, Tuple(anne, 80, c), Tuple(anne, 24, c), TupleLine(anne, 80, c))
	}
	// An SGR parameter list naming a foreground or background colour.
	colour := regexp.MustCompile(`\x1b\[(?:[0-9]*;)*(?:3[0-9]|4[0-9]|9[0-7]|10[0-7])[;m]`)
	for _, s := range out {
		if colour.MatchString(s) {
			t.Errorf("colour under mono: %q", s)
		}
	}
}

func TestBarIsAsLongAsItsShare(t *testing.T) {
	for _, tc := range []struct {
		frac  float64
		cells int
	}{{0, 0}, {0.001, 1}, {0.5, 5}, {1, 10}, {2, 10}} {
		if got := ansi.Strip(Bar(tc.frac, 10)); got != strings.Repeat("▆", tc.cells) {
			t.Errorf("Bar(%v) = %q, want %d cells", tc.frac, got, tc.cells)
		}
	}
}

func TestBigNumberIsThreeEvenRows(t *testing.T) {
	rows := BigNumber("0123456789+", style.Fg)
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	for _, r := range rows {
		if w := lipgloss.Width(r); w != 11*3+10 {
			t.Errorf("row width = %d, want 43: %q", w, ansi.Strip(r))
		}
	}
}

func TestSpreadDropsTheRightSideWhenBothDoNotFit(t *testing.T) {
	for _, tc := range []struct {
		w    int
		want string
	}{{10, "left right"}, {12, "left   right"}, {9, "left"}, {3, "le…"}} {
		if got := Spread("left", "right", tc.w); got != tc.want {
			t.Errorf("Spread(w=%d) = %q, want %q", tc.w, got, tc.want)
		}
	}
}
