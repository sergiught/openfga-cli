package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

func openSave(t *testing.T, m Model) Model {
	t.Helper()
	tm, _ := m.Update(key("a"))
	m = tm.(Model)
	require.Equal(t, formWriteAssertion, m.formKind, "no form: %q", m.status)
	return m
}

func sendForm(t *testing.T, m Model) Model {
	t.Helper()
	return pumpUntil(t, m, "the save", func(m Model) bool { return !m.assertionsWriting && !m.loading }, key("ctrl+s")).(Model)
}

func unboxed(view string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r >= 0x2500 && r < 0x2600 {
			return ' '
		}
		return r
	}, ansi.Strip(view))), " ")
}

func TestSaveOpensAFilledFormAndSendsNothing(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		s := newSaveServer(t)
		m := s.screen(t)
		if allowed {
			err := s.cl.Tuples.Write(t.Context(), &openfga.WriteRequest{Writes: &openfga.WriteRequestTuples{
				TupleKeys: []openfga.TupleKey{{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}},
			}}, openfga.WithStore(s.store))
			require.NoError(t, err)
		}
		m = answeredCheck(t, m)
		answer, expect := "denied", "allowed"
		if allowed {
			answer, expect = expect, answer
		}
		reads := len(s.sent("/assertions/"))
		m = openSave(t, m)

		assert.Len(t, s.sent("/assertions/"), reads, "opening sends nothing")
		assert.Equal(t, []string{"user:anne", "viewer", "document:roadmap"}, m.form.Values()[:3])
		assert.Equal(t, "Expect", m.form.FocusedLabel())
		view := unboxed(plainView(m))
		assert.Contains(t, view, "Save as an assertion")
		assert.Contains(t, view, "The answer was "+answer+". Change Expect if it should be "+expect+".")

		m = sendForm(t, m)
		assert.Equal(t, 1, s.puts()) // the tuple is written with a POST
		got := s.stored(t, s.older)
		require.Len(t, got, 1)
		assert.Equal(t, anneAssertion(allowed).TupleKey, got[0].TupleKey)
		assert.Equal(t, allowed, got[0].Expectation)
		wantToast(t, m, toast.Success, "Saved as an assertion: expects "+answer)
		assert.Equal(t, secQuery, m.section)
		assert.True(t, m.queryWhyReady(), "the answer is still there")
	}
}

func TestSaveWithExpectTurnedRound(t *testing.T) {
	s := newSaveServer(t)
	m := openSave(t, answeredCheck(t, s.screen(t)))
	tm, _ := m.Update(key("space"))
	m = sendForm(t, tm.(Model))

	got := s.stored(t, s.older)
	require.Len(t, got, 1)
	assert.True(t, got[0].Expectation)
	wantToast(t, m, toast.Success, "Saved as an assertion: expects allowed")
}

func TestSaveFormHoldsContextAndContextualTuples(t *testing.T) {
	s := newSaveServer(t)
	ctx := []string{`{"ip":"10.0.0.1"}`, "user:bob viewer document:other; user:carl viewer document:other"}
	m := openSave(t, answeredCheck(t, s.screen(t, ctx...)))
	view := unboxed(plainView(m))
	assert.Contains(t, view, "10.0.0.1")
	assert.Contains(t, view, "user:bob viewer document:other")
	sendForm(t, m)

	got := s.stored(t, s.older)
	require.Len(t, got, 1)
	assert.Equal(t, map[string]any{"ip": "10.0.0.1"}, got[0].Context)
	require.Len(t, got[0].ContextualTuples, 2)
	assert.Equal(t, "user:bob", got[0].ContextualTuples[0].User)
	assert.Equal(t, "user:carl", got[0].ContextualTuples[1].User)
}

