package playground

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	transformer "github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
)

// loadedAssertions is the Assertions section showing user:a and user:b, after
// which someone else writes then.
func loadedAssertions(t *testing.T, then ...openfga.Assertion) (*saveServer, tea.Model) {
	t.Helper()
	s := newSaveServer(t)
	s.write(t, assertionOf("user:a"), assertionOf("user:b"))
	var m tea.Model = s.screen(t)
	for _, k := range []string{"esc", "7"} {
		m, _ = m.Update(key(k))
	}
	s.write(t, then...)
	return s, m
}

func settleWrite(t *testing.T, m tea.Model, msg tea.Msg) Model {
	t.Helper()
	return pumpUntil(t, m, "the write", func(m Model) bool { return !m.assertionsWriting && !m.loading }, msg).(Model)
}

// editFirst opens the edit form on the first row and makes it expect denied.
func editFirst(t *testing.T, m tea.Model) Model {
	t.Helper()
	m, _ = m.Update(key("e"))
	mod := m.(Model)
	vals := mod.form.Values()
	vals[3] = "false"
	mod.form.SetValues(vals)
	mod.form.MarkDirty()
	return mod
}

func TestEditingAnAssertionKeepsAColleaguesNewOne(t *testing.T) {
	s, tm := loadedAssertions(t, assertionOf("user:a"), assertionOf("user:b"), assertionOf("user:mate"))
	m := settleWrite(t, editFirst(t, tm), tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	got := s.stored(t, s.older)
	if assertionUsers(got) != "user:a user:b user:mate" || got[0].Expectation {
		t.Fatalf("stored = %q, first expects %v", assertionUsers(got), got[0].Expectation)
	}
	if u := assertionUsers(m.assertions); u != "user:a user:b user:mate" {
		t.Fatalf("on screen = %q", u)
	}
	if v := plainView(m); !strings.Contains(v, "Assertion saved") {
		t.Fatalf("no toast:\n%s", v)
	}
}

func TestDeletingAnAssertionKeepsAColleaguesNewOne(t *testing.T) {
	s, m := loadedAssertions(t, assertionOf("user:a"), assertionOf("user:b"), assertionOf("user:mate"))
	m, _ = m.Update(key("d"))
	mod := settleWrite(t, m, key("y"))
	if u := assertionUsers(s.stored(t, s.older)); u != "user:b user:mate" {
		t.Fatalf("stored = %q", u)
	}
	if u := assertionUsers(mod.assertions); u != "user:b user:mate" {
		t.Fatalf("on screen = %q", u)
	}
	if v := plainView(mod); !strings.Contains(v, "Assertion deleted") {
		t.Fatalf("no toast:\n%s", v)
	}
}

// The one being changed is no longer as it was read: nothing is written.
func TestAnAssertionChangedByAColleagueIsNotOverwritten(t *testing.T) {
	theirs := assertionOf("user:a")
	theirs.Context = map[string]any{"ip": "10.0.0.1"}
	for name, then := range map[string][]openfga.Assertion{
		"changed": {theirs, assertionOf("user:b")},
		"deleted": {assertionOf("user:b")},
	} {
		t.Run("edit, "+name, func(t *testing.T) {
			s, tm := loadedAssertions(t, then...)
			writes := s.puts()
			form := editFirst(t, tm)
			draft := form.form.Values()
			m := settleWrite(t, form, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			if s.puts() != writes {
				t.Fatal("written")
			}
			if m.formKind != formWriteAssertion || !slices.Equal(m.form.Values(), draft) {
				t.Fatalf("form = %v, lost its text", m.formKind)
			}
			if v := plainView(m); !strings.Contains(v, "nothing saved") {
				t.Fatalf("not said:\n%s", v)
			}
		})
		t.Run("delete, "+name, func(t *testing.T) {
			s, tm := loadedAssertions(t, then...)
			writes := s.puts()
			tm, _ = tm.Update(key("d"))
			m := settleWrite(t, tm, key("y"))
			if s.puts() != writes {
				t.Fatal("written")
			}
			if v := plainView(m); !strings.Contains(v, "nothing deleted.") || strings.Contains(v, "server error") {
				t.Fatalf("not said:\n%s", v)
			}
			if u := assertionUsers(m.assertions); u != assertionUsers(then) {
				t.Fatalf("on screen = %q", u)
			}
		})
	}
}

// checkServer allows every check but that of broken, which it can't evaluate.
func checkServer(t *testing.T, broken string) *openfga.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(string(body), broken) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":"validation_error","message":"context is missing: current_time"}`))
			return
		}
		_, _ = w.Write([]byte(`{"allowed":true}`))
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return cl
}

