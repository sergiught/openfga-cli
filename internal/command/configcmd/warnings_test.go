package configcmd

import (
	"fmt"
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

// Warnings longer than the card is tall leave the step, its buttons and the
// footer on screen, and say that they were cut.
func TestWizardLongWarningsLeaveRoomForTheStep(t *testing.T) {
	long := "warning: " + strings.Repeat("sending credentials over plaintext http ", 30)
	for name, warnings := range map[string][]string{
		"long": {long}, "several": {long, long, "warning: last"},
	} {
		for at, drive := range fitSteps() {
			for _, sz := range [][2]int{{44, 16}, {60, 16}, {80, 24}, {100, 30}, {148, 39}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", name, at, sz[0], sz[1]), func(t *testing.T) {
					m := newTestWizard(&fakeProber{})
					m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
					drive(m)
					if m.step < stepProbe {
						t.Skip("draws no warnings")
					}
					m.viewString()
					buttons := m.hits.IDs()
					m.warnings = warnings
					view := ansi.Strip(m.viewString())
					if got := len(strings.Split(view, "\n")); got != sz[1] {
						t.Errorf("%d rows", got)
					}
					for _, id := range buttons {
						if _, ok := m.hits.Find(id); !ok && (strings.HasPrefix(id, "key:") || strings.HasPrefix(id, "do:")) {
							t.Errorf("%q is gone", id)
						}
					}
					hints := m.keys()
					if last := strings.TrimSpace(ansi.Strip(hints[len(hints)-1])); !strings.Contains(view, last) {
						t.Errorf("footer lost %q", last)
					}
					if !strings.Contains(view, "Warning: sending") && !strings.Contains(view, "Sending") {
						t.Error("no warning drawn")
					}
					if !strings.Contains(view, "…") {
						t.Error("the cut does not show")
					}
					first := map[step]string{
						stepProbe: "onnect", stepStore: "", stepModel: "", stepReview: "API URL",
					}[m.step]
					if p := m.shownList(); p != nil {
						first = p.Selected().Title
					} else if f := m.activeForm(); f != nil {
						first = f.FocusedLabel()
					}
					// A long title wraps in a narrow card.
					if words := strings.Fields(first); len(words) > 2 {
						first = strings.Join(words[:2], " ")
					}
					if !strings.Contains(view, first) {
						t.Errorf("the step lost %q", first)
					}
					if t.Failed() {
						t.Log("\n" + view)
					}
				})
			}
		}
	}
}
