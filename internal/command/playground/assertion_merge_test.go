package playground

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/configtest"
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
			if v := plainView(m); !strings.Contains(v, "nothing deleted") || strings.Contains(v, "server error") {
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
