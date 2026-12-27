package playground

import (
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// In the tree of a check that a "but not" denies, the box that holds the tuple
// still grants: the server only answered for the whole relation.
func TestWhyMarksTheDirectBoxThatAButNotOverrules(t *testing.T) {
	const ref = "document:roadmap#viewer"
	g := dslGraph(t, `type document
  relations
    define banned: [user]
    define viewer: [user] but not banned
`)
	given := tupleOn("user:anne", "document:roadmap")
	conditional := given
	conditional.Key.Condition = &openfga.RelationshipCondition{Name: "in_hours"}

	why := func(load []openfga.Tuple, loaded bool, contextual ...openfga.TupleKey) bool {
		s := &whyStub{
			trees: map[string]map[string]any{
				ref: {"name": ref, "difference": map[string]any{
					"base":     usersNode(ref, "user:anne"),
					"subtract": computedNode(ref, "document:roadmap#banned"),
				}},
				"document:roadmap#banned": usersNode("document:roadmap#banned", "user:anne"),
			},
			allow: []string{whyUser + " banned document:roadmap"},
		}
		m := tuplesModel(t, &objectStub{}, 141, 38, load...)
		m.graph, m.client, m.tuplesLoaded = *g, s.client(t), loaded
		msg := m.startWhy("m1", whyUser, "viewer", "document:roadmap", queryCtx{contextual: contextual})().(resolutionMsg)
		require.NoError(t, msg.err)
		require.False(t, msg.root.Granted, "the check is denied")
		return msg.root.Children[0].Granted
	}
	assert.True(t, why([]openfga.Tuple{given}, true), "the tuple is loaded")
	assert.True(t, why(nil, true, given.Key), "the tuple goes with the question")
	assert.False(t, why(nil, true), "no such tuple")
	assert.False(t, why([]openfga.Tuple{conditional}, true), "its condition may be false")
	assert.False(t, why([]openfga.Tuple{given}, false), "the tuples are not loaded")
}
