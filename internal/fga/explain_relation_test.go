package fga

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/racetest"
)

// docModel is a "doc" type with these rules, next to "user".
func docModel(t *testing.T, rules ...string) Graph {
	t.Helper()
	return parseDSL(t, "model\n  schema 1.1\ntype user\ntype doc\n  relations\n    define "+strings.Join(rules, "\n    define ")+"\n")
}

func explain(t *testing.T, g Graph, typ, relation string) Explanation {
	t.Helper()
	e, ok := g.Explain(typ, relation)
	require.True(t, ok, "%s#%s", typ, relation)
	return e
}

// allSteps is every step of the tree, in the order it is read.
func allSteps(steps []Step) []Step {
	var out []Step
	for _, s := range steps {
		out = append(out, s)
		out = append(out, allSteps(s.Kids)...)
	}
	return out
}

func stepNames(steps []Step) []string {
	names := []string{}
	for _, s := range steps {
		name := s.Relation
		if s.From != "" {
			name += " from " + s.From
		}
		names = append(names, name)
	}
	return names
}

var (
	aUser      = Source{Type: "user"}
	teamMember = Source{Type: "team", Relation: "member"}
)

func TestExplainGithubReader(t *testing.T) {
	e := explain(t, sampleGraphs(t)["github"], "repo", "reader")

	assert.Equal(t, "repo", e.Type)
	assert.Equal(t, "reader", e.Relation)
	assert.True(t, e.Recursive)
	assert.Equal(t, weightRecursive, e.Weight)
	assert.Equal(t, "team#member", e.Cause)
	assert.Equal(t, []Source{aUser, teamMember}, e.Sources)
	assert.Zero(t, e.Needs)
	assert.Empty(t, e.Never)
	require.Equal(t, []string{"triager", "repo_reader from owner"}, stepNames(e.Steps))

	triager := e.Steps[0]
	assert.Equal(t, "repo", triager.Type)
	assert.Equal(t, []Source{aUser, teamMember}, triager.Sources)
	var chain []string
	for s := triager; ; s = s.Kids[0] {
		chain = append(chain, s.Relation)
		if len(s.Kids) == 0 {
			break
		}
	}
	assert.Equal(t, []string{"triager", "writer", "maintainer", "admin", "repo_admin"}, chain)

	inherited := e.Steps[1]
	assert.Equal(t, "organization", inherited.Type)
	assert.Equal(t, "owner", inherited.From)
	assert.False(t, inherited.Qualified)
	assert.Equal(t, []Source{aUser, {Type: "organization", Relation: "member"}}, inherited.Sources)
}

