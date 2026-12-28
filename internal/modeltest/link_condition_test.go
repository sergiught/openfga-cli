package modeltest

import (
	"testing"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"google.golang.org/protobuf/types/known/structpb"
)

// A group linked by a tuple whose condition fails gives its members nothing, so
// that arm is not tested by them.
func TestALinkWhoseConditionFailsCoversNothing(t *testing.T) {
	const head = `model
  schema 1.1

type user

type group
  relations
    define member: [user]

type folder
  relations
    define viewer: [user]

type document
  relations
`
	const tail = `
condition in_hours(hour: int) {
  hour > 8 && hour < 18
}
`
	member := tk("user:anne", "member", "group:eng")
	banned := func() *openfgav1.TupleKey { return inHours(tk("group:eng#member", "banned", "document:1")) }
	const plainBan = "    define banned: [group#member with in_hours]\n    define viewer: [user] but not banned\n"
	for name, tc := range map[string]struct {
		rules, rel, arm string
		tuples          []*openfgav1.TupleKey
	}{
		"ban, no viewer tuple": {plainBan, "document#banned", "direct:group#member", []*openfgav1.TupleKey{member, banned()}},
		"ban in the rule itself": {
			"    define viewer: [user, group#member with in_hours] but not editor\n    define editor: [user]\n",
			"document#viewer", "direct:group#member",
			[]*openfgav1.TupleKey{member, inHours(tk("group:eng#member", "viewer", "document:1"))},
		},
		"under an and": {
			"    define viewer: [group#member with in_hours] and editor\n    define editor: [user]\n",
			"document#viewer", "direct:group#member",
			[]*openfgav1.TupleKey{member, inHours(tk("group:eng#member", "viewer", "document:1")), tk("user:anne", "editor", "document:1")},
		},
		"parent": {
			"    define parent: [folder with in_hours]\n    define viewer: viewer from parent\n",
			"document#viewer", "ttu:parent/viewer",
			[]*openfgav1.TupleKey{tk("user:anne", "viewer", "folder:x"), inHours(tk("folder:x", "parent", "document:1"))},
		},
	} {
		t.Run(name, func(t *testing.T) {
			for hour, want := range map[int]bool{20: false, 10: true} {
				req := CheckReq{User: "user:anne", Relation: "viewer", Object: "document:1", Context: map[string]any{"hour": hour}}
				exp, _, _, _, _ := traceModel(t, head+tc.rules+tail, req, tc.tuples...)
				if got := exp.grantedArms[tc.rel][tc.arm]; got != want {
					t.Errorf("at %d: %s covered on %s = %v, want %v", hour, tc.arm, tc.rel, got, want)
				}
			}
		})
	}
}

// The user's own tuple is judged by its condition too, also where the user gets
// in another way.
func TestAnOwnTupleWhoseConditionFailsCoversNothing(t *testing.T) {
	const model = `model
  schema 1.1

type user

type document
  relations
    define editor: [user]
    define viewer: [user with in_hours, user:* with in_hours] or editor

condition in_hours(hour: int) {
  hour > 8 && hour < 18
}
`
	at := func(user string, hour float64) *openfgav1.TupleKey {
		k := inHours(tk(user, "viewer", "document:1"))
		k.Condition.Context = &structpb.Struct{Fields: map[string]*structpb.Value{"hour": structpb.NewNumberValue(hour)}}
		return k
	}
	editor := tk("user:anne", "editor", "document:1")
	for name, tc := range map[string]struct {
		hour                int
		tuples              []*openfgav1.TupleKey
		direct, wildcard    bool
		condTrue, condFalse bool
	}{
		"fails":                     {hour: 20, tuples: []*openfgav1.TupleKey{editor, inHours(tk("user:anne", "viewer", "document:1"))}, condFalse: true},
		"holds":                     {hour: 10, tuples: []*openfgav1.TupleKey{editor, inHours(tk("user:anne", "viewer", "document:1"))}, direct: true, condTrue: true},
		"fails by its own context":  {hour: 10, tuples: []*openfgav1.TupleKey{editor, at("user:anne", 20)}, condFalse: true},
		"holds by its own context":  {hour: 20, tuples: []*openfgav1.TupleKey{editor, at("user:anne", 10)}, direct: true, condTrue: true},
		"fails beside a public one": {hour: 10, tuples: []*openfgav1.TupleKey{at("user:anne", 20), at("user:*", 10)}, wildcard: true, condTrue: true},
	} {
		t.Run(name, func(t *testing.T) {
			req := CheckReq{User: "user:anne", Relation: "viewer", Object: "document:1", Context: map[string]any{"hour": tc.hour}}
			exp, _, _, _, _ := traceModel(t, model, req, tc.tuples...)
			if !exp.Verdict {
				t.Fatal("want a granted check")
			}
			arms := exp.grantedArms["document#viewer"]
			if arms["direct:user"] != tc.direct || arms["wildcard:user"] != tc.wildcard {
				t.Errorf("covered = %v, want direct %v, wildcard %v", arms, tc.direct, tc.wildcard)
			}
			seen := map[string]*relOutcome{}
			resolvedRelations(exp, seen)
			out := seen["document#viewer"]
			if out.condTrue["in_hours"] != tc.condTrue || out.condFalse["in_hours"] != tc.condFalse {
				t.Errorf("condition seen true %v, false %v, want %v, %v", out.condTrue, out.condFalse, tc.condTrue, tc.condFalse)
			}
		})
	}
}

