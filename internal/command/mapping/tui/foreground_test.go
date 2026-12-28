package tui

import (
	"testing"

	"github.com/sergiught/openfga-cli/internal/style"
)

func TestViewSetsTheForegroundWithTheBackground(t *testing.T) {
	v := (&App{ws: applyWs(t, teamRules, &fakeStore{}).w}).View()
	if v.BackgroundColor == nil || v.ForegroundColor != style.Fg {
		t.Errorf("background = %v, foreground = %v, want %v", v.BackgroundColor, v.ForegroundColor, style.Fg)
	}
}
