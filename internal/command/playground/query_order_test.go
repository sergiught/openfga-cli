package playground

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// Every mode asks for user, relation and object in that order.
func TestQueryLabelsOrder(t *testing.T) {
	for mode, want := range map[string][3]string{
		"check":          {"User", "Relation", "Object"},
		"list-objects":   {"User", "Relation", "Object type"},
		"list-users":     {"User type", "Relation", "Object"},
		"list-relations": {"User", "Object", ""},
	} {
		if got, _ := queryLabels(mode, sampleGraph()); got != want {
			t.Errorf("queryLabels(%s) = %q, want %q", mode, got, want)
		}
	}
}

func TestQueryParts(t *testing.T) {
	for _, c := range []struct {
		mode                   string
		vals                   [3]string
		user, relation, object string
	}{
		{"check", [3]string{"user:anne", "viewer", "repo:x"}, "user:anne", "viewer", "repo:x"},
		{"list-objects", [3]string{"user:anne", "viewer", "repo"}, "user:anne", "viewer", "repo"},
		{"list-users", [3]string{"team#member", "viewer", "repo:x"}, "team#member", "viewer", "repo:x"},
		{"list-relations", [3]string{"user:anne", "repo:x", ""}, "user:anne", "", "repo:x"},
	} {
		u, r, o := queryParts(c.mode, c.vals)
		if u != c.user || r != c.relation || o != c.object {
			t.Errorf("queryParts(%s, %q) = %q, %q, %q", c.mode, c.vals, u, r, o)
		}
	}
}

// The form and a history rerun send each value in its own place of the request.
func TestListQueriesSendValuesInPlace(t *testing.T) {
	configtest.Isolate(t)
	var mu sync.Mutex
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/list-objects") || strings.HasSuffix(r.URL.Path, "/list-users") {
			mu.Lock()
			defer mu.Unlock()
			sent = nil
			_ = json.NewDecoder(r.Body).Decode(&sent)
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	var tm tea.Model = newModel(context.Background(), cli.New(log.New(io.Discard), config.New(), "test"), cl, "store-1", "")
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	tm, _ = tm.Update(storesLoadedMsg{stores: []openfga.Store{{ID: "store-1", Name: "demo"}}})
	tm, _ = tm.Update(modelLoadedMsg{modelID: "model-1", graph: suggestGraph()})
	tm, _ = tm.Update(key("6"))

	for _, c := range []struct {
		mode string
		vals [3]string
		want []string // substrings of the request body
	}{
		{"list-objects", [3]string{"user:anne", "reader", "repo"},
			[]string{`"user":"user:anne"`, `"relation":"reader"`, `"type":"repo"`}},
		{"list-users", [3]string{"user", "reader", "repo:x"},
			[]string{`"object":{"id":"x","type":"repo"}`, `"relation":"reader"`, `"user_filters":[{"type":"user"}]`}},
		{"list-users", [3]string{"team#member", "reader", "repo:x"},
			[]string{`"user_filters":[{"relation":"member","type":"team"}]`}},
	} {
		check := func(via string) {
			t.Helper()
			mu.Lock()
			defer mu.Unlock()
			body, _ := json.Marshal(sent)
			for _, want := range c.want {
				if !strings.Contains(string(body), want) {
					t.Errorf("%s from the %s sent %s, want %s", c.mode, via, body, want)
				}
			}
			sent = nil
		}
		done := func(m Model) bool { return m.hasResult && m.result.mode == c.mode }

		m := tm.(Model)
		m.setQueryMode(queryModeIndex(c.mode))
		m.editing = true
		m.qform.SetValues(c.vals[:])
		got := pumpUntil(t, m, "the "+c.mode+" result", done, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}).(Model)
		check("form")
		if got.result.vals != c.vals {
			t.Errorf("%s result vals = %q, want %q", c.mode, got.result.vals, c.vals)
		}

		nm, cmd := tm.(Model).rerunHistory(histEntry{mode: c.mode, vals: c.vals})
		if cmd == nil {
			t.Fatalf("%s: rerun ran nothing", c.mode)
		}
		nm.Update(cmd())
		check("history")
	}
}

// The type a list mode asks for is taken from the id typed in another mode,
// until the user types a type of their own.
func TestQueryTypeCarriedFromID(t *testing.T) {
	const check, listObjects, listUsers = 0, 1, 2
	m := queryModeModel(t)
	m.qform.SetValues([]string{"team:core#member", "reader", "repo:x"})
	m.setQueryMode(listObjects)
	if got := m.qform.Values()[2]; got != "repo" {
		t.Fatalf("object type = %q, want repo", got)
	}
	m.setQueryMode(listUsers)
	if got := m.qform.Values()[0]; got != "team#member" {
		t.Fatalf("user type = %q, want team#member", got)
	}

	// A filled-in type follows the id.
	m.setQueryMode(check)
	m.qform.SetValues([]string{"user:anne", "reader", "doc:1"})
	m.setQueryMode(listObjects)
	if got := m.qform.Values()[2]; got != "doc" {
		t.Fatalf("object type = %q, want doc", got)
	}
	m.setQueryMode(listUsers)
	if got := m.qform.Values()[0]; got != "user" {
		t.Fatalf("user type = %q, want user", got)
	}

	// A typed one stays, through other modes and a new id.
	m.setQueryMode(listObjects)
	m.qform.SetValues([]string{"user:anne", "reader", "folder"})
	m.setQueryMode(check)
	m.qform.SetValues([]string{"user:anne", "reader", "repo:y"})
	m.setQueryMode(listObjects)
	if got := m.qform.Values()[2]; got != "folder" {
		t.Fatalf("object type = %q, want the typed folder", got)
	}
}

// A user type that stops at the "#" is sent as typed, for the server to refuse,
// and is not answered as the bare type.
func TestListUsersHalfTypedUserset(t *testing.T) {
	var sent openfga.ListUsersRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"validation_error","message":"invalid user filter"}`))
	}))
	defer srv.Close()
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	msg := listUsersCmd(context.Background(), cl, "store-1", "model-1", "repo:x", "reader", "team#", queryCtx{}, 1)().(queryResultMsg)
	if want := []openfga.UserTypeFilter{{Type: "team#"}}; !reflect.DeepEqual(sent.UserFilters, want) {
		t.Errorf("user filters = %+v, want %+v", sent.UserFilters, want)
	}
	if msg.err == nil {
		t.Error("want the server's refusal as the result's error")
	}
}
