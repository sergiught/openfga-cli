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
		{"list-objects user", "list-objects", 0, []string{"", "", ""}, g, typesColon},
		{"list-objects relation team", "list-objects", 1, []string{"", "", "team"}, g, []string{"member"}},
		{"list-objects object type", "list-objects", 2, []string{"", "", ""}, g, types},
		{"list-users user type", "list-users", 0, []string{"", "", ""}, g, types},
		{"list-users relation", "list-users", 1, []string{"", "", "repo:1"}, g, []string{"admin", "reader"}},
		{"list-users object", "list-users", 2, []string{"", "", ""}, g, typesColon},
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
	// Stacked, where the matches line has room for every type.
	sm, _ := suggestModel(t).Update(stackedSize)
	m := sm.(Model)
	m.graph.Types = append(m.graph.Types, fga.TypeNode{Name: "tenant"})
	m.rebuildQueryForm()
	empty := m.qform.View()
	plain := ansi.Strip(empty)
	for _, want := range []string{"organization:", "team:", "tenant:", "user:"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("empty User field should list %s:\n%s", want, plain)
		}
	}
	// The placeholders now quote the model's first type with relations (team),
	// so only the lines that are not placeholders count as matches lines.
	if countOutsidePlaceholders(plain, "team:") != 1 {
		t.Fatalf("matches line must appear only under the focused field:\n%s", plain)
	}
	lines := strings.Count(empty, "\n")

	nm := typeSuggest(m, "t").(Model)
	narrowed := ansi.Strip(nm.qform.View())
	if !strings.Contains(narrowed, "team:") || !strings.Contains(narrowed, "tenant:") || strings.Contains(narrowed, "organization:") || strings.Contains(narrowed, "repo:") {
		t.Fatalf("typing t should narrow to team: and tenant:\n%s", narrowed)
	}
	if got := strings.Count(nm.qform.View(), "\n"); got != lines {
		t.Fatalf("form height changed: %d vs %d", got, lines)
	}
	// One match is only the ghost text: no matches line.
	nm = typeSuggest(nm, "ea").(Model)
	if v := ansi.Strip(nm.qform.View()); countOutsidePlaceholders(v, "team:") != 1 { // the ghost alone reads "team:" once
		t.Fatalf("single match must not draw a matches line:\n%s", v)
	}
	if got := strings.Count(nm.qform.View(), "\n"); got != lines {
		t.Fatalf("form height changed with one match: %d vs %d", got, lines)
	}
}

func TestQuerySuggestCtrlNCyclesThroughUpdate(t *testing.T) {
	m := suggestModel(t)
	m.graph.Types = append(m.graph.Types, fga.TypeNode{Name: "tenant"})
	m.rebuildQueryForm()
	tm := typeSuggest(m, "te")
	tm, _ = tm.Update(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if got := tm.(Model).qform.Values()[0]; got != "tenant:" {
		t.Fatalf("User = %q, want tenant:", got)
	}
}

func TestQuerySuggestGhostClearsWhenRelationHasNone(t *testing.T) {
	m := suggestModel(t)
	m.qform.FocusIndex(1)
	tm := typeSuggest(m, "me") // Relation: ghosts "member" while no object is typed
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	tm = typeSuggest(tm, "user:x")
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	// Back on Relation: Object now names the type "user", which has no relations,
	// so the ghost "mber" that showed a moment ago must be gone.
	if v := ansi.Strip(tm.(Model).qform.View()); strings.Contains(v, "mber") {
		t.Fatalf("stale ghost:\n%s", v)
	}
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if got := tm.(Model).qform.Values()[1]; got != "me" {
		t.Fatalf("right accepted a stale ghost: %q", got)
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
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyUp})           // to Relation
	v := withoutPlaceholders(ansi.Strip(tm.(Model).qform.View())) // the Relation placeholder is e.g. member
	if !strings.Contains(v, "admin") || !strings.Contains(v, "reader") || strings.Contains(v, "member") {
		t.Fatalf("relation matches should be repo's relations:\n%s", v)
	}
}

func tabMode(tm tea.Model) string { return queryModes[tm.(Model).qmode] }

func TestQueryTabAcceptsShownCompletion(t *testing.T) {
	m := suggestModel(t)
	tm := typeSuggest(m, "us")
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if got := tm.(Model).qform.Values()[0]; got != "user:" || tabMode(tm) != "check" {
		t.Fatalf("User = %q mode %s, want user: and check", got, tabMode(tm))
	}
}

func TestTabTakesAShownCompletion(t *testing.T) {
	tm := typeSuggest(suggestModel(t), "us")
	if h := footer(tm.(Model)); !strings.Contains(h, "tab complete") || strings.Contains(h, "tab next field") {
		t.Fatalf("with a ghost: footer = %s", h)
	}
	tm, _ = tm.Update(key("tab"))
	m := tm.(Model)
	if m.qform.Values()[0] != "user:" || m.qform.FocusedIndex() != 0 || !m.editing {
		t.Fatalf("User = %q field %d editing %v", m.qform.Values()[0], m.qform.FocusedIndex(), m.editing)
	}
	if h := footer(m); !strings.Contains(h, "tab next field") || strings.Contains(h, "tab complete") {
		t.Fatalf("ghost taken: footer = %s", h)
	}
	tm, _ = tm.Update(key("tab"))
	if got := tm.(Model).qform.FocusedIndex(); got != 1 || tabMode(tm) != "check" {
		t.Fatalf("second tab: field %d mode %s", got, tabMode(tm))
	}
}

