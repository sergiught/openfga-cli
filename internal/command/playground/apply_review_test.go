package playground

import (
	"encoding/json"
	"errors"
	"fmt"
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
)

const reviewOld = `model
  schema 1.1

type user

type document
  relations
    define owner: [user]
    define viewer: [user] or owner
`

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

func ownerTuple(user string) openfga.TupleKey {
	return openfga.TupleKey{User: user, Relation: "owner", Object: "document:plan"}
}

func asks(relation string) openfga.Assertion {
	return openfga.Assertion{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: relation, Object: "document:plan"}, Expectation: true}
}

const noOwner = `model
  schema 1.1

type user

type document
  relations
    define viewer: [user]
`

func save(t *testing.T, m Model, dsl string) (Model, tea.Cmd) {
	t.Helper()
	m.editor.SetValue(dsl)
	return send(t, m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
}

func TestAHarmlessEditAppliesAtOnce(t *testing.T) {
	m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, nil)
	m, cmd := save(t, m, reviewOld+"    define editor: [user]\n")
	assert.NotNil(t, cmd)
	assert.True(t, m.modelApplying)
	assert.NotContains(t, seen(m), "Apply this model?")
	m = feed(t, m, modelAppliedMsg{origin: m.mutationOrigin(m.storeID, "model-1", m.modelApplyGen), modelID: "model-2"})
	assert.Contains(t, seen(m), "Wrote a new version; the old one stays")
	assert.Contains(t, seen(m), "(m switches) · model-2")
}

func TestARemovedRelationIsReviewedFirst(t *testing.T) {
	m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne"), ownerTuple("user:bob")}, nil)
	m, _ = save(t, m, noOwner)
	require.False(t, m.modelApplying)
	view := seen(m)
	for _, want := range []string{
		"Apply this model?", "relation document#owner removed", "document#viewer is defined differently",
		"2 of the 2 loaded tuples no longer fit", "user:anne owner document:plan", "↵ apply", "esc back",
	} {
		assert.Contains(t, view, want)
	}
	assert.NotContains(t, view, "Only the")

	back := press(t, m, "esc")
	assert.True(t, back.editorOpen)
	assert.Equal(t, noOwner, back.editor.Value())
	assert.NotContains(t, seen(back), "Apply this model?")

	applied := press(t, m, "enter")
	assert.True(t, applied.modelApplying)
	assert.NotContains(t, seen(applied), "Apply this model?")
}

func TestEscFromTheReviewKeepsCaretAndUndo(t *testing.T) {
	m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, nil)
	m = press(t, m, "esc")
	for _, k := range []string{"G", "d", "d", "d", "d"} {
		m = press(t, m, k)
	}
	require.NotContains(t, m.editor.Value(), "define viewer")
	before, at, top := m.editor.Value(), m.editor.Cursor(), m.editorTop
	m, _ = send(t, m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	require.Contains(t, seen(m), "Apply this model?")
	m = press(t, m, "esc")
	assert.Equal(t, []any{before, at, top}, []any{m.editor.Value(), m.editor.Cursor(), m.editorTop})
	m = press(t, m, "u")
	assert.NotEqual(t, before, m.editor.Value())
}

func TestTheReviewSaysItOnlyCheckedWhatIsLoaded(t *testing.T) {
	m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, nil)
	m.tuplesCapped = true
	m, _ = save(t, m, noOwner)
	assert.Contains(t, seen(m), "Only the 1 loaded tuple was checked.")
}

func TestAConditionThatNoLongerFitsIsReviewed(t *testing.T) {
	m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, nil)
	m, _ = save(t, m, strings.Replace(reviewOld, "owner: [user]", "owner: [user with recent]", 1)+
		"\ncondition recent(age: int) {\n  age < 3\n}\n")
	assert.Contains(t, seen(m), "The loaded tuple no longer fits")
}

func TestAssertionsStayingBehindAreReviewed(t *testing.T) {
	m := editing(t, 120, 36, nil, []openfga.Assertion{asks("viewer"), asks("owner")})
	m, _ = save(t, m, noOwner)
	view := seen(m)
	assert.Contains(t, view, "2 assertions are saved with the old version.")
	assert.Contains(t, view, "1 of them fits the new model.")
	assert.Contains(t, view, "[x] Copy 1 assertion")
	assert.Contains(t, seen(press(t, m, "c")), "[ ] Copy 1 assertion")
	assert.Contains(t, seen(clickID(t, m, "type:c")), "[ ] Copy 1 assertion")
	assert.Contains(t, seen(press(t, press(t, m, "tab"), "enter")), "[ ] Copy 1 assertion")
	assert.True(t, clickID(t, m, "type:enter").modelApplying)
}