// Letters typed on after "a" are not commands and change nothing.
func TestSaveFormTakesNoStrayLetters(t *testing.T) {
	s := newSaveServer(t)
	m := openSave(t, answeredCheck(t, s.screen(t)))
	before, reads := m.form.Values(), len(s.sent("/assertions/"))
	tm := pump(t, m, key("n"), key("n"), key("e"))
	assert.Equal(t, before, tm.(Model).form.Values())
	tm = pump(t, tm, key("esc"))
	got := tm.(Model)
	assert.Equal(t, formNone, got.formKind)
	assert.Equal(t, secQuery, got.section)
	assert.True(t, got.queryWhyReady())
	assert.Len(t, s.sent("/assertions/"), reads)
}

// The add form of Assertions, opened after, is not the save form.
func TestAddAfterSaveIsTheAddForm(t *testing.T) {
	s := newSaveServer(t)
	m := openSave(t, answeredCheck(t, s.screen(t)))
	tm := pump(t, m, key("esc"), key("7"), key("a"))
	view := unboxed(plainView(tm.(Model)))
	assert.Contains(t, view, "Add an assertion")
	assert.NotContains(t, view, "The answer was")
}

func TestSaveFormFitsASmallScreen(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t))
	for _, size := range [][2]int{{60, 16}, {40, 10}} {
		tm, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		open := openSave(t, tm.(Model))
		view := plainView(open)
		assert.LessOrEqual(t, len(strings.Split(view, "\n")), size[1], "%v\n%s", size, view)
		assert.Contains(t, view, "Expect", "%v\n%s", size, view)
		if size[0] == 60 {
			assert.Contains(t, unboxed(view), "if it should be allowed.", "%v\n%s", size, view)
		}
	}
}

// A check asked from an assertion can have conditions, which the form's text
// leaves out: a retyped tuple would lose its own, so saving says so first.
func TestSaveFormSaysAConditionWouldBeDropped(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t, "", "user:bob viewer document:other"))
	m = openSave(t, m)
	m.assertOf.qctx.contextual[0].Condition = &openfga.RelationshipCondition{Name: "office_hours"}
	vals := m.form.Values()
	vals[6] = "user:carl editor document:other"
	m.form.SetValues(vals)

	tm, _ := m.Update(key("ctrl+s"))
	m = tm.(Model)
	assert.Equal(t, formWriteAssertion, m.formKind)
	assert.Contains(t, unboxed(plainView(m)), "Saving drops the condition office_hours")
	assert.Zero(t, s.puts())
}

// refusedSave opens the form, turns Expect round, changes the relation and
// sends it to a server that refuses the write.
func refusedSave(t *testing.T, s *saveServer, m Model) (Model, []string) {
	t.Helper()
	m = openSave(t, m)
	tm, _ := m.Update(key("space"))
	m = tm.(Model)
	vals := m.form.Values()
	vals[2] = "document:other"
	m.form.SetValues(vals)
	s.failing("PUT ")
	return m, vals
}

func TestARefusedSaveBringsTheFormBack(t *testing.T) {
	s := newSaveServer(t)
	ctx := []string{`{"ip":"10.0.0.1"}`, "user:bob viewer document:other"}
	m, sent := refusedSave(t, s, answeredCheck(t, s.screen(t, ctx...)))
	m = sendForm(t, m)

	require.Equal(t, formWriteAssertion, m.formKind)
	assert.Equal(t, sent, m.form.Values())
	assert.Contains(t, unboxed(plainView(m)), "refused here")
	tm := pump(t, m, key("esc")) // the reason
	view := unboxed(plainView(tm.(Model)))
	assert.Contains(t, view, "Save as an assertion")
	assert.Contains(t, view, "document:other")

	s.failing("")
	m = sendForm(t, tm.(Model))
	got := s.stored(t, s.older)
	require.Len(t, got, 1)
	assert.Equal(t, "document:other", got[0].TupleKey.Object)
	assert.True(t, got[0].Expectation)
}