func runAll(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = send(t, m, key("t"))
	msg := runAssertionsCmd(t.Context(), m.client, m.storeID, m.assertModelID, m.assertions, m.assertGen)()
	m, _ = send(t, m, msg)
	return m
}

func TestOneBrokenAssertionLeavesTheOthersResults(t *testing.T) {
	configtest.Isolate(t)
	m := threeAssertions(t, 150, 42)
	m.client = checkServer(t, "user:bob")
	m = runAll(t, m)
	m.assertionsList.Model.Select(1) // the broken one
	v := seen(m)
	for _, want := range []string{"2 of 3 passed, 1 could not run", "✓ passed", "! error", "context is missing: current_time"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q:\n%s", want, v)
		}
	}
	if n := strings.Count(stripANSIView(m.assertionsList.View()), "passed"); n != 2 {
		t.Errorf("%d rows passed", n)
	}
}

func selectedIndex(m Model) int {
	it, _ := m.assertionsList.Selected()
	return it.Index
}

func TestFirstFailureIsSelectedAfterARun(t *testing.T) {
	configtest.Isolate(t)
	ok := assertResult{ran: true, expected: true, got: true, pass: true}
	bad := assertResult{ran: true, expected: true}
	for name, tc := range map[string]struct {
		results []assertResult
		want    int
	}{
		"failed":     {[]assertResult{ok, bad, bad}, 1},
		"could not":  {[]assertResult{ok, ok, {errored: true}}, 2},
		"all passed": {[]assertResult{ok, ok, ok}, 0},
	} {
		m := threeAssertions(t, 150, 42)
		m, _ = send(t, m, assertTestMsg{storeID: m.storeID, modelID: m.assertModelID, gen: m.assertGen, results: tc.results, total: 3})
		if got := selectedIndex(m); got != tc.want {
			t.Errorf("%s: row %d selected, want %d", name, got, tc.want)
		}
		if v := seen(m); name == "failed" && !strings.Contains(v, "expected allowed, got") {
			t.Errorf("the failure is not shown:\n%s", v)
		}
	}
}

func TestFilterByVerdict(t *testing.T) {
	configtest.Isolate(t)
	ok := assertResult{ran: true, expected: true, got: true, pass: true}
	bad := assertResult{ran: true, expected: true}
	m := threeAssertions(t, 150, 42)
	m, _ = send(t, m, assertTestMsg{storeID: m.storeID, modelID: m.assertModelID, gen: m.assertGen, results: []assertResult{ok, bad, ok}, total: 3, passed: 2})
	for term, want := range map[string]int{"failed": 1, "passed": 2} {
		m.assertionsList.Model.SetFilterText(term)
		if n := len(m.assertionsList.Model.VisibleItems()); n != want {
			t.Errorf("/%s leaves %d rows, want %d", term, n, want)
		}
	}
}

