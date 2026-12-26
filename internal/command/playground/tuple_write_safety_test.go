package playground

import (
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
