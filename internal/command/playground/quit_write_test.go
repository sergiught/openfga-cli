package playground

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

const quitDuringWrite = "The new version is being written. If you quit, it may still be written."

// optimizing is the playground with an optimizer write on its way.
func optimizing(t *testing.T) Model {
	t.Helper()
	d, _ := writeDialog(t, referenceDSL(t), true)
	m := sized(t, d.(Model), 120, 36)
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
	// An older version is written again as it is.
	unchanged := func(t *testing.T) Model {
		m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, nil)
		m.client, _ = modelServer(t, reviewOld, "")
		m.modelIsLatest = false
		nm, _ := m.applyEditor()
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
	for name, open := range map[string]func(*testing.T) Model{
		"optimizer":       optimizing,
		"unchanged older": unchanged,
		"editor closed":   closed,
	} {
		for way, do := range ways {
			t.Run(name+"/"+way, func(t *testing.T) {
				m := do(open(t))
				require.NotNil(t, m.confirm)
				assert.Contains(t, flat(m), "Quit while the model is being written?")
				// The sentences wrap between what stands beside the box.
				assert.Equal(t, quitDuringWrite, m.confirm.detail)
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
			m := press(t, optimizing(t), "ctrl+c")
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
	m := optimizing(t)
	open := feed(t, m, optimizerLanded(m, io.ErrUnexpectedEOF))
	assert.Contains(t, open.opt.writeErr, writeUnsure)
	assert.Contains(t, flat(open), "may or", "drawn in the dialog")

	m.closeWriteDialog()
	m = feed(t, m, optimizerLanded(m, io.ErrUnexpectedEOF))
	assert.Contains(t, toastWords(m), writeUnsure)
}

const reviewOld = `model
  schema 1.1

type user

type document
  relations
    define owner: [user]
    define viewer: [user] or owner
`

func ownerTuple(user string) openfga.TupleKey {
	return openfga.TupleKey{User: user, Relation: "owner", Object: "document:plan"}
}

// editing is a playground with reviewOld open in the editor, the given tuples
// and assertions loaded.
func editing(t *testing.T, w, h int, tuples []openfga.TupleKey, assertions []openfga.Assertion) Model {
	t.Helper()
	m := playground(t, w, h)
	lm, err := modeltest.LoadModelBytes([]byte(reviewOld))
	require.NoError(t, err)
	m = feed(t, m, modelLoadedMsg{gen: m.modelGen, modelID: "model-1", dsl: reviewOld, graph: fga.ParseModel(lm.SDK), latest: true})
	var loaded []openfga.Tuple
	for _, k := range tuples {
		loaded = append(loaded, openfga.Tuple{Key: k})
	}
	m = feed(t, m, tuplesLoadedMsg{gen: m.tuplesGen, tuples: loaded})
	m = feed(t, m, assertionsLoadedMsg{gen: m.assertLoadGen, modelID: "model-1", assertions: assertions})
	m = press(t, panelOf(m, secModel), "e")
	require.True(t, m.editorOpen)
	return m
}

func save(t *testing.T, m Model, dsl string) (Model, tea.Cmd) {
	t.Helper()
	m.editor.SetValue(dsl)
	return send(t, m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
}

// switched is the Model section on an older version picked after model-1's
// assertions were read.
func switched(t *testing.T) Model {
	t.Helper()
	m := editing(t, 120, 36, nil, []openfga.Assertion{asks("viewer")})
	m.editorOpen = false
	lm, err := modeltest.LoadModelBytes([]byte(reviewOld))
	require.NoError(t, err)
	m = feed(t, m, modelLoadedMsg{gen: m.modelGen, modelID: "model-0", dsl: reviewOld, graph: fga.ParseModel(lm.SDK), older: true})
	return panelOf(m, secModel)
}

func asks(relation string) openfga.Assertion {
	return openfga.Assertion{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: relation, Object: "document:plan"}, Expectation: true}
}

// modelServer takes a model write and serves it back as model-2, with no
// assertions. A request whose path holds fail is refused.
func modelServer(t *testing.T, dsl, fail string) (*openfga.Client, *writeLog) {
	t.Helper()
	lm, err := modeltest.LoadModelBytes([]byte(dsl))
	require.NoError(t, err)
	lm.SDK.ID = "model-2"
	model, err := json.Marshal(map[string]any{"authorization_model": lm.SDK})
	require.NoError(t, err)
	l := &writeLog{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			l.mu.Lock()
			l.sent = append(l.sent, r.Method+" "+r.URL.Path)
			l.mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case fail != "" && r.Method != http.MethodGet && strings.Contains(r.URL.Path, fail):
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":"validation_error","message":"no"}`))
		case r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"authorization_model_id":"model-2"}`))
		case strings.Contains(r.URL.Path, "/authorization-models/"):
			_, _ = w.Write(model)
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	require.NoError(t, err)
	return cl, l
}