func TestDeleteQuestionShowsContextAndCondition(t *testing.T) {
	configtest.Isolate(t)
	m := threeAssertions(t, 150, 42)
	m.assertions[0].Context = map[string]any{"region": "eu"}
	m.assertions[0].ContextualTuples = []openfga.TupleKey{{User: "user:anne", Relation: "member", Object: "team:eng",
		Condition: &openfga.RelationshipCondition{Name: "in_hours", Context: map[string]any{"hour": 9}}}}
	m.populateAssertions()
	m, _ = send(t, m, key("d"))
	v := seen(m)
	for _, want := range []string{"It expects allowed.", `Context: {"region":"eu"}`, "user:anne member team:eng [in_hours]", `{"hour":9}`} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q:\n%s", want, v)
		}
	}
}

// writeModel writes a model of users and documents with these relations.
func writeModel(t *testing.T, s *saveServer, relations ...string) string {
	t.Helper()
	dsl := "model\n  schema 1.1\ntype user\ntype document\n  relations\n"
	for _, r := range relations {
		dsl += "    define " + r + ": [user]\n"
	}
	return writeDSL(t, s, dsl)
}

func writeDSL(t *testing.T, s *saveServer, dsl string) string {
	t.Helper()
	raw, err := transformer.TransformDSLToJSON(dsl)
	if err != nil {
		t.Fatal(err)
	}
	var req openfga.WriteAuthorizationModelRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatal(err)
	}
	w, err := s.cl.AuthorizationModels.Write(t.Context(), &req, openfga.WithStore(s.store))
	if err != nil {
		t.Fatal(err)
	}
	return w.AuthorizationModelID
}

func TestEmptyAssertionsOffersThePreviousVersions(t *testing.T) {
	s := newSaveServer(t)
	before := writeModel(t, s, "viewer", "editor")
	edits := assertionOf("user:b")
	edits.TupleKey.Relation = "editor"
	err := s.cl.Assertions.Write(t.Context(), before,
		&openfga.WriteAssertionsRequest{Assertions: []openfga.Assertion{assertionOf("user:a"), edits}}, openfga.WithStore(s.store))
	if err != nil {
		t.Fatal(err)
	}
	now := writeModel(t, s, "viewer")

	m := s.screen(t)
	m.modelID = now
	tm, _ := m.Update(key("esc"))
	m = pumpUntil(t, tm, "the offer", func(m Model) bool { return !m.loading && len(m.prevSet) > 0 }, key("7")).(Model)
	v := plainView(m)
	for _, want := range []string{"None on this model version", "The previous one has 2.", "c  Copy them here"} {
		if !strings.Contains(v, want) {
			t.Fatalf("no %q:\n%s", want, v)
		}
	}
	checkFrame(t, sized(t, m, 40, 10), 40, 10)

	m = settleWrite(t, m, key("c"))
	if u := assertionUsers(s.stored(t, now)); u != "user:a" {
		t.Fatalf("stored = %q", u)
	}
	if u := assertionUsers(m.assertions); u != "user:a" {
		t.Fatalf("on screen = %q", u)
	}
	if v := plainView(m); !strings.Contains(v, "1 does not fit") {
		t.Fatalf("not said what was left:\n%s", v)
	}
	// One look at the previous version, however often the section is opened.
	reads := len(s.sent("GET /stores/" + s.store + "/assertions/" + before))
	for _, k := range []string{"esc", "4", "esc", "7"} {
		m = pumpUntil(t, m, "back", func(m Model) bool { return !m.loading }, key(k)).(Model)
	}
	if reads != 1 || len(s.sent("GET /stores/"+s.store+"/assertions/"+before)) != 1 {
		t.Fatalf("the previous set was read %v", s.sent("/assertions/"+before))
	}
}