// A condition is covered only where it decided something, and only by the outcome
// it had.
func TestAConditionIsCoveredByItsOwnOutcomeOnly(t *testing.T) {
	at := func(tuple func() *openfgav1.TupleKey, hour float64) *openfgav1.TupleKey {
		k := inHours(tuple())
		k.Condition.Context = &structpb.Struct{Fields: map[string]*structpb.Value{"hour": structpb.NewNumberValue(hour)}}
		return k
	}
	const head = "model\n  schema 1.1\n\ntype user\n\n"
	const folder = head + `type folder
  relations
    define viewer: [user with in_hours]

type document
  relations
    define parent: [folder, folder with in_hours]
    define viewer: viewer from parent
`
	const both = head + `type document
  relations
    define editor: [user]
    define viewer: [user with in_hours] and editor
`
	const tail = "\ncondition in_hours(hour: int) {\n  hour > 8 && hour < 18\n}\n"
	parent := func() *openfgav1.TupleKey { return tk("folder:x", "parent", "document:1") }
	viewer := func() *openfgav1.TupleKey { return tk("user:anne", "viewer", "folder:x") }
	for name, tc := range map[string]struct {
		model, rel          string
		tuples              []*openfgav1.TupleKey
		condTrue, condFalse bool
	}{
		"parent link fails, tuple holds": {folder, "folder#viewer", []*openfgav1.TupleKey{at(parent, 20), at(viewer, 10)}, false, false},
		"parent link fails, tuple fails": {folder, "folder#viewer", []*openfgav1.TupleKey{at(parent, 20), at(viewer, 20)}, false, false},
		"parent link holds, tuple holds": {folder, "folder#viewer", []*openfgav1.TupleKey{at(parent, 10), at(viewer, 10)}, true, false},
		"plain parent, tuple fails":      {folder, "folder#viewer", []*openfgav1.TupleKey{parent(), at(viewer, 20)}, false, true},
		"parameter missing": {
			both, "document#viewer", []*openfgav1.TupleKey{inHours(tk("user:anne", "viewer", "document:1"))}, false, false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			exp, _, _, _, _ := traceModel(t, tc.model+tail, CheckReq{User: "user:anne", Relation: "viewer", Object: "document:1"}, tc.tuples...)
			seen := map[string]*relOutcome{}
			resolvedRelations(exp, seen)
			out := seen[tc.rel]
			if out == nil {
				out = &relOutcome{}
			}
			if out.condTrue["in_hours"] != tc.condTrue || out.condFalse["in_hours"] != tc.condFalse {
				t.Errorf("condition seen true %v, false %v, want %v, %v", out.condTrue, out.condFalse, tc.condTrue, tc.condFalse)
			}
		})
	}
}
