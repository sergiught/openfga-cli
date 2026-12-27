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
	assert.Equal(t, []string{"both", "poster", "viewer", "public_viewer"}, g.TakesAway("doc", "banned"),
		"through blocked too, and not where banned is only one side of an \"and\"")
	assert.Equal(t, []string{"poster"}, g.TakesAway("doc", "spammer"))
	assert.Empty(t, g.TakesAway("doc", "editor"), "what only grants")
	assert.Empty(t, g.TakesAway("x", "banned"))
	assert.Empty(t, Graph{}.TakesAway("doc", "banned"), "a graph without a model")
}