func TestUnreadAssertionsAreSaidNotOffered(t *testing.T) {
	m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, nil)
	m.assertionsLoaded = false
	m, _ = save(t, m, noOwner)
	view := seen(m)
	assert.Contains(t, view, "The assertions of this version were not read")
	assert.NotContains(t, view, "Copy")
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

func TestOpeningTheEditorReadsUnreadAssertions(t *testing.T) {
	m := switched(t)
	m, cmd := send(t, m, key("e"))
	require.True(t, m.editorOpen)
	require.NotNil(t, cmd, "the editor did not ask for the assertions")
	assert.Equal(t, "model-0", m.assertAsked)

	m = feed(t, m, assertionsLoadedMsg{gen: m.assertLoadGen, modelID: "model-0"})
	m, _ = save(t, m, reviewOld+"    define editor: [user]\n")
	require.NotNil(t, m.review, "an older version is always shown first")
	assert.True(t, m.review.assertionsRead)
}

func TestAModelArrivingUnderTheEditorHasItsAssertionsRead(t *testing.T) {
	m := editing(t, 120, 36, nil, nil)
	lm, err := modeltest.LoadModelBytes([]byte(reviewOld))
	require.NoError(t, err)
	m = feed(t, m, modelLoadedMsg{gen: m.modelGen, modelID: "model-2", dsl: reviewOld, graph: fga.ParseModel(lm.SDK), latest: true})
	assert.Equal(t, "model-2", m.assertAsked)
}

func TestAssertionsNotReadOpenTheReview(t *testing.T) {
	for name, answer := range map[string]error{"in flight": nil, "failed": errors.New("boom")} {
		t.Run(name, func(t *testing.T) {
			m := press(t, switched(t), "e")
			if answer != nil {
				m = feed(t, m, assertionsLoadedMsg{gen: m.assertLoadGen, modelID: "model-0", err: answer})
			}
			m, _ = save(t, m, reviewOld+"    define editor: [user]\n")
			require.False(t, m.modelApplying, "written without knowing what stays behind")
			assert.Contains(t, seen(m), "were not read")
		})
	}
}

func TestAssertionsReadUnderTheReviewAreTakenIn(t *testing.T) {
	m := press(t, switched(t), "e")
	m, _ = save(t, m, reviewOld+"    define editor: [user]\n")
	require.NotNil(t, m.review)
	before := m
	m = feed(t, m, assertionsLoadedMsg{gen: m.assertLoadGen, modelID: "model-0", assertions: []openfga.Assertion{asks("viewer"), asks("nobody")}})
	view := seen(m)
	assert.Contains(t, view, "2 assertions")
	assert.Contains(t, view, "[x] Copy 1 assertion")
	assert.NotContains(t, view, "were not read")
	assert.False(t, before.review.assertionsRead, "the earlier model's review changed")

	m = press(t, m, "esc")
	assert.Nil(t, m.review)
}

func TestLateAssertionsThatAreNoneAreSaid(t *testing.T) {
	m := press(t, switched(t), "e")
	m, _ = save(t, m, reviewOld+"    define editor: [user]\n")
	m = feed(t, m, assertionsLoadedMsg{gen: m.assertLoadGen, modelID: "model-0"})
	assert.Contains(t, seen(m), "This version has no assertions.")
}

func TestEnterTwiceInTheReviewTypesNothing(t *testing.T) {
	m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, nil)
	m, _ = save(t, m, noOwner)
	require.NotNil(t, m.review)
	m, _ = send(t, m, key("enter"))
	require.True(t, m.modelApplying)
	m = press(t, m, "enter")
	m = press(t, m, "o")
	m = feed(t, m, tea.PasteMsg{Content: "pasted"})
	assert.Equal(t, noOwner, m.editor.Value())
}

func TestTheReviewSaysWhatApplyDoes(t *testing.T) {
	m := editing(t, 120, 36, []openfga.TupleKey{ownerTuple("user:anne")}, []openfga.Assertion{asks("viewer"), asks("viewer")})
	m, _ = save(t, m, noOwner)
	view := seen(m)
	for _, want := range []string{
		"Apply writes a new version. The old one stays.",
		"It is not deleted, but the new version does not count it.",
		"2 assertions are saved with the old version.",
		"c toggle copy",
	} {
		assert.Contains(t, view, want)
	}
	assert.Less(t, strings.Index(view, "Apply writes"), strings.Index(view, "Changes"))
}

