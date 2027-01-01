package playground

import (
	"testing"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/style/styletest"
)

// Text with no colour of its own takes the terminal's, which may not show on
// the theme's background.
func TestViewSetsTheForegroundWithTheBackground(t *testing.T) {
	v := sizedModel(t, 110, 32).View()
	if v.BackgroundColor == nil || v.ForegroundColor != style.Fg {
		t.Errorf("background = %v, foreground = %v, want %v", v.BackgroundColor, v.ForegroundColor, style.Fg)
	}
}

// A terminal that ignores the background a view asks for must show the theme's
// all the same.
func TestViewPaintsEveryCell(t *testing.T) {
	for sec := range sectionNames {
		m := sizedModel(t, 110, 32)
		m.section = section(sec)
		styletest.Painted(t, sectionNames[sec], m.View().Content, 110, 32)
	}
	m := sizedModel(t, 110, 32)
	m.openPalette()
	styletest.Painted(t, "palette", m.View().Content, 110, 32)
	m = sizedModel(t, 110, 32)
	m.ready = false
	styletest.Painted(t, "starting", m.View().Content, 110, 32)
	styletest.Painted(t, "too small", sizedModel(t, 30, 8).View().Content, 30, 8)
}
