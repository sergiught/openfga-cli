package configcmd

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestWizardHidesSecretsInItsErrors(t *testing.T) {
	err := errors.New(`Post "https://i/t?client_secret=WIZSEC": refused`)
	for _, step := range []int{int(stepProbe), int(stepModel)} {
		m := newTestWizard(&fakeProber{})
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m.enter(stepConnection)
		if step == int(stepProbe) {
			m.step, m.probed, m.connErr = stepProbe, true, err
		} else {
			m.enter(stepModel)
			m.Update(modelsMsg{attempt: m.attempt, err: err})
			m.modelLoading, m.modelManual = false, false
		}
		view := strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(m.viewString()), "│", " ")), "")
		if strings.Contains(view, "WIZSEC") || !strings.Contains(view, "client_secret=******") {
			t.Errorf("step %d:\n%s", step, ansi.Strip(m.viewString()))
		}
	}
}
