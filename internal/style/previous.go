package style

// What the screens of the previous design still draw with. Each part goes with
// the last screen that uses it.

import (
	"image/color"
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/lucasb-eyer/go-colorful"
)

// FieldHighlight is the background that marks the focused form field's row:
// the base surface lifted toward the primary accent so the active field reads
// as "here" without falling back on a neutral gray.
func FieldHighlight() color.Color {
	return Blend(BgBase, Primary, 0.2)
}

// phaseOffset converts a looping drift phase into a smooth ping-pong ramp
// offset, so the gradient breathes back and forth with no wrap seam.
func phaseOffset(phase float64) float64 { return 0.25 * math.Sin(2*math.Pi*phase) }

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// GradientPillPhase is GradientPill with a drift phase; phase 0 matches
// GradientPill exactly.
func GradientPillPhase(text string, phase float64) string {
	if Active.Name == "mono" || Active.GradStartHex == "" || Active.GradEndHex == "" {
		return Chip(text, OnAccent, Primary)
	}
	c1, err1 := colorful.Hex(Active.GradStartHex)
	c2, err2 := colorful.Hex(Active.GradEndHex)
	if err1 != nil || err2 != nil {
		return Chip(text, OnAccent, Primary)
	}
	off := phaseOffset(phase)
	padded := " " + text + " "
	runes := []rune(padded)
	n := len(runes)
	var b strings.Builder
	for i, r := range runes {
		t := 0.0
		if n > 1 {
			t = float64(i) / float64(n-1)
		}
		t = clamp01(t + off)
		c := c1.BlendLab(c2, t).Clamped()
		b.WriteString(lipgloss.NewStyle().Bold(true).
			Foreground(OnAccent).Background(lipgloss.Color(c.Hex())).
			Render(string(r)))
	}
	return b.String()
}

// SectionHeaderFocused renders the header with both the title and rule in the
// Primary accent, marking the main panel as the focused region.
func SectionHeaderFocused(title string, width int) string {
	return sectionHeader(title, width, Primary, Primary)
}
