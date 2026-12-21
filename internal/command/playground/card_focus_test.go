package playground

import (
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// The detail card's title is cyan only once focus is in the right pane; while
// the sidebar has focus it stays grey.
func TestDetailCardTitleFollowsFocus(t *testing.T) {
	cyan := lipgloss.NewStyle().Bold(true).Foreground(style.Primary).Render("Tuple")
	grey := lipgloss.NewStyle().Bold(true).Render("Tuple")
	for _, w := range []int{110, 60} {
		m := helpModel(w, 32, secTuples)
		m.detailFull = true // the narrow layout shows the card alone
		m.focus = shell.FocusSidebar
		if v := m.viewString(); strings.Contains(v, cyan) || !strings.Contains(v, grey) {
			t.Errorf("width %d: the card title must be grey while the sidebar has focus", w)
		}
		m.focus = shell.FocusPanel
		if v := m.viewString(); !strings.Contains(v, cyan) {
			t.Errorf("width %d: the card title must be cyan once the pane has focus", w)
		}
	}
}
