package mapping_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

func problemsMatching(ps []mapping.Problem, substr string) []mapping.Problem {
	var out []mapping.Problem
	for _, p := range ps {
		if strings.Contains(p.Message, substr) {
			out = append(out, p)
		}
	}
	return out
}

func TestLintEmptyDocumentBlocks(t *testing.T) {
	ps := mapping.Lint(&mapping.Document{}, nil)
	if len(mapping.Blocking(ps)) == 0 {
		t.Fatalf("expected a blocking problem, got %+v", ps)
	}
	if len(problemsMatching(ps, "at least one rule")) == 0 {
		t.Fatalf("problems = %+v", ps)
	}
}

func TestLintRuleWithoutTuplesBlocks(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{{Name: "r", When: "true"}}}
	ps := mapping.Lint(d, nil)
	got := problemsMatching(ps, "no tuples")
	if len(got) != 1 || got[0].Warning {
		t.Fatalf("problems = %+v", ps)
	}
	if got[0].Rule != 0 || got[0].Section != "tuple" {
		t.Fatalf("problem = %+v", got[0])
	}
}

func TestLintIteratorTuplesSatisfyTheTupleRequirement(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name: "r",
		Iterator: &mapping.Iterator{
			Source: "input.data.object.identities", As: "identity",
			Tuples: []mapping.Tuple{{User: "user:1", Relation: "r", Object: "doc:1"}},
		},
	}}}
	if got := problemsMatching(mapping.Lint(d, nil), "no tuples"); len(got) != 0 {
		t.Fatalf("iterator tuples should count: %+v", got)
	}
}

func TestLintMissingNameAndDuplicateNamesBlock(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{
		{Name: "", Tuples: []mapping.Tuple{{User: "user:1", Relation: "r", Object: "doc:1"}}},
		{Name: "dup", Tuples: []mapping.Tuple{{User: "user:1", Relation: "r", Object: "doc:1"}}},
		{Name: "dup", Tuples: []mapping.Tuple{{User: "user:1", Relation: "r", Object: "doc:1"}}},
	}}
	ps := mapping.Lint(d, nil)
	if len(problemsMatching(ps, "needs a name")) != 1 {
		t.Fatalf("expected one unnamed-rule problem: %+v", ps)
	}
	dups := problemsMatching(ps, "duplicate")
	if len(dups) != 1 || dups[0].Rule != 2 || dups[0].Warning {
		t.Fatalf("expected one blocking duplicate on rule 2: %+v", ps)
	}
}

func TestLintIncompleteTupleBlocks(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name:   "r",
		Tuples: []mapping.Tuple{{User: "user:1", Object: "doc:1"}},
	}}}
	got := problemsMatching(mapping.Lint(d, nil), "relation")
	if len(got) == 0 || got[0].Warning {
		t.Fatalf("expected a blocking missing-relation problem: %+v", got)
	}
}

func TestLintRuleActionWithTupleActionBlocks(t *testing.T) {
	// The language forbids setting both; mapper would reject it, but catching it
	// here lets the section editor mark itself red before a compile runs.
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name:   "r",
		Action: "write",
		Tuples: []mapping.Tuple{{User: "user:1", Relation: "r", Object: "doc:1", Action: "delete"}},
	}}}
	got := problemsMatching(mapping.Lint(d, nil), "rule-level action")
	if len(got) == 0 || got[0].Warning {
		t.Fatalf("expected a blocking action conflict: %+v", mapping.Lint(d, nil))
	}
}

func TestLintUnknownTypeAndRelationWarn(t *testing.T) {
	ix := mapping.IndexModel(testModel())
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name: "r",
		Tuples: []mapping.Tuple{
			{User: "user:1", Relation: "member", Object: "widget:{{ input.id }}"},
			{User: "user:1", Relation: "owner", Object: "organization:{{ input.id }}"},
		},
	}}}
	ps := mapping.Lint(d, ix)

	typ := problemsMatching(ps, `type "widget"`)
	if len(typ) != 1 || !typ[0].Warning {
		t.Fatalf("expected one unknown-type warning: %+v", ps)
	}
	rel := problemsMatching(ps, `relation "owner"`)
	if len(rel) != 1 || !rel[0].Warning {
		t.Fatalf("expected one unknown-relation warning: %+v", ps)
	}
	if len(mapping.Blocking(ps)) != 0 {
		t.Fatalf("model mismatches must not block: %+v", mapping.Blocking(ps))
	}
}

