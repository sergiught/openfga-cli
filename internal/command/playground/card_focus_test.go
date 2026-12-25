package playground

import (
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// The bar beside the detail's title says it has focus, without relying on colour.
func TestDetailHeadingFollowsFocus(t *testing.T) {
	for _, w := range []int{150, 60} {
		marked := icons.Bar() + "Selected tuple"
		m := helpModel(w, 32, secTuples)
		m.detailFull = true // the narrow layout shows the detail alone
		m.focus = shell.FocusSidebar
		if v := stripANSIView(m.viewString()); strings.Contains(v, marked) || !strings.Contains(v, "Selected tuple") {
			t.Errorf("width %d: the detail's title must be unmarked while the sidebar has focus", w)
		}
		m.focus, m.panelFocus = shell.FocusPanel, true
		if v := stripANSIView(m.viewString()); !strings.Contains(v, marked) {
			t.Errorf("width %d: the detail's title must be marked once the pane has focus", w)
		}
	}
}
