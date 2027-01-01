package playground

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// loggedAnswer is a check answered by a server, its request in the log.
func loggedAnswer(t *testing.T, w, h int) Model {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"allowed":true}`))
	}))
	t.Cleanup(srv.Close)
	m := playground(t, w, h)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	cl, err := openfga.NewClient(srv.URL,
		openfga.WithBaseTransport(apilog.Transport(http.DefaultTransport, m.recorder, srv.URL, nil)))
	require.NoError(t, err)
	m.client, m.reqCtx = cl, context.Background()
	m.storeID, m.modelID = "01ARZ3NDEKTSV4RRFFQ69G5FAV", ""
	m = press(t, press(t, m, "6"), "esc")
	send := m.sendQuery("check", [3]string{"user:anne", "viewer", "doc:1"}, nil, queryCtx{})
	m.qform.SetValues([]string{"user:anne", "viewer", "doc:1"})
	m = feed(t, m, send())
	require.True(t, m.answerShown())
	return m
}

func TestMovesEscReturnsFromTheAnswersRequest(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		m := keyed(t, loggedAnswer(t, size[0], size[1]), "ctrl+o")
		require.Equal(t, secAPILogs, m.section)
		assert.Contains(t, footer(m), "esc back", "at %v", size)
		assert.NotContains(t, footer(m), "esc list", "at %v", size)

		m = keyed(t, m, "esc")
		assert.Equal(t, secQuery, m.section, "at %v", size)
		assert.Equal(t, shell.FocusPanel, m.focus)
		assert.True(t, m.answerShown(), "the answer is still there")
		assert.Equal(t, []string{"user:anne", "viewer", "doc:1"}, m.qform.Values()[:3])
	}
}

func TestMovesAnotherSectionForgetsTheWayBack(t *testing.T) {
	m := keyed(t, loggedAnswer(t, 150, 42), "ctrl+o", "7", "9")
	require.Equal(t, secAPILogs, m.section)
	m = keyed(t, m, "esc")
	assert.Equal(t, secAPILogs, m.section)
	assert.Equal(t, shell.FocusSidebar, m.focus)
}

// A check asked from a tuple is still one esc from it after a look at the request.
func TestMovesTheRequestKeepsTheWayBackToATuple(t *testing.T) {
	m := loggedAnswer(t, 150, 42)
	m.checkedFrom = secTuples
	m = keyed(t, m, "ctrl+o", "esc", "esc")
	assert.Equal(t, secTuples, m.section)
}

func TestMovesUpFromTheFirstFieldReachesTheModes(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}, {60, 16}} {
		m := inMode(t, size[0], size[1], "check", "user:anne")
		m = press(t, press(t, m, "i"), "up")
		assert.False(t, m.editing, "at %v", size)
		assert.Contains(t, footer(m), "←→ mode", "at %v", size)
		assert.Contains(t, seen(m), "‹check›", "the row with the keys is marked, at %v", size)

		m = press(t, m, "right")
		assert.Equal(t, "list-objects", queryModes[m.qmode])
		m = press(t, press(t, m, "right"), "left")
		assert.Equal(t, "list-objects", queryModes[m.qmode], "the row keeps the keys")
		m = press(t, m, "left")
		assert.Equal(t, "check", queryModes[m.qmode])

		for _, back := range []string{"down", "enter"} {
			n := press(t, m, back)
			assert.True(t, n.editing, "%s at %v", back, size)
			assert.Zero(t, n.qform.FocusedIndex(), back)
			assert.NotContains(t, seen(n), "‹check›")
		}
	}
}

func TestMovesDownFromTheLastFieldStillReachesContext(t *testing.T) {
	m := press(t, inMode(t, 150, 42, "check"), "i")
	m = press(t, press(t, press(t, m, "down"), "down"), "down")
	assert.Equal(t, 3, m.qform.FocusedIndex())
	assert.True(t, m.editing)
}

func TestMovesTheFooterNamesTheModeKeyInAField(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {80, 24}} {
		m := press(t, inMode(t, size[0], size[1], "check"), "i")
		assert.Contains(t, footer(m), "↑ mode", "empty, at %v", size)
		m = fieldType(t, m, "user:anne")
		assert.Contains(t, footer(m), "↑ mode", "typed, at %v", size)
	}
}

func TestMovesEnterAfterAnAnswerGoesToTheFirstField(t *testing.T) {
	for _, c := range []struct {
		mode  string
		field int
	}{{"check", 0}, {"list-objects", 0}, {"list-users", 2}, {"list-relations", 0}} {
		for _, k := range []string{"enter", "i"} {
			m := askedFromField(t, c.mode)
			m.qform.FocusIndex(1)
			m.qform.FocusIndex(queryFieldCount(c.mode) - 1)
			m.qform.Blur()
			m = press(t, m, k)
			require.True(t, m.editing, c.mode)
			assert.Equal(t, c.field, m.qform.FocusedIndex(), "%s %s", c.mode, k)
			held := m.qform.Values()[c.field]
			assert.Equal(t, held+"x", press(t, m, "x").qform.Values()[c.field], "the cursor is at the end")
		}
	}
}

// With no answer on screen, the field last used has the keys again.
func TestMovesEnterWithoutAnAnswerKeepsTheField(t *testing.T) {
	m := inMode(t, 150, 42, "check", "user:anne")
	m.qform.FocusIndex(2)
	m.qform.Blur()
	assert.Equal(t, 2, press(t, m, "enter").qform.FocusedIndex())
}

func TestMovesTypingNeverJoinsTwoObjects(t *testing.T) {
	const repo = "repo:openfga/openfga"
	listRelations := func() Model {
		m := inMode(t, 150, 42, "check", "user:anne", "admin", repo)
		m.graph = fga.Graph{Types: []fga.TypeNode{{Name: "user"}, {Name: "team"}, {Name: "repo"}}}
		m.rebuildQueryForm()
		m.qform.SetValues([]string{"user:anne", "admin", repo})
		m.qform.FocusIndex(2)
		m.setQueryMode(3)
		m.qform.FocusIndex(0)
		m = press(t, m, "i")
		return press(t, m, "tab")
	}
	m := listRelations()
	require.Equal(t, 1, m.qform.FocusedIndex())
	require.Equal(t, repo, m.qform.Values()[1], "the mode change keeps the object")
	assert.Equal(t, repo+"-2", fieldType(t, m, "-2").qform.Values()[1], "the cursor is at its end")
	// The models share one form, so each case starts its own.
	assert.Equal(t, "repo:other", fieldType(t, listRelations(), "repo:other").qform.Values()[1])
	assert.Equal(t, "team:core", fieldType(t, listRelations(), "team:core").qform.Values()[1])

	pasted := feed(t, listRelations(), tea.PasteMsg{Content: "team:core"})
	assert.Equal(t, "team:core", pasted.qform.Values()[1])
}

func TestMovesABadObjectIsCaughtBeforeItIsSent(t *testing.T) {
	for _, c := range []struct {
		mode string
		vals []string
	}{
		{"check", []string{"user:anne", "viewer", "a:b:c"}},
		{"list-users", []string{"user", "viewer", "a:b:c"}},
		{"list-relations", []string{"user:anne", "a:b:c"}},
	} {
		m := inMode(t, 150, 42, c.mode, c.vals...)
		m = press(t, press(t, m, "i"), "ctrl+s")
		assert.Zero(t, m.queryPendingGen, "%s: nothing is sent", c.mode)
		assert.Contains(t, seen(m), `Object is not type:id. You typed "a:b:c".`, c.mode)
	}
}
