package theme_test

import (
	"fmt"
	"image/color"
	"regexp"
	"strconv"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/field"
)

var fgSeq = regexp.MustCompile(`38;2;(\d+);(\d+);(\d+)`)

// drawnColor is the foreground a rendered string ends up with.
func drawnColor(s string) color.Color {
	p := fgSeq.FindStringSubmatch(s)
	n := func(i int) uint8 { v, _ := strconv.ParseUint(p[i], 10, 8); return uint8(v) }
	return color.RGBA{n(1), n(2), n(3), 255}
}

// Every variant keeps its text readable on the selected row and the surfaces
// faint text is drawn on, and its error text readable wherever errors are.
func TestTextReadsOnSelectedAndRaisedSurfaces(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	for _, name := range theme.Names() {
		if name == "mono" {
			continue
		}
		for _, light := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s light=%v", name, light), func(t *testing.T) {
				th, _ := theme.GetVariant(name, light)
				style.Apply(th)
				texts := map[string]color.Color{
					"Fg": style.Fg, "Muted": style.Muted, "Faint": style.Faintc,
					"user": style.TupleUser, "relation": style.TupleRelation, "object": style.TupleObject,
					"Primary": style.Primary, "Accent": style.Accent, "Keyword": style.Keyword,
					"Magenta": style.Magenta, "Violet": style.Violet, "Green": style.Green, "Amber": style.Amber, "Red": style.Red, "Orange": style.Orange,
				}
				for focused, tint := range map[bool]color.Color{true: style.SelectionTint(true), false: style.SelectionTint(false)} {
					for what, c := range texts {
						row := style.ReadableRows(lipgloss.NewStyle().Foreground(c).Render("x"), 4, tint)
						assert.GreaterOrEqual(t, style.Contrast(drawnColor(row), tint), 4.5, "%s on the selected row, focused=%v", what, focused)
					}
				}
				// An error is drawn on the page and the panels; on a raised
				// fill the row rule lifts it.
				for what, bg := range map[string]color.Color{"Base": style.BgBase, "Panel": style.BgPanel} {
					assert.GreaterOrEqual(t, style.Contrast(style.Red, bg), 4.5, "error text on %s", what)
				}
				raised := style.ReadableRows(lipgloss.NewStyle().Foreground(style.Red).Render("x"), 4, style.BgRaised)
				assert.GreaterOrEqual(t, style.Contrast(drawnColor(raised), style.BgRaised), 4.5, "error text on Raised")
				// Field hints and examples sit on a raised or highlighted fill.
				form := field.NewForm(field.NewExample("Name", "user:anne"), field.NewExample("Relation", "viewer"))
				form.SetWidth(30)
				form.Init()
				view := form.View()
				for _, p := range []string{"ser:anne", "viewer"} {
					row := view[:strings.Index(view, p)]
					bg := style.BgRaised
					if p == "ser:anne" {
						bg = style.BgHighlight // focused
					}
					assert.GreaterOrEqual(t, style.Contrast(drawnColor(row[strings.LastIndex(row, "38;2;"):]), bg), 4.5, "field example %q", p)
				}
			})
		}
	}
}

// A colour that already reads is not touched: table rows keep their colours.
func TestReadableRowsKeepsReadableColours(t *testing.T) {
	style.Apply(theme.Default())
	row := lipgloss.NewStyle().Foreground(style.TupleUser).Render("user:anne")
	assert.Contains(t, style.ReadableRows(row, 12, style.SelectionTint(true)), row[:len(row)-len("user:anne\x1b[m")])
}

// Headings are drawn in the gradient, so both ends read on the page and on the
// panels: at 4:1 where the colours before them did, never under 3.8:1.
func TestGradientEndsReadAsHeadings(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	// The ends, as "variant light end surface", that did not reach 4:1 before.
	underBefore := map[string]bool{"charm false from panel": true, "tokyonight true to panel": true}
	for _, name := range theme.Names() {
		if name == "mono" {
			continue
		}
		for _, light := range []bool{false, true} {
			th, _ := theme.GetVariant(name, light)
			style.Apply(th)
			from, to, ok := style.GradientEnds()
			assert.True(t, ok)
			for end, c := range map[string]color.Color{"from": from, "to": to} {
				for surface, bg := range map[string]color.Color{"base": style.BgBase, "panel": style.BgPanel} {
					want := 4.0
					if underBefore[fmt.Sprintf("%s %v %s %s", name, light, end, surface)] {
						want = 3.8
					}
					assert.GreaterOrEqual(t, style.Contrast(c, bg), want, "%s light=%v %s on %s", name, light, end, surface)
				}
			}
		}
	}
}
