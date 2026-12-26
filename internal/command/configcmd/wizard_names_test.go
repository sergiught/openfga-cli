package configcmd

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestWizardCallsOneThingByOneName(t *testing.T) {
	configtest.Isolate(t)
	fake := hundredStores()
	m := newTestWizard(fake)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	send(m, key("enter"))
	send(m, key("enter"))
	view := flat(m)
	for _, want := range []string{"Sign-in", "OPENFGA_API_TOKEN"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q:\n%s", want, drawn(m))
		}
	}
	if strings.Contains(view, "Authentication") || tourPhases[1] != "Sign-in" {
		t.Errorf("phase %q:\n%s", tourPhases[1], drawn(m))
	}

	// Review's buttons stand side by side, and the arrows do not go between them.
	m.authPick.SetCursor(3) // None
	enterToReview(t, m, fake)
	for range 2 { // on Save, then on a row
		if view := flat(m); !strings.Contains(view, "↑↓ rows") || strings.Contains(view, "↑↓ move") {
			t.Errorf("the footer does not say what the arrows move through:\n%s", drawn(m))
		}
		send(m, key("up"))
	}
}
