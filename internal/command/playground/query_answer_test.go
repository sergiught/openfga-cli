package playground

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

func TestAnswerChip(t *testing.T) {
	yes, no := icons.I().Check, icons.I().Cross
	users := func(u ...string) queryResultMsg { return queryResultMsg{mode: "list-users", lines: u} }
	cases := []struct {
		msg  queryResultMsg
		want string
	}{
		{queryResultMsg{mode: "list-objects"}, no + " NO OBJECTS"},
		{queryResultMsg{mode: "list-objects", lines: []string{"doc:1"}}, yes + " 1 OBJECT"},
		{queryResultMsg{mode: "list-objects", lines: []string{"doc:1", "doc:2", "doc:3"}}, yes + " 3 OBJECTS"},
		{users(), no + " NO USERS"},
		{users("user:anne"), yes + " 1 USER"},
		{users("user:anne", "user:*"), yes + " PUBLIC ACCESS"},
		{queryResultMsg{mode: "list-relations"}, no + " NO RELATIONS"},
		{queryResultMsg{mode: "list-relations", lines: []string{"a", "b"}}, yes + " 2 RELATIONS"},
		{queryResultMsg{mode: "check", badge: true, ok: true}, yes + " ALLOWED"},
		{queryResultMsg{mode: "check", badge: true}, no + " DENIED"},
	}
	for _, c := range cases {
		if got := strings.TrimSpace(ansi.Strip(answerChip(c.msg))); got != c.want {
			t.Errorf("answerChip(%s, %q) = %q, want %q", c.msg.mode, c.msg.lines, got, c.want)
		}
	}
}

func TestEmptyAnswer(t *testing.T) {
	cases := []struct {
		mode string
		vals [3]string
		want string
	}{
		{"list-objects", [3]string{"user:anne", "admin", "repo"}, "user:anne doesn't have admin on any repo."},
		{"list-users", [3]string{"team", "admin", "repo:openfga/openfga"}, "No team has admin on repo:openfga/openfga."},
		{
			"list-relations",
			[3]string{"user:nobody", "repo:openfga/openfga", ""},
			"user:nobody has no relation on repo:openfga/openfga.",
		},
	}
	for _, c := range cases {
		msg := queryResultMsg{mode: c.mode, vals: c.vals}
		if got := ansi.Strip(emptyAnswer(msg)); got != c.want {
			t.Errorf("emptyAnswer(%s) = %q, want %q", c.mode, got, c.want)
		}
		msg.lines = []string{"x"}
		if got := emptyAnswer(msg); got != "" {
			t.Errorf("emptyAnswer(%s) with something found = %q, want none", c.mode, got)
		}
	}
}

func TestRenderResultOfAList(t *testing.T) {
	m := newTestModel().(Model)
	m.result = queryResultMsg{
		mode: "list-objects",
		vals: [3]string{"user:anne", "admin", "repo"}, ms: 4,
	}
	got := ansi.Strip(shownAnswer(m))
	first, _, _ := strings.Cut(got, "\n")
	if !strings.Contains(first, "NO OBJECTS") || !strings.HasSuffix(first, "4ms") {
		t.Errorf("first row should hold the chip and the time, got %q", first)
	}
	for _, want := range []string{"user:anne doesn't have admin on any repo."} {
		if !strings.Contains(got, want) {
			t.Errorf("result lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "(none)") {
		t.Errorf("result still says (none):\n%s", got)
	}

	m.result = queryResultMsg{mode: "list-users", lines: []string{"user:*", "user:anne"}}
	got = ansi.Strip(shownAnswer(m))
	if !strings.Contains(got, "user:*  any user, unless the model excludes them") {
		t.Errorf("the public row should be explained:\n%s", got)
	}
	if strings.Contains(got, "user:anne  any") {
		t.Errorf("only the public row is explained:\n%s", got)
	}
}

// dslGraph parses a model written in the DSL.
func dslGraph(t *testing.T, dsl string) *fga.Graph {
	t.Helper()
	js, err := transformer.TransformDSLToJSON("model\n  schema 1.1\ntype user\n" + dsl)
	if err != nil {
		t.Fatal(err)
	}
	var am openfga.AuthorizationModel
	if err := json.Unmarshal([]byte(js), &am); err != nil {
		t.Fatal(err)
	}
	am.ID = "m1"
	g := fga.ParseModel(&am)
	return &g
}

// shownAnswer is the stored answer as laid out for the pane.
func shownAnswer(m Model) string {
	w, h := m.sh.MainSize()
	if m.result.badge {
		return checkCard(m.result, w, h-3)
	}
	return listAnswer(m.worded(m.result), w, 0, false)
}
