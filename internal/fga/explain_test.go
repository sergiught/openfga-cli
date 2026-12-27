package fga

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// docsModel has every kind of rule a card has a word for.
const docsModel = `model
  schema 1.1
type user
type folder
  relations
    define viewer: [user]
type document
  relations
    define parent: [folder]
    define approved: [user]
    define banned: [user]
    define editor: [user]
    define viewer: ([user, user:*] or editor or viewer from parent) but not banned
    define can_share: [user] and editor
    define can_publish: editor and approved
`

func factNames(facts []Fact) []string {
	names := []string{}
	for _, f := range facts {
		names = append(names, f.Name)
	}
	return names
}

// factsOf is the facts of the relations of a lone "doc" type with these rules,
// by name.
func factsOf(t *testing.T, rules ...string) map[string]Fact {
	t.Helper()
	g := parseDSL(t, "model\n  schema 1.1\ntype user\ntype doc\n  relations\n    define "+strings.Join(rules, "\n    define ")+"\n")
	out := map[string]Fact{}
	for _, f := range g.Facts("doc") {
		out[f.Name] = f
	}
	return out
}

func TestFactsOrderLinksThenAssignableThenTheRest(t *testing.T) {
	github := sampleGraphs(t)["github"]
	assert.Equal(t, []string{"owner", "admin", "maintainer", "writer", "triager", "reader"}, factNames(github.Facts("repo")))

	docs := parseDSL(t, docsModel)
	assert.Equal(t, []string{"parent", "approved", "banned", "editor", "viewer", "can_share", "can_publish"}, factNames(docs.Facts("document")))

	assert.Nil(t, docs.Facts("nothing"))
}

func TestFactsSayHowARelationIsGiven(t *testing.T) {
	docs := parseDSL(t, docsModel)
	facts := map[string]Fact{}
	for _, f := range docs.Facts("document") {
		facts[f.Name] = f
	}

	viewer := facts["viewer"]
	assert.True(t, viewer.Assigned)
	assert.True(t, viewer.Implied)
	assert.True(t, viewer.Inherited)
	assert.True(t, viewer.Public)
	assert.Equal(t, "banned", viewer.Except)
	assert.Zero(t, viewer.Needs)

	assert.True(t, facts["can_share"].Assigned)
	assert.True(t, facts["can_share"].Implied)
	assert.Equal(t, 2, facts["can_share"].Needs)
	assert.False(t, facts["can_publish"].Assigned)
	assert.Equal(t, 2, facts["can_publish"].Needs)
}

func TestFactsClaimOnlyWhatIsAlwaysTrue(t *testing.T) {
	facts := factsOf(t,
		"a: [user]", "b: [user]", "c: [user]", "parent: [doc]",
		"all: a and b and c",
		"nested: (a and b) and c",
		"either: (a and b) or c",
		"loose: (a but not b) or c",
		"far: a but not b from parent",
		"two: a but not (b or c)",
		"twice: (a but not b) but not c",
		"own: [user] but not (b and c)",
		"inside: (a but not b) and c",
		"both: (a but not b) and (c but not b)",
		"each: (a but not (b or c)) and (c but not (b or c))",
	)
	assert.Equal(t, 3, facts["all"].Needs)
	assert.Equal(t, 3, facts["nested"].Needs)
	assert.Zero(t, facts["either"].Needs)
	assert.Empty(t, facts["loose"].Except)
	assert.Equal(t, "b from parent", facts["far"].Except)
	assert.Equal(t, "b or c", facts["two"].Except)
	assert.Equal(t, "b or c", facts["twice"].Except)
	assert.Equal(t, "b and c", facts["own"].Except)
	assert.Equal(t, 2, facts["inside"].Needs)
	assert.Equal(t, "b", facts["inside"].Except)
	assert.Equal(t, "b", facts["both"].Except, "the same part is named once")
	assert.Equal(t, "b or c", facts["each"].Except, "and needs no brackets then")
}

func TestFactsLeaveOutWhatIsTakenAway(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type doc
  relations
    define parent: [doc]
    define a: [user]
    define direct: [user, user:*, user with office] but not a
    define other: a but not (a or a from parent)

condition office(now: timestamp) {
  now > timestamp("2000-01-01T00:00:00Z")
}
`)
	// The language writes "[...]" first only; the API takes it anywhere, so the
	// two sides are turned round here to get "a but not [...]".
	rule, _ := g.Rule("doc", "direct")
	rule.Difference.Base, rule.Difference.Subtract = rule.Difference.Subtract, rule.Difference.Base
	facts := map[string]Fact{}
	for _, f := range g.Facts("doc") {
		facts[f.Name] = f
	}
	direct := facts["direct"]
	assert.Equal(t, "[user, user:*, user with office]", direct.Except)
	assert.False(t, direct.Assigned)
	assert.False(t, direct.Public)
	assert.False(t, direct.Condition)
	assert.True(t, direct.Implied)

	other := facts["other"]
	assert.False(t, other.Inherited)
	assert.Equal(t, "a or a from parent", other.Except)
}

func TestFactsOfAssignableRelations(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type doc
  relations
    define friend: [doc#friend, user with office]

condition office(now: timestamp) {
  now > timestamp("2000-01-01T00:00:00Z")
}
`)
	friend := g.Facts("doc")[0]
	assert.True(t, friend.Condition)
	assert.True(t, friend.OwnType)
	assert.False(t, friend.Public)
}

func TestFactsKeepNumbersInOrderAndEndOnACircle(t *testing.T) {
	var rules, want []string
	for i := 1; i <= 12; i++ {
		want = append(want, fmt.Sprintf("rel%d", i))
		rules = append(rules, fmt.Sprintf("rel%d: [user]", i))
	}
	g := parseDSL(t, "model\n  schema 1.1\ntype user\ntype doc\n  relations\n    define "+strings.Join(rules, "\n    define ")+"\n")
	assert.Equal(t, want, factNames(g.Facts("doc")))

	circle := parseDSL(t, "model\n  schema 1.1\ntype user\ntype doc\n  relations\n    define a: b\n    define b: a\n")
	assert.Equal(t, []string{"a", "b"}, factNames(circle.Facts("doc")))

	// "a" is not on the circle, it only waits for it.
	behind := parseDSL(t, "model\n  schema 1.1\ntype user\ntype doc\n  relations\n    define a: b\n    define b: c\n    define c: b\n")
	assert.Equal(t, []string{"b", "a", "c"}, factNames(behind.Facts("doc")))
}

func TestFactsWeighWhatTheCardsWeigh(t *testing.T) {
	for name, g := range sampleGraphs(t) {
		for _, typ := range g.Types {
			facts := g.Facts(typ.Name)
			require.Len(t, facts, len(typ.Relations), name)
			for _, r := range typ.Relations {
				for _, f := range facts {
					if f.Name == r.Name {
						assert.Equal(t, r.Weight, f.Weight, "%s %s#%s", name, typ.Name, r.Name)
						assert.Equal(t, r.Recursive, f.Recursive, "%s %s#%s", name, typ.Name, r.Name)
					}
				}
			}
		}
	}
}