func TestOnlyAssertionsThatFitAreCopied(t *testing.T) {
	model := &openfga.AuthorizationModel{TypeDefinitions: []openfga.TypeDefinition{
		{Type: "user"},
		{Type: "team", Relations: map[string]openfga.Userset{"member": {}}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{
			"member": {DirectlyRelatedUserTypes: []openfga.RelationReference{{Type: "user", Condition: "in_hours"}}},
		}}},
	}}
	asks := func(user, relation, object string) openfga.Assertion {
		return openfga.Assertion{TupleKey: openfga.CheckRequestTupleKey{User: user, Relation: relation, Object: object}}
	}
	with := func(cond *openfga.RelationshipCondition) openfga.Assertion {
		a := asks("user:a", "member", "team:x")
		a.ContextualTuples = []openfga.TupleKey{{User: "user:a", Relation: "member", Object: "team:x", Condition: cond}}
		return a
	}
	for name, tc := range map[string]struct {
		a    openfga.Assertion
		fits bool
	}{
		"plain":                 {asks("user:a", "member", "team:x"), true},
		"userset":               {asks("team:y#member", "member", "team:x"), true},
		"wildcard":              {asks("user:*", "member", "team:x"), true},
		"relation gone":         {asks("user:a", "admin", "team:x"), false},
		"object type gone":      {asks("user:a", "member", "org:x"), false},
		"user type gone":        {asks("bot:a", "member", "team:x"), false},
		"userset relation gone": {asks("team:y#lead", "member", "team:x"), false},
		"contextual":            {with(&openfga.RelationshipCondition{Name: "in_hours"}), true},
		"contextual, unguarded": {with(nil), false},
	} {
		if got := fitsModel(model, typeSystemOf(model), tc.a); got != tc.fits {
			t.Errorf("%s: fits = %v", name, got)
		}
	}
}

// writeAnswered runs a key's command as far as the write's answer and gives the
// screen that answer, but not the reload that follows.
func writeAnswered(t *testing.T, m tea.Model, msg tea.Msg) Model {
	t.Helper()
	m, cmd := m.Update(msg)
	for queue := []tea.Cmd{cmd}; len(queue) > 0; queue = queue[1:] {
		if queue[0] == nil {
			continue
		}
		switch got := queue[0]().(type) {
		case tea.BatchMsg:
			queue = append(queue, got...)
		case assertionsWrittenMsg:
			m, _ = m.Update(got)
			return m.(Model)
		}
	}
	t.Fatal("nothing written")
	return Model{}
}

// writeDone is settleWrite for a screen whose last reload never lands.
func writeDone(t *testing.T, m tea.Model, msg tea.Msg) Model {
	t.Helper()
	return pumpUntil(t, m, "the write", func(m Model) bool { return !m.assertionsWriting }, msg).(Model)
}

// What was just saved has no contextual tuples; the server sends back an empty
// list of them. It is the same assertion.
func TestAJustSavedAssertionIsNotTakenForAChangedOne(t *testing.T) {
	ctrlSave := tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	s, tm := loadedAssertions(t, assertionOf("user:a"), assertionOf("user:b"))
	m := writeAnswered(t, editFirst(t, tm), ctrlSave)
	tm, _ = m.Update(key("d"))
	m = writeDone(t, tm, key("y"))
	if u := assertionUsers(s.stored(t, s.older)); u != "user:b" {
		t.Fatalf("edit, then delete: stored = %q\n%s", u, plainView(m))
	}

	s, tm = loadedAssertions(t, assertionOf("user:a"), assertionOf("user:b"))
	tm, _ = tm.Update(key("a"))
	form := tm.(Model)
	form.form.SetValues([]string{"user:new", "viewer", "document:roadmap", "true", "false", "", ""})
	form.form.MarkDirty()
	m = writeAnswered(t, form, ctrlSave)
	m = writeDone(t, editFirst(t, m), ctrlSave)
	got := s.stored(t, s.older)
	if len(got) != 3 || got[2].Expectation {
		t.Fatalf("add, then edit: stored = %q\n%s", assertionUsers(got), plainView(m))
	}
}

