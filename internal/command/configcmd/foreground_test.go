package configcmd

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/style/styletest"
)

func TestViewSetsTheForegroundWithTheBackground(t *testing.T) {
	configtest.Isolate(t)
	v := newTestWizard(&fakeProber{}).View()
	if v.BackgroundColor == nil || v.ForegroundColor != style.Fg {
		t.Errorf("background = %v, foreground = %v, want %v", v.BackgroundColor, v.ForegroundColor, style.Fg)
	}
}

// A terminal that ignores the background a view asks for must show the theme's
// all the same.
func TestViewPaintsEveryCell(t *testing.T) {
	configtest.Isolate(t)
	m := newTestWizard(&fakeProber{})
	for _, size := range []tea.WindowSizeMsg{{Width: 100, Height: 40}, {Width: 30, Height: 8}} {
		send(m, size)
		styletest.Painted(t, "welcome", m.View().Content, size.Width, size.Height)
	}
	send(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	send(m, key("enter"))
	styletest.Painted(t, "connection", m.View().Content, 100, 40)
}
