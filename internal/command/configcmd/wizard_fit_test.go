package configcmd

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/racetest"
)

// fitSteps drives a fresh wizard to each screen the tour can show.
func fitSteps() map[string]func(m *wizardModel) {
	stores := []openfga.Store{{ID: "01S1", Name: "alpha"}, {ID: "01S2", Name: "beta"}, {ID: "01S3", Name: "gamma"}}
	// From the first method, whatever the server preselects.
	toAuth := func(m *wizardModel) {
		send(m, key("enter"))
		send(m, key("enter"))
		m.authPick.SetCursor(0)
	}
	toDetails := func(downs int) func(m *wizardModel) {
		return func(m *wizardModel) {
			toAuth(m)
			for range downs {
				send(m, key("down"))
			}
			send(m, key("enter"))
		}
	}
	toStore := func(m *wizardModel) {
		toAuth(m)
		for range 3 {
			send(m, key("down"))
		}
		send(m, key("enter"))
		send(m, storesMsg{attempt: m.attempt, stores: stores})
		send(m, key("enter"))
	}
	toModel := func(m *wizardModel) {
		toStore(m)
		send(m, key("enter"))
		send(m, modelsMsg{attempt: m.attempt, models: []openfga.AuthorizationModel{
			{ID: "01M1", SchemaVersion: "1.1"}, {ID: "01M2", SchemaVersion: "1.1"}, {ID: "01M3", SchemaVersion: "1.1"},
		}})
	}
	return map[string]func(m *wizardModel){
		"welcome":           func(m *wizardModel) {},
		"welcome overwrite": func(m *wizardModel) { m.seed.overwrite = true },
		"server":            func(m *wizardModel) { send(m, key("enter")) },
		"auth method":       toAuth,
		"api token":         toDetails(0),
		"oauth":             toDetails(1),
		"jwt":               toDetails(2),
		"probing":           func(m *wizardModel) { toProbe(m) },
		"probe failed": func(m *wizardModel) {
			toProbe(m)
			send(m, storesMsg{attempt: m.attempt, err: errors.New("dial tcp 127.0.0.1:8080: connect: connection refused while reaching the server over the network")})
		},
		"store picker": toStore,
		"store manual": func(m *wizardModel) {
			toStore(m)
			for range 3 {
				send(m, key("down"))
			}
			send(m, key("enter"))
		},
		"model picker": toModel,
		"review": func(m *wizardModel) {
			toModel(m)
			send(m, key("enter"))
		},
	}
}

func TestWizardEveryStepFits(t *testing.T) {
	racetest.SkipSweep(t)
	sizes := [][2]int{{44, 16}, {46, 16}, {50, 18}, {60, 16}, {70, 20}, {80, 24}, {90, 22}, {90, 30}, {90, 33}, {148, 39}}
	for name, drive := range fitSteps() {
		for _, glyphs := range []bool{true, false} {
			for _, noColor := range []bool{false, true} {
				for _, sz := range sizes {
					t.Run(fmt.Sprintf("%s/glyphs=%v/nocolor=%v/%dx%d", name, glyphs, noColor, sz[0], sz[1]), func(t *testing.T) {
						if !glyphs {
							glyphsOff(t)
						}
						if noColor {
							t.Setenv("NO_COLOR", "1")
						}
						m := newTestWizard(&fakeProber{})
						m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
						drive(m)
						out := ansi.Strip(m.viewString())
						lines := strings.Split(out, "\n")
						if len(lines) != sz[1] {
							t.Errorf("frame is %d rows, want %d\n%s", len(lines), sz[1], out)
						}
						for i, l := range lines {
							if w := ansi.StringWidth(l); w > sz[0] {
								t.Errorf("row %d is %d cells, want <= %d: %q", i, w, sz[0], l)
							}
						}
						hints := m.keys()
						last := strings.TrimSpace(ansi.Strip(hints[len(hints)-1]))
						if !strings.Contains(out, last) {
							t.Errorf("footer lost its last hint %q\n%s", last, out)
						}
						label := ""
						switch {
						case m.activeForm() != nil:
							label = m.activeForm().FocusedLabel()
						case m.step == stepAuthMethod:
							label = m.authPick.Selected().Title
						case m.step == stepStore:
							label = m.storePick.Selected().Title
						case m.step == stepModel:
							label = m.modelPick.Selected().Title
						}
						if label != "" && !strings.Contains(out, label) {
							t.Errorf("focused %q missing\n%s", label, out)
						}
					})
				}
			}
		}
	}
}
