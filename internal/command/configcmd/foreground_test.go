package configcmd

import (
	"testing"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/style"
)

func TestViewSetsTheForegroundWithTheBackground(t *testing.T) {
	configtest.Isolate(t)
	v := newTestWizard(&fakeProber{}).View()
	if v.BackgroundColor == nil || v.ForegroundColor != style.Fg {
		t.Errorf("background = %v, foreground = %v, want %v", v.BackgroundColor, v.ForegroundColor, style.Fg)
	}
}
