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

// SectionHeaderNoted is SectionHeader with a note set into the right-hand end
// of the rule, the way a scrollbar's readout rides its own track: the title
// says what the section is, the note says which part of it you are looking at.
//
// Notes are offered longest first and the first that fits is the one set, so a
// caller with more to say than a narrow rule can hold says the shortest true
// version of it rather than nothing. A note is dropped rather than crushed when
// the rule has no room to hold it with a cell of daylight on either side,
// without which it reads as a ragged end to the title rather than as a marker
// on the rule.
func SectionHeaderNoted(title string, width int, notes ...string) string {
	rule := lipgloss.NewStyle().Foreground(Faintc)
	for _, note := range notes {
		rem := width - lipgloss.Width(title) - lipgloss.Width(note) - 4
		if note == "" || rem < 1 {
			continue
		}
		return lipgloss.NewStyle().Bold(true).Foreground(Muted).Render(title) +
			" " + rule.Render(strings.Repeat("─", rem)) +
			" " + rule.Render(note) + " " + rule.Render("─")
	}
	return SectionHeader(title, width)
}

// SectionHeaderFocused renders the header with both the title and rule in the
// Primary accent, marking the main panel as the focused region.
func SectionHeaderFocused(title string, width int) string {
	return sectionHeader(title, width, Primary, Primary)
}
