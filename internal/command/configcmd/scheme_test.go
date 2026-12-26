package configcmd

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestWizardSaysAnAddressNeedsAScheme(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {44, 16}} {
		m := newTestWizard(&fakeProber{})
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.enter(stepConnection)
		values := m.connForm.Values()
		values[0] = "api.example.com"
		m.connForm.SetValues(values)
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		view := strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(m.viewString()), "│", " ")), " ")
		if !strings.Contains(view, "Start the address with https:// or http://") {
			t.Fatalf("%v:\n%s", size, ansi.Strip(m.viewString()))
		}
	}
}
