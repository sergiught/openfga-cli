package mapping

import (
	"context"
	"testing"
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
