package playground

import (
	"fmt"
	"github.com/stretchr/testify/assert"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/stretchr/testify/require"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

// --- TUI-F4: mouse wheel must be gated under the takeover-form dialogs and
// routed to the model picker's own list instead of the graph behind it.

func threeTuples() []openfga.Tuple {
	return []openfga.Tuple{
		{Key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:roadmap"}},
		{Key: openfga.TupleKey{User: "user:bob", Relation: "viewer", Object: "document:roadmap"}},
		{Key: openfga.TupleKey{User: "user:carl", Relation: "viewer", Object: "document:other"}},
	}
}

func TestWheelGatedUnderTakeoverForm(t *testing.T) {
	configtest.Isolate(t)
	mod := newTestModel().(Model)
	var tm tea.Model = mod
	tm, _ = tm.Update(tuplesLoadedMsg{tuples: threeTuples()})
	m := tm.(Model)
	m.section, m.focus = secTuples, shell.FocusPanel
	m = press(t, m, "a")
	require.Equal(t, formWriteTuple, m.formKind)

	before, ok := m.tuplesList.Selected()
	if !ok {
		t.Fatal("expected a selected tuple before the wheel event")
	}

	got, _ := m.handleWheel(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	gm := got.(Model)
	after, ok := gm.tuplesList.Selected()
	if !ok {
		t.Fatal("expected a selected tuple after the wheel event")
	}
	if after.ID != before.ID {
		t.Fatalf("wheel while the Write Tuple dialog is open must not move the underlying list selection; before=%q after=%q", before.ID, after.ID)
	}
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
