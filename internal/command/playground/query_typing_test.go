package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func fieldType(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m = press(t, m, string(r))
	}
	return m
}

// answered is a query run from a field and answered, with the keys left where
// running it left them.
func askedFromField(t *testing.T, mode string) Model {
	t.Helper()
	m := inMode(t, 150, 42, mode, buttonQueries[mode]...)
	m = press(t, press(t, m, "i"), "ctrl+s")
	require.NotZero(t, m.queryPendingGen, "%v", m.result.err)
	return reply(t, m, answerFor(mode))
}

func TestOpeningTupleQueriesStartsTyping(t *testing.T) {
	m := atSize(t, 150, 42)
	m = press(t, m, "esc")
	m = press(t, press(t, m, "esc"), "4")
	m = press(t, m, "6")
	assert.True(t, m.editing)
}

func TestTypingAfterAnAnswerGoesIntoTheFields(t *testing.T) {
	for _, mode := range queryModes {
		m := askedFromField(t, mode)
		for _, text := range []string{"user:anne", "writer", "mhy"} {
			m = fieldType(t, m, text)
			assert.Contains(t, strings.Join(m.qform.Values(), "|"), text, mode)
		}
		assert.Equal(t, mode, queryModes[m.qmode])
		assert.False(t, m.assertionsWriting, mode)
		assert.False(t, m.historyPicking || m.helpOpen || m.showRes || m.pal != nil, mode)
		assert.Len(t, m.assertions, 1, mode)
	}
}

func TestTheModeActionIsNotTypedIntoAField(t *testing.T) {
	for _, typed := range []string{"", "user:an"} {
		m := inMode(t, 150, 42, "check")
		m = fieldType(t, press(t, m, "i"), typed)
		require.True(t, m.caretDrawn())
		held := m.qform.Values()[0]
		m, _ = pickPalette(t, press(t, m, "ctrl+k"), "Next query mode")
		assert.Equal(t, "list-objects", queryModes[m.qmode])
		assert.Equal(t, held, m.qform.Values()[0])
	}
}

func TestARunFreesTheLetterKeys(t *testing.T) {
	free := func() Model {
		m := askedFromField(t, "check")
		require.False(t, m.editing)
		return m
	}
	view := seen(free())
	for _, hint := range []string{"w why", "y copy", "m mode"} {
		assert.Contains(t, view, hint)
	}
	assert.NotEqual(t, free().resGen, press(t, free(), "w").resGen)
	assert.Equal(t, 1, press(t, free(), "m").qmode)
	assert.True(t, press(t, free(), "H").historyPicking)
	assert.False(t, press(t, free(), "y").editing)

	m := free()
	m = press(t, m, "u")
	assert.True(t, m.editing)
	// After an answer it starts the next question.
	assert.Zero(t, m.qform.FocusedIndex())
	assert.Equal(t, "u", m.qform.Values()[0])
}

// tab takes a completion and goes on, so that the next word does not land on the
// end of this one. A completion that still wants an id keeps the field.
func TestTabCompletesThenMovesOn(t *testing.T) {
	check := func(t *testing.T, m Model, values func(Model) []string, at func(Model) int) {
		t.Helper()
		m = press(t, fieldType(t, m, "us"), "tab")
		assert.Equal(t, "user:", values(m)[0])
		assert.Equal(t, 0, at(m), "it still needs an id")
		m = press(t, fieldType(t, m, "anne"), "tab")
		require.Equal(t, 1, at(m), "nothing to complete moves on")
		m = press(t, fieldType(t, m, "vie"), "tab")
		assert.Equal(t, "viewer", values(m)[1])
		assert.Equal(t, 2, at(m))
		m = fieldType(t, m, "repo:x")
		assert.Equal(t, []string{"user:anne", "viewer", "repo:x"}, values(m)[:3])
	}
	t.Run("query", func(t *testing.T) {
		check(t, press(t, inMode(t, 150, 42, "check"), "i"),
			func(m Model) []string { return m.qform.Values() },
			func(m Model) int { return m.qform.FocusedIndex() })
	})
	t.Run("write tuple", func(t *testing.T) {
		m := press(t, atSize(t, 150, 42), "4")
		m = press(t, m, "a")
		require.True(t, m.formDialogActive())
		check(t, m,
			func(m Model) []string { return m.form.Values() },
			func(m Model) int { return m.form.FocusedIndex() })
	})
}

// A server cuts a list at its limit and says nothing about it.
func TestListAnswerSaysItMayBeIncomplete(t *testing.T) {
	const want = "There may be more: a server stops a list at its limit (1,000 by default)"
	for _, mode := range []string{"list-objects", "list-users"} {
		for _, size := range [][2]int{{150, 42}, {100, 30}} {
			for n, told := range map[int]bool{999: false, 1000: true, 1200: false} {
				m := inMode(t, size[0], size[1], mode, buttonQueries[mode]...)
				var vals [3]string
				copy(vals[:], buttonQueries[mode])
				m = withAnswer(m, queryResultMsg{vals: vals, mode: mode, lines: repos(n)})
				words := strings.Join(strings.Fields(seen(m)), " ")
				assert.Equal(t, told, strings.Contains(words, "There may be more: a server stops"), "%s %v %d", mode, size, n)
				if told && size[0] == 150 {
					assert.Contains(t, words, want, "%s %d", mode, n)
				}
			}
		}
	}
}

