package fga

import (
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
)

// The check of a whole relation says no where a "but not" takes it away, so the
// tuples on hand say whether its direct box grants.
func TestMarkGrantedReadsADirectBoxFromTheTuplesUnderAButNot(t *testing.T) {
	const ref = "document:roadmap#viewer"
	tree := func() *ResNode {
		return &ResNode{Name: ref, Op: ResExclusion, Children: []*ResNode{
			{Name: ref, Users: []string{"user:anne"}},
			{Name: ref, Computed: "document:roadmap#banned"},
		}}
	}
	banned := func(_, rel, _ string) bool { return rel == "banned" }
	given := openfga.TupleKey{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}
	conditional := given
	conditional.Condition = &openfga.RelationshipCondition{Name: "in_hours"}
	with := func(change func(*openfga.TupleKey)) []openfga.TupleKey {
		k := given
		change(&k)
		return []openfga.TupleKey{k}
	}

	for name, tc := range map[string]struct {
		tuples []openfga.TupleKey
		first  bool
	}{
		"both tuples":         {[]openfga.TupleKey{given, {User: "user:anne", Relation: "banned", Object: "document:roadmap"}}, true},
		"without the first":   {[]openfga.TupleKey{{User: "user:anne", Relation: "banned", Object: "document:roadmap"}}, false},
		"a conditional first": {[]openfga.TupleKey{conditional}, false},
		"the tuples unread":   {nil, false},
		"another user":        {with(func(k *openfga.TupleKey) { k.User = "user:bob" }), false},
		"another relation":    {with(func(k *openfga.TupleKey) { k.Relation = "editor" }), false},
		"another object":      {with(func(k *openfga.TupleKey) { k.Object = "document:plan" }), false},
	} {
		root := tree()
		granted := MarkGranted(root, "user:anne", GrantResolver{Check: banned, CheckDirectLeaves: true, Tuples: tc.tuples})
		assert.False(t, granted, "%s: the check stays denied", name)
		assert.Equal(t, tc.first, root.Children[0].Granted, name)
		assert.True(t, root.Children[1].Granted, name)
	}
	tuples := []openfga.TupleKey{given}

	// A public tuple counts for the user it admits.
	root := tree()
	root.Children[0].Users = []string{"user:*"}
	public := with(func(k *openfga.TupleKey) { k.User = "user:*" })
	MarkGranted(root, "user:anne", GrantResolver{Check: banned, CheckDirectLeaves: true, Tuples: public})
	assert.True(t, root.Children[0].Granted)
	assert.Equal(t, "user:*", root.Children[0].Via)

	// Without a "but not" the server's answer stands.
	plain := &ResNode{Name: ref, Op: ResUnion, Children: []*ResNode{{Name: ref, Users: []string{"user:anne"}}}}
	assert.False(t, MarkGranted(plain, "user:anne", GrantResolver{Check: banned, CheckDirectLeaves: true, Tuples: tuples}))
	assert.False(t, plain.Children[0].Granted)

	// Nor does a "but not" of one relation carry into another one opened below it.
	above := &ResNode{Name: ref, Op: ResExclusion, Children: []*ResNode{
		{Name: ref, Computed: "document:roadmap#editor", Children: []*ResNode{
			{Name: "document:roadmap#editor", Users: []string{"user:anne"}},
		}},
		{Name: ref, Computed: "document:roadmap#banned"},
	}}
	editor := with(func(k *openfga.TupleKey) { k.Relation = "editor" })
	MarkGranted(above, "user:anne", GrantResolver{Check: banned, CheckDirectLeaves: true, Tuples: append(editor, given)})
	assert.False(t, above.Children[0].Granted)
}

// Nor can the check of a whole relation say which side of an "and" is missing.
func TestMarkGrantedReadsADirectBoxFromTheTuplesUnderAnAnd(t *testing.T) {
	const ref = "document:roadmap#viewer"
	root := &ResNode{Name: ref, Op: ResIntersection, Children: []*ResNode{
		{Name: ref, Users: []string{"user:anne"}},
		{Name: ref, Computed: "document:roadmap#paid"},
	}}
	granted := MarkGranted(root, "user:anne", GrantResolver{
		Check:             func(_, _, _ string) bool { return false },
		CheckDirectLeaves: true,
		Tuples:            []openfga.TupleKey{{User: "user:anne", Relation: "viewer", Object: "document:roadmap"}},
	})
	assert.False(t, granted, "the check stays denied")
	assert.True(t, root.Children[0].Granted, "the tuple is there")
	assert.False(t, root.Children[1].Granted, "paid is what is missing")
}

// The check of the whole relation says no for a group that is itself taken
// away, and that says nothing about the first side of the "but not".
func TestMarkGrantedDoesNotJudgeAGroupThatIsTakenAway(t *testing.T) {
	const ref = "document:roadmap#viewer"
	for name, banned := range map[string]bool{"banned": true, "not banned": false} {
		root := &ResNode{Name: ref, Op: ResExclusion, Children: []*ResNode{
			{Name: ref, Users: []string{"team:a#member"}},
			{Name: ref, Computed: "document:roadmap#banned"},
		}}
		check := func(_, rel, _ string) bool { return rel == "member" || rel == "banned" && banned }
		// The group's tuple has a condition, and the check of the group says no.
		missed := 0
		link := func(_, _, _ string, part bool) bool {
			if part {
				missed++
			}
			return false
		}
		granted := MarkGranted(root, "user:anne", GrantResolver{Check: check, CheckDirectLeaves: true, Link: link, Missed: func() int { return missed }})
		assert.False(t, granted, name)
		assert.Equal(t, banned, root.Children[1].Granted, name)
		assert.Equal(t, banned, root.Children[0].Unchecked, name)
	}
}

// Nor does it judge a tuple of the user's own there: its condition is asked
// about by itself.
func TestMarkGrantedDoesNotJudgeATupleThatIsTakenAway(t *testing.T) {
	const ref = "document:roadmap#viewer"
	for _, entry := range []string{"user:anne", "user:*"} {
		for _, op := range []ResOp{ResExclusion, ResIntersection} {
			root := &ResNode{Name: ref, Op: op, Children: []*ResNode{
				{Name: ref, Users: []string{entry}},
				{Name: ref, Computed: "document:roadmap#other"},
			}}
			check := func(_, rel, _ string) bool { return rel == "other" && op == ResExclusion }
			missed := 0
			unknown := func(_, _, _ string, part bool) bool {
				if part {
					missed++
				}
				return false
			}
			mark := func(link func(_, _, _ string, part bool) bool) bool {
				return MarkGranted(root, "user:anne", GrantResolver{Check: check, CheckDirectLeaves: true, Link: link, Missed: func() int { return missed }})
			}
			assert.False(t, mark(unknown), entry)
			assert.False(t, root.Children[0].Granted, entry)
			assert.True(t, root.Children[0].Unchecked, entry)

			// A tuple the model never conditions holds.
			assert.False(t, mark(func(_, _, _ string, _ bool) bool { return true }), entry)
			assert.True(t, root.Children[0].Granted, entry)
		}
	}
}
