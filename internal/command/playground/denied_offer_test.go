package playground

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/language/pkg/go/transformer"
	openfga "github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/sandbox"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

const offerWords = "This tuple would allow it:"

// sandboxStart is held while a sandbox starts: the migration library keeps its
// dialect in a global variable, which two parallel starts would both write.
var sandboxStart sync.Mutex

// startSandbox starts the embedded server and stops it when the test ends.
func startSandbox(t *testing.T) *sandbox.Session {
	t.Helper()
	sandboxStart.Lock()
	defer sandboxStart.Unlock()
	session, err := sandbox.Start(t.Context(), sandbox.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// offerServer is the embedded server with a store of the model dsl holding keys.
func offerServer(t *testing.T, dsl string, keys ...openfga.TupleKey) (*openfga.Client, string, openfga.AuthorizationModel) {
	t.Helper()
	ctx := t.Context()
	cl, err := openfga.NewClient(startSandbox(t).Endpoint())
	require.NoError(t, err)
	st, err := cl.Stores.Create(ctx, &openfga.CreateStoreRequest{Name: "offer"})
	require.NoError(t, err)
	js, err := transformer.TransformDSLToJSON(dsl)
	require.NoError(t, err)
	var req openfga.WriteAuthorizationModelRequest
	require.NoError(t, json.Unmarshal([]byte(js), &req))
	written, err := cl.AuthorizationModels.Write(ctx, &req, openfga.WithStore(st.ID))
	require.NoError(t, err)
	var am openfga.AuthorizationModel
	require.NoError(t, json.Unmarshal([]byte(js), &am))
	am.ID = written.AuthorizationModelID
	if len(keys) > 0 {
		require.NoError(t, cl.Tuples.Write(ctx, &openfga.WriteRequest{
			Writes: &openfga.WriteRequestTuples{TupleKeys: keys},
		}, openfga.WithStore(st.ID), openfga.WithAuthorizationModel(am.ID)))
	}
	return cl, st.ID, am
}

// offerAsked has just asked q in Tuple Queries of a real server holding keys,
// and shows the answer.
func offerAsked(t *testing.T, w, h int, q [3]string, qc queryCtx, keys ...openfga.TupleKey) Model {
	t.Helper()
	return offerAskedOf(t, deniedDSL, w, h, q, qc, keys...)
}

// offerAskedOf is offerAsked with a model of its own.
func offerAskedOf(t *testing.T, dsl string, w, h int, q [3]string, qc queryCtx, keys ...openfga.TupleKey) Model {
	t.Helper()
	m := sizedModel(t, w, h)
	m.client, m.storeID, m.modelID = nil, "", ""
	cl, store, am := offerServer(t, dsl, keys...)
	m.client, m.storeID, m.modelID = cl, store, am.ID
	m.graph, m.modelDSL = fga.ParseModel(&am), dsl
	m.tuples, m.tuplesLoaded = nil, true
	for _, k := range keys {
		m.tuples = append(m.tuples, openfga.Tuple{Key: k})
	}
	m.section, m.focus = secQuery, shell.FocusPanel
	m.enterQueryEdit()
	m.qShowContext = len(qc.contextual) > 0 || len(qc.context) > 0
	m.rebuildQueryForm()
	vals := []string{q[0], q[1], q[2]}
	if m.qShowContext {
		vals = append(vals, "true", formatContextJSON(qc.context), formatContextualTuples(qc.contextual))
	}
	m.qform.SetValues(vals)
	return offerAnswered(t, m, "ctrl+s")
}

// offerAnswered presses k and waits for the check's answer it leads to.
func offerAnswered(t *testing.T, m Model, k string) Model {
	t.Helper()
	seq := m.result.seq
	return pumpUntil(t, m, "the answer", func(m Model) bool {
		return m.result.badge && m.result.seq != seq && !m.loading && !m.tupleMutating
	}, key(k)).(Model)
}

// offerFlat is the answer's card as one line.
func offerFlat(m Model) string { return strings.Join(strings.Fields(card(m)), " ") }

func TestTheOfferedTupleAllowsTheCheckOnARealServer(t *testing.T) {
	t.Parallel()
	anne := func(rel string) [3]string { return [3]string{"user:anne", rel, "document:1"} }
	held := func(rel string) openfga.TupleKey { return key3("user:anne", rel, "document:1") }
	timed := held("timed")
	timed.Condition = &openfga.RelationshipCondition{Name: "temporal_access"}
	bans := key3("team:a#member", "banned", "document:1")
	bans.Condition = &openfga.RelationshipCondition{Name: "temporal_access"}
	bansNow := bans
	bansNow.Condition = &openfga.RelationshipCondition{
		Name: "temporal_access", Context: map[string]any{"current_time": "2022-01-01T00:00:00Z"},
	}
	for name, c := range map[string]struct {
		q     [3]string
		qc    queryCtx
		keys  []openfga.TupleKey
		offer string // the relation of the offered tuple, "" for none
	}{
		"direct": {q: anne("reader"), keys: []openfga.TupleKey{key3("user:bob", "writer", "document:1")}, offer: "reader"},
		"beside a group": {q: anne("reader"), keys: []openfga.TupleKey{
			key3("team:a#member", "reader", "document:1"), key3("user:bob", "member", "team:a"),
		}, offer: "reader"},
		"beside a parent": {q: anne("reader"), keys: []openfga.TupleKey{
			key3("folder:x", "parent", "document:1"), key3("user:bob", "viewer", "folder:x"),
		}, offer: "reader"},
		"under but not":    {q: anne("viewer"), keys: []openfga.TupleKey{key3("user:bob", "banned", "document:1")}, offer: "viewer"},
		"taken by but not": {q: anne("viewer"), keys: []openfga.TupleKey{held("viewer"), held("banned")}},
		// The server refuses a check whose "but not" needs a parameter it lacks.
		"but not lacks a parameter": {q: anne("viewer"), keys: []openfga.TupleKey{bans}},
		"but not has its parameter from the question": {
			q: anne("viewer"), keys: []openfga.TupleKey{bans}, offer: "viewer",
			qc: queryCtx{context: map[string]any{"current_time": "2022-01-01T00:00:00Z"}},
		},
		"but not has its parameter from the tuple": {q: anne("viewer"), keys: []openfga.TupleKey{bansNow}, offer: "viewer"},
		"the other side": {q: anne("can_publish"), keys: []openfga.TupleKey{held("editor")}, offer: "approved"},
		"its condition false": {
			q: anne("timed"), keys: []openfga.TupleKey{timed},
			qc: queryCtx{context: map[string]any{"current_time": "2024-01-01T00:00:00Z"}},
		},
		"only with a condition": {q: anne("timed"), keys: []openfga.TupleKey{key3("user:bob", "writer", "document:1")}},
		"contextual tuples":     {q: anne("can_publish"), qc: queryCtx{contextual: []openfga.TupleKey{held("editor")}}},
	} {
		t.Run(name, func(t *testing.T) {
			m := offerAsked(t, 150, 45, c.q, c.qc, c.keys...)
			require.False(t, m.result.ok)
			if c.offer == "" {
				assert.NotContains(t, offerFlat(m), offerWords)
				assert.NotContains(t, regionIDs(m), "do:action:"+writeAction)
				return
			}
			tuple := "user:anne " + c.offer + " document:1"
			require.Contains(t, offerFlat(m), offerWords+" "+tuple)
			before := m.history

			m = press(t, m, "t")
			require.Equal(t, formWriteTuple, m.formKind, seen(m))
			assert.Equal(t, []string{"user:anne", c.offer, "document:1"}, m.form.Values()[:3])
			m = offerAnswered(t, m, "ctrl+s")

			assert.True(t, m.result.ok, seen(m))
			assert.Contains(t, ansi.Strip(m.queryBody()), "ALLOWED")
			require.Len(t, m.history, len(before))
			assert.True(t, m.history[0].ok)
		})
	}
}

// The server passes over a tuple that lacks a condition's parameter when
// another of its kind on the same relation has no condition, and refuses the
// check otherwise.
func TestTheOfferKnowsWhichTupleTheServerPassesOver(t *testing.T) {
	t.Parallel()
	const dsl = `model
  schema 1.1

type user

type team
  relations
    define member: [user]

type group
  relations
    define member: [user]

type folder
  relations
    define blocked: [user]

type document
  relations
    define parent: [folder, folder with ca]
    define banned: [team#member, team#member with ca, group#member]
    define muted: [user]
    define allowed: [team#member, team#member with ca]
    define viewer: [user] but not banned
    define quiet: [user] but not (banned or muted)
    define loud: [user] but not (muted and banned)
    define both: [user] and allowed
    define seen: [user] but not blocked from parent

condition ca(x: int) {
  x > 0
}`
	k := func(user, rel string) openfga.TupleKey { return key3(user, rel, "document:1") }
	with := func(key openfga.TupleKey, context map[string]any) openfga.TupleKey {
		key.Condition = &openfga.RelationshipCondition{Name: "ca", Context: context}
		return key
	}
	lacks := with(k("team:a#member", "banned"), nil)
	plain := k("team:b#member", "banned")
	grants := with(k("team:a#member", "allowed"), nil)
	parent := with(k("folder:a", "parent"), nil)
	inA := key3("user:anne", "member", "team:a")
	inB := key3("user:anne", "member", "team:b")
	muted := k("user:anne", "muted")
	for name, c := range map[string]struct {
		rel   string
		keys  []openfga.TupleKey
		offer bool
	}{
		"beside a plain group":     {"viewer", []openfga.TupleKey{lacks, plain}, true},
		"user in the passed group": {"viewer", []openfga.TupleKey{lacks, plain, inA}, true},
		"user in the plain group":  {"viewer", []openfga.TupleKey{lacks, plain, inB}, false},
		"alone":                    {"viewer", []openfga.TupleKey{lacks}, false},
		"two of them":              {"viewer", []openfga.TupleKey{lacks, with(k("team:c#member", "banned"), nil)}, false},
		"beside a false condition": {"viewer", []openfga.TupleKey{lacks, with(plain, map[string]any{"x": 0})}, false},
		"beside another type":      {"viewer", []openfga.TupleKey{lacks, k("group:g#member", "banned")}, false},
		"under or":                 {"quiet", []openfga.TupleKey{lacks, plain}, true},
		"under or, alone":          {"quiet", []openfga.TupleKey{lacks}, false},
		"under and":                {"loud", []openfga.TupleKey{lacks, plain, muted}, true},
		"under and, alone":         {"loud", []openfga.TupleKey{lacks, muted}, false},
		"a side of and":            {"both", []openfga.TupleKey{grants, k("team:b#member", "allowed"), inB}, true},
		"a side of and, passed":    {"both", []openfga.TupleKey{grants, k("team:b#member", "allowed"), inA}, false},
		"a parent":                 {"seen", []openfga.TupleKey{parent, k("folder:b", "parent")}, true},
		"a parent alone":           {"seen", []openfga.TupleKey{parent}, false},
	} {
		t.Run(name, func(t *testing.T) {
			q := [3]string{"user:anne", c.rel, "document:1"}
			m := offerAskedOf(t, dsl, 150, 45, q, queryCtx{}, c.keys...)
			require.False(t, m.result.ok)
			if !c.offer {
				assert.NotContains(t, offerFlat(m), offerWords)
				// The server would not have allowed it.
				require.NoError(t, m.client.Tuples.Write(t.Context(), &openfga.WriteRequest{
					Writes: &openfga.WriteRequestTuples{TupleKeys: []openfga.TupleKey{k(q[0], c.rel)}},
				}, openfga.WithStore(m.storeID), openfga.WithAuthorizationModel(m.modelID)))
				res, err := m.client.Relationships.Check(t.Context(), &openfga.CheckRequest{
					TupleKey:             openfga.CheckRequestTupleKey{User: q[0], Relation: c.rel, Object: q[2]},
					AuthorizationModelID: m.modelID,
				}, openfga.WithStore(m.storeID))
				assert.True(t, err != nil || !res.Allowed)
				return
			}
			require.Contains(t, offerFlat(m), offerWords+" "+strings.Join(q[:], " "))
			m = offerAnswered(t, press(t, m, "t"), "ctrl+s")
			assert.True(t, m.result.ok, seen(m))
		})
	}
}

// deniedAnne has been denied reader on document:1 and offers to write it.
func deniedAnne(t *testing.T, w, h int) Model {
	t.Helper()
	m := offerAsked(t, w, h, [3]string{"user:anne", "reader", "document:1"}, queryCtx{},
		key3("user:bob", "writer", "document:1"))
	require.False(t, m.result.ok)
	return m
}

func storedTuples(t *testing.T, m Model) int {
	t.Helper()
	res, err := m.client.Tuples.Read(t.Context(), &openfga.ReadRequest{}, openfga.WithStore(m.storeID))
	require.NoError(t, err)
	return len(res.Tuples)
}

// While the question is typed the offer is a button, and esc in the form leaves
// the answer as it was. A click gives the letters back to the fields; tab had
// already left them.
func TestTheOfferIsAButtonWhileTyping(t *testing.T) {
	ways := map[string]func(*testing.T, Model) Model{
		"click": func(t *testing.T, m Model) Model { return clickID(t, m, "do:action:"+writeAction) },
		"tab": func(t *testing.T, m Model) Model {
			for range 10 {
				if m.qbtn == "do:action:"+writeAction {
					break
				}
				m = press(t, m, "tab")
			}
			return press(t, m, "enter")
		},
	}
	for name, open := range ways {
		t.Run(name, func(t *testing.T) {
			m := press(t, deniedAnne(t, 150, 45), "i")
			require.True(t, m.typingInQuery())
			assert.Contains(t, seen(m), "Write tuple")
			was := m.result.seq

			got := open(t, m)
			require.Equal(t, formWriteTuple, got.formKind, seen(got))
			assert.Equal(t, 1, storedTuples(t, got), "written before the form was sent")
			got = press(t, got, "esc")
			assert.Equal(t, formNone, got.formKind)
			assert.Equal(t, name == "click", got.typingInQuery())
			assert.Equal(t, was, got.result.seq)
			assert.Contains(t, offerFlat(got), offerWords)
		})
	}
}

// Without proof t is a letter like any other, and the help leaves it out.
func TestTIsOfferedOnlyWithProof(t *testing.T) {
	m := deniedAnne(t, 150, 45)
	assert.Contains(t, footer(m), "t write tuple")
	assert.Contains(t, seen(press(t, m, "?")), "write the tuple that would allow")

	no := offerAsked(t, 150, 45, [3]string{"user:anne", "timed", "document:1"}, queryCtx{},
		key3("user:bob", "writer", "document:1"))
	assert.NotContains(t, seen(no), "Write tuple")
	assert.NotContains(t, seen(press(t, no, "?")), "write the tuple that would allow")
	no = press(t, no, "t")
	assert.Equal(t, formNone, no.formKind)
	assert.Contains(t, no.qform.Values()[no.qform.FocusedIndex()], "t")
}

// A tuple changed in the form is written as typed, and the question is still
// the one asked again.
func TestAChangedTupleStillAsksTheCheckAgain(t *testing.T) {
	m := press(t, deniedAnne(t, 150, 45), "t")
	m.form.SetValues([]string{"user:bob", "reader", "document:1", "", ""})
	m = offerAnswered(t, m, "ctrl+s")
	assert.Equal(t, 2, storedTuples(t, m))
	assert.False(t, m.result.ok)
	assert.Equal(t, "user:anne", m.result.vals[0])
	assert.Len(t, m.history, 1)
	assert.Contains(t, offerFlat(m), offerWords)
}

// Who has gone elsewhere while the write was out stays there.
func TestNothingAsksAgainElsewhere(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(*Model){
		"another section": func(m *Model) { m.section = secTuples },
		"another store":   func(m *Model) { m.storeID = "other" },
		"another mode":    func(m *Model) { m.setQueryMode(1) },
		"another question": func(m *Model) {
			m.qform.SetValues([]string{"user:zed", "reader", "document:1"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := press(t, deniedAnne(t, 150, 45), "t")
			m, cmd := send(t, m, key("ctrl+s"))
			require.NotNil(t, cmd)
			require.True(t, m.tupleMutating)
			leave(&m)
			where := m.section
			m, _ = send(t, m, tupleWrittenMsg{
				origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen),
				key:    key3("user:anne", "reader", "document:1"),
			})
			assert.Equal(t, where, m.section)
			assert.Zero(t, m.queryPendingGen, "asked again")
		})
	}
}

// A refused write keeps the form and what was typed, and the check is asked
// once the tuple is put right.
func TestARefusedWriteKeepsTheFormAndTheQuestion(t *testing.T) {
	m := press(t, deniedAnne(t, 150, 45), "t")
	m.form.SetValues([]string{"user:bob", "writer", "document:1", "", ""})
	m = pumpUntil(t, m, "the refusal", func(m Model) bool { return m.formErr != "" }, key("ctrl+s")).(Model)
	assert.Equal(t, "user:bob", m.form.Values()[0])
	m = press(t, m, "enter")
	m.form.SetValues([]string{"user:anne", "reader", "document:1", "", ""})
	m = offerAnswered(t, m, "ctrl+s")
	assert.True(t, m.result.ok, seen(m))
}

// The answer from before the write may be cached, so the question that follows
// it asks for higher consistency, and only that one does.
func TestAskingAgainSkipsTheServersCache(t *testing.T) {
	var asked []openfga.ConsistencyPreference
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req openfga.CheckRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		asked = append(asked, req.Consistency)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"allowed":false}`))
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	require.NoError(t, err)

	m := deniedAnne(t, 150, 45)
	m.client = cl
	was := m.result
	m.reask = &was
	cmd := m.askAgain()
	require.NotNil(t, cmd)
	msg := cmd().(queryResultMsg)
	assert.False(t, msg.qctx.fresh)
	m.sendQuery("check", was.vals, nil, msg.qctx)()
	assert.Equal(t, []openfga.ConsistencyPreference{openfga.ConsistencyHigherConsistency, ""}, asked)
}

// The first denial of an empty store, or of a name no tuple has yet, offers the
// write too, after the advice on spelling.
func TestANameNoTupleHasStillOffersTheTuple(t *testing.T) {
	t.Parallel()
	bob := key3("user:bob", "writer", "document:1")
	for name, c := range map[string]struct {
		q     [3]string
		keys  []openfga.TupleKey
		words string
	}{
		"empty store": {[3]string{"user:anne", "reader", "document:1"}, nil,
			"No tuple mentions document:1. Check the spelling. "},
		"new object": {[3]string{"user:anne", "reader", "document:2"}, []openfga.TupleKey{bob},
			"No tuple mentions document:2. Check the spelling. "},
		"new user": {[3]string{"user:zed", "reader", "document:1"}, []openfga.TupleKey{bob}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			m := offerAsked(t, 150, 45, c.q, queryCtx{}, c.keys...)
			require.Contains(t, offerFlat(m), c.words+offerWords+" "+strings.Join(c.q[:], " "))
			m = offerAnswered(t, press(t, m, "t"), "ctrl+s")
			assert.True(t, m.result.ok, seen(m))
		})
	}
}

// What the screen can't draw as it is written is not offered. The fields drop
// such characters, so the proof is given one by hand.
func TestNoOfferOfANameDrawnOtherwise(t *testing.T) {
	q := [3]string{"user:anne", "reader", "document:1"}
	for part, spoil := range map[string]func(*openfga.TupleKey){
		"user":     func(k *openfga.TupleKey) { k.User += "\u202e" },
		"relation": func(k *openfga.TupleKey) { k.Relation += "\u200b" },
		"object":   func(k *openfga.TupleKey) { k.Object += "\x07" },
	} {
		m := deniedModel(t, q, key3("user:bob", "writer", "document:1"))
		m.section = secQuery
		m.qform.SetValues(q[:])
		k := m.offeredTuple()
		require.NotNil(t, k, part)
		spoil(k) // the denial is worked out once, and this is that one
		assert.Nil(t, m.offeredTuple(), part)
		assert.NotContains(t, card(m), offerWords, part)
	}
}

// drawnOffer is the screen from the offer's words on, as one line.
func drawnOffer(t *testing.T, m Model) string {
	t.Helper()
	said := strings.Join(strings.Fields(seen(m)), " ")
	i := strings.Index(said, "would allow it:")
	require.GreaterOrEqual(t, i, 0, seen(m))
	return said[i:]
}

// At every size the drawn screen has the whole tuple and one way to write it,
// while the question is typed and after esc.
func TestTheDrawnScreenOffersTheWriteAtEverySize(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{40, 10}, {40, 12}, {40, 24}, {45, 24}, {48, 24}, {50, 24}, {52, 24}, {55, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			typing := press(t, deniedAnne(t, size[0], size[1]), "i")
			require.True(t, typing.typingInQuery())
			for state, m := range map[string]Model{"typing": typing, "after esc": press(t, typing, "esc")} {
				for _, part := range []string{"user:anne", "reader", "document:1"} {
					assert.Contains(t, drawnOffer(t, m), part, "%s\n%s", state, seen(m))
				}
				way := []string{"Write tuple", "t write tuple"}
				if state == "typing" {
					way = []string{"Write tuple", "t write after esc"}
				}
				assert.True(t, strings.Contains(seen(m), way[0]) || strings.Contains(seen(m), way[1]),
					"%s: no way to write it\n%s", state, seen(m))
			}
			side := press(t, press(t, typing, "esc"), "esc")
			require.Equal(t, shell.FocusSidebar, side.focus)
			assert.Equal(t, formWriteTuple, press(t, side, "t").formKind, "t writes from the sidebar too")
		})
	}
}

// Where the three don't fit in a row and there is height, the write has a row of
// its own.
func TestTheWriteButtonTakesItsOwnRow(t *testing.T) {
	m := deniedAnne(t, 50, 40)
	ids := regionIDs(m)
	for _, name := range []string{whyAction, saveAction, writeAction} {
		assert.Contains(t, ids, "do:action:"+name)
	}
	stops := m.queryStops()
	require.NotEmpty(t, stops)
	assert.Equal(t, "do:action:"+writeAction, stops[len(stops)-1].ID, "tab goes in the order drawn")
	got := clickID(t, m, "do:action:"+writeAction)
	assert.Equal(t, formWriteTuple, got.formKind)
}

// Without the height for that row the write leaves it to the status row, and
// the other buttons stay.
func TestTheOtherButtonsStayWhereTheWriteHasNoRow(t *testing.T) {
	m := press(t, deniedAnne(t, 50, 12), "i")
	ids := regionIDs(m)
	for _, name := range []string{whyAction, saveAction} {
		assert.Contains(t, ids, "do:action:"+name)
	}
	assert.NotContains(t, ids, "do:action:"+writeAction)
	for _, b := range m.queryStops() {
		assert.NotEqual(t, "do:action:"+writeAction, b.ID, "tab must not stop on it")
	}
	assert.Contains(t, seen(m), "t write after esc")
}

// Names as long as the demo's still show whole on the smallest screens: the gap
// above the sentence gives way to them.
func TestALongTupleIsNotCutOnAShortScreen(t *testing.T) {
	t.Parallel()
	q := [3]string{"user:anne", "reader", "document:openfga/openfga"}
	for _, h := range []int{11, 12} {
		m := offerAsked(t, 40, h, q, queryCtx{}, key3("user:bob", "writer", q[2]))
		m = press(t, m, "i")
		require.True(t, m.typingInQuery())
		for _, m := range []Model{m, press(t, m, "esc")} {
			for _, part := range q {
				assert.Contains(t, drawnOffer(t, m), part, "height %d\n%s", h, seen(m))
			}
		}
	}
}
