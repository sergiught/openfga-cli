package playground

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	openfga "github.com/sergiught/go-openfga/openfga"
)

// askedWithAdded shows the card of an allowed check that was asked with the
// added tuples, on a server holding the stored ones and answering Expand with
// trees, by "object#relation".
func askedWithAdded(t *testing.T, q [3]string, trees map[string]map[string]any, stored []string, added ...openfga.TupleKey) Model {
	t.Helper()
	held := map[string]openfga.TupleKey{}
	for _, k := range stored {
		f := strings.Fields(k)
		held[k] = openfga.TupleKey{User: f[0], Relation: f[1], Object: f[2]}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Key openfga.TupleKey `json:"tuple_key"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		k := body.Key
		var out any = map[string]any{"allowed": true}
		switch {
		case strings.HasSuffix(r.URL.Path, "/read"):
			found := []any{}
			if tuple, ok := held[k.User+" "+k.Relation+" "+k.Object]; ok {
				found = append(found, map[string]any{"key": tuple})
			}
			out = map[string]any{"tuples": found}
		case strings.HasSuffix(r.URL.Path, "/expand"):
			out = map[string]any{"tree": map[string]any{"root": trees[k.Object+"#"+k.Relation]}}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	m := pathModel(t, &pathStub{}, 150, 45)
	msg := checkResult(m, true)
	msg.vals = q
	m, _ = send(t, m, msg)
	found := findPathCmd(t.Context(), cl, m.storeID, m.modelID, dslGraph(t, publicModel), q, queryCtx{contextual: added}, m.pathGen)()
	m, _ = send(t, m, found)
	return m
}

func TestAPublicTupleAddedToTheQuestionDoesNotSayEveryoneHasIt(t *testing.T) {
	m := askedWithAdded(t, [3]string{"user:anne", "public_viewer", "document:1"},
		map[string]map[string]any{"document:1#public_viewer": usersNode("document:1#public_viewer", "user:*")},
		nil, openfga.TupleKey{User: "user:*", Relation: "public_viewer", Object: "document:1"})
	wantSaid(t, m, "With the tuples you added, user:* public_viewer document:1 counts for every user.", "Everyone has this")
	wantBoxes(t, m, "user:*", "document:1")
}

// The public tuple is stored here, but only the added link leads to it.
func TestAParentLinkAddedToTheQuestionDoesNotSayEveryoneHasIt(t *testing.T) {
	m := askedWithAdded(t, [3]string{"user:anne", "viewer", "document:1"}, map[string]map[string]any{
		"document:1#viewer": {"name": "document:1#viewer", "union": map[string]any{"nodes": []any{
			usersNode("document:1#viewer"),
			ttuNode("document:1#viewer", "document:1#parent", "folder:f#viewer"),
		}}},
		"folder:f#viewer": computedNode("folder:f#viewer", "folder:f#owner"),
		"folder:f#owner":  usersNode("folder:f#owner", "user:*"),
	}, []string{"user:* owner folder:f"},
		openfga.TupleKey{User: "folder:f", Relation: "parent", Object: "document:1"})
	wantSaid(t, m, "With the tuples you added, user:* owner folder:f counts for every user.", "Everyone has this")
	wantBoxes(t, m, "user:*", "folder:f", "document:1")
}

// The public tuple is stored here, but only the added userset leads to it.
func TestAUsersetAddedToTheQuestionDoesNotSayEveryoneHasIt(t *testing.T) {
	m := askedWithAdded(t, [3]string{"user:anne", "viewer", "document:1"}, map[string]map[string]any{
		"document:1#viewer": {"name": "document:1#viewer", "union": map[string]any{"nodes": []any{
			usersNode("document:1#viewer", "team:core#member"),
			ttuNode("document:1#viewer", "document:1#parent"),
		}}},
		"team:core#member": usersNode("team:core#member", "user:*"),
	}, []string{"user:* member team:core"},
		openfga.TupleKey{User: "team:core#member", Relation: "viewer", Object: "document:1"})
	wantSaid(t, m, "With the tuples you added, user:* member team:core counts for every user.", "Everyone has this")
	wantBoxes(t, m, "user:*", "team:core", "document:1")
}
