package playground

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

// --- TUI-F4: mouse wheel must be gated under the takeover-form dialogs and
// routed to the model picker's own list instead of the graph behind it.

func TestWheelGatedUnderTakeoverForm(t *testing.T) {
	m := playground(t, 150, 20)
	m = clickID(t, m, nav(secTuples))
	many := make([]openfga.Tuple, 60)
	for i := range many {
		many[i] = openfga.Tuple{Key: openfga.TupleKey{User: fmt.Sprintf("user:%02d", i), Relation: "viewer", Object: "doc:1"}}
	}
	m = feed(t, m, tuplesLoadedMsg{storeID: m.storeID, gen: m.tuplesGen, tuples: many})
	x, y := regionAt(t, m, "list:tuples")
	m = press(t, m, "a")
	require.Equal(t, formWriteTuple, m.formKind)
	before := ansi.Strip(m.tuplesList.View())

	for range 3 {
		m = feed(t, m, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
	}
	assert.Equal(t, before, ansi.Strip(m.tuplesList.View()), "the list behind the form stays where it was")
}

func TestWheelRoutedToModelPickerList(t *testing.T) {
	configtest.Isolate(t)
	mod := newTestModel().(Model)
	var tm tea.Model = mod
	models := make([]openfga.AuthorizationModel, 40)
	for i := range models {
		models[i] = openfga.AuthorizationModel{ID: fmt.Sprintf("model-%02d", i), SchemaVersion: "1.1"}
	}
	tm, _ = tm.Update(modelsListedMsg{models: models})
	m := tm.(Model)
	m.section = secModel
	m.modelPicking = true

	before, ok := m.modelsList.Selected()
	if !ok {
		t.Fatal("expected a selected model before the wheel event")
	}

	m = sized(t, m, 100, 24)
	shown := seen(m)

	gm := wheelID(t, m, "list:models", 2)
	if gm.clock.Animating() || gm.graphTarget != 0 {
		t.Fatal("wheel while the model picker is open must not scroll the graph behind it")
	}
	after, ok := gm.modelsList.Selected()
	if !ok {
		t.Fatal("expected a selected model after the wheel event")
	}
	assert.Equal(t, before.ID, after.ID, "the wheel moves the view, not the selection")
	assert.NotEqual(t, shown, seen(gm), "the picker's own list should have scrolled")
}
