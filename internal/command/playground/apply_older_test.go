package playground

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/modeltest"
)

const newestID = "01MATBNEWEST0000000000ZZZZ"

// reviewNewest is what has been written since reviewOld.
const reviewNewest = `model
  schema 1.1

type billing

type user

type document
  relations
    define approved: [user]
    define owner: [user]
    define viewer: [user] or owner
`

// newestServer serves dsl as the store's newest model under id, or refuses
// while down is set. It counts the reads of the list of models.
func newestServer(t *testing.T, id, dsl string, down *atomic.Bool) (*openfga.Client, *atomic.Int32, *writeLog) {
	t.Helper()
	lm, err := modeltest.LoadModelBytes([]byte(dsl))
	require.NoError(t, err)
	lm.SDK.ID = id
	list, err := json.Marshal(map[string]any{"authorization_models": []any{lm.SDK}})
	require.NoError(t, err)
	reads, l := &atomic.Int32{}, &writeLog{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method != http.MethodGet:
			l.mu.Lock()
			l.sent = append(l.sent, r.Method+" "+r.URL.Path)
			l.mu.Unlock()
			_, _ = w.Write([]byte(`{"authorization_model_id":"model-2"}`))
		case down != nil && down.Load():
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":"validation_error","message":"no"}`))
		default:
			reads.Add(1)
			assert.Equal(t, "1", r.URL.Query().Get("page_size"), "more than the newest was read")
			_, _ = w.Write(list)
		}
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	require.NoError(t, err)
	return cl, reads, l
}

