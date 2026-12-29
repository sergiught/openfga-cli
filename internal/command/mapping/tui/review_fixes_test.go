package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/openfga/mapper/language"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// A write whose answer was lost may have changed the store, so the older record
// of the store no longer holds and the new report is the one to keep.
func TestALostAnswerReplacesTheOlderRecordOfTheStore(t *testing.T) {
	useIcons(t, icons.ModeUnicode)
	for name, tc := range map[string]struct {
		err  error
		kept bool // the older record still holds
	}{
		"timed out":      {errTimedOut, false},
		"cut":            {errCut, false},
		"gateway":        {errGateway, false},
		"never sent":     {errRefused, true},
		"no sign-in":     {errNoSignIn, true},
		"server refused": {errRefusedIt, true},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{}
			h := teamWs(t, store, added(2))
			h.w.apply.earlier = []pastRun{{store: applyStoreID, report: []string{"the older run"}}}
			h.w.opts.Apply.Writer = &failingWriter{store: store, at: 1, err: tc.err}
			h.resize(141, 38)
			h.planned()
			h.confirmApply()
			h.settleApply()
			h.w.apply.leaveStore(applyStoreID, "acme")
			require.Len(t, h.w.apply.earlier, 1)
			got := strings.Join(h.w.apply.earlier[0].report, "\n")
			require.Equal(t, tc.kept, got == "the older run", got)
			if !tc.kept {
				require.Contains(t, got, "Event 1 may or may not have been applied.")
			}
		})
	}
}

func TestDraggingThePanelScrollbarScrollsThePanel(t *testing.T) {
	var b strings.Builder
	b.WriteString("version: 1\nrules:\n")
	for i := range 30 {
		fmt.Fprintf(&b, "  - name: rule-%02d\n    when: input.type == \"x\"\n    tuples:\n", i)
		for j := range 40 {
			fmt.Fprintf(&b, "      - user: user:%d\n        relation: member\n        object: team:a\n", j)
		}
	}
	h := loadedWs(t, b.String())
	for i := range h.w.sess.Doc.Rules {
		h.w.sess.Doc.Rules[i].Sample = &mapping.Sample{Event: map[string]any{"type": "x"}}
	}
	h.w.rebuild()
	h.resize(160, 24)
	h.w.View()
	bar, ok := h.w.sh.Regions().Find("scrollbar:panel")
	require.True(t, ok, "the panel is not over full:\n%s", h.view())
	h.click(bar.X, bar.Y+bar.H-1)
	h.w.View()
	require.Positive(t, h.w.panelMax)
	require.Equal(t, h.w.panelMax, h.w.panelOff, "a press on the last row is the end")
	require.Contains(t, h.view(), "rule-00", "the list beside it stays")
	h.send(tea.MouseMotionMsg{X: bar.X, Y: bar.Y, Button: tea.MouseLeft})
	require.Zero(t, h.w.panelOff, "a drag to the first row is the start")
}

func TestTheWheelOverTheEventScrollsTheEvent(t *testing.T) {
	event := map[string]any{"type": "x"}
	for i := range 60 {
		event[fmt.Sprintf("field_%02d", i)] = i
	}
	h := loadedWs(t, twoRules)
	h.w.sess.Doc.Tests = []mapping.TestCase{{Name: "long", Input: event}}
	h.w.rebuild()
	h.resize(110, 30)
	h.press("3")
	st := h.w.stacks[paneTests]
	c := newTestEditor(h.w.sess, Focus{}, 0)
	st.items = append(st.items, c)
	x, y := cellOf(t, h.view(), "THE EVENT")

	h.wheel(tea.MouseWheelDown, x, y+2)
	h.w.View()
	require.Equal(t, wheelLines, c.evOff)
	for range 60 {
		h.wheel(tea.MouseWheelDown, x, y+2)
	}
	require.Contains(t, h.view(), "field_59")
	end := c.evOff
	h.wheel(tea.MouseWheelUp, x, y+2)
	h.w.View()
	require.Equal(t, end-wheelLines, c.evOff, "the first notch back moves it")

	h.wheel(tea.MouseWheelDown, x, y-2)
	h.w.View()
	require.Equal(t, end-wheelLines, c.evOff, "the wheel over the rows leaves the event")
}

// The model of the store is wanted still when one store could not give it.
func TestAStoreModelThatFailedIsReadFromTheNextStore(t *testing.T) {
	for name, tc := range map[string]struct {
		has   []string
		picks [][]string
		want  []string
	}{
		"back to a store that has one": {[]string{applyStoreID}, [][]string{{"down", "enter"}, {"up", "enter"}},
			[]string{applyStoreID, otherStoreID, applyStoreID}},
		"on from one that never had": {[]string{otherStoreID}, [][]string{{"down", "enter"}},
			[]string{applyStoreID, otherStoreID}},
	} {
		t.Run(name, func(t *testing.T) {
			var loads []string
			opts := storeModels(t, &loads, tc.has...)
			first, _ := opts.UseStore(applyStoreID)
			opts.Apply, opts.Store, opts.LoadStoreModel = first, "profile p, store "+applyStoreID, first.LoadModel
			h := loadedWsWith(t, twoRules, opts)
			h.resize(160, 40)
			h.cmds = append(h.cmds, h.w.useModel(modelChoice{kind: modelStore}))
			h.run()
			for _, keys := range tc.picks {
				choose(h, "4")
				h.press(keys...)
				h.run()
			}
			require.Equal(t, tc.want, loads, h.view())
			require.NotNil(t, h.w.sess.Index, h.view())
		})
	}
}

