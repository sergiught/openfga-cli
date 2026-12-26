package playground

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

// offerServer is the embedded server with a store of deniedDSL holding keys.
func offerServer(t *testing.T, keys ...openfga.TupleKey) (*openfga.Client, string, openfga.AuthorizationModel) {
	t.Helper()
	ctx := t.Context()
	session, err := sandbox.Start(ctx, sandbox.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	cl, err := openfga.NewClient(session.Endpoint())
	require.NoError(t, err)
	st, err := cl.Stores.Create(ctx, &openfga.CreateStoreRequest{Name: "offer"})
	require.NoError(t, err)
	js, err := transformer.TransformDSLToJSON(deniedDSL)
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
	m := sizedModel(t, w, h)
	m.client, m.storeID, m.modelID = nil, "", ""
	cl, store, am := offerServer(t, keys...)
	m.client, m.storeID, m.modelID = cl, store, am.ID
	m.graph, m.modelDSL = fga.ParseModel(&am), deniedDSL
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
	anne := func(rel string) [3]string { return [3]string{"user:anne", rel, "document:1"} }
	held := func(rel string) openfga.TupleKey { return key3("user:anne", rel, "document:1") }
	timed := held("timed")
	timed.Condition = &openfga.RelationshipCondition{Name: "temporal_access"}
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
		"the other side":   {q: anne("can_publish"), keys: []openfga.TupleKey{held("editor")}, offer: "approved"},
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

			m = press(t, m, "esc")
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
// the answer and the typing as they were.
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
			m := deniedAnne(t, 150, 45)
			require.True(t, m.typingInQuery())
			assert.Contains(t, seen(m), "Write tuple")
			was := m.result.seq

			got := open(t, m)
			require.Equal(t, formWriteTuple, got.formKind, seen(got))
			assert.Equal(t, 1, storedTuples(t, got), "written before the form was sent")
			got = press(t, got, "esc")
			assert.Equal(t, formNone, got.formKind)
			assert.True(t, got.typingInQuery())
			assert.Equal(t, was, got.result.seq)
			assert.Contains(t, offerFlat(got), offerWords)
		})
	}
}

// Without proof t is a letter like any other, and the help leaves it out.
func TestTIsOfferedOnlyWithProof(t *testing.T) {
	m := press(t, deniedAnne(t, 150, 45), "esc")
	assert.Contains(t, footer(m), "t write tuple")
	assert.Contains(t, seen(press(t, m, "?")), "write the tuple that would allow")

	no := offerAsked(t, 150, 45, [3]string{"user:anne", "timed", "document:1"}, queryCtx{},
		key3("user:bob", "writer", "document:1"))
	no = press(t, no, "esc")
	assert.NotContains(t, seen(no), "Write tuple")
	assert.NotContains(t, seen(press(t, no, "?")), "write the tuple that would allow")
	no = press(t, no, "t")
	assert.Equal(t, formNone, no.formKind)
	assert.Contains(t, no.qform.Values()[no.qform.FocusedIndex()], "t")
}

// Where the button has no room, the status row says the key.
func TestTheFooterOffersTheWriteWhereTheButtonDoesNotFit(t *testing.T) {
	m := deniedAnne(t, 40, 12)
	require.NotContains(t, regionIDs(m), "do:action:"+writeAction)
	assert.Contains(t, m.statusKeys(), writeHint)
	m = press(t, m, "esc")
	assert.Contains(t, m.statusKeys(), "t write tuple")

	side := press(t, m, "esc")
	require.Equal(t, shell.FocusSidebar, side.focus)
	assert.NotContains(t, side.statusKeys(), "t write tuple", "t does nothing from the sidebar")
}

// A tuple changed in the form is written as typed, and the question is still
// the one asked again.
func TestAChangedTupleStillAsksTheCheckAgain(t *testing.T) {
	m := press(t, press(t, deniedAnne(t, 150, 45), "esc"), "t")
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
	for name, leave := range map[string]func(*Model){
		"another section": func(m *Model) { m.section = secTuples },
		"another store":   func(m *Model) { m.storeID = "other" },
		"another mode":    func(m *Model) { m.setQueryMode(1) },
		"another question": func(m *Model) {
			m.qform.SetValues([]string{"user:zed", "reader", "document:1"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := press(t, press(t, deniedAnne(t, 150, 45), "esc"), "t")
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
	m := press(t, press(t, deniedAnne(t, 150, 45), "esc"), "t")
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

// Where the three don't fit in a row, the buttons that were there stay, and the
// footer says the write.
func TestAWriteButtonThatDoesNotFitLeavesTheOthers(t *testing.T) {
	m := deniedAnne(t, 50, 24)
	ids := regionIDs(m)
	assert.Contains(t, ids, "do:action:"+whyAction)
	assert.Contains(t, ids, "do:action:"+saveAction)
	assert.NotContains(t, ids, "do:action:"+writeAction)
	assert.Contains(t, m.statusKeys(), writeHint)
	for _, b := range m.queryStops() {
		assert.NotEqual(t, "do:action:"+writeAction, b.ID, "tab only goes to what is drawn")
	}
}

// The first denial of an empty store, or of a name no tuple has yet, offers the
// write too, after the advice on spelling.
func TestANameNoTupleHasStillOffersTheTuple(t *testing.T) {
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
			m = offerAnswered(t, press(t, press(t, m, "esc"), "t"), "ctrl+s")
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