func TestLintTemplatedTypeIsNotCheckedAgainstTheModel(t *testing.T) {
	// `{{ … }}:{{ … }}` cannot be resolved statically, so it must not be flagged.
	ix := mapping.IndexModel(testModel())
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name: "r",
		Tuples: []mapping.Tuple{{
			User: "user:1", Relation: "{{ lower(input.role) }}", Object: "{{ input.kind }}:{{ input.id }}",
		}},
	}}}
	if ps := mapping.Lint(d, ix); len(ps) != 0 {
		t.Fatalf("templated identifiers should not be linted: %+v", ps)
	}
}

func TestLintWithoutAModelSkipsModelChecks(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name:   "r",
		Tuples: []mapping.Tuple{{User: "user:1", Relation: "nope", Object: "widget:1"}},
	}}}
	if ps := mapping.Lint(d, nil); len(ps) != 0 {
		t.Fatalf("no model means no model checks: %+v", ps)
	}
}

func TestLintUnknownConditionAndParams(t *testing.T) {
	ix := mapping.IndexModel(testModel())
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name: "r",
		Tuples: []mapping.Tuple{{
			User: "user:1", Relation: "member", Object: "organization:1",
			Condition: "no_such_condition",
		}, {
			User: "user:1", Relation: "member", Object: "organization:1",
			Condition: "in_business_hours",
			Context: []mapping.ContextEntry{
				{Key: "timezone", Template: "UTC"},
				{Key: "bogus", Template: "x"},
			},
		}},
	}}}
	ps := mapping.Lint(d, ix)
	if got := problemsMatching(ps, `condition "no_such_condition"`); len(got) != 1 || !got[0].Warning {
		t.Fatalf("expected an unknown-condition warning: %+v", ps)
	}
	// end_time and grace_min are unset, which is fine: a Check request can
	// supply the rest of the context.
	if got := problemsMatching(ps, "end_time"); len(got) != 0 {
		t.Fatalf("a partial context must not warn: %+v", got)
	}
	// "bogus" is not a declared parameter of in_business_hours.
	if got := problemsMatching(ps, `has no parameter "bogus"`); len(got) != 1 || !got[0].Warning {
		t.Fatalf("expected an unknown-context-key warning: %+v", ps)
	}
}

func TestLintUserTypeNotDirectlyRelatedWarns(t *testing.T) {
	ix := mapping.IndexModel(testModel())
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name: "r",
		Tuples: []mapping.Tuple{
			{User: "user:1", Relation: "member", Object: "organization:1"},
			{User: "group:eng", Relation: "member", Object: "organization:1"},
			{User: "{{ input.kind }}:1", Relation: "member", Object: "organization:1"},
			// A templated relation half is only known at evaluation time, same as
			// a templated type half — it must not be flagged either.
			{User: "group:eng#{{ input.rel }}", Relation: "member", Object: "organization:1"},
		},
	}}}
	ps := mapping.Lint(d, ix)

	if len(ps) != 1 {
		t.Fatalf("expected exactly one problem: %+v", ps)
	}
	if !strings.Contains(ps[0].Message, `does not accept user type "group"`) || !ps[0].Warning {
		t.Fatalf("expected the unrelated-user-type warning for the plain group reference: %+v", ps[0])
	}
}

func TestLintHashInsideAnInterpolationIsNotAUserset(t *testing.T) {
	ix := mapping.IndexModel(testModel())
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name: "r",
		Tuples: []mapping.Tuple{
			// The "#" is inside a string in the expression, so the user is a
			// plain "user", which the relation accepts.
			{User: `user:{{ fga_escape("user#admin") }}`, Relation: "member", Object: "organization:1"},
			// Only the "#" after the interpolation separates the userset.
			{User: `group:{{ fga_escape("a#b") }}#member`, Relation: "member", Object: "organization:1"},
		},
	}}}

	if ps := mapping.Lint(d, ix); len(ps) != 0 {
		t.Fatalf("expected no problems: %+v", ps)
	}
}