// A file in use is kept, whatever store failed to give a model before.
func TestAFailedStoreModelDoesNotReplaceTheFileInUse(t *testing.T) {
	var loads []string
	opts := storeModels(t, &loads, otherStoreID)
	first, _ := opts.UseStore(applyStoreID)
	opts.Apply, opts.Store, opts.LoadStoreModel = first, "profile p, store "+applyStoreID, first.LoadModel
	h := loadedWsWith(t, twoRules, opts)
	h.resize(160, 40)
	path := h.w.path + ".fga"
	writeFile(t, path, twoTypeModel)
	h.cmds = append(h.cmds, h.w.useModel(modelChoice{kind: modelFile, path: path}))
	h.cmds = append(h.cmds, h.w.useModel(modelChoice{kind: modelStore}))
	h.run()
	choose(h, "4")
	h.press("down", "enter")
	h.run()
	require.Equal(t, []string{applyStoreID}, loads)
	require.Equal(t, path, h.w.model.path)
}

// While r resumes, a lost run names no command. It has to once another store is
// chosen, since r goes then.
func TestALostRunSaysHowToResumeWhenItsStoreIsLeft(t *testing.T) {
	for _, lost := range []error{errTimedOut, errCut, errRefused} {
		store := &fakeStore{}
		h := teamWs(t, store, added(3))
		stores := storeChoices(&fakeStore{}, nil, twoStores...)
		h.w.opts.Stores, h.w.opts.UseStore = stores.Stores, stores.UseStore
		h.w.opts.Apply.Writer = &failingWriter{store: store, at: 2, err: lost}
		h.resize(130, 40)
		h.planned()
		h.confirmApply()
		h.settleApply()
		require.Equal(t, 2, h.w.apply.resumeAt)
		require.Empty(t, h.w.apply.resumeHow, "r does it here")
		how := h.w.resumeCommand(2)
		require.Contains(t, how[0], "--from-event 2")
		for _, key := range []string{"down", "up"} {
			choose(h)
			h.press(key, "enter")
			h.run()
			require.Len(t, h.w.apply.earlier, 1)
			require.Equal(t, how, h.w.apply.earlier[0].how)
			require.Contains(t, strings.ReplaceAll(h.applyBody(), `\`, ""), flat(strings.ReplaceAll(how[0], `\`, "")))
		}
	}
}

// A model warning in the same part of a rule must not hide that it does not
// compile, neither in the list of rules nor in the rule's own rows.
func TestAnErrorIsShownOverAWarning(t *testing.T) {
	doc := &mapping.Document{Rules: []mapping.Rule{{Name: "r", When: `input.type == "a"`, Tuples: []mapping.Tuple{
		{User: "user:{{ input. }}", Relation: "member", Object: "robot:1"},
	}}}}
	s := NewSession(t.Context(), doc, &mapping.ModelIndex{Types: map[string][]string{"user": nil, "team": {"member"}}})
	lint := mapping.Lint(doc, s.Index)
	require.NotEmpty(t, lint)
	require.Empty(t, mapping.Blocking(lint), "the model only warns")

	// What only warns is not told twice, in Check's words too.
	s.Findings = []mapping.Finding{{Rule: 0, Section: "tuple", Message: lint[0].Message, Warning: true}}
	require.Equal(t, lint, s.withFindings(lint))

	s.Findings = []mapping.Finding{{Rule: 0, Section: "tuple", Message: "does not compile"}}
	all := s.withFindings(lint)
	for _, got := range []func() (mapping.Problem, bool){
		func() (mapping.Problem, bool) { return worstProblem(all, 0) },
		func() (mapping.Problem, bool) { return sectionProblem(all, 0, "tuples") },
	} {
		p, ok := got()
		require.True(t, ok)
		require.False(t, p.Warning)
		require.Equal(t, "does not compile", p.Message)
	}
	spoke := newRuleSpoke(s, Focus{Rule: 0})
	rows := spoke.rows()
	require.Contains(t, rows[len(rows)-1].Desc, "does not compile")
}

// A second apply to the same store must not go through the first one's writer,
// whose model may no longer be the latest.
func TestEveryRunGetsAWriterOfItsOwn(t *testing.T) {
	store := &fakeStore{}
	h := teamWs(t, store, added(3))
	h.w.opts.Apply.Writer = nil
	runs := 0
	h.w.opts.Apply.NewRun = func() mapping.TupleWriter {
		runs++
		return store
	}
	for want := 1; want <= 2; want++ {
		h.planned()
		h.confirmApply()
		h.settleApply()
		require.Equal(t, want, runs, h.applyBody())
	}
}

// An event sent in several requests says nothing by itself: the older record
// holds until one of them may have reached the store.
func TestAnEventInSeveralRequestsKeepsTheOlderRecordUntilOneIsWritten(t *testing.T) {
	for name, tc := range map[string]struct {
		at   int // the request that fails, 0 for a stop before the first
		err  error
		kept bool
	}{
		"stopped before the first": {0, nil, true},
		"first refused":            {1, errRefusedIt, true},
		"first never sent":         {1, errRefused, true},
		"first timed out":          {1, errTimedOut, false},
		"second refused":           {2, errRefusedIt, false},
		"second never sent":        {2, errRefused, false},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{}
			h := teamWs(t, store, added(1))
			h.w.apply.earlier = []pastRun{{store: applyStoreID, report: []string{"the older run"}}}
			h.w.opts.Apply.Writer = &failingWriter{store: store, at: tc.at, err: tc.err}
			ep := &h.planned().Events[0]
			gone := ep.Changes[0]
			gone.Action = language.ActionDelete
			ep.Atomic, ep.Changes = false, append(ep.Changes, gone)
			h.confirmApply()
			if tc.at == 0 {
				h.press("ctrl+c")
			}
			h.settleApply()
			require.Equal(t, tc.kept, len(h.w.apply.earlier) == 1, h.applyBody())
		})
	}
}
