package modeltest

import (
	"bytes"
	"context"
	"errors"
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
	req := CheckReq{User: "user:anne", Relation: "viewer", Object: "document:1"}
	if hour > 0 {
		req.Context = map[string]any{"hour": hour}
	}
	return traceModel(t, groupModel, req, tuples...)
}

func traceModel(t *testing.T, model string, req CheckReq, tuples ...*openfgav1.TupleKey) (*Explain, *LoadedModel, Engine, Scope, CheckReq) {
	t.Helper()
	eng, err := NewEmbeddedEngine(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	lm, err := LoadModelBytes([]byte(model))
	if err != nil {
		t.Fatal(err)
	}
	sc, err := setupScope(t, eng, lm.Proto, tuples)
	if err != nil {
		t.Fatal(err)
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
		// The condition holds, but "or owner" could have let her in.
		{"conditional membership beside another way", 9, []*openfgav1.TupleKey{viaEng, inHours(tk("user:anne", "member", "group:eng"))},
			nil},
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
	exp, lm, eng, sc, req := traceModel(t, onlyDirect, inOfficeHours(),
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

const (
	modelHead = "model\n  schema 1.1\ntype user\n"
	inHoursIs = "condition in_hours(hour: int) {\n  hour > 8 && hour < 18\n}\n"
	plainDoc  = "type document\n  relations\n    define viewer: [group#member]\n"
	nestGroup = "type group\n  relations\n    define member: [user, group#member]\n"
	// Every conditioned entry is its relation's whole rule.
	onlyDirect = modelHead + "type group\n  relations\n    define member: [user with in_hours, group#member with in_hours]\n" +
		"type document\n  relations\n    define viewer: [group#member with in_hours]\n" + inHoursIs
)

func inOfficeHours() CheckReq {
	return CheckReq{User: "user:anne", Relation: "viewer", Object: "document:1", Context: map[string]any{"hour": 9}}
}

type pathCase struct {
	name, model string
	hour        int
	contextual  []*openfgav1.TupleKey
	tuples      []*openfgav1.TupleKey
	want        []string
	bare        string // a leaf that must have nothing under it
}

func pathCases() []pathCase {
	viaEng := tk("group:eng#member", "viewer", "document:1")
	webInEng := tk("group:web#member", "member", "group:eng")
	anneInWeb := tk("user:anne", "member", "group:web")
	doc := func(rules string) string {
		return modelHead + nestGroup + "type document\n  relations\n" + rules + inHoursIs
	}
	group := func(rules string) string {
		return modelHead + "type group\n  relations\n" + rules + plainDoc + inHoursIs
	}
	bans := "    define owner: [user]\n    define suspended: [user]\n" +
		"    define banned: [group#member, group#member with in_hours] or suspended\n" +
		"    define member: ([user] but not banned) or owner\n"
	lapsing := "    define owner: [user]\n" +
		"    define banned: [user, user with in_hours, group#member with in_hours]\n" +
		"    define member: ([user] but not banned) or owner\n"
	pardons := "    define owner: [user]\n    define pardoned: [user, group#member]\n" +
		"    define banned: [group#member with in_hours] but not pardoned\n" +
		"    define member: ([user] but not banned) or owner\n"
	parents := "    define parent: [group, group with in_hours]\n    define member: [user] or member from parent\n"
	viaTwo := []string{"group:eng#member", "group:web#member", "user:anne"}
	direct := []string{"group:eng#member", "user:anne"}
	return []pathCase{
		{name: "parent link with a failing condition", model: group(parents), hour: 20,
			tuples: []*openfgav1.TupleKey{viaEng, inHours(tk("group:p1", "parent", "group:eng")), tk("group:p2", "parent", "group:eng"),
				tk("user:anne", "member", "group:p1"), tk("user:anne", "member", "group:p2")},
			want: []string{"group:eng#member", "group:p2#member", "user:anne"}},
		{name: "wildcard with a failing condition", hour: 20,
			model:  group("    define owner: [user]\n    define member: [user, user:* with in_hours] or owner\n"),
			tuples: []*openfgav1.TupleKey{viaEng, inHours(tk("user:*", "member", "group:eng")), tk("user:anne", "owner", "group:eng")},
			want:   []string{"group:eng#member", "group:eng#owner", "user:anne"}},
		{name: "own tuple with a failing condition", hour: 20,
			model:  group("    define member: [user, user with in_hours, group#member]\n"),
			tuples: []*openfgav1.TupleKey{viaEng, inHours(tk("user:anne", "member", "group:eng")), webInEng, anneInWeb},
			want:   viaTwo},
		{name: "failing viewer entry beside editor", hour: 20,
			model: doc("    define editor: [group#member]\n    define viewer: [group#member with in_hours] or editor\n"),
			tuples: []*openfgav1.TupleKey{tk("group:a#member", "editor", "document:1"),
				inHours(tk("group:a#member", "viewer", "document:1")), tk("user:anne", "member", "group:a")},
			// The way through editor is sure; the viewer entry is not.
			want: []string{"group:a#member", "user:anne"}, bare: "document:1#viewer ["},
		{name: "failing parent of the document", hour: 20,
			model: modelHead + nestGroup + "type folder\n  relations\n    define viewer: [group#member]\n" +
				"type document\n  relations\n    define parent: [folder, folder with in_hours]\n    define viewer: [user] or viewer from parent\n" + inHoursIs,
			tuples: []*openfgav1.TupleKey{tk("user:anne", "viewer", "document:1"), inHours(tk("folder:1", "parent", "document:1")),
				tk("group:eng#member", "viewer", "folder:1"), tk("user:anne", "member", "group:eng")}},
		{name: "and", model: doc("    define allowed: [user]\n    define viewer: [group#member] and allowed\n"),
			tuples: []*openfgav1.TupleKey{viaEng, tk("user:anne", "allowed", "document:1"), tk("user:anne", "member", "group:eng")},
			want:   direct},
		{name: "but not", model: doc("    define banned: [user]\n    define viewer: [group#member] but not banned\n"),
			tuples: []*openfgav1.TupleKey{viaEng, tk("user:anne", "member", "group:eng")},
			want:   direct},
		{name: "nested and", model: doc("    define a: [user]\n    define b: [user]\n    define viewer: [group#member] and (a and b)\n"),
			tuples: []*openfgav1.TupleKey{viaEng, tk("user:anne", "a", "document:1"), tk("user:anne", "b", "document:1"), tk("user:anne", "member", "group:eng")},
			want:   direct},
		{name: "and inside a group", model: group("    define active: [user]\n    define member: [group#member, user] and active\n"),
			tuples: []*openfgav1.TupleKey{viaEng, webInEng, tk("user:anne", "active", "group:eng"), tk("user:anne", "active", "group:web"), anneInWeb},
			want:   viaTwo},
		{name: "conditions that hold, each the whole rule", model: onlyDirect, hour: 9,
			tuples: []*openfgav1.TupleKey{inHours(viaEngCopy()), inHours(tk("group:web#member", "member", "group:eng")), inHours(tk("user:anne", "member", "group:web"))},
			want:   viaTwo},
		{name: "membership only in the request", model: doc("    define viewer: [group#member]\n"),
			contextual: []*openfgav1.TupleKey{tk("user:anne", "member", "group:eng")},
			tuples:     []*openfgav1.TupleKey{viaEng}},
		// The request's tuple replaces the stored one, and its condition fails.
		{name: "request overrides a step with a failing condition", model: group("    define member: [user, user with in_hours, group#member]\n"), hour: 20,
			contextual: []*openfgav1.TupleKey{inHours(tk("user:anne", "member", "group:eng"))},
			tuples:     []*openfgav1.TupleKey{viaEng, tk("user:anne", "member", "group:eng"), webInEng, anneInWeb},
			want:       viaTwo},
		// Listed first, the long way runs out of depth at x; the short way must
		// still be allowed to try x.
		{name: "a group rejected deep down is tried again nearer", model: doc("    define viewer: [group#member]\n"),
			tuples: longAndShort(),
			want:   []string{"group:a#member", "group:x#member", "group:y#member", "user:anne"}},
		// Banned for real, but through a condition Check cannot pin on the tuple:
		// the way past "but not" must not be drawn, the one through owner is.
		{name: "an uncertain ban", model: group(bans), hour: 9,
			tuples: []*openfgav1.TupleKey{viaEng, tk("user:anne", "member", "group:eng"), tk("user:anne", "owner", "group:eng"),
				inHours(tk("group:bad#member", "banned", "group:eng")), tk("user:anne", "member", "group:bad")},
			want: []string{"group:eng#member", "group:eng#owner", "user:anne"}},
		// The server says the ban's condition fails: nothing is undecided.
		{name: "a ban that surely does not hold", model: group(lapsing), hour: 20,
			tuples: []*openfgav1.TupleKey{viaEng, tk("user:anne", "member", "group:eng"),
				inHours(tk("group:bad#member", "banned", "group:eng")), tk("user:anne", "owner", "group:bad")},
			want: direct},
		{name: "a ban that holds", model: group(lapsing), hour: 9,
			tuples: []*openfgav1.TupleKey{viaEng, tk("user:anne", "member", "group:eng"), tk("user:anne", "owner", "group:eng"),
				inHours(tk("group:bad#member", "banned", "group:eng")), tk("user:anne", "owner", "group:bad")},
			want: []string{"group:eng#member", "group:eng#owner", "user:anne"}},
		// "banned" is itself an exclusion, so a no for the group does not say
		// that its tuple fails: it is the group that is pardoned, not anne.
		{name: "a ban a no cannot clear", model: group(pardons), hour: 9,
			tuples: []*openfgav1.TupleKey{viaEng, tk("user:anne", "member", "group:eng"), tk("user:anne", "owner", "group:eng"),
				inHours(tk("group:bad#member", "banned", "group:eng")), tk("user:anne", "owner", "group:bad"),
				tk("group:bad#member", "pardoned", "group:eng")},
			want: []string{"group:eng#member", "group:eng#owner", "user:anne"}},
		{name: "a ban the budget cannot reach", model: group(bans),
			tuples: append(subgroups("banned", "group:eng", traceSearchBudget+10),
				viaEng, tk("user:anne", "member", "group:eng"), tk("user:anne", "owner", "group:eng"))},
		{name: "a wide group", model: doc("    define viewer: [group#member]\n"),
			tuples: append(subgroups("member", "group:eng", 90), viaEng),
			want:   []string{"group:eng#member", "group:g089#member", "user:anne"}},
	}
}

// subgroups puts n groups in relation of object, and anne in the last of them.
func subgroups(relation, object string, n int) []*openfgav1.TupleKey {
	var tuples []*openfgav1.TupleKey
	for i := range n {
		tuples = append(tuples, tk(fmt.Sprintf("group:g%03d#member", i), relation, object))
	}
	return append(tuples, tk("user:anne", "member", fmt.Sprintf("group:g%03d", n-1)))
}

func viaEngCopy() *openfgav1.TupleKey { return tk("group:eng#member", "viewer", "document:1") }

// longAndShort reaches group x from a both through a chain of groups, too long
// to end below x, and directly.
func longAndShort() []*openfgav1.TupleKey {
	tuples := []*openfgav1.TupleKey{
		tk("group:a#member", "viewer", "document:1"),
		tk("group:b0#member", "member", "group:a"),
		tk("group:x#member", "member", "group:a"),
		tk("group:y#member", "member", "group:x"),
		tk("user:anne", "member", "group:y"),
	}
	last := traceMaxDepth - 3
	for i := range last {
		tuples = append(tuples, tk(fmt.Sprintf("group:b%d#member", i+1), "member", fmt.Sprintf("group:b%d", i)))
	}
	return append(tuples, tk("group:x#member", "member", fmt.Sprintf("group:b%d", last)))
}

func (tc pathCase) request() CheckReq {
	req := CheckReq{User: "user:anne", Relation: "viewer", Object: "document:1", ContextualTuples: tc.contextual}
	if tc.hour > 0 {
		req.Context = map[string]any{"hour": tc.hour}
	}
	return req
}

func findLabelPrefix(n *ExplainNode, prefix string) *ExplainNode {
	if strings.HasPrefix(n.Label, prefix) {
		return n
	}
	for _, c := range n.Children {
		if found := findLabelPrefix(c, prefix); found != nil {
			return found
		}
	}
	return nil
}

// withoutUsersetPaths drops what the search adds: the children of a
// direct-users leaf.
func withoutUsersetPaths(n *ExplainNode) *ExplainNode {
	if n == nil {
		return nil
	}
	c := *n
	c.Children = nil
	if !strings.Contains(n.Label, " [") {
		for _, k := range n.Children {
			c.Children = append(c.Children, withoutUsersetPaths(k))
		}
	}
	return &c
}

func TestTraceNamesOnlyStepsThatSurelyHold(t *testing.T) {
	for _, tc := range pathCases() {
		t.Run(tc.name, func(t *testing.T) {
			exp, lm, eng, sc, req := traceModel(t, tc.model, tc.request(), tc.tuples...)
			if !exp.Verdict {
				t.Fatal("want a granted check")
			}
			if got := below(exp.Tree); !slices.Equal(got, tc.want) {
				t.Errorf("below the leaf = %q, want %q", got, tc.want)
			}
			if tc.bare != "" {
				if n := findLabelPrefix(exp.Tree, tc.bare); n == nil || len(n.Children) != 0 {
					t.Errorf("want a leaf %q with nothing under it, got %+v", tc.bare, n)
				}
			}
			plain, err := traceWithVerdict(t.Context(), lm, eng, sc, req, true, false, newTraceCache())
			if err != nil {
				t.Fatal(err)
			}
			// Marks and coverage are those of a trace that never searched.
			if !reflect.DeepEqual(withoutUsersetPaths(exp.Tree), plain.Tree) {
				t.Errorf("the search changed the marked tree")
			}
			if !reflect.DeepEqual(exp.grantedArms, plain.grantedArms) || !reflect.DeepEqual(exp.subtractRels, plain.subtractRels) {
				t.Errorf("arm grants differ: %v vs %v", exp.grantedArms, plain.grantedArms)
			}
			got, want := map[string]*relOutcome{}, map[string]*relOutcome{}
			resolvedRelations(exp, got)
			resolvedRelations(plain, want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("coverage differs: %v vs %v", got, want)
			}
		})
	}
}

type checkCounter struct {
	Engine
	n int
}

func (c *checkCounter) Check(ctx context.Context, sc Scope, r CheckReq) (bool, error) {
	c.n++
	return c.Engine.Check(ctx, sc, r)
}

func TestTraceBoundsTheChecksOfTheSearch(t *testing.T) {
	// Many groups inside one, each with its own condition to rule out.
	model := modelHead + "type group\n  relations\n    define member: [user, group#member with in_hours]\n" + plainDoc + inHoursIs
	tuples := []*openfgav1.TupleKey{tk("group:top#member", "viewer", "document:1")}
	for i := range 3 * traceSearchBudget {
		g := fmt.Sprintf("group:g%03d", i)
		tuples = append(tuples, inHours(tk(g+"#member", "member", "group:top")))
	}
	tuples = append(tuples, tk("user:anne", "member", fmt.Sprintf("group:g%03d", 3*traceSearchBudget-1)))
	exp, lm, eng, sc, req := traceModel(t, model, inOfficeHours(), tuples...)
	if !exp.Verdict {
		t.Fatal("want a granted check")
	}
	calls := func(follow bool) int {
		c := &checkCounter{Engine: eng}
		if _, err := traceWithVerdict(t.Context(), lm, c, sc, req, true, follow, newTraceCache()); err != nil {
			t.Fatal(err)
		}
		return c.n
	}
	if extra := calls(true) - calls(false); extra > traceSearchBudget {
		t.Errorf("the search made %d checks, want at most %d", extra, traceSearchBudget)
	}
}

// anne is banned in every case below, and gets in as an owner: a search that
// ran short may name that way or none, never the one past "but not".
func neverPastTheBan(t *testing.T, got []string) {
	t.Helper()
	owner := []string{"group:eng#member", "group:eng#owner", "user:anne"}
	if got != nil && !slices.Equal(got, owner) {
		t.Errorf("below the leaf = %q, want %q or nothing", got, owner)
	}
}

// bannedInLastParent gives group:eng n parents and bans anne in the last.
func bannedInLastParent(n int) (string, []*openfgav1.TupleKey) {
	model := modelHead + "type group\n  relations\n    define parent: [group]\n    define owner: [user]\n    define banned: [user]\n" +
		"    define member: ([user] but not banned from parent) or owner\n" + plainDoc
	tuples := []*openfgav1.TupleKey{viaEngCopy(), tk("user:anne", "member", "group:eng"), tk("user:anne", "owner", "group:eng")}
	for i := range n {
		tuples = append(tuples, tk(fmt.Sprintf("group:p%03d", i), "parent", "group:eng"))
	}
	return model, append(tuples, tk("user:anne", "banned", fmt.Sprintf("group:p%03d", n-1)))
}

func TestTraceWithMoreParentsThanTheBudget(t *testing.T) {
	model, tuples := bannedInLastParent(traceSearchBudget + 2)
	exp, _, _, _, _ := traceModel(t, model, inOfficeHours(), tuples...)
	neverPastTheBan(t, below(exp.Tree))
}

type brokenExpand struct {
	Engine
	object string
}

func (b brokenExpand) Expand(ctx context.Context, sc Scope, object, relation string) (*openfgav1.UsersetTree, error) {
	if object == b.object {
		return nil, errors.New("broken")
	}
	return b.Engine.Expand(ctx, sc, object, relation)
}

func TestTraceWithAParentThatCannotBeExpanded(t *testing.T) {
	model, tuples := bannedInLastParent(3)
	_, lm, eng, sc, req := traceModel(t, model, inOfficeHours(), tuples...)
	exp, err := traceWithVerdict(t.Context(), lm, brokenExpand{eng, "group:p002"}, sc, req, true, true, newTraceCache())
	if err != nil {
		t.Fatal(err)
	}
	neverPastTheBan(t, below(exp.Tree))
}

func TestTraceWhateverTheBudget(t *testing.T) {
	model := modelHead + "type group\n  relations\n    define member: ([user] but not banned) or owner\n    define owner: [user]\n" +
		"    define banned: [group#member with in_hours]\n" + plainDoc + inHoursIs
	_, lm, eng, sc, req := traceModel(t, model, inOfficeHours(), viaEngCopy(), tk("user:anne", "member", "group:eng"),
		tk("user:anne", "owner", "group:eng"), inHours(tk("group:bad#member", "banned", "group:eng")), tk("user:anne", "member", "group:bad"))
	defer func(budget int) { traceSearchBudget = budget }(traceSearchBudget)
	for budget := 1; budget <= 24; budget++ {
		traceSearchBudget = budget
		t.Run(fmt.Sprint(budget), func(t *testing.T) {
			exp, err := traceWithVerdict(t.Context(), lm, eng, sc, req, true, true, newTraceCache())
			if err != nil {
				t.Fatal(err)
			}
			neverPastTheBan(t, below(exp.Tree))
		})
	}
}

// A ban sent with the request is in no expansion, so it is not seen there.
func TestTraceWithABanSentWithTheRequest(t *testing.T) {
	inGroup := modelHead + "type group\n  relations\n    define owner: [user]\n    define banned: [user, group#member]\n" +
		"    define member: ([user] but not banned) or owner\n" + plainDoc
	onDocument := modelHead + nestGroup + "type document\n  relations\n    define owner: [user]\n    define banned: [user]\n" +
		"    define viewer: ([group#member] but not banned) or owner\n"
	for _, tc := range []struct {
		name, model string
		tuples, ban []*openfgav1.TupleKey
	}{
		{"on the group", inGroup,
			[]*openfgav1.TupleKey{viaEngCopy(), tk("user:anne", "member", "group:eng"), tk("user:anne", "owner", "group:eng")},
			[]*openfgav1.TupleKey{tk("user:anne", "banned", "group:eng")}},
		{"through a banned group", inGroup,
			[]*openfgav1.TupleKey{viaEngCopy(), tk("user:anne", "member", "group:eng"), tk("user:anne", "owner", "group:eng"), tk("user:anne", "owner", "group:bad")},
			[]*openfgav1.TupleKey{tk("group:bad#member", "banned", "group:eng")}},
		{"on the document", onDocument,
			[]*openfgav1.TupleKey{viaEngCopy(), tk("user:anne", "member", "group:eng"), tk("user:anne", "owner", "document:1")},
			[]*openfgav1.TupleKey{tk("user:anne", "banned", "document:1")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := inOfficeHours()
			req.ContextualTuples = tc.ban
			exp, _, _, _, _ := traceModel(t, tc.model, req, tc.tuples...)
			if !exp.Verdict {
				t.Fatal("want a granted check")
			}
			neverPastTheBan(t, below(exp.Tree))
		})
	}
}

// The document's own tree is cut too, and may lack the parent that bans.
func TestTraceWithACutTreeAboveTheGroup(t *testing.T) {
	model := modelHead + nestGroup + "type folder\n  relations\n    define banned: [user]\n" +
		"type document\n  relations\n    define parent: [folder]\n    define owner: [user]\n" +
		"    define viewer: ([group#member] but not banned from parent) or owner\n"
	for _, n := range []int{3, traceMaxNodes + 6} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			tuples := []*openfgav1.TupleKey{viaEngCopy(), tk("user:anne", "member", "group:eng"), tk("user:anne", "owner", "document:1"),
				tk("user:anne", "banned", fmt.Sprintf("folder:p%03d", n-1))}
			for i := range n {
				tuples = append(tuples, tk(fmt.Sprintf("folder:p%03d", i), "parent", "document:1"))
			}
			exp, _, _, _, _ := traceModel(t, model, inOfficeHours(), tuples...)
			if got := below(exp.Tree); !exp.Verdict || exp.Bounded != (n > traceMaxNodes) || got != nil {
				t.Errorf("verdict %v, cut %v, below the leaf = %q, want nothing", exp.Verdict, exp.Bounded, got)
			}
		})
	}
}
