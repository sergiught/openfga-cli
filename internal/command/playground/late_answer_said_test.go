package playground

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writingModel is a playground whose edited model is on its way to the server.
func writingModel(t *testing.T) (Model, mutationOrigin) {
	t.Helper()
	m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, nil)
	m.client, _ = modelServer(t, reviewOld, "")
	m.storeName = "demo"
	m, _ = save(t, m, reviewOld+"    define editor: [user]\n")
	require.True(t, m.modelApplying)
	return m, m.mutationOrigin(m.storeID, m.modelID, m.modelApplyGen)
}

// How a model write ended is said wherever the person has gone.
func TestALateModelApplyIsSaid(t *testing.T) {
	m, origin := writingModel(t)
	_ = m.selectStore(openfga.Store{ID: "store-2", Name: "other"})
	for _, tc := range []struct {
		msg  modelAppliedMsg
		want []string
	}{
		{modelAppliedMsg{origin: origin, err: errors.New("refused by the server")}, []string{"Could not apply the model in store demo", "refused by the server"}},
		{modelAppliedMsg{origin: origin, modelID: "model-2"}, []string{"Wrote a new version of the model in store demo"}},
	} {
		m.toasts.Drop("")
		nm, cmd := m.Update(tc.msg)
		require.NotNil(t, cmd, "nothing was said")
		for _, want := range tc.want {
			assert.Contains(t, flat(nm.(Model)), want)
		}
	}

	// Over a connection that was left a success needs no words, a failure does.
	m.connGen++
	_, cmd := m.Update(modelAppliedMsg{origin: origin, modelID: "model-2"})
	assert.Nil(t, cmd)
	_, cmd = m.Update(modelAppliedMsg{origin: origin, err: errors.New("refused by the server")})
	assert.NotNil(t, cmd)
}

const (
	notApplied   = "The changes to the model are not applied yet."
	beingWritten = "The new version is being written."
)

// While the model is being written, no question says it is not applied, and the
// question goes when the answer closes the editor.
func TestTheQuestionOverAModelBeingWritten(t *testing.T) {
	for name, tc := range map[string]struct {
		ask  func(t *testing.T, m Model) Model
		says string
	}{
		"close": {func(t *testing.T, m Model) Model { return press(t, press(t, m, "esc"), "esc") }, "Closing does not stop it."},
		"section": {func(t *testing.T, m Model) Model {
			nm, _ := m.pressSection(secTuples)
			return nm.(Model)
		}, "Closing does not stop it."},
		"quit": {func(t *testing.T, m Model) Model { return press(t, m, "ctrl+c") }, "If you quit, it may still be written."},
	} {
		t.Run(name, func(t *testing.T) {
			m, origin := writingModel(t)
			m = tc.ask(t, m)
			require.NotNil(t, m.confirm)
			got := flat(m)
			assert.Contains(t, got, beingWritten)
			assert.Contains(t, got, tc.says)
			assert.NotContains(t, got, notApplied)

			failed := feed(t, m, modelAppliedMsg{origin: origin, err: errors.New("refused by the server")})
			require.NotNil(t, failed.confirm, "the edits are still to lose")
			assert.Contains(t, flat(failed), notApplied)

			m, _ = writingModel(t)
			m = tc.ask(t, m)
			nm, _ := m.Update(modelAppliedMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.modelApplyGen), modelID: "model-2"})
			landed := nm.(Model)
			assert.False(t, landed.editorOpen)
			assert.Nil(t, landed.confirm)
		})
	}

	// A question about something else stays.
	m, origin := writingModel(t)
	other := &confirmAction{title: "Delete this tuple?", action: "Delete", run: func(*Model) tea.Cmd { return nil }}
	m.confirm = other
	nm, _ := m.Update(modelAppliedMsg{origin: origin, modelID: "model-2"})
	assert.Same(t, other, nm.(Model).confirm)
}

// A store that could not be created or deleted is said after a switch of
// profile.
func TestALateStoreFailureIsSaidAfterAProfileSwitch(t *testing.T) {
	for verb, msg := range map[string]func(o mutationOrigin, err error) tea.Msg{
		"create": func(o mutationOrigin, err error) tea.Msg { return storeCreatedMsg{origin: o, err: err} },
		"delete": func(o mutationOrigin, err error) tea.Msg { return storeDeletedMsg{origin: o, id: "store-9", err: err} },
	} {
		t.Run(verb, func(t *testing.T) {
			m, _ := recorded(t)
			origin := m.mutationOrigin("", "", 1)
			origin.storeName = "demo"
			was := m.profile
			m.connGen++
			m.profile = "another"

			nm, cmd := m.Update(msg(origin, errors.New("refused by the server")))
			require.NotNil(t, cmd, "nothing was said")
			assert.Contains(t, toastText(nm.(Model)), "Could not "+verb+" store demo of profile "+was)
			_, cmd = m.Update(msg(origin, nil))
			assert.Nil(t, cmd, "nobody waits for this success")
		})
	}
}
