package configcmd

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/client"
)

func TestWizardDrawsTheClientWarning(t *testing.T) {
	t.Cleanup(client.HoldWarnings())
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.step = stepProbe
	client.Warn("warning: sending credentials over plaintext http to fga.invalid")
	m.Update(storesMsg{attempt: m.attempt})
	for _, size := range [][2]int{{80, 24}, {44, 16}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := ansi.Strip(m.viewString())
		if !strings.Contains(view, "Sending credentials") {
			t.Fatalf("%v: warning not drawn:\n%s", size, view)
		}
		if got := len(strings.Split(view, "\n")); got > size[1] {
			t.Fatalf("%v: %d rows", size, got)
		}
	}
	m.probeStores()
	if strings.Contains(ansi.Strip(m.viewString()), "Sending credentials") {
		t.Fatal("a new test of the server still shows the old warning")
	}
}

// A warning held from before the program started is not about one test of the
// server, so a later test does not clear it.
func TestWizardKeepsTheStartUpWarning(t *testing.T) {
	t.Cleanup(client.HoldWarnings())
	client.Warn(`warning: unknown theme "x" in the config`)
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	for range 2 {
		m.probeStores()
		m.step = stepProbe
		m.Update(storesMsg{attempt: m.attempt})
		if view := ansi.Strip(m.viewString()); !strings.Contains(view, "Unknown theme") {
			t.Fatalf("warning gone:\n%s", view)
		}
	}
}