// hoursModel guards viewers with a condition of one parameter.
func hoursModel(t *testing.T, s *saveServer, param string) string {
	t.Helper()
	return writeDSL(t, s, "model\n  schema 1.1\ntype user\ntype document\n  relations\n    define viewer: [user, user with in_hours]\n\n"+
		"condition in_hours("+param+") {\n  "+strings.Split(param, ":")[0]+" != "+map[bool]string{true: `""`, false: "0"}[strings.HasSuffix(param, "string")]+"\n}\n")
}

// guarded is user's assertion with a contextual tuple under in_hours.
func guarded(user string, context map[string]any) openfga.Assertion {
	a := assertionOf(user)
	a.ContextualTuples = []openfga.TupleKey{{User: user, Relation: "viewer", Object: "document:roadmap",
		Condition: &openfga.RelationshipCondition{Name: "in_hours", Context: context}}}
	return a
}

func TestACopyLeavesOutContextTheConditionNoLongerTakes(t *testing.T) {
	for name, param := range map[string]string{"renamed": "minute: int", "retyped": "hour: string"} {
		s := newSaveServer(t)
		before := hoursModel(t, s, "hour: int")
		from := []openfga.Assertion{assertionOf("user:a"), guarded("user:b", map[string]any{"hour": 9}), guarded("user:c", nil)}
		err := s.cl.Assertions.Write(t.Context(), before, &openfga.WriteAssertionsRequest{Assertions: from}, openfga.WithStore(s.store))
		if err != nil {
			t.Fatal(err)
		}
		res, err := s.cl.Assertions.Read(t.Context(), before, openfga.WithStore(s.store))
		if err != nil {
			t.Fatal(err)
		}
		now := hoursModel(t, s, param)
		_, copied, dropped, _, err := copyAssertions(t.Context(), s.cl, s.store, now, res.Assertions)
		if err != nil || copied != 2 || dropped != 1 {
			t.Fatalf("%s: copied %d, dropped %d, %v", name, copied, dropped, err)
		}
		if u := assertionUsers(s.stored(t, now)); u != "user:a user:c" {
			t.Fatalf("%s: stored = %q", name, u)
		}
	}
}

func TestARefusedCopyIsSaidInOurWords(t *testing.T) {
	s := newSaveServer(t)
	now := writeModel(t, s, "viewer")
	m := s.screen(t)
	m.modelID = now
	tm, _ := m.Update(key("esc"))
	err := s.cl.Assertions.Write(t.Context(), s.newer,
		&openfga.WriteAssertionsRequest{Assertions: []openfga.Assertion{assertionOf("user:a")}}, openfga.WithStore(s.store))
	if err != nil {
		t.Fatal(err)
	}
	m = pumpUntil(t, tm, "the offer", func(m Model) bool { return !m.loading && len(m.prevSet) > 0 }, key("7")).(Model)
	s.failing("PUT ")
	m = settleWrite(t, m, key("c"))
	for _, want := range []string{"Nothing was copied.", "The server said:"} {
		if v := plainView(m); !strings.Contains(v, want) {
			t.Fatalf("no %q:\n%s", want, v)
		}
	}
}

