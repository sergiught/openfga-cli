package logo

import (
	"image/color"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

func sgrOf(c color.Color) string {
	p := lipgloss.NewStyle().Foreground(c).Render("x")
	return p[:strings.Index(p, "x")]
}

// The lit path takes the theme's own gradient, and no unlit dot outshines it.
func TestLogoIsLitByTheThemesGradient(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	for _, name := range theme.Names() {
		if name == "mono" {
			continue
		}
		th, _ := theme.GetVariant(name, false)
		style.Apply(th)
		from, to, _ := style.GradientEnds()
		joined := strings.Join(Mark(1), "\n")
		unlit := style.Blend(style.Muted, style.BgBase, 0.45)
		if !strings.Contains(joined, sgrOf(unlit)) {
			t.Errorf("%s: unlit dots are not softened", name)
		}
		for _, d := range markDots {
			if !d.linked {
				continue
			}
			lit := style.Blend(from, to, gradT(float64(d.col), float64(d.row)))
			if !strings.Contains(joined, sgrOf(lit)) {
				t.Errorf("%s: a lit dot is not on the theme's gradient", name)
			}
			if style.Contrast(unlit, style.BgBase) >= style.Contrast(lit, style.BgBase) {
				t.Errorf("%s: an unlit dot is as bright as a lit one", name)
			}
		}
	}
}

// Without a Nerd Font the powerline caps draw as boxes.
func TestMarkHasDotsInEveryIconStyle(t *testing.T) {
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	for mode, dot := range map[icons.Mode]string{icons.ModeNerdFont: markDotGlyph, icons.ModeUnicode: "⬤ ", icons.ModeOff: "()"} {
		icons.Apply(mode)
		rows := Mark(1)
		plain := ansi.Strip(strings.Join(rows, "\n"))
		if got := strings.Count(plain, dot); got != len(markDots) {
			t.Errorf("mode %d draws %d dots %q, want %d", mode, got, dot, len(markDots))
		}
		for i, row := range rows {
			if w := lipgloss.Width(row); w != MarkWidth {
				t.Errorf("mode %d row %d is %d wide, want %d", mode, i, w, MarkWidth)
			}
		}
	}
	// The big dot keeps the two-cell grid, so links run where they do with the
	// caps.
	icons.Apply(icons.ModeNerdFont)
	caps := ansi.Strip(strings.Join(Mark(1), "\n"))
	icons.Apply(icons.ModeUnicode)
	if got := ansi.Strip(strings.Join(Mark(1), "\n")); got != strings.ReplaceAll(caps, markDotGlyph, "⬤ ") {
		t.Errorf("the dots are not on the caps' grid:\n%s", got)
	}
}

// Softened unlit dots can still be seen, on dark and light.
func TestUnlitDotsStayVisible(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	for _, name := range theme.Names() {
		for _, light := range []bool{false, true} {
			if name == "mono" {
				continue
			}
			th, _ := theme.GetVariant(name, light)
			style.Apply(th)
			unlit := style.Blend(style.Muted, style.BgBase, 0.45)
			if got := style.Contrast(unlit, style.BgBase); got < 1.8 {
				t.Errorf("%s light=%v: unlit dots at %.2f:1", name, light, got)
			}
		}
	}
}
