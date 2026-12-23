package playground

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// Saving an edited assertion writes back every contextual tuple it had.
func TestEditingAnAssertionKeepsItsContextualTuples(t *testing.T) {
	configtest.Isolate(t)
	var sent openfga.WriteAssertionsRequest
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &sent); err != nil {
			t.Errorf("write body: %v", err)
		}
	}))
	defer srv.Close()

	var tuples []openfga.TupleKey
	for i := range 40 {
		tuples = append(tuples, openfga.TupleKey{
			User:     fmt.Sprintf("user:01JZ8Q4M7N2P5R8T1V3X6Y9A%02d", i),
			Relation: "member",
			Object:   fmt.Sprintf("organization:01JZ8Q4M7N2P5R8T1V3X6Y9B%02d", i),
		})
	}
	m := newTestModel()
	mm := m.(Model)
	mm.client, _ = openfga.NewClient(srv.URL)
	m, _ = mm.Update(assertionsLoadedMsg{modelID: "model-1", assertions: []openfga.Assertion{{
		TupleKey:         openfga.CheckRequestTupleKey{User: "user:anne", Relation: "viewer", Object: "document:roadmap"},
		Expectation:      true,
		ContextualTuples: tuples,
	}}})
	for _, k := range []string{"7", "e", "tab", "tab", "tab", " "} { // flip the expectation
		m, _ = m.Update(key(k))
	}
	m, cmd := m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if cmd == nil || !m.(Model).assertionsWriting {
		t.Fatalf("ctrl+s did not save the form: status %q", m.(Model).status)
	}
	collectMsgs(cmd)
	if len(sent.Assertions) != 1 || sent.Assertions[0].Expectation {
		t.Fatalf("sent = %+v", sent.Assertions)
	}
	if got := sent.Assertions[0].ContextualTuples; !slices.EqualFunc(got, tuples, func(a, b openfga.TupleKey) bool {
		return a.User == b.User && a.Relation == b.Relation && a.Object == b.Object
	}) {
		t.Fatalf("sent %d contextual tuples, last %+v; want the original %d", len(got), got[len(got)-1], len(tuples))
	}
}