// A colleague has asserted some of the previous set on the new version already.
func TestACopyDoesNotDoubleWhatIsAlreadyThere(t *testing.T) {
	denies := assertionOf("user:a")
	denies.Expectation = false
	for name, tc := range map[string]struct {
		theirs openfga.Assertion
		want   []string
		stored string
	}{
		"same":         {assertionOf("user:a"), []string{"Copied 1 assertion."}, "user:a user:b"},
		"other answer": {denies, []string{"Copied 1 assertion.", "expecting the other answer", "kept as it is"}, "user:a user:b"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSaveServer(t)
			now := writeModel(t, s, "viewer")
			m := s.screen(t)
			m.modelID = now
			tm, _ := m.Update(key("esc"))
			err := s.cl.Assertions.Write(t.Context(), s.newer, &openfga.WriteAssertionsRequest{
				Assertions: []openfga.Assertion{assertionOf("user:a"), assertionOf("user:b")}}, openfga.WithStore(s.store))
			if err != nil {
				t.Fatal(err)
			}
			m = pumpUntil(t, tm, "the offer", func(m Model) bool { return !m.loading && len(m.prevSet) > 0 }, key("7")).(Model)
			err = s.cl.Assertions.Write(t.Context(), now,
				&openfga.WriteAssertionsRequest{Assertions: []openfga.Assertion{tc.theirs}}, openfga.WithStore(s.store))
			if err != nil {
				t.Fatal(err)
			}
			m = writeAnswered(t, m, key("c"))
			if v := plainView(m); !strings.Contains(v, "Copied 1") {
				t.Errorf("no toast:\n%s", v)
			}
			got := s.stored(t, now)
			if u := assertionUsers(got); u != tc.stored || got[0].Expectation != tc.theirs.Expectation {
				t.Fatalf("stored = %q, first expects %v", u, got[0].Expectation)
			}
			said := strings.Join(strings.Fields(m.status), " ")
			for _, want := range tc.want {
				if !strings.Contains(said, want) {
					t.Errorf("no %q in %q", want, said)
				}
			}
		})
	}
	for want, got := range map[string]string{
		"Nothing copied: they are here already.":                                                copiedWords(0, 0, 0),
		"Nothing copied. 2 are asked here expecting the other answer and are kept as they are.": copiedWords(0, 0, 2),
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	s := newSaveServer(t)
	s.write(t, denies)
	_, copied, _, kept, err := copyAssertions(t.Context(), s.cl, s.store, s.older, []openfga.Assertion{assertionOf("user:a")})
	if err != nil || copied != 0 || kept != 1 {
		t.Fatalf("copied %d, kept %d, %v", copied, kept, err)
	}
}

// After "nothing saved" the same form can still be saved, as a new one.
func TestAnEditRefusedAsGoneCanBeSavedAsNew(t *testing.T) {
	ctrlSave := tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	s, tm := loadedAssertions(t, assertionOf("user:b"))
	m := settleWrite(t, editFirst(t, tm), ctrlSave)
	if v := plainView(m); !strings.Contains(v, "Save again") {
		t.Fatalf("not told how to go on:\n%s", v)
	}
	tm, _ = m.Update(key("esc"))
	m = settleWrite(t, tm, ctrlSave)
	got := s.stored(t, s.older)
	if u := assertionUsers(got); u != "user:b user:a" || got[1].Expectation {
		t.Fatalf("stored = %q\n%s", u, plainView(m))
	}
}