func TestExplainStopsWhereItComesBackToItself(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type folder
  relations
    define parent: [folder]
    define viewer: [user] or viewer from parent
`)
	e := explain(t, g, "folder", "viewer")
	require.Equal(t, []string{"viewer from parent"}, stepNames(e.Steps))
	assert.True(t, e.Steps[0].Again)
	assert.Empty(t, e.Steps[0].Kids)
	assert.Equal(t, "folder#viewer", e.Cause)
}

func TestExplainOpensARelationOutOnce(t *testing.T) {
	g := docModel(t, "a: [user]", "b: a", "c: a", "d: b or c")
	steps := allSteps(explain(t, g, "doc", "d").Steps)
	require.Equal(t, []string{"b", "a", "c", "a"}, stepNames(steps))
	assert.False(t, steps[1].Above)
	assert.Equal(t, []Source{aUser}, steps[1].Sources)
	assert.True(t, steps[3].Above)
	assert.False(t, steps[3].Again)
	assert.Empty(t, steps[3].Sources)
}

func TestExplainWhatAnAndNeeds(t *testing.T) {
	g := docModel(t,
		"a: [user]", "b: [user]", "c: [user]",
		"editor: [user]",
		"can_share: [user] and editor",
		"first: (a and b) or c",
		"second: a and (b or c)",
		"flat: (a and b) and c",
		"own: ([user] or a) and b",
	)

	share := explain(t, g, "doc", "can_share")
	assert.Equal(t, 2, share.Needs)
	assert.Empty(t, share.Sources)
	require.Len(t, share.Steps, 2)
	assert.Equal(t, Step{Sources: []Source{aUser}}, share.Steps[0])
	assert.Equal(t, "editor", share.Steps[1].Relation)

	first := explain(t, g, "doc", "first")
	assert.Zero(t, first.Needs)
	require.Equal(t, []string{"", "c"}, stepNames(first.Steps))
	assert.Equal(t, 2, first.Steps[0].Needs)
	assert.Equal(t, []string{"a", "b"}, stepNames(first.Steps[0].Kids))

	second := explain(t, g, "doc", "second")
	assert.Equal(t, 2, second.Needs)
	require.Equal(t, []string{"a", ""}, stepNames(second.Steps))
	assert.Zero(t, second.Steps[1].Needs)
	assert.Equal(t, []string{"b", "c"}, stepNames(second.Steps[1].Kids))

	assert.Equal(t, 3, explain(t, g, "doc", "flat").Needs)

	own := explain(t, g, "doc", "own")
	require.Len(t, own.Steps, 2)
	assert.Equal(t, []Source{aUser}, own.Steps[0].Kids[0].Sources)
}

// A step that leads to an "and" says so itself, for what a tuple can name there
// is not enough on its own.
func TestExplainAStepThatNeedsBoth(t *testing.T) {
	g := docModel(t, "editor: [user]", "can_share: [user] and editor", "can_see: can_share")
	steps := explain(t, g, "doc", "can_see").Steps
	require.Equal(t, []string{"can_share"}, stepNames(steps))
	assert.Equal(t, 2, steps[0].Needs)
	assert.Empty(t, steps[0].Sources)
	assert.Equal(t, []string{"", "editor"}, stepNames(steps[0].Kids))
}

func TestExplainButNot(t *testing.T) {
	g := docModel(t,
		"a: [user]", "b: [user]", "banned: [user]",
		"viewer: [user] but not banned",
		"two: a but not (b or banned)",
		"both: a but not (b and banned)",
		"loose: (a but not banned) or b",
		"ownloose: ([user] but not banned) or b",
		"above: viewer",
		"more: (both but not banned) or b",
		"same: (viewer but not banned) or b",
		"each: (a but not banned) and (b but not banned)",
	)

	viewer := explain(t, g, "doc", "viewer")
	assert.Equal(t, []Source{aUser}, viewer.Sources)
	assert.Empty(t, viewer.Steps)
	require.Equal(t, []string{"banned"}, stepNames(viewer.Never))
	assert.Equal(t, []Source{aUser}, viewer.Never[0].Sources)

	assert.Equal(t, []string{"b", "banned"}, stepNames(explain(t, g, "doc", "two").Never))
	assert.Equal(t, []string{"banned"}, stepNames(explain(t, g, "doc", "each").Never), "named once")

	both := explain(t, g, "doc", "both").Never
	require.Len(t, both, 1)
	assert.Equal(t, 2, both[0].Needs)

	// Under an "or" it is not true of the whole relation: the step says it.
	loose := explain(t, g, "doc", "loose")
	assert.Empty(t, loose.Never)
	assert.Equal(t, "banned", loose.Steps[0].Except)

	ownloose := explain(t, g, "doc", "ownloose")
	assert.Empty(t, ownloose.Sources)
	require.Equal(t, []string{"", "b"}, stepNames(ownloose.Steps))
	assert.Equal(t, "banned", ownloose.Steps[0].Except)
	assert.Equal(t, []Source{aUser}, ownloose.Steps[0].Sources)

	assert.Equal(t, "banned", explain(t, g, "doc", "above").Steps[0].Except)

	// What the step takes away itself and what is taken from it here.
	assert.Equal(t, "(b and banned) or banned", explain(t, g, "doc", "more").Steps[0].Except)
	assert.Equal(t, "banned", explain(t, g, "doc", "same").Steps[0].Except)
}

func TestExplainNamesTheTypeWhereFromCanMeanSeveral(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type folder
  relations
    define viewer: [user, user:*]
    define editor: [user]
type drive
  relations
    define viewer: [user]
    define owner: [user]
type doc
  relations
    define parent: [folder, drive]
    define viewer: viewer from parent
    define owner: owner from parent
`)
	viewer := explain(t, g, "doc", "viewer").Steps
	require.Len(t, viewer, 2)
	assert.Equal(t, []string{"folder", "drive"}, []string{viewer[0].Type, viewer[1].Type})
	assert.True(t, viewer[0].Qualified)
	assert.True(t, viewer[1].Qualified)
	assert.Equal(t, []Source{aUser, {Type: "user", Everyone: true}}, viewer[0].Sources)

	owner := explain(t, g, "doc", "owner").Steps
	require.Len(t, owner, 1)
	assert.Equal(t, "drive", owner[0].Type)
	assert.True(t, owner[0].Qualified)
}