func TestLintIteratorNeedsSourceAndAlias(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name:     "r",
		Iterator: &mapping.Iterator{Tuples: []mapping.Tuple{{User: "u:1", Relation: "r", Object: "d:1"}}},
	}}}
	ps := mapping.Lint(d, nil)
	if len(problemsMatching(ps, "iterator needs a source")) != 1 {
		t.Fatalf("problems = %+v", ps)
	}
	if len(problemsMatching(ps, "iterator needs an alias")) != 1 {
		t.Fatalf("problems = %+v", ps)
	}
}

func TestLintVariableNeedsNameAndExpression(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name:      "r",
		Variables: []mapping.Variable{{Name: "", Expr: "1"}, {Name: "ok", Expr: ""}},
		Tuples:    []mapping.Tuple{{User: "u:1", Relation: "r", Object: "d:1"}},
	}}}
	ps := mapping.Lint(d, nil)
	if len(mapping.Blocking(ps)) != 2 {
		t.Fatalf("expected two blocking variable problems: %+v", ps)
	}
}

func TestLintFilterNeedsAnObject(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name:    "r",
		Filters: []mapping.TupleFilter{{User: "user:1"}},
		Tuples:  []mapping.Tuple{{User: "u:1", Relation: "r", Object: "d:1"}},
	}}}
	if got := problemsMatching(mapping.Lint(d, nil), "filter needs an object"); len(got) != 1 {
		t.Fatalf("problems = %+v", mapping.Lint(d, nil))
	}
}

func TestLintCleanDocumentHasNoProblems(t *testing.T) {
	ix := mapping.IndexModel(testModel())
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name: "member-added",
		When: `input.type == "organization.member.added"`,
		Tuples: []mapping.Tuple{{
			User:     "user:{{ fga_escape(input.data.object.user.user_id) }}",
			Relation: "member",
			Object:   "organization:{{ input.data.object.organization.id }}",
		}},
	}}}
	if ps := mapping.Lint(d, ix); len(ps) != 0 {
		t.Fatalf("expected a clean document: %+v", ps)
	}
}

// A rule that only deletes tuples has no tuples of its own. mapper compiles
// such a rule, so the workspace must let it be saved: this is the entire shape of
// the four Auth0 deletion recipes.
func TestAFilterOnlyRuleIsNotMissingTuples(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name:    "organization.deleted",
		When:    `input.type == "organization.deleted"`,
		Filters: []mapping.TupleFilter{{Object: "organization:{{ input.data.object.id }}", Action: "delete"}},
	}}}

	for _, p := range mapping.Blocking(mapping.Lint(d, nil)) {
		t.Errorf("blocking problem on a valid filter-only rule: [%s/%s] %s", p.Section, p.Field, p.Message)
	}
}

// A rule with neither tuples nor filters still does nothing, and still says so.
func TestARuleWithNeitherTuplesNorFiltersIsFlagged(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{{Name: "r", When: "true"}}}

	var found bool
	for _, p := range mapping.Lint(d, nil) {
		if p.Section == "tuple" && strings.Contains(p.Message, "no tuples") {
			found = true
		}
	}
	if !found {
		t.Fatal("an empty rule should still be flagged")
	}
}

// A filter with no action is a patch, and a patch reconciles the tuples the
// rule produced against the ones it matches. A rule that produces none has an
// empty desired state, which mapper refuses rather than reading as "delete
// everything" — and that fails the whole event. Nothing reveals that
// until the first event arrives, so the save has to.
func TestLintPatchFilterWithoutTuplesBlocks(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name: "r", When: "true",
		Filters: []mapping.TupleFilter{{Object: "connection:"}},
	}}}
	got := problemsMatching(mapping.Lint(d, nil), "reconcile against")
	if len(got) != 1 || got[0].Warning {
		t.Fatalf("problems = %+v", mapping.Lint(d, nil))
	}
	if got[0].Section != "filters" || got[0].Field != "action" {
		t.Fatalf("problem = %+v", got[0])
	}
}

func TestLintDeleteFilterWithoutTuplesIsFine(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name: "r", When: "true",
		Filters: []mapping.TupleFilter{{Object: "connection:", Action: "delete"}},
	}}}
	if got := problemsMatching(mapping.Lint(d, nil), "reconcile against"); len(got) != 0 {
		t.Fatalf("a delete filter needs no tuples: %+v", got)
	}
}

