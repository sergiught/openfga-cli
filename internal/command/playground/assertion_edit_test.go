package playground

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// saveEditedAssertion opens the edit form on an assertion with the given
// contextual tuples, lets edit change it, saves, and returns what was written.
func saveEditedAssertion(t *testing.T, tuples []openfga.TupleKey, edit func(tea.Model) tea.Model) openfga.Assertion {
	t.Helper()
	configtest.Isolate(t)
	loaded := []openfga.Assertion{{
		TupleKey:         openfga.CheckRequestTupleKey{User: "user:anne", Relation: "viewer", Object: "document:roadmap"},
		Expectation:      true,
		ContextualTuples: tuples,
	}}
	var sent openfga.WriteAssertionsRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet { // the save reads the set it changes
			_ = json.NewEncoder(w).Encode(openfga.WriteAssertionsRequest{Assertions: loaded})
			return
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &sent); err != nil {
			t.Errorf("write body: %v", err)
		}
	}))
	defer srv.Close()

	m := newTestModel()
	mm := m.(Model)
	mm.client, _ = openfga.NewClient(srv.URL)
	m, _ = mm.Update(assertionsLoadedMsg{modelID: "model-1", assertions: loaded})
	for _, k := range []string{"7", "e"} {
		m, _ = m.Update(key(k))
	}
	m, cmd := edit(m).Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if cmd == nil || !m.(Model).assertionsWriting {
		t.Fatalf("ctrl+s did not save the form: status %q", m.(Model).status)
	}
	collectMsgs(cmd)
	if len(sent.Assertions) != 1 {
		t.Fatalf("sent = %+v", sent.Assertions)
	}
	return sent.Assertions[0]
}

// Saving an edited assertion writes back every contextual tuple it had, each
// with its condition: the form's text has no place for one.
func TestEditingAnAssertionKeepsItsContextualTuples(t *testing.T) {
	var tuples []openfga.TupleKey
	for i := range 40 {
		k := openfga.TupleKey{
			User:     fmt.Sprintf("user:01JZ8Q4M7N2P5R8T1V3X6Y9A%02d", i),
			Relation: "member",
			Object:   fmt.Sprintf("organization:01JZ8Q4M7N2P5R8T1V3X6Y9B%02d", i),
		}
		if i%2 == 0 {
			k.Condition = &openfga.RelationshipCondition{Name: "in_region", Context: map[string]any{"region": fmt.Sprint("eu-", i)}}
		}
		tuples = append(tuples, k)
	}
	got := saveEditedAssertion(t, tuples, func(m tea.Model) tea.Model {
		for _, k := range []string{"tab", "tab", "tab", " "} { // flip the expectation
			m, _ = m.Update(key(k))
		}
		return m
	})
	if got.Expectation {
		t.Error("the flipped expectation was not saved")
	}
	if !reflect.DeepEqual(got.ContextualTuples, tuples) {
		t.Fatalf("sent %d contextual tuples %+v; want the original %d", len(got.ContextualTuples), got.ContextualTuples, len(tuples))
	}
}

// A condition stays with the tuple it was on: reordering the list keeps it, as
// does retyping one part of one tuple.
func TestEditedContextualTuplesOnlyKeepTheirOwnCondition(t *testing.T) {
	cond := func(region string) *openfga.RelationshipCondition {
		return &openfga.RelationshipCondition{Name: "in_region", Context: map[string]any{"region": region}}
	}
	got := saveEditedAssertion(t, []openfga.TupleKey{
		{User: "user:anne", Relation: "member", Object: "team:eng", Condition: cond("eu")},
		{User: "user:bob", Relation: "member", Object: "team:eng", Condition: cond("us")},
	}, func(m tea.Model) tea.Model {
		m.(Model).form.SetValues([]string{"user:anne", "viewer", "document:roadmap", "true", "true", "",
			"user:bob member team:eng; user:anne member team:ops"})
		return m
	})
	want := []openfga.TupleKey{
		{User: "user:bob", Relation: "member", Object: "team:eng", Condition: cond("us")},
		{User: "user:anne", Relation: "member", Object: "team:ops", Condition: cond("eu")},
	}
	if !reflect.DeepEqual(got.ContextualTuples, want) {
		t.Fatalf("sent %+v, want %+v", got.ContextualTuples, want)
	}
}
