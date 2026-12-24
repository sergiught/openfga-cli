package logo

import (
	"image/color"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/style/styletest"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

func plainMark(p float64) []string {
	rows := Mark(p)
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = ansi.Strip(r)
	}
	return out
}

func lit(p float64) int {
	n := 0
	for _, r := range plainMark(p) {
		n += strings.Count(r, markDotGlyph) + strings.Count(r, "━")
	}
	return n
}

func TestMarkFinishedIsTheLogo(t *testing.T) {
	// O stands for the two-cell dot glyph; trailing blanks are trimmed.
	want := []string{
		"     O━━━O   O",
		"",
		"   O   O━━━O   O",
		"",
		"O   O        O   O",
		"",
		"   O━━━O━━━O   O",
		"",
		"     O   O━━━O",
	}
	for _, p := range []float64{1, 2} {
		got := plainMark(p)
		for i := range want {
			want := strings.ReplaceAll(want[i], "O", markDotGlyph)
			got := strings.TrimRight(got[i], " ")
			if got != want {
				t.Errorf("progress %v row %d = %q, want %q", p, i, got, want)
			}
		}
	}
}

func TestMarkRowsAreMarkWidthAtEveryProgress(t *testing.T) {
	for p := -0.5; p <= 1.5; p += 0.01 {
		rows := Mark(p)
		if len(rows) != MarkHeight {
			t.Fatalf("progress %v: %d rows", p, len(rows))
		}
		for i, r := range rows {
			if w := lipgloss.Width(r); w != MarkWidth {
				t.Fatalf("progress %v row %d is %d wide", p, i, w)
			}
		}
	}
}

func TestMarkIsBlankAtZero(t *testing.T) {
	for _, r := range plainMark(0) {
		if strings.TrimSpace(r) != "" {
			t.Fatalf("progress 0 must be blank, got %q", r)
		}
	}
}

func TestMarkOnlyGrowsAndConnectsAfterTheDots(t *testing.T) {
	prev := 0
	for p := 0.0; p <= 1.0001; p += 0.005 {
		n := lit(p)
		if n < prev {
			t.Fatalf("progress %v lit %d < %d before", p, n, prev)
		}
		prev = n
	}
	if want := 18 + 5*3; lit(1) != want {
		t.Fatalf("finished lit = %d, want %d", lit(1), want)
	}
	// Dots first: at 35% every dot is up and no link is.
	if got := strings.Count(strings.Join(plainMark(0.35), ""), "━"); got != 0 {
		t.Errorf("links at 35%% = %d, want 0", got)
	}
	if got := strings.Count(strings.Join(plainMark(0.35), ""), markDotGlyph); got != 18 {
		t.Errorf("dots at 35%% = %d, want 18", got)
	}
	// Links connect one by one in order: the first link (top row) is up
	// before the last (bottom row).
	rows := plainMark(0.5)
	if !strings.Contains(rows[0], "━") || strings.Contains(rows[MarkHeight-1], "━") {
		t.Errorf("links must connect in order: %q", rows)
	}
}

func TestMarkColours(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("aurora")
	joined := strings.Join(Mark(1), "\n")
	if !styletest.ColourSGR.MatchString(joined) {
		t.Fatal("aurora mark must be coloured")
	}
	style.SetTheme("mono")
	joined = strings.Join(Mark(1), "\n")
	if styletest.ColourSGR.MatchString(joined) {
		t.Errorf("mono mark must be plain: %q", joined)
	}
}

// TestLogoNodesNotBrightest: the unjoined nodes use the muted tone, never the
// theme's brightest foreground.
func TestLogoNodesNotBrightest(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("aurora")
	probe := lipgloss.NewStyle().Foreground(style.Fg).Render("x")
	fgSGR := probe[:strings.Index(probe, "x")]
	if fgSGR == "" {
		t.Fatal("could not derive the Fg SGR")
	}
	if joined := strings.Join(Mark(1), "\n"); strings.Contains(joined, fgSGR) {
		t.Errorf("mark still uses the brightest foreground %q", fgSGR)
	}
	mp := lipgloss.NewStyle().Foreground(style.Muted).Render("x")
	if !strings.Contains(strings.Join(Mark(1), "\n"), mp[:strings.Index(mp, "x")]) {
		t.Error("unjoined nodes should use the muted tone")
	}
}

// On a light terminal the muted text tone is dark enough to read, which makes
// the unjoined nodes heavy blots; they soften toward the background instead.
func TestLogoNodesSoftOnLight(t *testing.T) {
	t.Cleanup(func() { style.SetLight(false); style.SetTheme("aurora") })
	style.SetLight(true)
	style.SetTheme("aurora")
	sgr := func(c color.Color) string {
		p := lipgloss.NewStyle().Foreground(c).Render("x")
		return p[:strings.Index(p, "x")]
	}
	joined := strings.Join(Mark(1), "\n")
	if strings.Contains(joined, sgr(style.Muted)) {
		t.Error("unjoined nodes still use the muted text tone on a light terminal")
	}
	if !strings.Contains(joined, sgr(style.Blend(style.Muted, style.BgBase, 0.45))) {
		t.Error("unjoined nodes should blend the muted tone toward the background")
	}
}

func TestMarkGlyphsOffIsASCII(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	for i, row := range Mark(1) {
		plain := ansi.Strip(row)
		for _, r := range plain {
			if r >= 0xE000 && r <= 0xF8FF {
				t.Errorf("row %d has private-use rune U+%04X with glyphs off: %q", i, r, plain)
			}
		}
		if w := lipgloss.Width(row); w != MarkWidth {
			t.Errorf("row %d is %d wide, want %d", i, w, MarkWidth)
		}
	}
}
