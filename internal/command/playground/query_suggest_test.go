package playground

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/go-openfga/openfga"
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
	// No relation is defined on user, so nothing can be asked about one.
	objects := []string{"organization:", "repo:", "team:"}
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
		{"check object", "check", 2, []string{"", "", ""}, g, objects},
		{"check relation known object", "check", 1, []string{"", "", "repo:x"}, g, []string{"admin", "reader"}},
		{"check relation padded object", "check", 1, []string{"", "", " repo:x"}, g, []string{"admin", "reader"}},
		{"check relation empty object", "check", 1, []string{"", "", ""}, g, all},
		{"check relation unknown type", "check", 1, []string{"", "", "nope:x"}, g, all},
		{"list-objects user", "list-objects", 0, []string{"", "", ""}, g, typesColon},
		{"list-objects relation team", "list-objects", 1, []string{"", "", "team"}, g, []string{"member"}},
		{"list-objects object type", "list-objects", 2, []string{"", "", ""}, g, []string{"organization", "repo", "team"}},
		{"list-users user type", "list-users", 0, []string{"", "", ""}, g, types},
		{"list-users relation", "list-users", 1, []string{"", "", "repo:1"}, g, []string{"admin", "reader"}},
		{"list-users object", "list-users", 2, []string{"", "", ""}, g, objects},
		{"list-relations user", "list-relations", 0, []string{"", ""}, g, typesColon},
		{"list-relations object", "list-relations", 1, []string{"", ""}, g, objects},
		{"check object follows relation", "check", 2, []string{"", "member", ""}, g, []string{"organization:", "team:"}},
		{"check object trims relation", "check", 2, []string{"", " member ", ""}, g, []string{"organization:", "team:"}},
		{"check object half a relation", "check", 2, []string{"", "mem", ""}, g, objects},
		{"check object keeps its narrowing with an id typed", "check", 2, []string{"", "admin", "team:core"}, g, []string{"repo:"}},
		{"check user ignores relation", "check", 0, []string{"", "admin", ""}, g, typesColon},
		{"list-objects type follows relation", "list-objects", 2, []string{"", "admin", ""}, g, []string{"repo"}},
		{"list-users object follows relation", "list-users", 2, []string{"", "admin", ""}, g, []string{"repo:"}},
		{"list-users user type ignores relation", "list-users", 0, []string{"", "admin", ""}, g, types},
		{"list-relations object has no relation to follow", "list-relations", 1, []string{"member", ""}, g, objects},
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

// The user fields offer the types some relation takes directly, a userset's type
// included; with none of those, every type.
func TestUserSuggestionsAreAssignableTypes(t *testing.T) {
	g := suggestGraph()
	g.Edges = []fga.DiagramEdge{
		{Kind: "direct", From: "team", To: "user", Via: "member"},
		{Kind: "direct", From: "repo", To: "team", Via: "reader", ToRelation: "member"},
		{Kind: "direct", From: "repo", To: "organization", Via: "owner"},
		{Kind: "ttu", From: "organization", To: "repo", Via: "x"},
	}
	for _, mode := range queryModes {
		want := []string{"organization:", "team:", "user:"}
		if mode == "list-users" {
			want = []string{"organization", "team", "user"}
		}
		if got := querySuggestions(mode, 0, []string{"", "", ""}, g); !reflect.DeepEqual(got, want) {
			t.Errorf("%s user = %v, want %v", mode, got, want)
		}
	}
}

func TestObjectSuggestionsFallBackToEveryType(t *testing.T) {
	g := fga.Graph{Types: []fga.TypeNode{{Name: "user"}, {Name: "team"}}}
	if got, want := querySuggestions("check", 2, []string{"", "", ""}, g), []string{"team:", "user:"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("object = %v, want %v", got, want)
	}
}

