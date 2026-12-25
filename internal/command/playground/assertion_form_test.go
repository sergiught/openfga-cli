package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

// assertionForm opens the assertion form with key over one stored assertion.
func assertionForm(t *testing.T, k string, a openfga.Assertion) Model {
	t.Helper()
	configtest.Isolate(t)
	mod := sizedModel(t, 120, 50)
	mod.assertions, mod.assertOrder = []openfga.Assertion{a}, []openfga.Assertion{a}
	mod.populateAssertions()
	var m tea.Model = mod
	for _, press := range []string{"7", k} {
		m, _ = m.Update(key(press))
	}
	if got := m.(Model); got.formKind != formWriteAssertion {
		t.Fatalf("%s did not open the assertion form: kind %v, status %q", k, got.formKind, got.status)
	}
	return m.(Model)
}

func showsContextFields(m Model) bool {
	view := ansi.Strip(m.form.View())
	return strings.Contains(view, "Context (JSON)") && strings.Contains(view, "\nContextual Tuples")
}

func focusLabel(t *testing.T, m Model, label string) Model {
	t.Helper()
	for range 10 {
		if m.form.FocusedLabel() == label {
			return m
		}
		nm, _ := m.Update(key("tab"))
		m = nm.(Model)
	}
	t.Fatalf("no field %q to focus:\n%s", label, ansi.Strip(m.form.View()))
	return m
}

var plainAssertion = openfga.Assertion{
	TupleKey:    openfga.CheckRequestTupleKey{User: "user:anne", Relation: "viewer", Object: "document:roadmap"},
	Expectation: true,
}

// Context is rare, so a new assertion hides it behind the switch Tuple Queries has.
func TestAssertionFormHidesContextUntilAsked(t *testing.T) {
	m := assertionForm(t, "a", plainAssertion)
	if showsContextFields(m) {
		t.Fatalf("context fields shown before they were asked for:\n%s", ansi.Strip(m.form.View()))
	}
	m = focusLabel(t, m, contextToggle)
	if hint := strings.Join(m.formHints(), " · "); !strings.Contains(hint, "space toggle") {
		t.Errorf("the switch does not say how to flip it: %s", hint)
	}
	nm, _ := m.Update(key(" "))
	if m = nm.(Model); !showsContextFields(m) {
		t.Fatalf("the switch did not show the context fields:\n%s", ansi.Strip(m.form.View()))
	}
	if got := m.form.FocusedLabel(); got != contextToggle {
		t.Errorf("focus moved to %q", got)
	}
}

// With the context hidden the switch is the last field, so enter there saves.
func TestEnterOnTheAssertionContextSwitchSaves(t *testing.T) {
	m := focusLabel(t, assertionForm(t, "e", plainAssertion), contextToggle)
	nm, _ := m.Update(key("enter"))
	if m = nm.(Model); !m.assertionsWriting {
		t.Fatalf("enter did not save; form error %q", m.formErr)
	}
}

func TestEditingAnAssertionShowsTheContextItHas(t *testing.T) {
	withContext, withTuples := plainAssertion, plainAssertion
	withContext.Context = map[string]any{"a": 1.0}
	withTuples.ContextualTuples = []openfga.TupleKey{{User: "user:anne", Relation: "member", Object: "team:eng"}}
	for name, c := range map[string]struct {
		a    openfga.Assertion
		want bool
	}{"none": {plainAssertion, false}, "context": {withContext, true}, "contextual tuples": {withTuples, true}} {
		t.Run(name, func(t *testing.T) {
			if m := assertionForm(t, "e", c.a); showsContextFields(m) != c.want {
				t.Fatalf("context shown = %v, want %v:\n%s", !c.want, c.want, ansi.Strip(m.form.View()))
			}
		})
	}
}

// What the form no longer shows is not saved, valid or not.
func TestAssertionContextSwitchedOffIsNotSaved(t *testing.T) {
	a := plainAssertion
	a.Context = map[string]any{"a": 1.0}
	a.ContextualTuples = []openfga.TupleKey{{User: "user:anne", Relation: "member", Object: "team:eng"}}
	m := focusLabel(t, assertionForm(t, "e", a), "Context (JSON)")
	nm, _ := m.Update(key("{"))
	m = focusLabel(t, nm.(Model), contextToggle)
	for _, press := range []tea.KeyPressMsg{key(" "), {Code: 's', Mod: tea.ModCtrl}} {
		nm, _ = m.Update(press)
		m = nm.(Model)
	}
	if !m.assertionsWriting {
		t.Fatalf("the save did not start; form error %q", m.formErr)
	}
	if got := m.assertOrderNext[0]; got.Context != nil || len(got.ContextualTuples) != 0 {
		t.Fatalf("saved hidden context %v and tuples %v", got.Context, got.ContextualTuples)
	}
}