func TestRestoringAnOlderVersionSaysWhatItWasComparedWith(t *testing.T) {
	m := switched(t)
	m = press(t, m, "e")
	m, _ = save(t, m, reviewOld)
	require.NotNil(t, m.review)
	view := seen(m)
	assert.Contains(t, view, "Changes from the older version you opened")
	assert.Contains(t, view, "No type or relation changes.")
}

func TestASmallWindowStartsWithTheCounts(t *testing.T) {
	m := editing(t, 40, 12, []openfga.TupleKey{ownerTuple("user:anne")}, []openfga.Assertion{asks("viewer"), asks("viewer")})
	m, _ = save(t, m, noOwner)
	require.NotNil(t, m.review)
	assert.Equal(t, "1 removed · 1 tuple doesn't fit · 2 assertions", m.review.counts())
	view := seen(m)
	// The line wraps here, so only its start is looked for whole.
	for _, want := range []string{"1 removed · 1 tuple", "2 assertions"} {
		assert.Contains(t, view, want)
	}
}

func TestTheReviewScrollsInASmallWindow(t *testing.T) {
	m := editing(t, 40, 12, []openfga.TupleKey{ownerTuple("user:anne")}, []openfga.Assertion{asks("viewer")})
	m, _ = save(t, m, noOwner)
	top := seen(m)
	require.Contains(t, top, "Apply this model?")
	assert.NotEqual(t, top, seen(press(t, m, "down")))
	ctrlD, _ := send(t, m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	assert.NotEqual(t, top, seen(ctrlD))
	wheeled := feed(t, m, tea.MouseWheelMsg{X: 20, Y: 5, Button: tea.MouseWheelDown})
	assert.NotEqual(t, top, seen(wheeled))
}

func TestTheReviewCopiesAfterTheWrite(t *testing.T) {
	for _, tc := range []struct {
		name, fail, want string
		writes           int
	}{
		{"copied", "", "Copied 1 assertion. 1 does not fit this model and was not copied.", 2},
		{"write refused", "/authorization-models", "", 1},
		{"copy refused", "/assertions/", "Nothing was copied.", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := editing(t, 140, 44, nil, []openfga.Assertion{asks("viewer"), asks("owner")})
			srv, log := modelServer(t, noOwner, tc.fail)
			m.client = srv
			m, _ = save(t, m, noOwner)
			m, cmd := send(t, m, key("enter"))
			var applied modelAppliedMsg
			for _, msg := range collectMsgs(cmd) {
				if a, ok := msg.(modelAppliedMsg); ok {
					applied = a
				}
			}
			m = feed(t, m, applied)
			assert.Len(t, log.writes(), tc.writes, "%v", log.writes())
			view := strings.Join(strings.Fields(strings.NewReplacer("│", " ", "┃", " ").Replace(seen(m))), " ")
			if tc.want == "" {
				assert.True(t, m.editorOpen)
				return
			}
			for _, word := range strings.Fields(tc.want) {
				assert.Contains(t, view, word)
			}
			assert.Equal(t, "model-2", m.assertReread)
			if tc.fail != "" {
				assert.Contains(t, m.status, "The server said: no. c in Assertions copies them.")
			}
		})
	}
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

// The review is made on the key itself, so it has to be quick.
func BenchmarkReviewApply(b *testing.B) {
	var d strings.Builder
	d.WriteString("model\n  schema 1.1\n\ntype user\n")
	for i := range 100 {
		fmt.Fprintf(&d, "\ntype t%d\n  relations\n    define owner: [user]\n    define editor: [user] or owner\n    define viewer: [user] or editor\n", i)
	}
	lm, _ := modeltest.LoadModelBytes([]byte(d.String()))
	m := newTestModel().(Model)
	m.modelDSL, m.graph, m.modelIsLatest = d.String(), fga.ParseModel(lm.SDK), true
	m.tuples = nil
	for i := range 1000 {
		m.tuples = append(m.tuples, openfga.Tuple{Key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: fmt.Sprintf("t%d:x", i%100)}})
	}
	nm, _ := m.Update(keyMsg("e"))
	m = nm.(Model)
	m.editorOpen = true
	m.editor.SetValue(strings.Replace(d.String(), "define viewer: [user] or editor", "define reader: [user] or editor", 1))
	for b.Loop() {
		if m.reviewApply() == nil {
			b.Fatal("no review")
		}
	}
}

// optWriting is the optimizer's write dialog, checked, over a model with one
// assertion that the optimized one takes and one that it does not.
func optWriting(t *testing.T, known bool) Model {
	t.Helper()
	m := review(t, referenceDSL(t)).(Model)
	m.assertions = []openfga.Assertion{
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: "can_view", Object: "organization:a"}, Expectation: true},
		asks("nobody"),
	}
	m.assertionsLoaded = known
	m = press(t, m, "a")
	opened, msgs := pressW(t, m, true)
	require.Len(t, msgs, 1)
	return opened.(Model)
}

