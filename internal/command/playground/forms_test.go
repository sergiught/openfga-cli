package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/field"
)

// placeholdersOf is what the form shows with each of its fields focused in turn.
func placeholdersOf(f *field.Form) string {
	var b strings.Builder
	for i := range f.Values() {
		f.FocusIndex(i)
		b.WriteString(ansi.Strip(f.View()) + "\n")
	}
	return b.String()
}

func TestModelExamplesFallBackWithoutAModel(t *testing.T) {
	u, r, o := modelExamples(fga.Graph{})
	if u != "user:anne" || r != "viewer" || o != "document:roadmap" {
		t.Errorf("fallback = %q %q %q", u, r, o)
	}
}

func TestPlaceholdersFollowModel(t *testing.T) {
	g := githubSampleGraph(t)
	u, r, o := modelExamples(g)
	if !strings.HasSuffix(u, ":anne") || r == "" || !strings.HasSuffix(o, ":roadmap") {
		t.Fatalf("examples = %q %q %q", u, r, o)
	}
	if strings.HasPrefix(o, "document:") {
		t.Fatalf("object example %q is not from the github model", o)
	}
	for name, f := range map[string]*field.Form{
		"add tuple": buildWriteTupleForm(80, g),
		"check":     buildQueryForm("check", 80, false, g),
		"assertion": buildWriteAssertionForm(80, g),
	} {
		v := placeholdersOf(f)
		if !strings.Contains(v, "e.g. "+u) || !strings.Contains(v, o) {
			t.Errorf("%s form does not show the model's examples (%s, %s):\n%s", name, u, o, v)
		}
		if strings.Contains(v, "document:roadmap") {
			t.Errorf("%s form still shows document:roadmap:\n%s", name, v)
		}
	}
}

func TestConditionFieldsHiddenWithoutConditions(t *testing.T) {
	plain := sampleGraph()
	if n := len(buildWriteTupleForm(80, plain).Values()); n != 3 {
		t.Fatalf("no-condition model: %d fields, want 3", n)
	}
	withCond := fga.ParseModel(&openfga.AuthorizationModel{
		SchemaVersion:   "1.1",
		TypeDefinitions: []openfga.TypeDefinition{{Type: "user"}},
		Conditions:      map[string]openfga.Condition{"c": {Name: "c", Expression: "true"}},
	})
	if n := len(buildWriteTupleForm(80, withCond).Values()); n != 5 {
		t.Fatalf("model with conditions: %d fields, want 5", n)
	}
}

func TestThreeFieldTupleFormStillWrites(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.section = secTuples
	nm, _ := m.enterForm(formWriteTuple)
	m = nm.(Model)
	if n := len(m.form.Values()); n != 3 {
		t.Fatalf("fields = %d, want 3", n)
	}
	m.form.SetValues([]string{"user:anne", "owner", "document:roadmap"})
	nm, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	got := nm.(Model)
	if !got.tupleMutating {
		t.Fatalf("submit did not start a write (formErr=%q)", got.formErr)
	}
}

func TestDialogDropsItsOwnKeyHint(t *testing.T) {
	m := newTestModel().(Model)
	nm, _ := m.enterForm(formWriteTuple)
	if v := stripANSIView(nm.(Model).viewString()); strings.Contains(v, "ctrl+s submit") {
		t.Errorf("dialog still carries its own key hint:\n%s", v)
	}
}

func TestFiveValueDraftReopensInThreeFieldForm(t *testing.T) {
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.section = secTuples
	m.tupleDraft = []string{"user:anne", "owner", "document:budget", "cond", "{}"}
	m.tupleDraftSection = secTuples
	m.tupleMutating = true
	nm, _ := m.Update(tupleWrittenMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.tupleMutationGen), err: apiErr()})
	got := nm.(Model)
	if got.formKind != formWriteTuple {
		t.Fatalf("formKind = %v, want formWriteTuple", got.formKind)
	}
	vals := got.form.Values()
	if len(vals) != 3 || vals[0] != "user:anne" || vals[1] != "owner" || vals[2] != "document:budget" {
		t.Fatalf("reopened values = %q", vals)
	}
}