func TestExplainSaysTheConditionOfASource(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type doc
  relations
    define friend: [user with office]

condition office(now: timestamp) {
  now > timestamp("2000-01-01T00:00:00Z")
}
`)
	assert.Equal(t, []Source{{Type: "user", Condition: "office"}}, explain(t, g, "doc", "friend").Sources)
}

func TestExplainUsedBy(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type folder
  relations
    define parent: [folder]
    define viewer: [user, folder#viewer] or viewer from parent
type team
  relations
    define member: [user]
type doc
  relations
    define parent: [folder]
    define banned: [team#member]
    define viewer: viewer from parent but not banned
    define can_see: viewer or viewer
    define also: [folder#viewer] or viewer from parent
`)
	used := func(typ, relation string) []RelationRef { return explain(t, g, typ, relation).UsedBy }

	assert.Equal(t, []RelationRef{{"doc", "also"}, {"doc", "viewer"}}, used("folder", "viewer"), "as x, as a userset, never itself")
	assert.Equal(t, []RelationRef{{"doc", "also"}, {"doc", "viewer"}}, used("doc", "parent"), "as y")
	assert.Equal(t, []RelationRef{{"doc", "viewer"}}, used("doc", "banned"), "what is taken away is used too")
	assert.Equal(t, []RelationRef{{"doc", "can_see"}}, used("doc", "viewer"), "once")
	assert.Equal(t, []RelationRef{{"doc", "banned"}}, used("team", "member"))
}

