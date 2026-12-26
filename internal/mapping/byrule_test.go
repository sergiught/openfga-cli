package mapping

import (
	"context"
	"testing"

	"github.com/openfga/mapper/language"
)

func TestByRuleSplitsFilterOperationsAmongTheirRules(t *testing.T) {
	event := map[string]any{"id": "anne"}
	rule := func(name, object string) Rule {
		return Rule{
			Name: name, When: "true",
			Filters: []TupleFilter{{User: "user:{{ input.id }}", Object: object + ":"}},
			Tuples:  []Tuple{{User: "user:{{ input.id }}", Relation: "member", Object: object + ":1"}},
		}
	}
	d := &Document{Rules: []Rule{rule("a", "team"), rule("b", "organization")}}
	p := Evaluate(context.Background(), d, event)
	if !p.OK() || len(p.Filters) != 2 {
		t.Fatalf("preview: %+v", p)
	}
	groups, rest := ByRule(context.Background(), d, event, p)
	if len(groups) != 2 || len(rest) != 0 {
		t.Fatalf("groups %+v, rest %+v", groups, rest)
	}
	n := 0
	for i, g := range groups {
		if g.Rule != i || len(g.Filters) != 1 || g.Filters[0].Filters[0] != p.Filters[i].Filters[0] {
			t.Errorf("group %d: %+v", i, g)
		}
		n += len(g.Tuples)
		for _, op := range g.Filters {
			n += len(op.Tuples)
		}
	}
	if n != p.TupleCount() {
		t.Errorf("groups hold %d tuples, the preview counts %d", n, p.TupleCount())
	}
}

// The count the preview shows is what mapper charges against an event's budget,
// which is more than is written where two filters list one tuple.
func TestAFilterTupleOfTwoRulesCountsTwiceAndIsWrittenOnce(t *testing.T) {
	rule := func(name string) Rule {
		return Rule{
			Name: name, When: "true",
			Filters: []TupleFilter{{User: "user:{{ input.id }}", Object: "team:"}},
			Tuples:  []Tuple{{User: "user:{{ input.id }}", Relation: "member", Object: "team:1"}},
		}
	}
	d := &Document{Rules: []Rule{rule("a"), rule("b")}}
	event := map[string]any{"id": "anne"}
	_, m, _, err := Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanEvents(context.Background(), m, []map[string]any{event}, 1, emptyStore{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := Evaluate(context.Background(), d, event).TupleCount(); n != 2 || plan.Writes != 1 || plan.Deletes != 0 {
		t.Errorf("count %d, writes %d, deletes %d", n, plan.Writes, plan.Deletes)
	}
}

type emptyStore struct{}

func (emptyStore) ReadTuples(context.Context, language.TupleFilter) ([]language.Tuple, error) {
	return nil, nil
}
