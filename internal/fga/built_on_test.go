package fga

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBuiltOnTellsWhatFollowsFromWhatIsOnlyAPart(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type team
  relations
    define writer: [user]
    define reader: writer
type repo
  relations
    define parent: [repo]
    define approved: [user]
    define blocked: [user]
    define writer: [user]
    define reader: [user] or triager or reader from parent
    define triager: writer
    define can_merge: writer and approved
    define can_push: writer but not blocked
    define can_ship: can_merge or approved
    define can_label: writer and triager
    define outsider: approved but not writer
`)
	follows, partly := g.BuiltOn("repo", "writer")
	assert.Equal(t, []string{"triager", "can_label", "reader"}, follows, "the nearest first")
	assert.Equal(t, []string{"can_merge", "can_push", "can_ship"}, partly)

	for name, at := range map[string][2]string{"nothing uses it": {"repo", "reader"}, "no such relation": {"repo", "x"}, "no such type": {"x", "writer"}} {
		follows, partly = g.BuiltOn(at[0], at[1])
		assert.Empty(t, follows, name)
		assert.Empty(t, partly, name)
	}
	follows, partly = Graph{}.BuiltOn("repo", "writer")
	assert.Empty(t, append(follows, partly...), "a graph without a model")
}
