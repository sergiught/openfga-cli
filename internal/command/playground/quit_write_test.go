package playground

import (
	"errors"
	"io"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

const (
	quitDuringWrite = "The new version is being written. If you quit, it may still be written."
	notCopied       = "The assertions may then not be copied."
)

// optimizing is the playground with an optimizer write on its way.
func optimizing(t *testing.T, copies bool) Model {
	t.Helper()
	d, _ := writeDialog(t, referenceDSL(t), true)
	m := sized(t, d.(Model), 120, 36)
	m.opt.carry = nil
	if copies {
		m.opt.carry = &applyReview{assertions: []openfga.Assertion{{Expectation: true}}, copy: true}
	}
	m = press(t, m, "y")
	require.True(t, m.modelApplying)
	return m
}

func optimizerLanded(m Model, err error) modelAppliedMsg {
	msg := modelAppliedMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.modelApplyGen), err: err, optimized: 3}
	if err == nil {
		msg.modelID = "model-2"
	}
	return msg
}

func TestQuittingDuringAnyModelWriteAsks(t *testing.T) {
	t.Parallel()
	// An older version is written again as it is, with its assertions copied.
	unchanged := func(t *testing.T) Model {
		m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, nil)
		m.client, _ = modelServer(t, reviewOld, "")
		m.modelIsLatest = false
		nm, _ := m.writeModel(&applyReview{assertions: []openfga.Assertion{{Expectation: true}}, copy: true})
		m = nm.(Model)
		require.False(t, m.modelEdited())
		return m
	}
	closed := func(t *testing.T) Model {
		m, _ := writingModel(t)
		m = keyed(t, m, "esc", "esc", "y")
		require.False(t, m.editorOpen)
		require.True(t, m.modelApplying)
		return m
	}
	ways := map[string]func(Model) Model{
		"ctrl+c": func(m Model) Model { return press(t, m, "ctrl+c") },
		"q at the sidebar": func(m Model) Model {
			m.editorOpen, m.focus = false, shell.FocusSidebar
			m.opt.dialog = false
			return press(t, m, "q")
		},
		"palette": func(m Model) Model {
			nm, _ := m.quit()
			return nm.(Model)
		},
	}
	for name, c := range map[string]struct {
		m      func(*testing.T) Model
		copies bool
	}{
		"optimizer":            {func(t *testing.T) Model { return optimizing(t, false) }, false},
		"optimizer with copy":  {func(t *testing.T) Model { return optimizing(t, true) }, true},
		"unchanged older copy": {unchanged, true},
		"editor closed":        {closed, false},
	} {
		for way, do := range ways {
			t.Run(name+"/"+way, func(t *testing.T) {
				m := do(c.m(t))
				require.NotNil(t, m.confirm)
				assert.Contains(t, flat(m), "Quit while the model is being written?")
				// The sentences wrap between what stands beside the box.
				want := quitDuringWrite
				if c.copies {
					want += " " + notCopied
				}
				assert.Equal(t, want, m.confirm.detail)
				_, cmd := m.Update(key("ctrl+c"))
				require.NotNil(t, cmd)
				assert.Equal(t, tea.Quit(), cmd())
			})
		}
	}
}

func TestAWriteThatEndsTakesItsQuitQuestionAway(t *testing.T) {
	t.Parallel()
	for name, err := range map[string]error{"written": nil, "refused": errors.New("no"), "unknown": io.ErrUnexpectedEOF} {
		t.Run(name, func(t *testing.T) {
			m := press(t, optimizing(t, false), "ctrl+c")
			require.NotNil(t, m.confirm)
			m = feed(t, m, optimizerLanded(m, err))
			assert.Nil(t, m.confirm, flat(m))
		})
	}
}

// The edits were never sent: what became of the optimizer's write is no news of them.
func TestAFailedOptimizerWriteLeavesTheEditsQuestion(t *testing.T) {
	m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, nil)
	m.editor.SetValue(reviewOld + "    define editor: [user]\n")
	m.modelApplying = true
	m = press(t, m, "ctrl+c")
	require.NotNil(t, m.confirm)
	m = feed(t, m, optimizerLanded(m, io.ErrUnexpectedEOF))
	require.NotNil(t, m.confirm)
	assert.Equal(t, editsNotApplied, m.confirm.detail)
}

func TestAnOptimizerWriteThatMayHaveArrivedSaysSo(t *testing.T) {
	t.Parallel()
	m := optimizing(t, false)
	open := feed(t, m, optimizerLanded(m, io.ErrUnexpectedEOF))
	assert.Contains(t, open.opt.writeErr, writeUnsure)
	assert.Contains(t, flat(open), "may or", "drawn in the dialog")

	m.closeWriteDialog()
	m = feed(t, m, optimizerLanded(m, io.ErrUnexpectedEOF))
	assert.Contains(t, toastWords(m), writeUnsure)
}
