package playground

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/sandbox"
)

// relationsAsked sends a list-relations question from the fields and feeds the
// answer back.
func relationsAsked(t *testing.T, m Model, user, object string, relations []string, qc queryCtx) Model {
	t.Helper()
	m.section = secQuery
	m.setQueryMode(queryModeIndex("list-relations"))
	m.qShowContext = len(qc.context) > 0
	m.qCtxJSON = formatContextJSON(qc.context)
	m.rebuildQueryForm()
	vals := m.qform.Values()
	vals[0], vals[1] = user, object
	if m.qShowContext {
		vals[3] = m.qCtxJSON
	}
	m.qform.SetValues(vals)
	cmd := m.sendQuery("list-relations", [3]string{user, object}, relations, qc)
	tm, _ := m.Update(cmd())
	return tm.(Model)
}

func TestListRelationsSaysWhatARealServerCouldNotCheck(t *testing.T) {
	m := sizedModel(t, 130, 34)
	session, err := sandbox.Start(t.Context(), sandbox.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	cl, err := openfga.NewClient(session.Endpoint())
	if err != nil {
		t.Fatal(err)
	}
	stores, err := cl.Stores.List(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(stores.Stores, func(s openfga.Store) bool { return s.Name == "temporal-access" })
	if i < 0 {
		t.Fatal("no temporal-access sample")
	}
	m.client, m.storeID, m.modelID = cl, stores.Stores[i].ID, ""
	ask := func(user string, qc queryCtx) Model {
		return relationsAsked(t, m, user, "document:1", []string{"viewer"}, qc)
	}

	got := ask("user:anne", queryCtx{})
	body := bodyText(got)
	if !strings.Contains(body, "needs current_time: turn on Context and add it") ||
		strings.Contains(body, "no relation") || strings.Contains(body, "NO RELATIONS") {
		t.Errorf("undecided: %s", body)
	}
	if len(got.history) != 0 {
		t.Errorf("an undecided answer was recorded: %v", got.history)
	}
	if l := got.topBarPills().ConnLabel; l != "connected" {
		t.Errorf("pill = %q", l)
	}

	if body := bodyText(ask("user:anne", queryCtx{context: map[string]any{"current_time": "2023-01-01T00:10:00Z"}})); !strings.Contains(body, "1 RELATION") {
		t.Errorf("with the value: %s", body)
	}
	if body := bodyText(ask("user:carl", queryCtx{})); !strings.Contains(body, "user:carl has no relation on document:1.") {
		t.Errorf("a plain no: %s", body)
	}
}

// batchServer answers a batch check by relation: "yes" and "no" are verdicts,
// "drop" leaves the item out and anything else is the item's error message.
func batchServer(t *testing.T, say map[string]string) *openfga.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model  string `json:"authorization_model_id"`
			Checks []struct {
				ID  string                       `json:"correlation_id"`
				Key openfga.CheckRequestTupleKey `json:"tuple_key"`
			} `json:"checks"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "01ARZ3NDEKTSV4RRFFQ69G5FAV" {
			t.Errorf("batch check of model %q: %v", req.Model, err)
		}
		result := map[string]any{}
		for _, c := range req.Checks {
			switch s := say[c.Key.Relation]; s {
			case "yes", "no":
				result[c.ID] = map[string]any{"allowed": s == "yes"}
			case "drop":
			default:
				result[c.ID] = map[string]any{"error": map[string]any{"input_error": "validation_error", "message": s}}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"result": result})
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return cl
}

func batchScreen(t *testing.T, w, h int, say map[string]string) Model {
	t.Helper()
	m := sizedModel(t, w, h)
	m = press(t, m, "6")
	m.client, m.storeID, m.modelID = batchServer(t, say), "01ARZ3NDEKTSV4RRFFQ69G5FAV", "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	return m
}

func TestUncheckedRelationsStandUnderTheOnesThatHold(t *testing.T) {
	say := map[string]string{
		"a": "yes", "b": "yes", "c": "yes", "d": "yes", "e": "yes", "f": "yes", "g": "no",
		"viewer": "x is missing context parameters '[current_time]'",
		"editor": "x is missing context parameters '[region current_time]'",
		"owner":  "drop",
	}
	rels := []string{"a", "b", "c", "d", "e", "f", "g", "viewer", "editor", "owner"}
	for _, size := range [][2]int{{40, 10}, {80, 24}, {130, 34}} {
		m := relationsAsked(t, batchScreen(t, size[0], size[1], say), "user:anne", "document:1", rels, queryCtx{})
		body := bodyText(m)
		// The advice stays at every size.
		if !strings.Contains(body, "needs current_time, region:") {
			t.Errorf("%v: %s", size, body)
		}
		if size[1] > 10 && (!strings.Contains(body, "Not checked: viewer, editor, owner") ||
			!strings.Contains(body, "turn on Context and add them")) {
			t.Errorf("%v: %s", size, body)
		}
		if view := ansi.Strip(m.View().Content); strings.Count(view, "\n")+1 > size[1] {
			t.Errorf("%v: the screen is too tall:\n%s", size, view)
		}
		if len(m.history) != 1 || m.history[0].found != 6 {
			t.Errorf("%v: history = %+v", size, m.history)
		}
		if l := m.topBarPills().ConnLabel; l != "connected" {
			t.Errorf("%v: pill = %q", size, l)
		}
		// The reasons under the list leave all six on it where there is room.
		for _, rel := range rels[:6] {
			if size[1] > 10 && !strings.Contains(body, "• "+rel+" ") {
				t.Errorf("%v: %s is gone: %s", size, rel, body)
			}
		}
	}
}

func TestNothingHeldAndSomethingUncheckedIsAnError(t *testing.T) {
	for _, c := range []struct {
		say  map[string]string
		want string
	}{
		{map[string]string{"viewer": "it \x1b[31mbroke", "editor": "no"}, "error: it broke"},
		{map[string]string{"viewer": "drop", "editor": "no"}, "error: the server sent no result for a relation"},
	} {
		var tm tea.Model = relationsAsked(t, batchScreen(t, 130, 34, c.say), "user:anne", "document:1", []string{"viewer", "editor"}, queryCtx{})
		m := tm.(Model)
		body := bodyText(m)
		if !strings.Contains(body, c.want) || strings.Contains(body, "no relation") || len(m.history) != 0 {
			t.Errorf("%v: %d recorded: %s", c.say, len(m.history), body)
		}
		if l := m.topBarPills().ConnLabel; l != "connected" {
			t.Errorf("pill = %q", l)
		}
	}
}
