package playground

import (
	"fmt"
	"testing"

	openfga "github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
)

func TestPathOnARealServer(t *testing.T) {
	t.Parallel()
	// Groups that are all in each other, with the way in under the first.
	tangle := []openfga.TupleKey{
		key3("team:1#member", "viewer", "document:1"),
		key3("team:zz#member", "member", "team:1"),
		key3("user:anne", "member", "team:zz"),
	}
	for i := range 6 {
		for j := range 6 {
			if i != j {
				tangle = append(tangle, key3(fmt.Sprintf("team:%d#member", i+1), "member", fmt.Sprintf("team:%d", j+1)))
			}
		}
	}
	const ca = "\ncondition ca(ok: bool) {\n  ok\n}\n"
	with := func(k openfga.TupleKey) openfga.TupleKey {
		k.Condition = &openfga.RelationshipCondition{Name: "ca"}
		return k
	}
	for name, c := range map[string]struct {
		dsl  string
		keys []openfga.TupleKey
		want accessPath
	}{
		// A parent of a type without the relation gives nothing: asking about it
		// is refused.
		"a parent without the relation": {
			dsl: `type account
type folder
  relations
    define viewer: [user]
type document
  relations
    define parent: [account, folder]
    define viewer: viewer from parent
`,
			keys: []openfga.TupleKey{
				key3("account:acme", "parent", "document:1"),
				key3("folder:x", "parent", "document:1"),
				key3("user:anne", "viewer", "folder:x"),
			},
			want: nodes(at("user:anne"), at("folder:x", "viewer"), viaParent("document:1", "viewer")),
		},
		"a group that lacks a parameter beside one that grants": {
			dsl: `type team
  relations
    define member: [user, user with ca]
type document
  relations
    define viewer: [team#member]
` + ca,
			keys: []openfga.TupleKey{
				key3("team:a#member", "viewer", "document:1"),
				key3("team:b#member", "viewer", "document:1"),
				with(key3("user:anne", "member", "team:a")),
				key3("user:anne", "member", "team:b"),
			},
			want: nodes(at("user:anne"), at("team:b", "member"), at("document:1", "viewer")),
		},
		// b is not known to be false, so "a but not b" is not known to grant.
		"a but not that lacks a parameter": {
			dsl: `type team
  relations
    define member: [user, user with ca]
type document
  relations
    define a: [user]
    define b: [team#member]
    define c: [user]
    define viewer: (a but not b) or c
` + ca,
			keys: []openfga.TupleKey{
				key3("user:anne", "a", "document:1"),
				key3("team:a#member", "b", "document:1"),
				with(key3("user:anne", "member", "team:a")),
				key3("user:anne", "c", "document:1"),
			},
			want: nodes(at("user:anne"), at("document:1", "c", "viewer")),
		},
		"groups in each other": {
			dsl: `type team
  relations
    define member: [user, team#member]
type document
  relations
    define a: [team#member]
    define b: [user]
    define c: [team#member]
    define viewer: (a and b) or c
`,
			keys: []openfga.TupleKey{
				key3("team:y#member", "a", "document:1"),
				key3("team:x#member", "member", "team:y"),
				key3("team:z#member", "member", "team:y"),
				key3("team:y#member", "member", "team:x"),
				key3("user:anne", "member", "team:z"),
				key3("team:x#member", "c", "document:1"),
			},
			want: nodes(at("user:anne"), at("team:z", "member"), at("team:y", "member"),
				at("team:x", "member"), at("document:1", "c", "viewer")),
		},
		"many groups in each other": {
			dsl: `type team
  relations
    define member: [user, team#member]
type document
  relations
    define viewer: [team#member]
`,
			keys: tangle,
			want: nodes(at("user:anne"), at("team:zz", "member"), at("team:1", "member"), at("document:1", "viewer")),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cl, store, am := offerServer(t, "model\n  schema 1.1\ntype user\n"+c.dsl, c.keys...)
			g := fga.ParseModel(&am)
			q := [3]string{"user:anne", "viewer", "document:1"}
			res, err := cl.Relationships.Check(t.Context(), &openfga.CheckRequest{
				TupleKey: openfga.CheckRequestTupleKey{User: q[0], Relation: q[1], Object: q[2]},
			}, openfga.WithStore(store), openfga.WithAuthorizationModel(am.ID))
			require.NoError(t, err)
			require.True(t, res.Allowed)
			got := findPathCmd(t.Context(), cl, store, am.ID, &g, q, queryCtx{}, 1)().(pathFoundMsg).path
			assert.False(t, got.failed, "the search failed")
			assert.False(t, got.tooBig, "the search ran out of requests")
			wantPath(t, got, c.want)
		})
	}
}
