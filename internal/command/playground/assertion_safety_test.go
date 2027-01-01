package playground

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

func assertionOf(user string) openfga.Assertion {
	return openfga.Assertion{
		TupleKey:    openfga.CheckRequestTupleKey{User: user, Relation: "viewer", Object: "document:roadmap"},
		Expectation: true,
	}
}

// withAssertions is the Assertions section holding one assertion per user.
func withAssertions(t *testing.T, users ...string) tea.Model {
	t.Helper()
	configtest.Isolate(t)
	return landAssertions(newTestModel(), "7", users...)
}

// landAssertions delivers a load of one assertion per user, then presses k.
func landAssertions(m tea.Model, k string, users ...string) tea.Model {
	var as []openfga.Assertion
	for _, u := range users {
		as = append(as, assertionOf(u))
	}
	m, _ = m.Update(assertionsLoadedMsg{modelID: "model-1", gen: m.(Model).assertLoadGen, assertions: as})
	if k != "" {
		m, _ = m.Update(key(k))
	}
	return m
}

func assertionUsers(as []openfga.Assertion) string {
	var us []string
	for _, a := range as {
		us = append(us, a.TupleKey.User)
	}
	return strings.Join(us, " ")
}

func written(m tea.Model) tea.Model {
	mod := m.(Model)
	m, _ = m.Update(assertionsWrittenMsg{
		origin: mod.mutationOrigin(mod.storeID, mod.assertModelID, mod.assertionWriteGen), modelID: "model-1",
	})
	return m
}

// A write replaces a model's whole set of assertions, so adding to a list that
// was never read would delete every assertion on the server.
func TestAssertionsThatDidNotLoadCannotBeAddedTo(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel()
	fail := func() {
		m, _ = m.Update(assertionsLoadedMsg{modelID: "model-1", gen: m.(Model).assertLoadGen, err: errors.New("rate limited")})
	}
	fail()
	m, _ = m.Update(key("7")) // reads them again
	fail()
	if v := plainView(m.(Model)); strings.Contains(v, "None on this model") || !strings.Contains(v, "could not be read") {
		t.Fatalf("a failed read looks like an empty list:\n%s", v)
	}
	m, _ = m.Update(key("a"))
	if mod := m.(Model); mod.formKind != formNone || !strings.Contains(mod.status, "could not be read") {
		t.Fatalf("form = %v, status = %q", mod.formKind, mod.status)
	}
}

// The next edit builds on m.assertions: until a reload landed it was the set
// from before the write, and saving that undid the write.
func TestAWrittenSetIsTheListAtOnce(t *testing.T) {
	m := withAssertions(t, "user:a", "user:b", "user:c")
	for _, k := range []string{"d", "y"} {
		m, _ = m.Update(key(k))
	}
	m = written(m)
	if got := assertionUsers(m.(Model).assertions); got != "user:b user:c" {
		t.Fatalf("assertions = %q before the reload, want user:a gone", got)
	}
}

func TestEditingFollowsTheAssertionNotItsPlace(t *testing.T) {
	m := withAssertions(t, "user:a", "user:b", "user:c")
	for _, k := range []string{"j", "e"} {
		m, _ = m.Update(key(k))
	}
	m = landAssertions(m, "", "user:b", "user:c") // someone else deleted user:a
	m, _ = m.Update(key("tab"))
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if got := assertionUsers(m.(Model).assertOrderNext); got != "user:b user:c" {
		t.Fatalf("wrote %q", got)
	}
}

func TestAnAssertionGoneWhileEditedIsNotSaved(t *testing.T) {
	m := withAssertions(t, "user:a", "user:b", "user:c")
	for _, k := range []string{"j", "e"} {
		m, _ = m.Update(key(k))
	}
	m = landAssertions(m, "", "user:a", "user:c")
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	mod := m.(Model)
	if mod.assertionsWriting || !strings.Contains(mod.formErr, "changed") || mod.formKind != formWriteAssertion {
		t.Fatalf("writing = %v, err = %q, form = %v", mod.assertionsWriting, mod.formErr, mod.formKind)
	}
}

// The editor must never hold one store's model while another store is open.
func TestTheEditorNeverOpensAnotherStoresModel(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel()
	m, _ = m.Update(modelLoadedMsg{modelID: "model-1", graph: sampleGraph(), dsl: "model\n  schema 1.1\n\ntype first_store\n"})
	mod := m.(Model)
	mod.selectStore(openfga.Store{ID: "store-2", Name: "other"})
	m = mod
	for _, k := range []string{"3", "e"} {
		m, _ = m.Update(key(k))
	}
	if mod = m.(Model); mod.editorOpen || !strings.Contains(mod.status, "still loading") {
		t.Fatalf("e opened the editor before the store's model arrived; status = %q, text:\n%s", mod.status, mod.editor.Value())
	}
	m, _ = m.Update(modelLoadedMsg{storeID: "store-2", gen: mod.modelGen, err: errors.New("no authorization models found")})
	m, _ = m.Update(key("e"))
	mod = m.(Model)
	if got := mod.editor.Value(); !mod.editorOpen || got != modelTemplate {
		t.Fatalf("the editor of a store with no model holds:\n%s", got)
	}
}