func TestTabWithoutAShownCompletionMovesOn(t *testing.T) {
	// "USER:" matches "user:" in another case: right would respell it, but no
	// ghost is drawn.
	for _, typed := range []string{"", "zzz", "user:", "USER:"} {
		tm := typeSuggest(suggestModel(t), typed)
		if h := footer(tm.(Model)); !strings.Contains(h, "tab next field") {
			t.Errorf("%q: footer = %s", typed, h)
		}
		tm, _ = tm.Update(key("tab"))
		m := tm.(Model)
		if m.qform.FocusedIndex() != 1 || m.qform.Values()[0] != typed || tabMode(tm) != "check" {
			t.Errorf("%q: field %d value %q mode %s", typed, m.qform.FocusedIndex(), m.qform.Values()[0], tabMode(tm))
		}
	}
}

func TestShiftTabGoesBackPastACompletion(t *testing.T) {
	m := suggestModel(t)
	m.qform.FocusIndex(2)
	tm := typeSuggest(m, "us")
	if h := footer(tm.(Model)); !strings.Contains(h, "tab complete") {
		t.Fatalf("Object should show a ghost: footer = %s", h)
	}
	tm, _ = tm.Update(key("shift+tab"))
	got := tm.(Model)
	if got.qform.FocusedIndex() != 1 || got.qform.Values()[2] != "us" || tabMode(tm) != "check" {
		t.Fatalf("field %d Object %q mode %s", got.qform.FocusedIndex(), got.qform.Values()[2], tabMode(tm))
	}
}

func TestQueryTabAcceptsCycledCompletion(t *testing.T) {
	m := suggestModel(t)
	m.graph.Types = append(m.graph.Types, fga.TypeNode{Name: "tenant"})
	m.rebuildQueryForm()
	tm := typeSuggest(m, "te")
	tm, _ = tm.Update(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if got := tm.(Model).qform.Values()[0]; got != "tenant:" || tabMode(tm) != "check" {
		t.Fatalf("User = %q mode %s, want tenant: and check", got, tabMode(tm))
	}
}

func unsafeGraph() fga.Graph {
	g := suggestGraph()
	g.Types = append(g.Types,
		fga.TypeNode{Name: "ev\x1b]0;PWN\x07il", Relations: []fga.Relation{{Name: "r\x1b]0;REL\x07"}, {Name: "fine"}}},
		fga.TypeNode{Name: "document", Relations: []fga.Relation{{Name: "viewer"}}},
	)
	return g
}

func TestQuerySuggestionsSkipUnsafeNames(t *testing.T) {
	m := suggestModel(t)
	m.graph = unsafeGraph()
	m.rebuildQueryForm()
	if v := m.qform.View(); strings.Contains(v, "\x1b]0;") {
		t.Fatalf("view leaks an OSC from a model name: %q", v)
	}
	tm := typeSuggest(m, "e")
	if v := tm.(Model).qform.View(); strings.Contains(v, "\x1b]0;") {
		t.Fatalf("view leaks an OSC after typing: %q", v)
	}
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	for _, v := range tm.(Model).qform.Values() {
		if strings.Contains(v, "\x1b") {
			t.Fatalf("field value carries ESC: %q", v)
		}
	}
	for _, r := range querySuggestions("check", 1, []string{"", "", "ev\x1b]0;PWN\x07il:x"}, unsafeGraph()) {
		if strings.Contains(r, "\x1b") {
			t.Fatalf("relation suggestion carries ESC: %q", r)
		}
	}
	m2 := suggestModel(t)
	m2.graph = unsafeGraph()
	m2.rebuildQueryForm()
	m2 = typeSuggest(m2, "doc").(Model)
	tm2, _ := m2.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if got := tm2.(Model).qform.Values()[0]; got != "document:" {
		t.Fatalf("normal types must still complete, got %q", got)
	}
}

func TestQuerySuggestAcceptTakesModelCase(t *testing.T) {
	m := suggestModel(t)
	m.graph.Types = append(m.graph.Types, fga.TypeNode{Name: "document"})
	m.rebuildQueryForm()
	tm := typeSuggest(m, "DOC")
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if got := tm.(Model).qform.Values()[0]; got != "document:" {
		t.Fatalf("User = %q, want document:", got)
	}
}

func TestQueryClickRefreshesMatches(t *testing.T) {
	m := suggestModel(t)
	m.qform.FocusIndex(1) // focus moved without a key press
	tm, _ := m.Update(tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
	v := ansi.Strip(tm.(Model).qform.View())
	if !strings.Contains(v, "admin") {
		t.Fatalf("matches line not refreshed after click:\n%s", v)
	}
}

// withoutPlaceholders drops the "e.g. ..." placeholder rows of a form view.
func withoutPlaceholders(view string) string {
	var keep []string
	for _, l := range strings.Split(view, "\n") {
		if !strings.Contains(l, "e.g. ") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

func countOutsidePlaceholders(view, sub string) int {
	return strings.Count(withoutPlaceholders(view), sub)
}
