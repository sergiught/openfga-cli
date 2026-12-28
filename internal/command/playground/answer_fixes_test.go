package playground

import (
	"errors"
	"slices"
	"strings"
	"testing"

	openfga "github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// reply is the server's answer to the question in the fields.
func reply(t *testing.T, m Model, msg queryResultMsg) Model {
	t.Helper()
	msg.storeID, msg.modelID, msg.gen = m.storeID, m.modelID, m.queryGen
	msg.mode, msg.ms = queryModes[m.qmode], 3
	copy(msg.vals[:], m.qform.Values())
	msg.badge = msg.mode == "check"
	return feed(t, m, msg)
}

// said is the screen down to the recent questions, which name older ones.
func said(m Model) string {
	s, _, _ := strings.Cut(seen(m), "Recent")
	return s
}

func TestAnotherQuestionsListIsNeverShown(t *testing.T) {
	t.Run("list-objects, none for either", func(t *testing.T) {
		m := inMode(t, 150, 42, "list-objects", "user:anne", "reader", "repo")
		m = reply(t, m, queryResultMsg{})
		assert.Contains(t, said(m), "user:anne doesn't have reader")
		m.qform.SetValues([]string{"user:beth", "writer", "team"})
		m = reply(t, m, queryResultMsg{})
		assert.Contains(t, said(m), "user:beth doesn't have writer")
		assert.NotContains(t, said(m), "user:anne")
	})
	t.Run("list-relations, as many unchecked", func(t *testing.T) {
		undecided := func(rel string) queryResultMsg {
			return queryResultMsg{unchecked: []string{rel}, why: errors.New("too deep")}
		}
		m := inMode(t, 150, 42, "list-relations", "user:anne", "repo:x")
		m = reply(t, m, undecided("reader"))
		first := seen(m)
		assert.Contains(t, said(m), "no relation on repo:x")
		m.qform.SetValues([]string{"user:anne", "doc:y"})
		m = reply(t, m, undecided("writer"))
		assert.NotEqual(t, first, seen(m))
		assert.Contains(t, said(m), "no relation on doc:y")
		assert.NotContains(t, said(m), "repo:x")
	})
	t.Run("across a store switch", func(t *testing.T) {
		m := inMode(t, 150, 42, "list-objects", "user:anne", "reader", "repo")
		m = reply(t, m, queryResultMsg{})
		assert.Contains(t, said(m), "user:anne doesn't have reader")
		m.selectStore(openfga.Store{ID: "other", Name: "other"})
		m.section = secQuery
		m.setQueryMode(1)
		m.qform.SetValues([]string{"user:beth", "writer", "team"})
		m = reply(t, m, queryResultMsg{})
		assert.Contains(t, said(m), "user:beth doesn't have writer")
		assert.NotContains(t, said(m), "user:anne")
	})
}

func TestStackedAnswerGoesWithItsQuestion(t *testing.T) {
	for _, c := range []struct {
		mode, shown string
		msg         queryResultMsg
		vals        []string
	}{
		{"check", "ALLOWED", queryResultMsg{ok: true}, []string{"user:anne", "reader", "repo:x"}},
		{"list-objects", "1 OBJECT", queryResultMsg{lines: []string{"repo:x"}}, []string{"user:anne", "reader", "repo"}},
	} {
		m := inMode(t, 80, 24, c.mode, c.vals...)
		m = reply(t, m, c.msg)
		assert.Contains(t, seen(m), c.shown, c.mode)
		changed := []string{c.vals[0], "read", c.vals[2]}
		m.qform.SetValues(changed)
		assert.NotContains(t, seen(m), c.shown, c.mode)
		m.qform.SetValues(c.vals)
		assert.Contains(t, seen(m), c.shown, c.mode)
	}
}

func TestDirectGrantIsDrawnTopToBottom(t *testing.T) {
	user, object := "user:anne.margaret.vanderbilt@example.com", "document:engineering/2026-roadmap-final"
	for _, size := range [][2]int{{70, 14}, {52, 10}} {
		m := inMode(t, size[0], size[1], "check", user, "viewer", object)
		p := nodes(at(user), at(object, "viewer"))
		m = withAnswer(m, queryResultMsg{vals: [3]string{user, "viewer", object}, ok: true, path: &p})
		assert.Contains(t, seen(m), "user:anne.margaret", "%v", size)
		assert.Contains(t, seen(m), "document:engineering", "%v", size)
	}
}

func TestPathNamesAreCutOnlyWithoutRoom(t *testing.T) {
	team := "team:openfga/backend-platform-engineers" // 39 cells
	m := inMode(t, 70, 24, "check", longQuestion[:]...)
	p := nodes(at("user:diane"), at(team, "member"), at("repo:openfga/openfga", "admin"))
	rows := strings.Join(m.pathRows(p, 52, 20), "\n")
	assert.Contains(t, rows, team)
}

func TestStepsNotShownCountsSteps(t *testing.T) {
	m := inMode(t, 150, 42, "check", longQuestion[:]...)
	m = withAnswer(m, queryResultMsg{vals: longQuestion, ok: true, path: &longPath})
	for rows := 1; rows < 8; rows++ {
		got := drawn(m, 30, rows)
		assert.NotContains(t, got, "4 steps", "%d rows", rows)
		// Drawn whole or counted: the object end is never cut off unsaid.
		if rows >= 3 && !strings.Contains(got, "3 steps not shown") {
			assert.Contains(t, got, "repo:openfga", "%d rows", rows)
		}
	}
}

func TestCrossIsPlainWithGlyphsOff(t *testing.T) {
	before := icons.Current()
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(before) })
	m := inMode(t, 150, 42, "check")
	assert.NotContains(t, m.resHeader(), "×")
	assert.Contains(t, m.resHeader(), "x")
}