// What is typed while an apply is on its way was not sent, so the editor stays.
func TestTypingDuringAnApplyKeepsTheEditor(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel()
	for _, k := range []string{"3", "e"} {
		m, _ = m.Update(key(k))
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	for _, k := range []string{"i", "#"} {
		m, _ = m.Update(key(k))
	}
	mod := m.(Model)
	typed := mod.editor.Value()
	m, _ = m.Update(modelAppliedMsg{origin: mod.mutationOrigin(mod.storeID, mod.modelID, mod.modelApplyGen), modelID: "model-2"})
	if mod = m.(Model); !mod.editorOpen || mod.editor.Value() != typed || mod.modelApplying {
		t.Fatalf("open = %v, applying = %v", mod.editorOpen, mod.modelApplying)
	}
}

// addingAssertion is the Assertions section with the add form filled in for
// user:zed, the older model holding three assertions.
func addingAssertion(t *testing.T) (*saveServer, Model) {
	t.Helper()
	s := newSaveServer(t)
	s.write(t, assertionOf("user:a"), assertionOf("user:b"), assertionOf("user:c"))
	var m tea.Model = s.screen(t)
	for _, k := range []string{"esc", "7", "a"} {
		m, _ = m.Update(key(k))
	}
	for _, v := range []string{"user:zed", "viewer", "document:roadmap"} {
		for _, r := range v {
			m, _ = m.Update(key(string(r)))
		}
		m, _ = m.Update(key("tab"))
	}
	mod := m.(Model)
	if mod.section != secAssertions || mod.formKind != formWriteAssertion {
		t.Fatalf("section = %v, form = %v", mod.section, mod.formKind)
	}
	return s, mod
}

func submitAssertion(t *testing.T, m Model) Model {
	t.Helper()
	return pumpUntil(t, m, "the save", func(m Model) bool { return !m.assertionsWriting && !m.loading },
		tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}).(Model)
}

func wantAssertions(t *testing.T, s *saveServer, m Model, model string) {
	t.Helper()
	const want = "user:a user:b user:c user:zed"
	if got := assertionUsers(s.stored(t, model)); got != want {
		t.Fatalf("stored = %q, want %q", got, want)
	}
	if got := assertionUsers(m.assertions); got != want {
		t.Fatalf("on screen = %q, want %q", got, want)
	}
	if got := assertionUsers(m.assertOrder); got != want {
		t.Fatalf("order = %q, want %q", got, want)
	}
}

func TestAddAssertionKeepsTheOthersAfterAFailedReload(t *testing.T) {
	s, m := addingAssertion(t)
	tm, _ := m.Update(assertionsLoadedMsg{
		storeID: m.storeID, modelID: s.older, gen: m.assertLoadGen, err: errors.New("rate limited"),
	})
	m = submitAssertion(t, tm.(Model))
	wantAssertions(t, s, m, s.older)
}

func TestAddAssertionKeepsTheOthersAfterAModelSwitch(t *testing.T) {
	s, m := addingAssertion(t)
	err := s.cl.Assertions.Write(t.Context(), s.newer, &openfga.WriteAssertionsRequest{Assertions: []openfga.Assertion{
		assertionOf("user:a"), assertionOf("user:b"), assertionOf("user:c"),
	}}, openfga.WithStore(s.store))
	if err != nil {
		t.Fatal(err)
	}
	// The reload the switch starts is left unanswered: the add must not need it.
	tm, _ := m.Update(modelLoadedMsg{storeID: m.storeID, modelID: s.newer, graph: sampleGraph(), gen: m.modelGen})
	m = tm.(Model)
	m.loading, m.pendingLoads = false, 0
	m = submitAssertion(t, m)
	wantAssertions(t, s, m, s.newer)
	if got := assertionUsers(s.stored(t, s.older)); got != "user:a user:b user:c" {
		t.Fatalf("older model = %q", got)
	}
}

func TestModelSwitchReloadsOpenAssertions(t *testing.T) {
	for _, k := range []string{"7", "4"} {
		s := newSaveServer(t)
		m := s.screen(t)
		m.assertions = []openfga.Assertion{assertionOf("user:a")}
		tm, _ := m.Update(key("esc"))
		tm, _ = tm.Update(key(k))
		m = tm.(Model)
		gen := m.assertLoadGen
		tm, cmd := m.Update(modelLoadedMsg{storeID: m.storeID, modelID: s.newer, graph: sampleGraph(), gen: m.modelGen})
		m = tm.(Model)
		if k != "7" {
			if m.assertLoadGen != gen {
				t.Fatalf("a load was started with another section open")
			}
			continue
		}
		unread := func(m Model) {
			t.Helper()
			if v := plainView(m); strings.Contains(v, "could not be read") {
				t.Fatalf("nothing failed:\n%s", v)
			}
		}
		unread(m)
		m = drive(t, m, nil, cmd, "the reload", func(m Model) bool { return m.assertionsLoaded }).(Model)
		unread(m)
		if len(s.sent("/assertions/"+s.newer)) != 1 || m.assertModelID != s.newer {
			t.Fatalf("sent = %v, model = %q", s.sent("/assertions/"), m.assertModelID)
		}
	}
}

func TestAddAssertionReadFailureWritesNothing(t *testing.T) {
	s, m := addingAssertion(t)
	writes, draft := s.puts(), m.form.Values()
	s.failing("GET /stores/")
	m = submitAssertion(t, m)
	if s.puts() != writes {
		t.Fatal("an assertion was written")
	}
	if m.formKind != formWriteAssertion || !strings.Contains(m.formErr, "refused here") {
		t.Fatalf("form = %v, err = %q", m.formKind, m.formErr)
	}
	if got := m.form.Values(); !slices.Equal(got, draft) {
		t.Fatalf("draft = %q, want %q", got, draft)
	}
}