// The iterator's tuples are the desired state too — they are appended to the
// rule's own before mapper diffs them against the filter.
func TestLintAnIteratorSatisfiesAPatchFilter(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name: "r", When: "true",
		Filters: []mapping.TupleFilter{{Object: "connection:"}},
		Iterator: &mapping.Iterator{
			Source: "input.data.object.identities", As: "identity",
			Tuples: []mapping.Tuple{{User: "user:1", Relation: "identity", Object: "connection:c"}},
		},
	}}}
	if got := problemsMatching(mapping.Lint(d, nil), "reconcile against"); len(got) != 0 {
		t.Fatalf("iterator tuples are a desired state: %+v", got)
	}
}

func TestLintChecksTupleFiltersAgainstTheModel(t *testing.T) {
	ix := mapping.IndexModel(testModel())
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name: "r",
		Filters: []mapping.TupleFilter{
			{User: "user:{{ input.u }}", Relation: "memebr", Object: "organization:", Action: "delete"},
			{User: "user:{{ input.u }}", Relation: "member", Object: "orgnization:", Action: "delete"},
			{User: "widget:{{ input.u }}", Relation: "member", Object: "organization:", Action: "delete"},
			{User: "gadget:{{ input.u }}", Object: "organization:", Action: "delete"},
			// Templated parts are only known at evaluation time.
			{User: "{{ input.kind }}:1", Relation: "{{ input.rel }}", Object: "{{ input.type }}:1", Action: "delete"},
			{User: "group:eng#member", Relation: "member", Object: "organization:{{ input.org }}", Action: "delete"},
		},
	}}}
	ps := mapping.Lint(d, ix)
	want := []string{
		`type "organization" has no relation "memebr"`,
		`the model has no type "orgnization"`,
		`relation "member" on type "organization" does not accept user type "widget"`,
		`the model has no type "gadget"`,
	}
	if len(ps) != len(want) {
		t.Fatalf("problems = %+v", ps)
	}
	for i, p := range ps {
		if p.Message != want[i] || !p.Warning || p.Section != "filters" || p.Rule != 0 {
			t.Errorf("problem %d = %+v, want %q", i, p, want[i])
		}
	}
}

// Each structural rule mapper enforces at compile time has a Lint check, so the
// workspace reports it on the row where it is fixed instead of only as a raw
// diagnostic in the preview. Every case is checked against mapper too: a check
// that drifts from what mapper rejects fails here.
func TestLintCatchesWhatMapperRejects(t *testing.T) {
	tup := func(action string) mapping.Tuple {
		return mapping.Tuple{User: "user:{{ input.id }}", Relation: "member", Object: "group:g", Action: action}
	}
	tests := []struct {
		name           string
		rule           mapping.Rule
		section, field string
	}{
		{"a filter fixing all three fields", mapping.Rule{
			Filters: []mapping.TupleFilter{{User: "user:alice", Relation: "viewer", Object: "document:roadmap", Action: "delete"}},
		}, "filters", ""},
		{"delete filters beside tuples", mapping.Rule{
			Filters: []mapping.TupleFilter{{Object: "group:", User: "user:{{ input.id }}", Action: "delete"}},
			Tuples:  []mapping.Tuple{tup("")},
		}, "filters", "action"},
		{"a patch filter with a tuple that deletes", mapping.Rule{
			Filters: []mapping.TupleFilter{{Object: "group:g", Relation: "member"}},
			Tuples:  []mapping.Tuple{tup(""), tup("delete")},
		}, "tuple", "action"},
		{"an explicit patch filter with a tuple that deletes", mapping.Rule{
			Filters: []mapping.TupleFilter{{Object: "group:g", Relation: "member", Action: "patch"}},
			Tuples:  []mapping.Tuple{tup("delete")},
		}, "tuple", "action"},
		{"a patch filter on a rule that deletes", mapping.Rule{
			Action:  "delete",
			Filters: []mapping.TupleFilter{{Object: "group:g", Relation: "member"}},
			Tuples:  []mapping.Tuple{tup("")},
		}, "action", ""},
		{"an iterator alias of input", mapping.Rule{
			Iterator: &mapping.Iterator{Source: "input.ids", As: "input", Tuples: []mapping.Tuple{tup("")}},
		}, "iterator", "as"},
		{"an iterator alias of variables", mapping.Rule{
			Iterator: &mapping.Iterator{Source: "input.ids", As: "variables", Tuples: []mapping.Tuple{tup("")}},
		}, "iterator", "as"},
		{"a trigger reading a variable", mapping.Rule{
			When:      `variables.uid != ""`,
			Variables: []mapping.Variable{{Name: "uid", Expr: "input.id"}},
			Tuples:    []mapping.Tuple{tup("")},
		}, "trigger", "when"},
		{"a trigger indexing the variables", mapping.Rule{
			When:      `variables["uid"] != ""`,
			Variables: []mapping.Variable{{Name: "uid", Expr: "input.id"}},
			Tuples:    []mapping.Tuple{tup("")},
		}, "trigger", "when"},
		{"a variable name mapper cannot parse", mapping.Rule{
			Variables: []mapping.Variable{{Name: "örg", Expr: "input.id"}},
			Tuples:    []mapping.Tuple{tup("")},
		}, "variables", "name"},
		{"two variables with one name", mapping.Rule{
			Variables: []mapping.Variable{{Name: "uid", Expr: "input.id"}, {Name: "uid", Expr: "input.other"}},
			Tuples:    []mapping.Tuple{tup("")},
		}, "variables", "name"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.rule.Name = "r"
			d := &mapping.Document{Rules: []mapping.Rule{tc.rule}}
			if _, _, diags, err := mapping.Compile(d); err == nil && len(diags) == 0 {
				t.Fatalf("mapper accepts this, so Lint must not block it")
			}
			var found bool
			for _, p := range mapping.Blocking(mapping.Lint(d, nil)) {
				if p.Section == tc.section && p.Field == tc.field {
					found = true
				}
			}
			if !found {
				t.Fatalf("no blocking problem on %s/%s: %+v", tc.section, tc.field, mapping.Lint(d, nil))
			}
		})
	}
}

