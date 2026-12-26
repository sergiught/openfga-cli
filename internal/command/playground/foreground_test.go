package playground

import (
	"testing"

	"github.com/sergiught/openfga-cli/internal/style"
)

// Text with no colour of its own takes the terminal's, which may not show on
// the theme's background.
func TestViewSetsTheForegroundWithTheBackground(t *testing.T) {
	v := sizedModel(t, 110, 32).View()
	if v.BackgroundColor == nil || v.ForegroundColor != style.Fg {
		t.Errorf("background = %v, foreground = %v, want %v", v.BackgroundColor, v.ForegroundColor, style.Fg)
	}
}