// Every tuple form shows the model's names and no example beside them, and its
// context switch on one row, at the narrowest column too.
func TestTupleFormsShowOneHint(t *testing.T) {
	configtest.Isolate(t)
	base := sizedModel(t, 80, 24)
	base.graph = githubSampleGraph(t)
	// check walks the three parts of a form and reads each one's view.
	check := func(name string, parts int, sw bool, view func(i int) string) {
		t.Helper()
		for i := range parts {
			v := ansi.Strip(view(i))
			if strings.Contains(v, "e.g. ") {
				t.Errorf("%s field %d: an example beside the suggestions:\n%s", name, i, v)
			}
			if sw && !strings.Contains(v, "Context + tuples  ‹ off ›") {
				t.Errorf("%s field %d: the switch is not on one row:\n%s", name, i, v)
			}
		}
	}
	for i, mode := range queryModes {
		m := base
		m.section, m.editing, m.qmode = secQuery, true, i
		m.rebuildQueryForm()
		m.qform.SetWidth(30)
		m.qform.SetHeight(1 << 20)
		check(mode, queryFieldCount(mode), true, func(i int) string {
			m.qform.FocusIndex(i)
			m.refreshQuerySuggestions()
			return m.qform.View()
		})
	}
	for name, kind := range map[string]formKind{"write tuple": formWriteTuple, "filter": formTupleFilter, "assertion": formWriteAssertion} {
		nm, _ := base.enterForm(kind)
		m := nm.(Model)
		m.form.SetHeight(1 << 20)
		check(name, 3, kind == formWriteAssertion, func(i int) string {
			m.form.FocusIndex(i)
			m.refreshFormSuggestions()
			return m.form.View()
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
	if strings.Count(plain, "team:") != 1 {
		t.Fatalf("the types must appear only in the focused field:\n%s", plain)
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
	if v := ansi.Strip(nm.qform.View()); strings.Count(v, "team:") != 1 { // the ghost alone reads "team:" once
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
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyUp}) // to Relation
	v := ansi.Strip(tm.(Model).qform.View())
	if !strings.Contains(v, "admin") || !strings.Contains(v, "reader") || strings.Contains(v, "member") {
		t.Fatalf("relation matches should be repo's relations:\n%s", v)
	}
}

func TestQuerySuggestObjectFollowsRelation(t *testing.T) {
	m := suggestModel(t)
	m.qform.FocusIndex(1)
	tm := typeSuggest(m, "member")
	tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyDown}) // to Object
	v := ansi.Strip(tm.(Model).qform.View())
	if !strings.Contains(v, "organization:") || !strings.Contains(v, "team:") || strings.Contains(v, "repo:") || strings.Contains(v, "user:") {
		t.Fatalf("object matches should be the types with member:\n%s", v)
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
	tm := typeSuggest(m, "te")
	if h := footer(tm.(Model)); !strings.Contains(h, "tab complete") {
		t.Fatalf("Object should show a ghost: footer = %s", h)
	}
	tm, _ = tm.Update(key("shift+tab"))
	got := tm.(Model)
	if got.qform.FocusedIndex() != 1 || got.qform.Values()[2] != "te" || tabMode(tm) != "check" {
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
	x, y := regionAt(t, m, "field:query:1")
	tm, _ := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	v := ansi.Strip(tm.(Model).qform.View())
	if !strings.Contains(v, "admin") {
		t.Fatalf("matches line not refreshed after click:\n%s", v)
	}
}

func TestQueryRefusesWhatTheModelCannotAnswer(t *testing.T) {
	tests := []struct {
		mode  string
		vals  []string
		msg   string
		field int
	}{
		{"check", []string{"user:anne", "admin", "team:core"}, "team has no relation admin, it has: member", 1},
		{"check", []string{"user:anne", "owner", "repo:api"}, "repo has no relation owner, it has: admin, reader", 1},
		{"list-objects", []string{"user:anne", "admin", "team"}, "team has no relation admin, it has: member", 1},
		{"list-users", []string{"user", "admin", "team:core"}, "team has no relation admin, it has: member", 1},
		{"check", []string{"user:anne", "member", "nope:1"}, `Type "nope" is not defined in the model`, 2},
		{"check", []string{"user:anne", "member", "user:bob"}, `Type "user" has no relations to test`, 2},
		{"list-objects", []string{"user:anne", "admin", "repo:"}, "type only, e.g. team", 2},
		{"list-objects", []string{"user:anne", "admin", "repo:api"}, "type only, e.g. team", 2},
	}
	for _, tc := range tests {
		t.Run(tc.mode+" "+strings.Join(tc.vals, " "), func(t *testing.T) {
			m := runSuggestQuery(t, suggestGraph(), tc.mode, tc.vals)
			if m.result.err == nil || m.result.err.Error() != tc.msg {
				t.Fatalf("error = %v, want %q", m.result.err, tc.msg)
			}
			if m.queryPendingGen != 0 || !m.editing || m.qform.FocusedIndex() != tc.field {
				t.Fatalf("pending %d editing %v field %d, want nothing sent and field %d", m.queryPendingGen, m.editing, m.qform.FocusedIndex(), tc.field)
			}
			if got := m.qform.Values()[:3]; !reflect.DeepEqual(got, tc.vals) {
				t.Fatalf("values = %v, want %v", got, tc.vals)
			}
		})
	}
}

func TestQuerySendsWhatTheModelCanAnswer(t *testing.T) {
	m := runSuggestQuery(t, suggestGraph(), "check", []string{"user:anne", "admin", "repo:api"})
	if m.queryPendingGen == 0 {
		t.Fatalf("not sent: %v", m.result.err)
	}
}

func TestQueryWithoutAModelRefusesNoRelation(t *testing.T) {
	m := runSuggestQuery(t, fga.Graph{}, "check", []string{"user:anne", "admin", "team:core"})
	if m.queryPendingGen == 0 {
		t.Fatalf("not sent: %v", m.result.err)
	}
}

// runSuggestQuery fills mode's form with vals and submits it with ctrl+s.
func runSuggestQuery(t *testing.T, g fga.Graph, mode string, vals []string) Model {
	t.Helper()
	m := suggestModel(t)
	m.graph = g
	m.setQueryMode(slices.Index(queryModes, mode))
	m.editing = true
	m.rebuildQueryForm()
	m.qform.SetValues(vals)
	tm, _ := m.Update(key("ctrl+s"))
	return tm.(Model)
}

func TestQueryErrorShowsOnlyTheServersMessage(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://x/stores/1/check", nil)
	if err != nil {
		t.Fatal(err)
	}
	apiErr := &openfga.ErrorResponse{
		Response: &http.Response{StatusCode: http.StatusBadRequest, Request: req},
		Code:     "validation_error",
		Message:  "invalid relation: relation 'team#owner' not found",
	}
	for name, size := range map[string]tea.WindowSizeMsg{"beside": {Width: 200, Height: 50}, "stacked": stackedSize} {
		t.Run(name, func(t *testing.T) {
			sm, _ := suggestModel(t).Update(size)
			m := sm.(Model)
			m.editing = false
			m.qform.SetValues([]string{"user:anne", "owner", "team:core"})
			m.hasResult = true
			m.result = queryResultMsg{mode: "check", err: apiErr}
			m.result.vals = [3]string{"user:anne", "owner", "team:core"}
			v := strings.Join(strings.Fields(ansi.Strip(m.View().Content)), " ")
			if !strings.Contains(v, "error: invalid relation:") || strings.Contains(v, "POST") || strings.Contains(v, "http://x") {
				t.Fatalf("want only the server's message:\n%s", ansi.Strip(m.View().Content))
			}
		})
	}
}

func TestRelationNotes(t *testing.T) {
	g := suggestGraph()
	all := map[string]string{"member": "organization, team", "admin": "repo", "reader": "repo"}
	tests := []struct {
		name string
		mode string
		idx  int
		vals []string
		g    fga.Graph
		want map[string]string
	}{
		{"no object", "check", 1, []string{"", "", ""}, g, all},
		{"unknown type", "check", 1, []string{"", "", "nope:x"}, g, all},
		{"known object", "check", 1, []string{"", "", "repo:x"}, g, nil},
		{"known object without an id", "check", 1, []string{"", "", "repo:"}, g, nil},
		{"list-objects known type", "list-objects", 1, []string{"", "", "repo"}, g, nil},
		{"user field", "check", 0, []string{"", "", ""}, g, nil},
		{"object field", "check", 2, []string{"", "", ""}, g, nil},
		{"list-relations", "list-relations", 1, []string{"", ""}, g, nil},
		{"empty graph", "check", 1, []string{"", "", ""}, fga.Graph{}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := relationNotes(tc.mode, tc.idx, tc.vals, tc.g)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
	for rel, types := range relationNotes("check", 1, []string{"", "", ""}, unsafeGraph()) {
		if strings.Contains(rel+types, "\x1b") {
			t.Fatalf("note carries ESC: %q: %q", rel, types)
		}
	}
}

func TestSuggestedRelationSaysItsTypes(t *testing.T) {
	queryForm := func(t *testing.T) Model {
		sm, _ := suggestModel(t).Update(stackedSize)
		m := sm.(Model)
		m.qform.FocusIndex(1)
		return m
	}
	writeForm := func(t *testing.T) Model {
		sm, _ := suggestModel(t).Update(stackedSize)
		m := sm.(Model)
		m.editing = false
		tm, _ := m.enterForm(formWriteTuple)
		m = tm.(Model)
		m.form.FocusIndex(1)
		return m
	}
	for name, open := range map[string]func(*testing.T) Model{"query": queryForm, "write tuple": writeForm} {
		t.Run(name, func(t *testing.T) {
			view := func(tm tea.Model) string {
				m := tm.(Model)
				if m.form != nil {
					return ansi.Strip(m.form.View())
				}
				return ansi.Strip(m.qform.View())
			}
			tm := typeSuggest(open(t), "mem")
			if v := view(tm); !strings.Contains(v, "member · organization, team") {
				t.Fatalf("the relation should name its types:\n%s", v)
			}
			tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyDown}) // to Object
			tm = typeSuggest(tm, "team:x")
			tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyUp})
			if v := view(tm); strings.Contains(v, " · ") {
				t.Fatalf("the object's type is known:\n%s", v)
			}

			// reader is on one type only: the empty object still names it.
			tm = typeSuggest(open(t), "reader")
			tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			lines := strings.Split(view(tm), "\n")
			if !slices.ContainsFunc(lines, func(l string) bool {
				return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "▎ ")) == "repo:"
			}) {
				t.Fatalf("the empty object should show repo:\n%s", strings.Join(lines, "\n"))
			}
		})
	}
}