func TestTheOptimizerWriteOffersTheAssertions(t *testing.T) {
	t.Parallel()
	m := optWriting(t, true)
	view := seen(m)
	assert.Equal(t, "Write [x] Copy 1 assertion [Cancel]", buttons(m))
	for _, want := range []string{"2 assertions are saved with the old version.", "1 of them fits the new model.", "[x] Copy 1 assertion", "c toggle copy"} {
		assert.Contains(t, view, want)
	}
	assert.Contains(t, seen(press(t, m, "c")), "[ ] Copy 1 assertion")
	assert.Contains(t, seen(clickID(t, m, "type:c")), "[ ] Copy 1 assertion")
	assert.Contains(t, seen(m), "[x] Copy 1 assertion", "the earlier model's box changed")

	after, err := m.opt.subset.After.DSL()
	require.NoError(t, err)
	srv, log := modelServer(t, after, "")
	m.client = srv
	m, cmd := send(t, m, key("y"))
	var applied modelAppliedMsg
	for _, msg := range collectMsgs(cmd) {
		if a, ok := msg.(modelAppliedMsg); ok {
			applied = a
		}
	}
	require.NotNil(t, applied.copy)
	assert.Equal(t, 1, applied.copy.copied)
	assert.Len(t, log.writes(), 2, "%v", log.writes())
	m = feed(t, m, applied)
	assert.Contains(t, m.status, "Copied 1 assertion.")
	assert.Equal(t, "model-2", m.assertReread)
}

func TestTheOptimizerWriteSaysUnreadAssertions(t *testing.T) {
	t.Parallel()
	m := optWriting(t, false)
	assert.Equal(t, "model-1", m.assertAsked)
	assert.Contains(t, seen(m), "were not read")
	m = feed(t, m, assertionsLoadedMsg{gen: m.assertLoadGen, modelID: "model-1", assertions: m.assertions})
	assert.NotContains(t, seen(m), "were not read")
}

// The copy box costs a narrow window no more than one row of the changes.
func TestTheCopyBoxTakesOneRowAtMost(t *testing.T) {
	t.Parallel()
	for _, h := range []int{16, 18, 20, 24} {
		m := feed(t, optWriting(t, true), tea.WindowSizeMsg{Width: 40, Height: h})
		_, _, with := m.writeDialogLayout()
		m.opt.carry = nil
		_, _, without := m.writeDialogLayout()
		assert.LessOrEqual(t, without-with, 1, "height %d", h)
	}
}

// landing is the assertions arriving under the open dialog.
func landing(t *testing.T, m Model) Model {
	t.Helper()
	return feed(t, m, assertionsLoadedMsg{gen: m.assertLoadGen, modelID: m.modelID, assertions: []openfga.Assertion{
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: "can_view", Object: "organization:a"}, Expectation: true},
		asks("viewer"),
	}})
}

func TestLateAssertionsLeaveTheFocusOnItsButton(t *testing.T) {
	t.Parallel()
	review := func(t *testing.T) Model {
		m := playground(t, 100, 30)
		lm, err := modeltest.LoadModelBytes([]byte(reviewOld))
		require.NoError(t, err)
		m = feed(t, m, modelLoadedMsg{gen: m.modelGen, modelID: "model-1", dsl: reviewOld, graph: fga.ParseModel(lm.SDK), latest: true})
		m = feed(t, m, tuplesLoadedMsg{gen: m.tuplesGen})
		m.assertions, m.assertionsLoaded = nil, false
		m = press(t, panelOf(m, secModel), "e")
		m, _ = save(t, m, reviewOld+"# a comment\n")
		require.NotNil(t, m.review)
		return m
	}
	write := func(t *testing.T) Model { return optWriting(t, false) }
	for name, tc := range map[string]struct {
		open func(*testing.T) Model
		keys []string
		on   string
	}{
		"review, tab to Apply":       {review, []string{"tab"}, "Apply"},
		"review, tab to Back":        {review, []string{"tab", "tab"}, "Back"},
		"review, shift+tab to Back":  {review, []string{"shift+tab"}, "Back"},
		"review, shift+tab to Apply": {review, []string{"shift+tab", "shift+tab"}, "Apply"},
		"write, on Cancel untouched": {write, nil, "Cancel"},
		"write, tab to Write":        {write, []string{"tab"}, "Write"},
		"write, tab to Cancel":       {write, []string{"tab", "tab"}, "Cancel"},
		"write, shift+tab to Write":  {write, []string{"shift+tab"}, "Write"},
		"write, shift+tab to Cancel": {write, []string{"shift+tab", "shift+tab"}, "Cancel"},
	} {
		t.Run(name, func(t *testing.T) {
			m := tc.open(t)
			for _, k := range tc.keys {
				m = press(t, m, k)
			}
			require.Contains(t, buttons(m), "["+tc.on+"]")
			m = landing(t, m)
			require.Contains(t, buttons(m), "Copy", "the box did not come")
			assert.Contains(t, buttons(m), "["+tc.on+"]")
		})
	}
}

