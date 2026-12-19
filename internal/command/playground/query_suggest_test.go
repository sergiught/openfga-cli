package playground

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
)

func suggestGraph() fga.Graph {
	rel := func(names ...string) []fga.Relation {
		var out []fga.Relation
		for _, n := range names {
			out = append(out, fga.Relation{Name: n})
		}
		return out
	}
	return fga.Graph{Types: []fga.TypeNode{
		{Name: "user"},
		{Name: "team", Relations: rel("member")},
		{Name: "repo", Relations: rel("admin", "reader")},
		{Name: "organization", Relations: rel("member")},
	}}
}

func TestQuerySuggestionsPerField(t *testing.T) {
	g := suggestGraph()
	typesColon := []string{"organization:", "repo:", "team:", "user:"}
	types := []string{"organization", "repo", "team", "user"}
	all := []string{"admin", "member", "reader"}
	tests := []struct {
		name string
		mode string
		idx  int
		vals []string
		g    fga.Graph
		want []string
	}{
		{"check user", "check", 0, []string{"", "", ""}, g, typesColon},
		{"check object", "check", 2, []string{"", "", ""}, g, typesColon},
		{"check relation known object", "check", 1, []string{"", "", "repo:x"}, g, []string{"admin", "reader"}},
		{"check relation empty object", "check", 1, []string{"", "", ""}, g, all},
		{"check relation unknown type", "check", 1, []string{"", "", "nope:x"}, g, all},
		{"list-objects type", "list-objects", 0, []string{"", "", ""}, g, types},
		{"list-objects relation team", "list-objects", 1, []string{"team", "", ""}, g, []string{"member"}},
		{"list-objects user", "list-objects", 2, []string{"", "", ""}, g, typesColon},
		{"list-users object", "list-users", 0, []string{"", "", ""}, g, typesColon},
		{"list-users relation", "list-users", 1, []string{"repo:1", "", ""}, g, []string{"admin", "reader"}},
		{"list-users user type", "list-users", 2, []string{"", "", ""}, g, types},
		{"list-relations user", "list-relations", 0, []string{"", ""}, g, typesColon},
		{"list-relations object", "list-relations", 1, []string{"", ""}, g, typesColon},
		{"toggle", "check", 3, []string{"", "", "", "false"}, g, nil},
		{"context", "check", 4, []string{"", "", "", "true", ""}, g, nil},
		{"empty graph", "check", 0, []string{"", "", ""}, fga.Graph{}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := querySuggestions(tc.mode, tc.idx, tc.vals, tc.g)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func suggestModel(t *testing.T) Model {
	t.Helper()
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.graph = suggestGraph()
	m.section = secQuery
	m.editing = true
	m.rebuildQueryForm()
	return m
}

func typeSuggest(tm tea.Model, s string) tea.Model {
	for _, r := range s {
		tm, _ = tm.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return tm
}

func TestQueryMatchesLineOnlyOnFocusedField(t *testing.T) {
	m := suggestModel(t)
	empty := m.qform.View()
	plain := ansi.Strip(empty)
	if !strings.Contains(plain, "organization:") || !strings.Contains(plain, "team:") || !strings.Contains(plain, "user:") {
		t.Fatalf("empty User field should list every type:\n%s", plain)
	}
	if strings.Count(plain, "team:") != 1 {
		t.Fatalf("matches line must appear only under the focused field:\n%s", plain)
	}
	lines := strings.Count(empty, "\n")

	tm := typeSuggest(m, "t")
	nm := tm.(Model)
	narrowed := ansi.Strip(nm.qform.View())
	if !strings.Contains(narrowed, "team:") || strings.Contains(narrowed, "organization:") || strings.Contains(narrowed, "repo:") {
		t.Fatalf("typing t should narrow to team:\n%s", narrowed)
	}
	if got := strings.Count(nm.qform.View(), "\n"); got != lines {
		t.Fatalf("form height changed: %d vs %d", got, lines)
	}
	// A value nothing matches shows no line, same height.
	nm = typeSuggest(nm, "zz").(Model)
	if got := strings.Count(nm.qform.View(), "\n"); got != lines {
		t.Fatalf("form height changed with no matches: %d vs %d", got, lines)
	}
}

func TestQuerySuggestAcceptThroughUpdate(t *testing.T) {
	m := suggestModel(t)
	tm := typeSuggest(m, "us")
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if got := tm.(Model).qform.Values()[0]; got != "user:" {
		t.Fatalf("User = %q, want user:", got)
	}
}

func TestQuerySuggestRelationFollowsObject(t *testing.T) {
	m := suggestModel(t)
	m.qform.FocusIndex(2)
	tm := typeSuggest(m, "repo:x")
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyUp}) // to Relation
	v := ansi.Strip(tm.(Model).qform.View())
	if !strings.Contains(v, "admin") || !strings.Contains(v, "reader") || strings.Contains(v, "member") {
		t.Fatalf("relation matches should be repo's relations:\n%s", v)
	}
}
