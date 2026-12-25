package style

import (
	"regexp"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/theme"
)

func useTheme(t *testing.T, name string) {
	t.Helper()
	was := Active
	t.Cleanup(func() { Apply(was) })
	require.True(t, SetTheme(name))
}

func TestHoverPaintLightensEveryBackgroundAndPutsItBack(t *testing.T) {
	useTheme(t, theme.Default().Name)
	red := lipgloss.NewStyle().Background(lipgloss.Color("#800000"))
	panel, _, _ := cut(lipgloss.NewStyle().Background(lipgloss.Color("#102030")).Render("x"))

	part := "a" + red.Render("b") + panel + "c"
	got := HoverPaint(panel+"before", part)
	assert.Equal(t, "abc", ansi.Strip(got))

	lit := func(hex string) string {
		return "\x1b[" + litBackground(nextBackground("", sgr(lipgloss.NewStyle().Background(lipgloss.Color(hex)).Render("x")))) + "m"
	}
	assert.Regexp(t, "^"+quote(lit("#102030")), got, "starts lit")
	assert.Contains(t, got, lit("#800000")+"b")
	assert.Contains(t, got, lit("#102030")+"c")
	assert.Regexp(t, quote(panel)+"$", got, "the line goes on as it was")
}

func TestHoverPaintOnABareLine(t *testing.T) {
	useTheme(t, theme.Default().Name)
	got := HoverPaint("", "a"+lipgloss.NewStyle().Bold(true).Render("b")+"c")
	lit := "\x1b[" + litBackground("") + "m"
	assert.Regexp(t, "^"+quote(lit)+"a", got)
	assert.Contains(t, got, "\x1b[m"+lit+"c", "a reset does not end the light")
	assert.Regexp(t, quote("\x1b[49m")+"$", got)
}

func TestHoverPaintUnderlinesUnderMono(t *testing.T) {
	useTheme(t, "mono")
	got := HoverPaint("", "a"+lipgloss.NewStyle().Bold(true).Render("b")+"c")
	assert.Equal(t, "\x1b[4ma\x1b[1mb\x1b[m\x1b[4mc\x1b[24m", got)
}

func TestNextBackground(t *testing.T) {
	for _, c := range []struct{ bg, params, want string }{
		{"", "48;2;1;2;3", "48;2;1;2;3"},
		{"", "1;38;2;48;5;6;48;5;9", "48;5;9"},
		{"41", "38;5;48", "41"},
		{"41", "", ""},
		{"41", "0;1", ""},
		{"41", "49", ""},
		{"41", "104", "104"},
		{"41", "48;2;1", "41"},
	} {
		assert.Equal(t, c.want, nextBackground(c.bg, c.params), "%q then %q", c.bg, c.params)
	}
}

func cut(s string) (before, after string, ok bool) { return strings.Cut(s, "x") }
func quote(s string) string                        { return regexp.QuoteMeta(s) }

func sgr(s string) string {
	before, _, _ := cut(s)
	return strings.TrimSuffix(strings.TrimPrefix(before, "\x1b["), "m")
}

// Behind a dialog every colour goes towards the base, the text that had none
// too, and what is written stays.
func TestRecedeMovesEveryColourTowardsTheBase(t *testing.T) {
	useTheme(t, theme.Default().Name)
	red, back := lipgloss.Color("#ff0000"), lipgloss.Color("#204060")
	view := "plain\n" + lipgloss.NewStyle().Bold(true).Foreground(red).Background(back).Render("lit") + "after"

	got := Recede(view, 1)
	assert.Equal(t, "plain\nlitafter", ansi.Strip(got))
	plain := sgrParams(lipgloss.NewStyle().Foreground(Blend(Fg, BgBase, recedeText)))
	rows := strings.Split(got, "\n")
	assert.Equal(t, "\x1b["+plain+"mplain\x1b[m", rows[0])
	assert.Contains(t, rows[1], sgrParams(lipgloss.NewStyle().Foreground(Blend(red, BgBase, recedeText))))
	assert.Contains(t, rows[1], sgrParams(lipgloss.NewStyle().Background(Blend(back, BgBase, recedeBack))))
	assert.NotContains(t, got, sgrParams(lipgloss.NewStyle().Foreground(red)))
	assert.Contains(t, rows[1], plain+"mafter", "text after a reset is dimmed again")

	assert.Contains(t, Recede(view, 0), sgrParams(lipgloss.NewStyle().Foreground(red)), "a dialog still shut")
}

func TestRecedeInMonoIsFaint(t *testing.T) {
	useTheme(t, "mono")
	got := Recede(lipgloss.NewStyle().Bold(true).Render("text"), 1)
	assert.Equal(t, "text", ansi.Strip(got))
	assert.NotContains(t, got, "\x1b[1m")
}