// The box only ticks: unlike a button that answers, it leaves the focus where it
// was, by mouse as by key.
func TestTickingTheCopyBoxLeavesTheFocus(t *testing.T) {
	t.Parallel()
	m := optWriting(t, true)
	for _, toggled := range []Model{press(t, m, "c"), clickID(t, m, "type:c")} {
		assert.Equal(t, "Write [ ] Copy 1 assertion [Cancel]", buttons(toggled))
	}
	box := press(t, press(t, m, "tab"), "tab")
	require.Equal(t, "Write [[x] Copy 1 assertion] Cancel", buttons(box))
	for _, k := range []string{"space", "enter", "c"} {
		assert.Equal(t, "Write [[ ] Copy 1 assertion] Cancel", buttons(press(t, box, k)), "%s", k)
	}

	r := editing(t, 100, 30, nil, []openfga.Assertion{asks("viewer")})
	r, _ = save(t, r, reviewOld+"# a comment\n")
	require.Equal(t, "[x] Copy 1 assertion Apply Back", buttons(r))
	apply := press(t, r, "tab")
	apply = press(t, apply, "tab")
	require.Equal(t, "[x] Copy 1 assertion [Apply] Back", buttons(apply))
	for _, toggled := range []Model{press(t, apply, "c"), clickID(t, apply, "type:c")} {
		assert.Equal(t, "[ ] Copy 1 assertion [Apply] Back", buttons(toggled))
	}
}

// The server's message ends how it likes; the sentence after it starts after a
// stop either way.
func TestAFailedCopyEndsTheServersMessage(t *testing.T) {
	for message, want := range map[string]string{
		"invalid thing":  "invalid thing. They stay",
		"invalid thing.": "invalid thing. They stay",
	} {
		said, failed := appliedWords(modelAppliedMsg{copy: &modelCopy{err: errors.New(message)}})
		assert.True(t, failed)
		assert.Contains(t, said, want)
	}
}

// While the reviewed write is out no key of the editor answers, so nothing on
// screen offers one.
func TestTheEditorOffersNothingWhileAReviewedWriteIsOut(t *testing.T) {
	m := editing(t, 100, 30, []openfga.TupleKey{ownerTuple("user:anne")}, nil)
	m = press(t, m, "i")
	m, _ = save(t, m, noOwner)
	require.NotNil(t, m.review)
	m, _ = send(t, m, key("enter"))
	require.True(t, m.modelApplying)
	assert.Contains(t, statusRow(m), "writing…")
	assert.NotContains(t, statusRow(m), "esc")
	assert.Empty(t, titleTexts(m))

	refused := feed(t, m, modelAppliedMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.modelApplyGen), err: errors.New("no")})
	assert.Contains(t, statusRow(refused), "esc normal mode")
	assert.Contains(t, titleTexts(refused), "Close")
}

// A short window has one row to spare for the assertions, and the changes come
// into view under it.
func TestAShortWriteDialogShowsAChangeUnderTheAssertions(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{60, 16}, {40, 18}} {
		m := feed(t, optWriting(t, true), tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := seen(m)
		assert.Contains(t, view, "1 of 2 assertions fits.", "%v", size)
		assert.Contains(t, view, "organization#can_view", "%v:\n%s", size, view)
		assert.Contains(t, statusRow(m), " copy", "%v", size)
		assert.Contains(t, statusRow(m), "esc cancel", "%v", size)
	}
}

// The box is read away from the lines that count the assertions, so it says
// what it copies.
func TestTheCopyBoxSaysWhatItCopies(t *testing.T) {
	t.Parallel()
	for size, want := range map[[2]int]string{
		{80, 24}: "[x] Copy 1 assertion",
		{60, 16}: "[x] Copy 1 assertion",
		{40, 18}: "[x] Assertions",
		{40, 12}: "[x] Assertions",
		{40, 10}: "[x] Assertions",
	} {
		m := feed(t, optWriting(t, true), tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assert.Contains(t, seen(m), want, "%v", size)
	}
}