func TestARefusedSaveIsKeptWhileAway(t *testing.T) {
	for name, away := range map[string]func(*Model){
		"another section": func(m *Model) { m.section = secTuples },
		"typing":          func(m *Model) { m.enterQueryEdit() },
	} {
		s := newSaveServer(t)
		m, sent := refusedSave(t, s, answeredCheck(t, s.screen(t)))
		tm, cmd := m.Update(key("ctrl+s"))
		m = tm.(Model)
		away(&m)
		m = drive(t, m, nil, cmd, "the refusal", func(m Model) bool { return !m.assertionsWriting && !m.loading }).(Model)
		require.Equal(t, formNone, m.formKind, name)
		wantToast(t, m, toast.Error, "refused here")

		m.section, m.editing = secQuery, false
		m.qform.Blur()
		m = openSave(t, m)
		assert.Equal(t, sent, m.form.Values(), name)
	}
}

func TestANewAnswerForgetsARefusedSave(t *testing.T) {
	s := newSaveServer(t)
	m, _ := refusedSave(t, s, answeredCheck(t, s.screen(t)))
	m = sendForm(t, m)
	tm := pump(t, m, key("esc")) // the reason
	m = tm.(Model)
	m.formKind, m.form = formNone, nil // left as it is, not given up
	m = openSave(t, answeredCheck(t, m))
	assert.Equal(t, []string{"user:anne", "viewer", "document:roadmap", "false"}, m.form.Values()[:4])
}

func TestEscForgetsARefusedSave(t *testing.T) {
	s := newSaveServer(t)
	m, _ := refusedSave(t, s, answeredCheck(t, s.screen(t)))
	tm := pump(t, sendForm(t, m), key("esc"), key("esc"))
	m = openSave(t, tm.(Model))
	assert.Equal(t, "false", m.form.Values()[expectField])
}

// A condition warned about is not warned about again after the reopen.
func TestARefusedSaveRemembersTheConditionWarning(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t, "", "user:bob viewer document:other"))
	// As `w` on an assertion leaves it: its tuples have conditions the fields
	// cannot show.
	m.resFromAssert, m.showRes = true, false
	m.result.qctx.contextual[0].Condition = &openfga.RelationshipCondition{Name: "office_hours"}
	m = openSave(t, m)
	vals := m.form.Values()
	vals[6] = "user:carl editor document:other"
	m.form.SetValues(vals)
	s.failing("PUT ")
	tm := pump(t, m, key("ctrl+s"), key("esc")) // the warning
	m = sendForm(t, tm.(Model))
	require.Equal(t, formWriteAssertion, m.formKind)
	assert.Contains(t, unboxed(plainView(m)), "refused here")
	tm = pump(t, m, key("esc"))
	tm, _ = tm.Update(key("ctrl+s"))
	assert.True(t, tm.(Model).assertionsWriting)
}

// The open model is another than the check's: it has no say.
func TestSaveForAnOlderModelIsNotJudgedByTheOpenOne(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t))
	m.modelID = s.newer
	m.graph = fga.Graph{Types: []fga.TypeNode{{Name: "user"}, {Name: "document", Relations: []fga.Relation{{Name: "editor"}}}}}
	m = sendForm(t, openSave(t, m))

	assert.Equal(t, formNone, m.formKind)
	assert.NotContains(t, unboxed(plainView(m)), "no relation")
	assert.Len(t, s.stored(t, s.older), 1)
	wantToast(t, m, toast.Success, "Saved as an assertion")
}

func TestSaveFormKeepsItsWordsWhenTheStoreGoes(t *testing.T) {
	s := newSaveServer(t)
	m := openSave(t, answeredCheck(t, s.screen(t)))
	m.replaceStoreState("", "", "")
	view := unboxed(plainView(m))
	assert.Contains(t, view, "Save as an assertion")
	assert.Contains(t, view, "The answer was denied.")
	tm, _ := m.Update(key("ctrl+s"))
	m = tm.(Model)
	assert.Equal(t, formWriteAssertion, m.formKind)
	assert.Contains(t, strings.ToLower(unboxed(plainView(m))), m.noStoreReason())
	m = pump(t, m, key("esc")).(Model)
	assert.Contains(t, unboxed(plainView(m)), "Save as an assertion")
	assert.Zero(t, s.puts())
}

