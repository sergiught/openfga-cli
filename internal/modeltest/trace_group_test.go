package modeltest

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	openfgav1 "github.com/openfga/api/proto/openfga/v1"
)

const groupModel = `model
  schema 1.1

type user

type group
  relations
    define owner: [user]
    define member: [user, user:*, group#member, user with in_hours, group#member with in_hours] or owner

type document
  relations
    define viewer: [user, group#member, group#member with in_hours]

condition in_hours(hour: int) {
  hour > 8 && hour < 18
}
`

func tk(user, relation, object string) *openfgav1.TupleKey {
	return &openfgav1.TupleKey{User: user, Relation: relation, Object: object}
}

func inHours(t *openfgav1.TupleKey) *openfgav1.TupleKey {
	t.Condition = &openfgav1.RelationshipCondition{Name: "in_hours"}
	return t
}

func traceGroups(t *testing.T, hour int, tuples ...*openfgav1.TupleKey) (*Explain, *LoadedModel, Engine, Scope, CheckReq) {
	t.Helper()
	eng, err := NewEmbeddedEngine(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	lm, err := LoadModelBytes([]byte(groupModel))
	if err != nil {
		t.Fatal(err)
	}
	sc, err := setupScope(t, eng, lm.Proto, tuples)
	if err != nil {
		t.Fatal(err)
	}
	req := CheckReq{User: "user:anne", Relation: "viewer", Object: "document:1"}
	if hour > 0 {
		req.Context = map[string]any{"hour": hour}
	}
	exp, err := trace(t.Context(), lm, eng, sc, req)
	if err != nil {
		t.Fatal(err)
	}
	return exp, lm, eng, sc, req
}

// below lists the labels under the first direct-users leaf that has any.
func below(n *ExplainNode) []string {
	if n == nil {
		return nil
	}
	if strings.Contains(n.Label, " [") && len(n.Children) > 0 {
		var out []string
		for c := n.Children; len(c) > 0; c = c[0].Children {
			if !c[0].Result || c[0].Rel != "" {
				return []string{"bad node " + c[0].Label}
			}
			out = append(out, c[0].Label)
		}
		return out
	}
	for _, c := range n.Children {
		if got := below(c); got != nil {
			return got
		}
	}
	return nil
}

func TestTraceFollowsAGroupToTheUser(t *testing.T) {
	viaEng := tk("group:eng#member", "viewer", "document:1")
	nested := []*openfgav1.TupleKey{viaEng, tk("group:web#member", "member", "group:eng")}
	for _, tc := range []struct {
		name   string
		hour   int
		tuples []*openfgav1.TupleKey
		want   []string
	}{
		{"direct member", 0, []*openfgav1.TupleKey{viaEng, tk("user:anne", "member", "group:eng")},
			[]string{"group:eng#member", "user:anne"}},
		{"group in a group", 0, append(slices.Clone(nested), tk("user:anne", "member", "group:web")),
			[]string{"group:eng#member", "group:web#member", "user:anne"}},
		{"wildcard", 0, append(slices.Clone(nested), tk("user:*", "member", "group:web")),
			[]string{"group:eng#member", "group:web#member", "user:*"}},
		{"computed userset", 0, []*openfgav1.TupleKey{viaEng, tk("user:anne", "owner", "group:eng")},
			[]string{"group:eng#member", "group:eng#owner", "user:anne"}},
		{"conditional membership", 9, []*openfgav1.TupleKey{viaEng, inHours(tk("user:anne", "member", "group:eng"))},
			[]string{"group:eng#member", "user:anne"}},
		// a contains b and b contains a; anne is only in c.
		{"groups that contain each other", 0, []*openfgav1.TupleKey{
			tk("group:a#member", "viewer", "document:1"),
			tk("group:b#member", "member", "group:a"),
			tk("group:a#member", "member", "group:b"),
			tk("group:c#member", "member", "group:a"),
			tk("user:anne", "member", "group:c"),
		}, []string{"group:a#member", "group:c#member", "user:anne"}},
		// The group listed first holds anne, but its link's condition fails.
		{"failing link", 20, []*openfgav1.TupleKey{
			inHours(tk("group:a#member", "viewer", "document:1")),
			tk("group:b#member", "viewer", "document:1"),
			tk("user:anne", "member", "group:a"),
			tk("user:anne", "member", "group:b"),
		}, []string{"group:b#member", "user:anne"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exp, _, _, _, _ := traceGroups(t, tc.hour, tc.tuples...)
			if !exp.Verdict {
				t.Fatal("want a granted check")
			}
			if got := below(exp.Tree); !slices.Equal(got, tc.want) {
				t.Errorf("below the leaf = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTraceStopsAtTheGroupPastTheLimits(t *testing.T) {
	tuples := []*openfgav1.TupleKey{tk("group:g0#member", "viewer", "document:1")}
	for i := range traceMaxDepth + 2 {
		tuples = append(tuples, tk(fmt.Sprintf("group:g%d#member", i+1), "member", fmt.Sprintf("group:g%d", i)))
	}
	tuples = append(tuples, tk("user:anne", "member", fmt.Sprintf("group:g%d", traceMaxDepth+2)))
	exp, _, _, _, _ := traceGroups(t, 0, tuples...)
	if !exp.Verdict {
		t.Fatal("want a granted check")
	}
	if got := below(exp.Tree); got != nil {
		t.Errorf("below the leaf = %q, want nothing", got)
	}
}

func TestTraceGroupChainLeavesCoverageAlone(t *testing.T) {
	exp, lm, eng, sc, req := traceGroups(t, 9,
		inHours(tk("group:eng#member", "viewer", "document:1")),
		inHours(tk("group:web#member", "member", "group:eng")),
		inHours(tk("user:anne", "member", "group:web")),
	)
	if len(below(exp.Tree)) != 3 {
		t.Fatalf("below the leaf = %q", below(exp.Tree))
	}
	plain, err := traceWithVerdict(t.Context(), lm, eng, sc, req, true, false, newTraceCache())
	if err != nil {
		t.Fatal(err)
	}
	if got := below(plain.Tree); got != nil {
		t.Fatalf("not followed, but below the leaf = %q", got)
	}
	coverage := func(e *Explain) map[string]*relOutcome {
		acc := map[string]*relOutcome{}
		resolvedRelations(e, acc)
		return acc
	}
	if !reflect.DeepEqual(coverage(exp), coverage(plain)) {
		t.Errorf("coverage differs: %v vs %v", coverage(exp), coverage(plain))
	}
	if !reflect.DeepEqual(exp.grantedArms, plain.grantedArms) || !reflect.DeepEqual(exp.subtractRels, plain.subtractRels) {
		t.Errorf("arm grants differ: %v vs %v", exp.grantedArms, plain.grantedArms)
	}
}

func TestExplanationFollowsGroupsOnlyWhenItIsShown(t *testing.T) {
	_, lm, eng, sc, _ := traceGroups(t, 0,
		tk("group:eng#member", "viewer", "document:1"),
		tk("user:anne", "member", "group:eng"),
	)
	tt := Test{Check: []CheckCase{{User: "user:anne", Object: "document:1", Assertions: map[string]bool{"viewer": true}}}}
	for _, tc := range []struct {
		explain string
		want    int
	}{{"", 0}, {"full", 2}} {
		got, err := evaluateAssertions(t.Context(), lm, Options{Engine: eng, Coverage: true, Explain: tc.explain}, sc, tt)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(below(got[0].Explain.Tree)); n != tc.want {
			t.Errorf("explain %q: %d lines below the leaf, want %d", tc.explain, n, tc.want)
		}
	}
}

func TestRenderExplainGroupInAGroup(t *testing.T) {
	exp, _, _, _, _ := traceGroups(t, 0,
		tk("group:eng#member", "viewer", "document:1"),
		tk("group:web#member", "member", "group:eng"),
		tk("user:anne", "member", "group:web"),
	)
	var buf bytes.Buffer
	RenderExplain(&buf, AssertionResult{Kind: kindCheck, Expected: false, Got: true, Explain: exp})
	want := `document:1#viewer [group:eng#member] [true]
└─ group:eng#member [true]
   └─ group:web#member [true]
      └─ user:anne [true]
`
	if got := ansi.Strip(buf.String()); !strings.HasSuffix(got, want) {
		t.Errorf("drawn:\n%s\nwant it to end with:\n%s", got, want)
	}
}