func TestANewQuestionShowsTheTopOfRecent(t *testing.T) {
	m := inMode(t, 150, 42, "check")
	m.history, m.recentTop = recentChecks(5), 3
	m.pushHistory(histEntry{mode: "check", vals: longQuestion, ok: true})
	assert.Zero(t, m.recentTop)
}

func TestCompletionsThatArriveLateEndTheStepping(t *testing.T) {
	m := suggestModel(t)
	m.qform.FocusIndex(1)
	m.refreshQuerySuggestions()
	m = feed(t, m, key("ctrl+p")) // the last of three
	one := fga.Graph{Types: []fga.TypeNode{{Name: "repo", Relations: []fga.Relation{{Name: "admin"}}}}}
	m = feed(t, m, modelLoadedMsg{storeID: m.storeID, gen: m.modelGen, modelID: "another", graph: one})
	assert.Equal(t, one, m.graph)
	m = feed(t, m, key("right"))
	assert.Empty(t, m.qform.Values()[1])
}

func TestTypingDoesNotMoveTheForm(t *testing.T) {
	row := func(m Model) int {
		return slices.IndexFunc(strings.Split(seen(m), "\n"), func(l string) bool { return strings.Contains(l, "user:anne") })
	}
	m := inMode(t, 80, 24, "check", "user:anne", "reader", "repo:x")
	p := nodes(at("user:anne"), at("team:openfga/backend", "member"), at("team:openfga/core", "member"), at("repo:x", "admin"))
	m = withAnswer(m, queryResultMsg{vals: [3]string{"user:anne", "reader", "repo:x"}, ok: true, path: &p})
	m.enterQueryEdit()
	m.qform.FocusIndex(1)
	before := row(m)
	m = feed(t, m, key("backspace"))
	assert.NotContains(t, seen(m), "ALLOWED")
	assert.Equal(t, before, row(m), "the form moved")
	m = feed(t, m, key("r"))
	assert.Contains(t, seen(m), "ALLOWED")
	assert.Equal(t, before, row(m), "the form moved")
}
