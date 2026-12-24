package playground

import (
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// The heading over the detail is cyan only once focus is in the right pane; while
// the sidebar has focus it stays grey.
func TestDetailHeadingFollowsFocus(t *testing.T) {
	for w, name := range map[int]string{110: "Selected tuple", 60: "Tuples ▸ Selected tuple"} {
		cyan := lipgloss.NewStyle().Bold(true).Foreground(style.Primary).Render(name)
		grey := lipgloss.NewStyle().Bold(true).Foreground(style.Fg).Render(name)
		m := helpModel(w, 32, secTuples)
		m.detailFull = true // the narrow layout shows the detail alone
		m.focus = shell.FocusSidebar
		if v := m.viewString(); strings.Contains(v, cyan) || !strings.Contains(v, grey) {
			t.Errorf("width %d: the detail's title must be grey while the sidebar has focus", w)
		}
		m.focus = shell.FocusPanel
		if v := m.viewString(); !strings.Contains(v, cyan) {
			t.Errorf("width %d: the detail's title must be cyan once the pane has focus", w)
		}
	}
}