func TestSaveFormSaysTheQuestionChanged(t *testing.T) {
	const changed = "You changed the question. Set Expect to the answer it should give."
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t, `{"ip":"10.0.0.1"}`, "user:bob viewer document:other"))
	for _, size := range [][2]int{{150, 42}, {80, 24}, {60, 16}} {
		tm, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		open := openSave(t, tm.(Model))
		asked := open.form.Values()
		tall := len(strings.Split(plainView(open), "\n"))
		rows := func() int { head, form := open.formRows(); return head*100 + form }
		was := rows()
		for i, v := range map[int]string{0: "user:bob", 1: "editor", 2: "document:x", 5: `{"ip":"10.0.0.2"}`, 6: ""} {
			vals := append([]string(nil), asked...)
			vals[i] = v
			open.form.SetValues(vals)
			assert.Contains(t, unboxed(plainView(open)), changed, "%v field %d", size, i)
			assert.Equal(t, was, rows(), "%v", size)
			assert.Len(t, strings.Split(plainView(open), "\n"), tall, "%v", size)
			open.form.SetValues(asked)
			assert.Contains(t, unboxed(plainView(open)), "The answer was denied.", "%v field %d", size, i)
		}
	}
}

func TestSaveFormHasShortWordsWhereTheSentenceDoesNotFit(t *testing.T) {
	s := newSaveServer(t)
	m := answeredCheck(t, s.screen(t))
	tm, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	open := openSave(t, tm.(Model))
	assert.Contains(t, unboxed(plainView(open)), "Answer: denied. Change Expect?")
	vals := open.form.Values()
	vals[0] = "user:bob"
	open.form.SetValues(vals)
	assert.Contains(t, unboxed(plainView(open)), "Set Expect to the right answer")
}

func TestARefusedSaveStaysAMessageWhereTheFormWouldCoverSomething(t *testing.T) {
	for name, away := range map[string]func(*Model){
		"the sidebar":  func(m *Model) { m.focus = shell.FocusSidebar },
		"the Why tree": func(m *Model) { m.showRes = true },
	} {
		s := newSaveServer(t)
		m, _ := refusedSave(t, s, answeredCheck(t, s.screen(t)))
		tm, cmd := m.Update(key("ctrl+s"))
		m = tm.(Model)
		away(&m)
		m = drive(t, m, nil, cmd, "the refusal", func(m Model) bool { return !m.assertionsWriting && !m.loading }).(Model)
		assert.Equal(t, formNone, m.formKind, name)
		wantToast(t, m, toast.Error, "refused here")
	}
}

func TestAQuestionExplainedAgainStartsItsOwnSave(t *testing.T) {
	s := newSaveServer(t)
	asked := anneAssertion(true)
	m := s.screen(t)
	m.assertions, m.assertionsLoaded, m.assertModelID = []openfga.Assertion{asked}, true, m.modelID
	m.populateAssertions()
	explain := func(m Model) Model {
		m.formKind, m.form = formNone, nil
		m.section, m.focus, m.showRes = secAssertions, shell.FocusPanel, false
		// The check's own answer, with the tree still on its way.
		tm, _ := m.Update(key("w"))
		m = tm.(Model)
		tm, _ = m.Update(assertOneMsg{storeID: m.storeID, modelID: m.assertModelID, gen: m.assertGen, result: assertResult{got: true}})
		m = tm.(Model)
		require.True(t, m.answerShown())
		m.pendingLoads, m.loading = 0, false // the tree is not waited for
		return m
	}

	first, sent := refusedSave(t, s, explain(m))
	first = sendForm(t, first)
	first = pump(t, first, key("esc")).(Model) // the reason

	again := openSave(t, explain(first))
	assert.NotEqual(t, sent, again.form.Values())
	assert.Equal(t, []string{"user:anne", "viewer", "document:roadmap"}, again.form.Values()[:3])
}