// A run stopped halfway: what was answered stands, what was not tried is not
// run, and only the one that was refused could not run.
func TestARunStoppedHalfwayKeepsItsAnswers(t *testing.T) {
	configtest.Isolate(t)
	m := threeAssertions(t, 150, 42)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(string(body), "user:bob") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"forbidden","message":"not allowed to check"}`))
			return
		}
		_, _ = w.Write([]byte(`{"allowed":true}`))
	}))
	t.Cleanup(srv.Close)
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	m.client = cl
	m = runAll(t, m)
	if v := plainView(m); !strings.Contains(v, "1 could not run · 1 not run") {
		t.Errorf("tally:\n%s", v)
	}
	rows := stripANSIView(m.assertionsList.View())
	if strings.Count(rows, "passed") != 1 || strings.Count(rows, "not run") != 1 || strings.Count(rows, "error") != 1 {
		t.Errorf("rows:\n%s", rows)
	}
}

func TestFilterByCouldNot(t *testing.T) {
	configtest.Isolate(t)
	ok := assertResult{ran: true, expected: true, got: true, pass: true}
	m := threeAssertions(t, 150, 42)
	m, _ = send(t, m, assertTestMsg{storeID: m.storeID, modelID: m.assertModelID, gen: m.assertGen,
		results: []assertResult{ok, {errored: true}, {}}, total: 3, passed: 1})
	for _, term := range []string{"could not", "error"} {
		m.assertionsList.Model.SetFilterText(term)
		if n := len(m.assertionsList.Model.VisibleItems()); n != 1 || selectedIndex(m) != 1 {
			t.Errorf("/%s leaves %d rows", term, n)
		}
	}
}

// A save or a delete says nothing about the entries it did not touch.
func TestVerdictsOfUntouchedAssertionsSurviveAWrite(t *testing.T) {
	_, tm := loadedAssertions(t, assertionOf("user:a"), assertionOf("user:b"), assertionOf("user:c"))
	m := settleWrite(t, tm, key("r"))
	ok := assertResult{ran: true, expected: true, got: true, pass: true}
	bad := assertResult{ran: true, expected: true}
	m, _ = send(t, m, assertTestMsg{storeID: m.storeID, modelID: m.assertModelID, gen: m.assertGen,
		results: []assertResult{ok, bad, ok}, total: 3, passed: 2})
	m.assertionsList.Model.Select(0)
	m = settleWrite(t, editFirst(t, m), tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	verdicts := func(m Model) (got []verdict) {
		for i := range m.assertions {
			got = append(got, m.verdict(i))
		}
		return got
	}
	if got := verdicts(m); !slices.Equal(got, []verdict{verdictNotRun, verdictFailed, verdictPassed}) {
		t.Fatalf("after the edit: %v\n%s", got, plainView(m))
	}
	m.assertionsList.Model.Select(1)
	tm, _ = m.Update(key("d"))
	m = settleWrite(t, tm, key("y"))
	if got := verdicts(m); !slices.Equal(got, []verdict{verdictNotRun, verdictPassed}) {
		t.Fatalf("after the delete: %v\n%s", got, plainView(m))
	}
}

// hoursEntry is the screen on a model with a condition, its one assertion
// having a conditional contextual tuple, with the edit form open and a
// colleague's change written behind it.
func hoursEntry(t *testing.T) (*saveServer, Model) {
	t.Helper()
	s := newSaveServer(t)
	s.older = hoursModel(t, s, "hour: int")
	s.write(t, guarded("user:a", map[string]any{"hour": 3}))
	var m tea.Model = s.screen(t)
	for _, k := range []string{"esc", "7"} {
		m, _ = m.Update(key(k))
	}
	s.write(t, assertionOf("user:mate"))
	return s, editFirst(t, m)
}

func conditionOf(a openfga.Assertion) string {
	if len(a.ContextualTuples) != 1 || a.ContextualTuples[0].Condition == nil {
		return "none"
	}
	c := a.ContextualTuples[0].Condition
	return c.Name + " " + fga.FormatContextJSON(c.Context)
}

// Saving a refused edit as a new assertion asks what the original asked: the
// form's text can't carry conditions.
func TestASaveAsNewKeepsTheConditions(t *testing.T) {
	ctrlSave := tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	for name, reloaded := range map[string]bool{"refused by the server": false, "refused on screen": true} {
		t.Run(name, func(t *testing.T) {
			s, m := hoursEntry(t)
			if reloaded {
				m, _ = send(t, m, loadAssertionsCmd(t.Context(), s.cl, s.store, s.older, m.assertLoadGen)())
			}
			m = settleWrite(t, m, ctrlSave)
			if v := plainView(m); !strings.Contains(v, "Save again") {
				t.Fatalf("not told how to go on:\n%s", v)
			}
			m, _ = send(t, m, key("esc")) // the error
			if v := plainView(m); !strings.Contains(v, "Add an assertion") {
				t.Fatalf("not an add:\n%s", v)
			}
			// A refused add brings the form back with the conditions still held.
			s.failing("PUT ")
			m = settleWrite(t, m, ctrlSave)
			s.failing("")
			m, _ = send(t, m, key("esc"))
			m = settleWrite(t, m, ctrlSave)
			got := s.stored(t, s.older)
			if len(got) != 2 || conditionOf(got[1]) != `in_hours {"hour":3}` {
				t.Fatalf("stored %d, condition %s\n%s", len(got), conditionOf(got[len(got)-1]), plainView(m))
			}
		})
	}
}

func TestTheOriginalOfARefusedEditIsDropped(t *testing.T) {
	ctrlSave := tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	for name, leave := range map[string]func(*testing.T, Model) Model{
		"form closed": func(t *testing.T, m Model) Model {
			m, _ = send(t, m, key("esc")) // the error
			m, _ = send(t, m, key("esc"))
			return m
		},
		// The open form still needs the original, for its conditions.
		"model changed, then form closed": func(t *testing.T, m Model) Model {
			m.clearResourcePending()
			if m.assertEditing == nil {
				t.Fatal("dropped under the open form")
			}
			m, _ = send(t, m, key("esc")) // the error
			m, _ = send(t, m, key("esc"))
			return m
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, m := hoursEntry(t)
			m = leave(t, settleWrite(t, m, ctrlSave))
			if m.assertEditing != nil || m.assertAsNew {
				t.Fatalf("still held: %+v", m.assertEditing)
			}
		})
	}
	t.Run("another opened", func(t *testing.T) {
		for _, k := range []string{"a", "e"} {
			s, m := hoursEntry(t)
			m = settleWrite(t, m, ctrlSave)
			m, _ = send(t, m, key("esc"))
			m, _ = send(t, m, key("esc"))
			m.assertAsNew = true // as if the close had not dropped it
			m, _ = send(t, m, key(k))
			if m.assertAsNew {
				t.Fatalf("%s: still held", k)
			}
			if k == "a" {
				m.form.SetValues([]string{"user:new", "viewer", "document:roadmap", "true", "true", "", "user:a viewer document:roadmap"})
				m.form.MarkDirty()
				m = settleWrite(t, m, ctrlSave)
				got := s.stored(t, s.older)
				if c := conditionOf(got[len(got)-1]); c != "none" {
					t.Fatalf("leaked %s\n%s", c, plainView(m))
				}
			}
		}
	})
}

// Only a refusal or a failed read proves that nothing arrived.
func TestAFailedCopySaysWhetherItMayHaveArrived(t *testing.T) {
	const unsure, nothing = "The copy may have arrived: r loads the list again.", "Nothing was copied."
	for name, tc := range map[string]struct {
		fail   string
		status int
		want   string
	}{
		"write, 502":     {"PUT ", http.StatusBadGateway, unsure},
		"write, 504":     {"PUT ", http.StatusGatewayTimeout, unsure},
		"write, dropped": {"PUT ", -1, unsure},
		"write, 403":     {"PUT ", http.StatusForbidden, nothing},
		"read, 502":      {"/assertions/", http.StatusBadGateway, nothing},
		"read, dropped":  {"/assertions/", -1, nothing},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSaveServer(t)
			now := writeModel(t, s, "viewer")
			err := s.cl.Assertions.Write(t.Context(), s.newer,
				&openfga.WriteAssertionsRequest{Assertions: []openfga.Assertion{assertionOf("user:a")}}, openfga.WithStore(s.store))
			if err != nil {
				t.Fatal(err)
			}
			m := s.screen(t)
			m.modelID = now
			tm, _ := m.Update(key("esc"))
			m = pumpUntil(t, tm, "the offer", func(m Model) bool { return !m.loading && len(m.prevSet) > 0 }, key("7")).(Model)
			s.status = tc.status
			s.failing(tc.fail)
			m = settleWrite(t, m, key("c"))
			v := strings.Join(strings.Fields(strings.ReplaceAll(plainView(m), "│", " ")), " ")
			other := map[string]string{unsure: nothing, nothing: unsure}[tc.want]
			if !strings.Contains(v, tc.want) || strings.Contains(v, other) {
				t.Fatalf("want %q:\n%s", tc.want, plainView(m))
			}
		})
	}
}
