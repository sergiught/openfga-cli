package fga

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTakesAwayNamesTheRelationsThatExclude(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type doc
  relations
    define banned: [user]
    define spammer: [user]
    define blocked: banned or spammer
    define paid: [user]
    define editor: [user]
    define viewer: (editor but not banned) or paid
    define public_viewer: [user:*] but not banned
    define poster: editor but not blocked
    define free: editor but not (banned and paid)
    define both: (editor but not banned) and paid
`)
	whole, partly := g.TakesAway("doc", "banned")
	assert.Equal(t, []string{"both", "poster", "public_viewer"}, whole,
		"through blocked too, and not where banned is only one side of an \"and\"")
	assert.Equal(t, []string{"viewer"}, partly, "paid still gives viewer")
	whole, partly = g.TakesAway("doc", "spammer")
	assert.Equal(t, []string{"poster"}, whole)
	assert.Empty(t, partly)
	none := func(typ, relation string, g Graph, msg string) {
		whole, partly := g.TakesAway(typ, relation)
		assert.Empty(t, append(whole, partly...), msg)
	}
	none("doc", "editor", g, "what only grants")
	none("x", "banned", g, "no such type")
	none("doc", "banned", Graph{}, "a graph without a model")
}

// A relation is taken away whole only where no other way to it is left.
func TestTakesAwayTellsAWholeRuleFromOneWayToIt(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type doc
  relations
    define banned: [user]
    define paid: [user]
    define editor: [user]
    define one_way: (editor but not banned) or paid
    define every_way: (editor but not banned) or (paid but not banned)
    define own: editor but not banned
    define one_side: (editor but not banned) and paid
`)
	whole, partly := g.TakesAway("doc", "banned")
	assert.Equal(t, []string{"own", "one_side", "every_way"}, whole)
	assert.Equal(t, []string{"one_way"}, partly)
}