// The near misses of the checks above compile, so Lint must leave them alone.
func TestLintLeavesTheValidNeighboursAlone(t *testing.T) {
	tup := mapping.Tuple{User: "user:{{ input.id }}", Relation: "member", Object: "group:g"}
	tests := []struct {
		name string
		rule mapping.Rule
	}{
		{"all three fixed, but the object is a type", mapping.Rule{
			Filters: []mapping.TupleFilter{{User: "user:alice", Relation: "viewer", Object: "document:", Action: "delete"}},
		}},
		{"all three set, one templated", mapping.Rule{
			Filters: []mapping.TupleFilter{{User: "user:{{ input.id }}", Relation: "viewer", Object: "document:d", Action: "delete"}},
		}},
		{"a patch and a delete filter beside tuples", mapping.Rule{
			Filters: []mapping.TupleFilter{{Object: "group:g", Relation: "member"}, {Object: "group:h", Action: "delete"}},
			Tuples:  []mapping.Tuple{tup},
		}},
		{"a delete tuple without a patch filter", mapping.Rule{
			Tuples: []mapping.Tuple{{User: tup.User, Relation: tup.Relation, Object: tup.Object, Action: "delete"}},
		}},
		{"a trigger naming variables only inside a string", mapping.Rule{
			When:   `input.type == "variables.changed"`,
			Tuples: []mapping.Tuple{tup},
		}},
		{"a field called variables on the event", mapping.Rule{
			When:   `input.variables.x != ""`,
			Tuples: []mapping.Tuple{tup},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.rule.Name = "r"
			d := &mapping.Document{Rules: []mapping.Rule{tc.rule}}
			if _, _, diags, err := mapping.Compile(d); err != nil || len(diags) > 0 {
				t.Fatalf("mapper rejects this (%v %v), so the case is not a near miss", err, diags)
			}
			if got := mapping.Blocking(mapping.Lint(d, nil)); len(got) > 0 {
				t.Fatalf("Lint blocks a document mapper accepts: %+v", got)
			}
		})
	}
}

func TestMissingTypesSkipsTemplates(t *testing.T) {
	d := &mapping.Document{Rules: []mapping.Rule{
		{Tuples: []mapping.Tuple{
			{User: "user:1", Relation: "member", Object: "team:1"},
			{User: "{{ input.t }}:1", Relation: "member", Object: "{{ input.o }}:1"},
			{User: "group:eng#member", Relation: "member", Object: "folder:1"},
		}},
		{Iterator: &mapping.Iterator{Tuples: []mapping.Tuple{{User: "robot:*", Relation: "member", Object: "team:{{ it }}"}}}},
	}}
	ix := &mapping.ModelIndex{Types: map[string][]string{"user": nil, "team": nil}}
	got := mapping.MissingTypes(d, ix)
	if want := []string{"folder", "group", "robot"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("missing = %v, want %v", got, want)
	}
	if got := mapping.MissingTypes(d, nil); got != nil {
		t.Fatalf("no model: missing = %v, want none", got)
	}
}