// olderEditing is the editor on an older version, with the server holding dsl as
// the newest.
func olderEditing(t *testing.T, w, h int, newest string, down *atomic.Bool) (Model, *writeLog) {
	t.Helper()
	m := switched(t)
	m = feed(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	cl, _, log := newestServer(t, newestID, newest, down)
	m.client = cl
	m = press(t, m, "e")
	m = feed(t, m, assertionsLoadedMsg{gen: m.assertLoadGen, modelID: "model-0"})
	return m, log
}

// newestAnswered feeds m what cmd brings about the newest version.
func newestAnswered(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	for _, msg := range collectMsgs(cmd) {
		if n, ok := msg.(newestModelMsg); ok {
			return feed(t, m, n)
		}
	}
	require.Fail(t, "the newest version was not asked for")
	return m
}

// oneLine is the screen with the wrapping taken out.
func oneLine(m Model) string {
	return strings.Join(strings.Fields(strings.NewReplacer("│", " ", "┃", " ").Replace(seen(m))), " ")
}

const added = reviewOld + "    define editor: [user]\n"

func TestWritingAnOlderModelSaysWhatOfTheNewestWillBeGone(t *testing.T) {
	m, log := olderEditing(t, 120, 36, reviewNewest, nil)
	m, cmd := save(t, m, added)
	require.False(t, m.modelApplying)
	view := seen(m)
	assert.Contains(t, view, "Write an older model as the newest?")
	assert.Contains(t, view, "Reading the newest version…")
	assert.Equal(t, "(Apply) [Cancel]", buttons(m))
	assert.False(t, press(t, m, "y").modelApplying, "written before the newest was known")

	m = newestAnswered(t, m, cmd)
	view = oneLine(m)
	for _, want := range []string{
		"You opened version model-0. The newest version has these, and they will be gone:",
		"type billing", "relation document#approved", "Changes from the older version you opened",
		"relation document#editor added", "y apply", "esc cancel",
	} {
		assert.Contains(t, view, want)
	}
	assert.Less(t, strings.Index(view, "type billing"), strings.Index(view, "Changes from"))
	assert.NotContains(t, view, "↵ apply")

	// A second press of the key that opened it, and ↵, write nothing.
	again, _ := send(t, m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	assert.False(t, again.modelApplying)
	back := press(t, again, "enter")
	assert.False(t, back.modelApplying)
	assert.Nil(t, back.review)
	assert.True(t, back.editorOpen)
	assert.Equal(t, added, back.editor.Value(), "the text was lost")
	assert.Empty(t, log.writes())

	for name, do := range map[string]func() Model{
		"y":       func() Model { return press(t, m, "y") },
		"tab ↵":   func() Model { return press(t, press(t, m, "tab"), "enter") },
		"a click": func() Model { return clickID(t, m, "type:y") },
	} {
		assert.True(t, do().modelApplying, "%s", name)
	}
}

func TestAnOlderModelIsReviewedWhenNothingGoes(t *testing.T) {
	m, _ := olderEditing(t, 120, 36, reviewOld, nil)
	m, cmd := save(t, m, added)
	require.False(t, m.modelApplying)
	m = newestAnswered(t, m, cmd)
	// The box alone: the sentence wraps, and the editor's line numbers show beside it.
	assert.Contains(t, strings.Join(strings.Fields(strings.Join(boxText(m), " ")), " "),
		"You opened version model-0. No type, relation or condition of the newest version will be gone.")
}

func TestARedefinedRelationIsNotCalledNothing(t *testing.T) {
	m, _ := olderEditing(t, 120, 36, strings.Replace(reviewOld, "[user] or owner", "[user, user:*]", 1), nil)
	m, cmd := save(t, m, added)
	view := oneLine(newestAnswered(t, m, cmd))
	assert.Contains(t, view, "the newest definition of document#viewer")
	assert.Contains(t, view, "user:* as a user of document#viewer")
}

func TestAnUnreadNewestVersionIsSaidAndCanBeTriedAgain(t *testing.T) {
	down := &atomic.Bool{}
	down.Store(true)
	m, _ := olderEditing(t, 120, 36, reviewNewest, down)
	m, cmd := save(t, m, added)
	m = newestAnswered(t, m, cmd)
	view := oneLine(m)
	assert.Contains(t, view, "The newest version could not be read, so what will be gone is not known. r tries again.")
	assert.Contains(t, view, "r try again")
	assert.NotContains(t, view, "No type, relation or condition")
	assert.True(t, press(t, m, "y").modelApplying, "writing stays possible")

	down.Store(false)
	m, cmd = send(t, m, key("r"))
	m = newestAnswered(t, m, cmd)
	assert.Contains(t, oneLine(m), "type billing")
}

// An answer to a dialog that was closed does not land in the next one.
func TestAnEarlierNewestAnswerIsDropped(t *testing.T) {
	m, _ := olderEditing(t, 120, 36, reviewNewest, nil)
	m, first := save(t, m, added)
	m = press(t, m, "esc")
	m, _ = save(t, m, added)
	m = newestAnswered(t, m, first)
	assert.Contains(t, seen(m), "Reading the newest version…")
}

// The open version turns out to be the newest after all, so nothing is left
// behind and it is written as the newest one is.
func TestAVersionThatTurnsOutNewestIsNotCalledOlder(t *testing.T) {
	m := switched(t)
	m.client, _, _ = newestServer(t, "model-0", reviewOld, nil)
	m = press(t, m, "e")
	m = feed(t, m, assertionsLoadedMsg{gen: m.assertLoadGen, modelID: "model-0"})
	m, cmd := save(t, m, added)
	m = newestAnswered(t, m, cmd)
	assert.True(t, m.modelApplying)
	assert.Nil(t, m.review)
}

// The store may go, and its models with it, while the newest one is read.
func TestTheNewestModelOfAStoreThatWentWritesNothing(t *testing.T) {
	for _, tt := range []struct {
		name  string
		leave func(*Model)
	}{
		{"store gone", func(m *Model) { m.loseStore() }},
		{"other store", func(m *Model) {
			m.replaceStoreState("store-2", "Other", "model-9")
			m.modelLoaded, m.modelDSL = true, reviewOld
		}},
		{"other model", func(m *Model) { m.modelID, m.modelDSL = "model-9", reviewOld }},
		{"other connection", func(m *Model) { m.connGen++ }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, log := olderEditing(t, 120, 36, reviewNewest, nil)
			m, _ = save(t, m, added)
			require.True(t, m.review.reading)
			tt.leave(&m)
			answer := m.answer

			nm, cmd := send(t, m, newestModelMsg{gen: m.review.gen, id: m.review.modelID, dsl: reviewOld})
			collectMsgs(cmd)
			assert.False(t, nm.modelApplying, "written to what the review was not about")
			assert.Empty(t, log.sent)
			assert.False(t, nm.modelIsLatest)
			assert.Equal(t, answer, nm.answer, "the answer is not this connection's")
			assert.False(t, nm.review.reading, "the review waits for good")
			assert.True(t, nm.review.unread)
			assert.Equal(t, added, nm.editor.Value())
		})
	}
}
