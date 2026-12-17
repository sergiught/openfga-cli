package logo

import (
	"regexp"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

func TestWordmarkDimensions(t *testing.T) {
	w, h := WordmarkSize()
	if w != 23 || h != 11 {
		t.Fatalf("WordmarkSize = (%d,%d), want (23,11)", w, h)
	}
	lines := strings.Split(Wordmark(-1), "\n")
	if len(lines) != h {
		t.Fatalf("wordmark rows = %d, want %d", len(lines), h)
	}
	for i, ln := range lines {
		if lw := lipgloss.Width(ln); lw != w {
			t.Fatalf("row %d width = %d, want %d", i, lw, w)
		}
	}
}

func TestWordmarkHasGradientColors(t *testing.T) {
	out := Wordmark(-1)
	if !strings.Contains(out, "38;2;") {
		t.Fatal("wordmark must carry truecolor foregrounds under aurora")
	}
	// the block glyphs survive an ANSI strip
	if !strings.Contains(ansi.Strip(out), "▟███▙") {
		t.Fatal("wordmark must contain the rounded block glyphs")
	}
}

func TestWordmarkMonoIsUncolored(t *testing.T) {
	style.Apply(theme.Mono())
	t.Cleanup(func() { style.Apply(theme.Default()) })
	out := Wordmark(-1)
	if strings.Contains(out, "38;2;") || strings.Contains(out, "48;2;") {
		t.Fatal("mono wordmark must carry no truecolor sequences")
	}
}

func TestWordmarkShimmerDiffersButKeepsShape(t *testing.T) {
	a, b := Wordmark(-1), Wordmark(0.5)
	if a == b {
		t.Fatal("shimmer phase must change colors under aurora")
	}
	if ansi.Strip(a) != ansi.Strip(b) {
		t.Fatal("shimmer must not alter the glyph layout")
	}
}

func TestSlimWidthExact(t *testing.T) {
	for _, w := range []int{10, 24, 40} {
		got := Slim("v0.272.0-11-gabc", w, 0)
		if lw := lipgloss.Width(got); lw != w {
			t.Errorf("width %d: got %d cells: %q", w, lw, ansi.Strip(got))
		}
		if !strings.Contains(ansi.Strip(got), "openfga") {
			t.Errorf("width %d: missing wordmark: %q", w, ansi.Strip(got))
		}
	}
}

func TestSlimTruncatesThenDropsVersion(t *testing.T) {
	got := ansi.Strip(Slim("v0.272.0-11-gabc", 16, 0))
	if !strings.HasSuffix(got, "…") {
		t.Errorf("width 16: version should end in an ellipsis: %q", got)
	}
	got = ansi.Strip(Slim("v0.272.0-11-gabc", 11, 0))
	if strings.Contains(got, "v") {
		t.Errorf("width 11: version should be dropped: %q", got)
	}
	if lipgloss.Width(got) != 11 {
		t.Errorf("width 11: got %d cells", lipgloss.Width(got))
	}
}

func TestSlimOmitsMarkWhenIconsOff(t *testing.T) {
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	icons.Apply(icons.ModeOff)
	for _, w := range []int{7, 10, 24} {
		got := Slim("v1.2.3", w, 0)
		plain := ansi.Strip(got)
		if strings.Contains(plain, "◆") || !strings.HasPrefix(plain, "openfga") {
			t.Errorf("width %d: want bare wordmark, got %q", w, plain)
		}
		if lipgloss.Width(got) != w {
			t.Errorf("width %d: got %d cells", w, lipgloss.Width(got))
		}
	}
}

func TestSlimMono(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("charm") })
	if !style.SetTheme("mono") {
		t.Fatal("mono theme missing")
	}
	for _, w := range []int{10, 24} {
		if got := Slim("v1.2.3", w, 0.5); lipgloss.Width(got) != w {
			t.Errorf("width %d: got %d cells", w, lipgloss.Width(got))
		}
	}
}

func TestSlimShortensVersionToCore(t *testing.T) {
	for in, want := range map[string]string{
		"v1.2.3-rc.1+abc": "v1.2.3",
		"v0.272.0+dirty":  "v0.272.0",
		"v1.2.3":          "v1.2.3",
	} {
		got := ansi.Strip(Slim(in, 40, 0))
		if !strings.HasSuffix(got, want) || strings.Contains(got, "rc") || strings.Contains(got, "+") || strings.Contains(got, "dirty") {
			t.Errorf("Slim(%q) = %q, want it to end in %q with no suffix", in, got, want)
		}
		if w := lipgloss.Width(Slim(in, 40, 0)); w != 40 {
			t.Errorf("Slim(%q) width = %d, want 40", in, w)
		}
	}
}

func TestSlimLettersSweepCyanMintCyan(t *testing.T) {
	style.Apply(theme.Default())
	out := Slim("", 30, 0)
	// Per-letter foregrounds: the first and the last letter share a colour, the
	// middle one differs (cyan -> mint -> cyan).
	cols := regexp.MustCompile(`38;2;\d+;\d+;\d+`).FindAllString(out, -1)
	if len(cols) < 9 {
		t.Fatalf("expected a foreground per letter, got %d", len(cols))
	}
	if cols[0] == cols[len(cols)/2] {
		t.Error("middle letter must differ from the first")
	}
}