func TestLintLiteralWithoutType(t *testing.T) {
	const (
		tuple = "tuple"
		iter  = "iterator tuple"
		filt  = "filter"
	)
	// lint is the blocking problems on field of a rule holding value there.
	lint := func(where, field, value string) []mapping.Problem {
		user, object := "user:1", "doc:1"
		if field == "user" {
			user = value
		} else {
			object = value
		}
		tup := mapping.Tuple{User: user, Relation: "member", Object: object}
		r := mapping.Rule{Name: "r"}
		switch where {
		case tuple:
			r.Tuples = []mapping.Tuple{tup}
		case iter:
			r.Iterator = &mapping.Iterator{Source: "input.ids", As: "id", Tuples: []mapping.Tuple{tup}}
		case filt:
			r.Filters = []mapping.TupleFilter{{User: user, Object: object, Action: "delete"}}
		}
		var out []mapping.Problem
		for _, p := range mapping.Blocking(mapping.Lint(&mapping.Document{Rules: []mapping.Rule{r}}, nil)) {
			if p.Field == field {
				out = append(out, p)
			}
		}
		return out
	}
	all := []string{tuple, iter, filt}
	tuples := []string{tuple, iter}
	for _, tc := range []struct {
		where        []string
		field, value string
		want         string // "" for no problem
	}{
		{tuples, "object", "nope", `object "nope" is not type:id`},
		{tuples, "object", "doc:", `object "doc:" is not type:id`},
		{tuples, "object", ":x", `object ":x" is not type:id`},
		{tuples, "object", "{{ t }}:", `object "{{ t }}:" is not type:id`},
		{tuples, "object", ":{{ x }}", `object ":{{ x }}" is not type:id`},
		{tuples, "object", "doc:a:b", `object "doc:a:b" is not type:id: it has a space or an extra ":" or "#"`},
		{tuples, "object", "doc:a:{{ x }}", `object "doc:a:{{ x }}" is not type:id: it has a space or an extra ":" or "#"`},
		{tuples, "object", "doc:{{ x }} b", `object "doc:{{ x }} b" is not type:id: it has a space or an extra ":" or "#"`},
		{tuples, "object", "{{ x }} b", `object "{{ x }} b" is not type:id: it has a space or an extra ":" or "#"`},
		{tuples, "object", "doc:a#b", `object "doc:a#b" is not type:id: it has a space or an extra ":" or "#"`},
		{[]string{filt}, "object", "doc:{{ x }} b", `the filter object "doc:{{ x }} b" has a space, which the server refuses`},
		{[]string{filt}, "user", "user:a b", `user "user:a b" has a space, which the server refuses`},
		// A read takes more than a write does.
		{[]string{filt}, "object", "doc:a:b", ""},
		{[]string{filt}, "user", "user:a:b", ""},
		{tuples, "user", "user:a:b", `user "user:a:b" is not type:id: it has a space or an extra ":" or "#"`},
		{tuples, "user", "user:{{ x }} ", `user "user:{{ x }} " is not type:id: it has a space or an extra ":" or "#"`},
		{tuples, "user", "group:{{ g }}#a#b", `user "group:{{ g }}#a#b" is not type:id: it has a space or an extra ":" or "#"`},
		{tuples, "user", "group:*#member", `user "group:*#member" is not type:id#relation: "*" can't have a relation`},
		{tuples, "user", "anne", `user "anne" is not type:id`},
		{tuples, "user", "user:", `user "user:" is not type:id`},
		{tuples, "user", "{{ t }}:", `user "{{ t }}:" is not type:id`},
		{tuples, "user", "group:eng#", `user "group:eng#" is not type:id#relation`},
		{tuples, "user", "group:#member", `user "group:#member" is not type:id#relation`},
		{[]string{filt}, "object", "nope", `the filter object "nope" needs a type: use "nope:" for every nope, or "nope:<id>"`},
		{[]string{filt}, "object", ":x", `the filter object ":x" needs a type before the colon, as in "team:" or "team:<id>"`},
		{[]string{filt}, "object", "doc:", ""},
		{[]string{filt}, "object", "{{ t }}:", ""},
		{[]string{filt}, "user", "anne", `user "anne" is not type:id`},
		{[]string{filt}, "user", ":x", `user ":x" is not type:id`},
		{[]string{filt}, "user", "group:eng#", `user "group:eng#" is not type:id#relation`},
		// A filter may name every user, or userset, of a type.
		{[]string{filt}, "user", "user:", ""},
		{[]string{filt}, "user", "group:#member", ""},
		{all, "object", "doc:1", ""},
		{all, "object", "{{ x }}", ""},
		{all, "object", "doc:{{ x }}", ""},
		{all, "object", "{{ t }}:1", ""},
		{all, "object", "doc-{{ x }}", ""},
		{all, "object", `{{ t + ":" }}`, ""},
		{all, "user", "user:*", ""},
		{all, "user", "group:eng#member", ""},
		{all, "user", "group:{{ g }}#member", ""},
		{all, "user", `user:{{ a + "#" }}`, ""},
		{all, "user", "{{ x }}", ""},
		{all, "user", "{{ t }}{{ x }}", ""},
		{all, "user", "{{ x }}#member", ""},
		{all, "user", `user:{{ a ? "b c" : "d" }}-{{ e }}`, ""},
	} {
		for _, where := range tc.where {
			got := lint(where, tc.field, tc.value)
			switch {
			case tc.want == "" && len(got) != 0:
				t.Errorf("%s %s %q: %+v, want none", where, tc.field, tc.value, got)
			case tc.want != "" && (len(got) != 1 || got[0].Message != tc.want || got[0].Item != 1):
				t.Errorf("%s %s %q: %+v, want one %q", where, tc.field, tc.value, got, tc.want)
			}
		}
	}
	// A field not yet filled in has its own finding, and only that one.
	for _, where := range all {
		if got := lint(where, "object", " "); len(got) != 1 || strings.Contains(got[0].Message, "type:id") {
			t.Errorf("%s with no object: %+v", where, got)
		}
	}
}

