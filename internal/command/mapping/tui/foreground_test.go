package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/style/styletest"
)

func TestViewSetsTheForegroundWithTheBackground(t *testing.T) {
	v := (&App{ws: applyWs(t, teamRules, &fakeStore{}).w}).View()
	if v.BackgroundColor == nil || v.ForegroundColor != style.Fg {
		t.Errorf("background = %v, foreground = %v, want %v", v.BackgroundColor, v.ForegroundColor, style.Fg)
	}
}

// A terminal that ignores the background a view asks for must show the theme's
// all the same.
func TestViewPaintsEveryCell(t *testing.T) {
	for name, a := range map[string]*App{
		"file":  {ws: applyWs(t, teamRules, &fakeStore{}).w},
		"start": {start: newStartHarness(t, nil).s},
	} {
		for _, size := range []tea.WindowSizeMsg{{Width: 120, Height: 40}, {Width: 30, Height: 8}} {
			a.Update(size)
			styletest.Painted(t, name, a.View().Content, size.Width, size.Height)
			a.Update(key("?"))
			styletest.Painted(t, name+" help", a.View().Content, size.Width, size.Height)
		}
	}
}