// A first visit offers questions the loaded tuples can answer.
func TestEmptyQueriesOffersQuestions(t *testing.T) {
	m := atSize(t, 150, 42)
	require.NotEmpty(t, m.tuples)
	view := seen(m)
	assert.Contains(t, view, "Try")
	assert.Contains(t, regionIDs(m), "do:try:0")
	assert.NotContains(t, regionIDs(m), "do:try:3")

	clicked := clickID(t, m, "do:try:0")
	assert.NotZero(t, clicked.queryPendingGen)
	assert.Equal(t, m.tuples[0].Key.User, clicked.qform.Values()[0])

	for name, start := range map[string]Model{"letters": m, "typing": press(t, m, "i")} {
		picked := start
		for range len(picked.qform.Values()) + 1 {
			if picked.tryAt > 0 {
				break
			}
			picked = press(t, picked, "down")
		}
		require.Equal(t, 1, picked.tryAt, name)
		assert.Contains(t, seen(picked), "↵ ask", name)
		back := press(t, picked, "up")
		assert.Zero(t, back.tryAt, name)
		asked := press(t, picked, "enter")
		assert.NotZero(t, asked.queryPendingGen, name)
		assert.False(t, asked.editing, name)
	}

	// With no room for them, the arrows leave them alone.
	small := atSize(t, 80, 20)
	require.NotContains(t, regionIDs(small), "do:try:0")
	assert.Zero(t, press(t, small, "down").tryAt)

	m.tuples = nil
	assert.NotContains(t, regionIDs(m), "do:try:0")
}

// A check asked from a tuple is a look at that row: esc goes back to it.
func TestEscAfterCheckFromATupleGoesBack(t *testing.T) {
	m := press(t, atSize(t, 150, 42), "4")
	m = press(t, m, "down")
	row := m.tuplesList.Model.Index()
	m = press(t, m, "c")
	require.Equal(t, secQuery, m.section)
	require.False(t, m.editing)
	m = press(t, m, "esc")
	assert.Equal(t, secTuples, m.section)
	assert.Equal(t, row, m.tuplesList.Model.Index())
	assert.Equal(t, shell.FocusPanel, m.focus)

	// Gone elsewhere, esc is what it was.
	m = press(t, press(t, press(t, m, "c"), "7"), "6")
	m = press(t, press(t, m, "esc"), "esc")
	assert.Equal(t, secQuery, m.section)
}

// The fields keep the letters while a tree is on its way: none of them may run
// as a command in the meantime.
func TestLettersStayInTheFieldsUntilTheTreeLands(t *testing.T) {
	asks := map[string]func(Model) Model{
		"ctrl+w": func(m Model) Model { return press(t, m, "ctrl+w") },
		"click":  func(m Model) Model { return clickID(t, m, "type:ctrl+w") },
	}
	land := func(m Model) Model {
		nm, _ := m.Update(resolutionMsg{storeID: m.storeID, modelID: m.modelID, gen: m.resGen, root: &fga.ResNode{}})
		return nm.(Model)
	}
	for how, ask := range asks {
		typing := func() Model { return press(t, askedFromField(t, "check"), "i") }
		from := typing()
		waiting := ask(from)
		require.NotEqual(t, from.resGen, waiting.resGen, how)
		for _, key := range []string{"a", "w", "m", "y", "H", "p", "c", "q", "i", "h", "j", "k", "l", "g", "[", "]", "?"} {
			m := press(t, ask(typing()), key)
			assert.True(t, m.editing, "%s %s", how, key)
			assert.Contains(t, strings.Join(m.qform.Values(), "|"), key, "%s %s", how, key)
			assert.False(t, m.assertionsWriting || m.historyPicking || m.helpOpen || m.showRes, "%s %s", how, key)
			// Typed past the question: the tree does not jump over it.
			assert.False(t, land(m).showRes, "%s %s", how, key)
		}
		open := land(waiting)
		require.True(t, open.showRes, how)
		assert.False(t, open.editing, how)
		assert.True(t, press(t, open, "w").editing, how)
	}
}

const whyID = "do:action:Why it was answered this way"

func TestAPasteWhileTheFieldsAreLeftGoesIntoThem(t *testing.T) {
	m := atSize(t, 150, 42)
	require.False(t, m.editing)
	m = feed(t, m, tea.PasteMsg{Content: "user:anne"})
	assert.True(t, m.editing)
	assert.Equal(t, "user:anne", m.qform.Values()[0])
}

// A question the open model can only refuse is not offered.
func TestOfferedQuestionsFitTheModel(t *testing.T) {
	m := atSize(t, 150, 42)
	m.graph = *dslGraph(t, "type document\n  relations\n    define viewer: [user]\n")
	m.tuples = []openfga.Tuple{
		{Key: openfga.TupleKey{User: "user:anne", Relation: "removed", Object: "document:a"}},
		{Key: openfga.TupleKey{User: "robot:r2", Relation: "viewer", Object: "document:b"}},
		{Key: openfga.TupleKey{User: "user:beth", Relation: "viewer", Object: "gone:c"}},
		{Key: openfga.TupleKey{User: "user:carl", Relation: "viewer", Object: "document:d"}},
	}
	got := m.tryQuestions()
	require.Len(t, got, 1)
	assert.Equal(t, [3]string{"user:carl", "viewer", "document:d"}, got[0].vals)
}

func TestFooterSaysHowToReachTheQuestions(t *testing.T) {
	m := atSize(t, 150, 42)
	seen(m)
	assert.Contains(t, seen(m), "↓ questions")
	assert.Contains(t, seen(press(t, m, "i")), "↓ questions")
}