func TestExplainUsedByIsInOrderOfTypeThenName(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type team
  relations
    define member: [user]
type beta
  relations
    define ant: [team#member]
type alpha
  relations
    define zebra: [team#member]
    define yak: [team#member]
`)
	assert.Equal(t, []RelationRef{{"alpha", "yak"}, {"alpha", "zebra"}, {"beta", "ant"}}, explain(t, g, "team", "member").UsedBy)
}

func TestExplainCauseBehindFrom(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type folder
  relations
    define parent: [folder]
    define viewer: [user] or viewer from parent
type doc
  relations
    define parent: [folder]
    define viewer: viewer from parent
`)
	assert.Equal(t, "folder#viewer", explain(t, g, "doc", "viewer").Cause)
}

func TestPathTakesOnlyTheParentsThatHaveTheRelation(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type folder
  relations
    define viewer: [user]
type drive
  relations
    define owner: [user]
type doc
  relations
    define parent: [folder, drive]
    define owner: owner from parent
    define home: [user] or parent
`)
	path := g.Path("doc", "owner")
	for _, want := range []string{"doc#owner", "doc#parent", "drive#owner", "drive", "user"} {
		assert.True(t, path[want], want)
	}
	assert.False(t, path["folder"], "nothing comes from a folder")

	// Where the relation itself leads there, a folder does count.
	assert.True(t, g.Path("doc", "parent")["folder"])
	assert.True(t, g.Path("doc", "home")["folder"])
}

// The panel explains the relation under the cursor as it moves.
func TestExplainALongChainIsFast(t *testing.T) {
	for _, last := range []string{"[user]", "[user, doc#r900]"} {
		var rules []string
		for i := 1; i < 900; i++ {
			rules = append(rules, fmt.Sprintf("r%d: r%d", i, i+1))
		}
		g := docModel(t, append(rules, "r900: "+last)...)
		start := time.Now()
		e := explain(t, g, "doc", "r1")
		limit := 200 * time.Millisecond
		if racetest.Enabled {
			limit *= 10
		}
		assert.Less(t, time.Since(start), limit, last)
		assert.Equal(t, last != "[user]", e.Cause == "doc#r900", last)
	}
}

func TestExplainACircleOverThreeTypes(t *testing.T) {
	g := parseDSL(t, `model
  schema 1.1
type user
type a
  relations
    define x: [user, b#x]
type b
  relations
    define x: [c#x]
type c
  relations
    define x: [a#x]
`)
	e := explain(t, g, "a", "x")
	assert.Equal(t, "a#x", e.Cause)
	path := g.Path("a", "x")
	for _, want := range []string{"a#x", "b#x", "c#x", "a", "b", "c", "user"} {
		assert.True(t, path[want], want)
	}
}

func TestExplainUnknown(t *testing.T) {
	g := sampleGraphs(t)["github"]
	for _, unknown := range [][2]string{{"repo", "nope"}, {"nope", "x"}} {
		_, ok := g.Explain(unknown[0], unknown[1])
		assert.False(t, ok, unknown)
		assert.Empty(t, g.Path(unknown[0], unknown[1]))
	}
	_, ok := Graph{}.Explain("repo", "reader")
	assert.False(t, ok)
}

func TestPathIsWhatLeadsThere(t *testing.T) {
	path := sampleGraphs(t)["github"].Path("repo", "reader")
	for _, want := range []string{"repo#reader", "repo#triager", "repo#owner", "organization#repo_reader", "team#member", "user", "team", "organization"} {
		assert.True(t, path[want], want)
	}
	assert.False(t, path["repo"], "no tuple names a repo")
	assert.False(t, path["organization#repo_billing"])

	docs := parseDSL(t, docsModel).Path("document", "viewer")
	assert.True(t, docs["document#editor"])
	assert.True(t, docs["folder#viewer"])
	assert.False(t, docs["document#banned"])
	assert.False(t, docs["document#can_share"])
}

func TestExplainTheStressModelIsFast(t *testing.T) {
	g := ParseModel(stressModel(t))
	relations := 0
	for _, typ := range g.Types {
		relations += len(typ.Relations)
	}
	start := time.Now()
	for _, typ := range g.Types {
		for _, r := range typ.Relations {
			opened := 0
			for _, s := range allSteps(explain(t, g, typ.Name, r.Name).Steps) {
				if s.Relation != "" && !s.Above && !s.Again {
					opened++
				}
			}
			assert.LessOrEqual(t, opened, relations)
		}
	}
	limit := 10 * time.Second
	if racetest.Enabled {
		limit *= 10 // the detector makes everything several times slower
	}
	assert.Less(t, time.Since(start), limit)
}

// The rows of "Used by" are asked for again when one is opened, so their order
// may not change, even between names that sort as equal.
func TestUsedByKeepsItsOrder(t *testing.T) {
	g := docModel(t, "base: [user]", "level1: base", "level01: base", "level001: base")
	first := explain(t, g, "doc", "base")
	for range 100 {
		require.Equal(t, first, explain(t, g, "doc", "base"))
	}
}
