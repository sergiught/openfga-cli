package playground

import (
	"errors"
	"net"
	"net/url"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
)

// flat is the view as text, on one line, so that a wrapped message still reads.
func flat(m Model) string {
	s := ansi.Strip(m.viewString())
	s = strings.NewReplacer("│", " ", "┃", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// writeForm opens the Write Tuple form in Tuples on a graph, with vals typed.
func writeForm(t *testing.T, g fga.Graph, vals ...string) Model {
	t.Helper()
	m := newTestModel().(Model)
	m.graph = g
	m.section = secTuples
	nm, _ := m.enterForm(formWriteTuple)
	m = nm.(Model)
	m.form.SetValues(vals)
	return m
}

func submit(m Model) (Model, tea.Cmd) {
	nm, cmd := m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	return nm.(Model), cmd
}

func TestContextWithoutAConditionIsRefused(t *testing.T) {
	configtest.Isolate(t)
	g := conditionGraph(t)
	m, _ := submit(writeForm(t, g, "user:anne", "viewer", "document:1", "", `{"current_time":"x"}`))
	if m.tupleMutating || m.formKind != formWriteTuple {
		t.Fatalf("the tuple was sent: mutating=%v kind=%v", m.tupleMutating, m.formKind)
	}
	if got := m.form.FocusedLabel(); got != "Condition" {
		t.Fatalf("focus on %q, want Condition", got)
	}
	if want := "This context needs a condition: pick one, or empty the context"; !strings.Contains(flat(m), want) {
		t.Fatalf("the view lacks %q:\n%s", want, ansi.Strip(m.viewString()))
	}
}

// conditionGraph is a model with a condition, so the form has its two fields.
func conditionGraph(t *testing.T) fga.Graph {
	t.Helper()
	return *dslGraph(t, `type organization
type repo
  relations
    define owner: [organization]
    define reader: [user, user with recent]
condition recent(current_time: timestamp) {
  current_time < timestamp("2030-01-01T00:00:00Z")
}`)
}

// netErr is what a request to a server that is away comes back with: op "dial"
// never left, anything later may have arrived.
func netErr(op string) error {
	return &url.Error{Op: "Post", URL: "http://localhost:8080/x", Err: &net.OpError{Op: op, Err: errors.New("connection broke")}}
}

const maybeArrived = "The write may or may not have arrived"

func TestFormsStayOpenWhenTheConnectionFails(t *testing.T) {
	configtest.Isolate(t)
	for _, op := range []string{"dial", "read"} {
		t.Run(op, func(t *testing.T) {
			sent := op != "dial"
			check := func(m Model, kind formKind, vals ...string) {
				t.Helper()
				if m.formKind != kind {
					t.Fatalf("kind = %v, want %v\n%s", m.formKind, kind, ansi.Strip(m.viewString()))
				}
				for i, v := range vals {
					if got := m.form.Values()[i]; got != v {
						t.Fatalf("value %d = %q, want %q", i, got, v)
					}
				}
				got := flat(m)
				if !strings.Contains(got, "Can't reach") || strings.Contains(got, maybeArrived) != sent {
					t.Fatalf("sent=%v: wrong error:\n%s", sent, ansi.Strip(m.viewString()))
				}
			}

			m := submitTupleForm(t)
			nm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), err: netErr(op)})
			check(nm.(Model), formWriteTuple, "user:anne", "owner", "document:budget")

			m = newTestModel().(Model)
			m.section, m.assertionsWriting = secAssertions, true
			m.assertDraft = []string{"user:anne", "viewer", "document:budget", "true", "false", "", ""}
			nm, _ = m.Update(assertionsWrittenMsg{origin: m.mutationOrigin(m.storeID, m.assertModelID, m.assertionWriteGen), err: netErr(op)})
			check(nm.(Model), formWriteAssertion, "user:anne", "viewer", "document:budget")

			m = newTestModel().(Model)
			m.section = secStores
			tm, _ := m.enterForm(formCreateStore)
			m = tm.(Model)
			m.form.SetValues([]string{"new-store"})
			m, _ = submit(m)
			nm, _ = m.Update(storeCreatedMsg{origin: m.mutationOrigin("", "", m.storeCreateGen), err: netErr(op)})
			check(nm.(Model), formCreateStore, "new-store")
		})
	}
}

func TestStoreFormStaysOpenOnARefusal(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.section = secStores
	nm, _ := m.enterForm(formCreateStore)
	m = nm.(Model)
	m.form.SetValues([]string{"new-store"})
	m, _ = submit(m)
	nm, _ = m.Update(storeCreatedMsg{origin: m.mutationOrigin("", "", m.storeCreateGen), err: apiErr()})
	m = nm.(Model)
	if m.formKind != formCreateStore || m.form.Values()[0] != "new-store" || !strings.Contains(flat(m), "type 'document' not found") {
		t.Fatalf("kind=%v\n%s", m.formKind, ansi.Strip(m.viewString()))
	}
}