// A blank value is not a filled-in one: validate must report it, and Lint,
// which asks for a missing field itself, must say so only once.
func TestABlankUserOrObjectIsReportedOnce(t *testing.T) {
	const tupleRule = `version: "1"
rules:
  - name: r
    when: input.type == "added"
    tuples:
      - user: %q
        relation: member
        object: %q
`
	const filterRule = `version: "1"
rules:
  - name: r
    when: input.type == "removed"
    tuple_filters:
      - user: %q
        object: %q
        action: delete
`
	for name, tc := range map[string]struct{ src, field string }{
		"tuple user":    {fmt.Sprintf(tupleRule, "  ", "doc:1"), "user"},
		"tuple object":  {fmt.Sprintf(tupleRule, "user:1", "  "), "object"},
		"filter user":   {fmt.Sprintf(filterRule, "  ", "doc:1"), "user"},
		"filter object": {fmt.Sprintf(filterRule, "user:1", "  "), "object"},
	} {
		path := filepath.Join(t.TempDir(), "mapping.yaml")
		if err := os.WriteFile(path, []byte(tc.src), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := mapping.LoadDraft(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := mapping.Check(f, nil); len(got) != 1 {
			t.Errorf("%s: Check = %+v, want one finding", name, got)
		}
		var n int
		for _, p := range mapping.Lint(f.Doc, nil) {
			if p.Field == tc.field {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s: Lint = %+v, want one on %s", name, mapping.Lint(f.Doc, nil), tc.field)
		}
	}
}

func TestLintReportsAUsersetWithNoRelationOnce(t *testing.T) {
	ix := mapping.IndexModel(testModel())
	d := &mapping.Document{Rules: []mapping.Rule{{
		Name:    "r",
		Tuples:  []mapping.Tuple{{User: "group:eng#", Relation: "member", Object: "organization:1"}},
		Filters: []mapping.TupleFilter{{User: "group:eng#", Relation: "member", Object: "organization:"}},
	}}}
	ps := mapping.Lint(d, ix)
	want := `user "group:eng#" is not type:id#relation`
	if len(ps) != 2 || ps[0].Message != want || ps[1].Message != want || ps[0].Section == ps[1].Section {
		t.Fatalf("problems = %+v", ps)
	}
}
