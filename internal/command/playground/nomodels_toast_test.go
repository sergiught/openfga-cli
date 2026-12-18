package playground

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestNoModelsErrorsDoNotToast(t *testing.T) {
	noModels := errors.New("openfga: no authorization models found")

	m, _ := newTestModel().Update(modelLoadedMsg{err: noModels})
	m, _ = m.Update(assertionsLoadedMsg{err: noModels})
	if m.(Model).toasts.Active() {
		t.Fatal("no-model errors must not toast")
	}
	if m.(Model).connLost {
		t.Fatal("no-model errors must clear connLost")
	}

	for name, msg := range map[string]tea.Msg{
		"model":      modelLoadedMsg{err: errors.New("boom")},
		"assertions": assertionsLoadedMsg{err: errors.New("boom")},
	} {
		mm, _ := newTestModel().Update(msg)
		if !mm.(Model).toasts.Active() {
			t.Errorf("%s: a real error must still toast", name)
		}
	}
}
