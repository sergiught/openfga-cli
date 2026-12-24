package playground

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/ui/toast"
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

// A run-result toast describes the store and model it ran against, so switching
// either takes it down.
func TestResultToastsDropOnStoreAndModelSwitch(t *testing.T) {
	for _, key := range []string{"assertions-result", "tests-result"} {
		t.Run("store/"+key, func(t *testing.T) {
			m := newTestModel().(Model)
			m.toasts.PushKeyed(key, toast.Error, "1/2 passed")
			m.selectStore(openfga.Store{ID: "s2", Name: "other"})
			if m.toasts.Active() {
				t.Fatal("the result toast survived a store switch")
			}
		})
		t.Run("model/"+key, func(t *testing.T) {
			m := newTestModel().(Model)
			m.modelID = "m1"
			m.toasts.PushKeyed(key, toast.Error, "1/2 passed")
			nm, _ := m.Update(modelLoadedMsg{storeID: m.storeID, modelID: "m2", gen: m.modelGen})
			if nm.(Model).toasts.Active() {
				t.Fatal("the result toast survived a model switch")
			}
		})
	}
}
