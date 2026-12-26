package playground

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestCtrlZSuspendsThePlayground(t *testing.T) {
	m := newBareModel(loadStoreID)
	for name, open := range map[string]func(*Model){
		"a section": func(*Model) {},
		"the help":  func(m *Model) { m.helpOpen = true },
		"a dialog":  func(m *Model) { m.formErr = "no" },
		"a query":   func(m *Model) { m.section, m.editing = secQuery, true },
	} {
		mm := m
		open(&mm)
		_, cmd := mm.handleKey(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
		if cmd == nil {
			t.Fatalf("%s: nothing happens", name)
		}
		if _, ok := cmd().(tea.SuspendMsg); !ok {
			t.Errorf("%s: no suspend", name)
		}
	}
}
