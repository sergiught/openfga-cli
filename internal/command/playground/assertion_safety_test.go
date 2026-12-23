package playground

import (
	"errors"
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
	if v := plainView(m.(Model)); strings.Contains(v, "No assertions yet") || !strings.Contains(v, "could not be read") {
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
