package mapping

import (
	"reflect"
	"testing"
)

func TestRelationUses(t *testing.T) {
	ix := indexFromDSL(t, `model
  schema 1.1
type user
type team
  relations
    define member: [user]
type org
  relations
    define admin: [user]
    define member: [user]
    define can_read: member or admin
`)
	tuple := func(object, relation, action string) Tuple {
		return Tuple{User: "user:1", Relation: relation, Object: object, Action: action}
	}
	// uses is the model's assignable relations with written ones ticked.
	uses := func(written ...string) []RelationUse {
		out := []RelationUse{{"org", "admin", false}, {"org", "member", false}, {"team", "member", false}}
		for i, u := range out {
			for _, w := range written {
				out[i].Written = out[i].Written || w == u.Type+"#"+u.Relation
			}
		}
		return out
	}
	for name, tc := range map[string]struct {
		rule    Rule
		want    []RelationUse
		unknown int
	}{
		"static":             {Rule{Tuples: []Tuple{tuple("org:1", "member", "")}}, uses("org#member"), 0},
		"templated id":       {Rule{Tuples: []Tuple{tuple("org:{{ a }}", "admin", "write")}}, uses("org#admin"), 0},
		"templated relation": {Rule{Tuples: []Tuple{tuple("org:1", "{{ r }}", "")}}, uses(), 1},
		"templated type":     {Rule{Tuples: []Tuple{tuple("{{ t }}:1", "member", "")}}, uses(), 1},
		"iterator": {Rule{Iterator: &Iterator{Tuples: []Tuple{tuple("team:1", "member", "")}}},
			uses("team#member"), 0},
		"delete by tuple": {Rule{Tuples: []Tuple{tuple("org:1", "member", "delete"), tuple("org:1", "{{ r }}", "delete")}},
			uses(), 0},
		"delete by rule": {Rule{Action: "delete", Tuples: []Tuple{tuple("org:1", "member", ""), tuple("{{ t }}:1", "member", "")}},
			uses(), 0},
		"filters are not tuples": {Rule{Filters: []TupleFilter{{User: "user:1", Relation: "member", Object: "org:1"}}},
			uses(), 0},
		"computed relation": {Rule{Tuples: []Tuple{tuple("org:1", "can_read", "")}}, uses(), 0},
	} {
		t.Run(name, func(t *testing.T) {
			got, unknown := RelationUses(&Document{Rules: []Rule{tc.rule}}, ix)
			if !reflect.DeepEqual(got, tc.want) || unknown != tc.unknown {
				t.Fatalf("got %v, %d; want %v, %d", got, unknown, tc.want, tc.unknown)
			}
		})
	}
	if got, unknown := RelationUses(&Document{Rules: []Rule{{Tuples: []Tuple{tuple("{{ t }}:1", "x", "")}}}}, nil); got != nil || unknown != 0 {
		t.Fatalf("nil index: %v, %d", got, unknown)
	}
}

// The server refuses these tuples, so they write no relation, and there is
// nothing about them that is chosen when they run.
func TestCoverageDoesNotCallABrokenLiteralDynamic(t *testing.T) {
	ix := indexFromDSL(t, "model\n  schema 1.1\ntype user\ntype team\n  relations\n    define member: [user]\n")
	for _, tup := range []Tuple{
		{User: "user:1", Relation: "member", Object: "nope"},
		{User: "user:1", Relation: "{{ r }}", Object: "nope"},
		{User: "user:1", Relation: "member", Object: "team:"},
		{User: "anne", Relation: "member", Object: "team:1"},
		// Not filled in yet.
		{User: "user:1", Relation: "member"},
		{Relation: "member", Object: "team:1"},
	} {
		uses, unknown := RelationUses(&Document{Rules: []Rule{{Tuples: []Tuple{tup}}}}, ix)
		if unknown != 0 || len(uses) != 1 || uses[0].Written {
			t.Errorf("%+v: uses %+v, %d dynamic", tup, uses, unknown)
		}
	}
}
