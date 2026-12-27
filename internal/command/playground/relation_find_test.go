package playground

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
)

func rowTitles(cmds []paletteCmd) []string {
	var out []string
	for _, c := range cmds {
		out = append(out, c.title)
	}
	return out
}

func TestSlashInModelFindsTypesAndRelations(t *testing.T) {
	m := press(t, githubOpen(t, 141, 38), "/")
	require.NotNil(t, m.pal)
	screen := seen(m)
	assert.Contains(t, screen, "Type or relation")
	assert.Contains(t, screen, "Find in the model")
	rows := rowTitles(m.paletteRows())
	assert.Contains(t, rows, "user")
	assert.Contains(t, rows, "team#member")
	for _, r := range m.paletteRows() {
		assert.Equal(t, findGroup, r.group, r.title)
	}

	m = typeIn(t, m, "read")
	assert.Equal(t, "repo#reader", m.paletteRows()[0].title)
	m = press(t, m, "enter")
	assert.Nil(t, m.pal)
	assert.Contains(t, seen(m), "repo#reader ╱")
	assertWalkedInView(t, m)
}

func TestFindSaysWhenNothingMatches(t *testing.T) {
	m := typeIn(t, press(t, githubOpen(t, 141, 38), "/"), "zzz")
	assert.Empty(t, m.paletteRows())
	assert.Contains(t, seen(m), "No type or relation matches.")
	assert.NotContains(t, seen(m), "No command")
	m = press(t, m, "enter")
	assert.NotNil(t, m.pal, "nothing to open")
	assert.Nil(t, press(t, m, "esc").pal)
}

func TestFindSelectsATypeWithoutRelations(t *testing.T) {
	m := typeIn(t, press(t, readerOpen(t, 141, 38), "/"), "user")
	m = press(t, m, "enter")
	assert.Equal(t, "user", m.graphSel)
	assert.False(t, m.relationOpen(), "it has none to explain")
	assert.Contains(t, seen(m), "user has no relations.")
}

func TestFindingATypeOpensItsFirstRelation(t *testing.T) {
	m := press(t, typeIn(t, press(t, githubOpen(t, 141, 38), "/"), "team"), "enter")
	assert.Equal(t, "team", m.graphSel)
	require.True(t, m.relationOpen())
	assert.Equal(t, m.graph.Facts("team")[0].Name, m.rel.rel)
}

func TestCommandBarFindsRelationsAfterItsCommands(t *testing.T) {
	m := press(t, githubOpen(t, 141, 38), "4")
	m.tuples = []openfga.Tuple{{Key: openfga.TupleKey{User: "user:anne", Relation: "reader", Object: "repo:a"}}}
	m = searching(t, m, "re")
	var groups []string
	for _, r := range m.paletteRows() {
		if len(groups) == 0 || groups[len(groups)-1] != r.group {
			groups = append(groups, r.group)
		}
	}
	at := slices.Index(groups, findGroup)
	require.Positive(t, at, "commands first: %v", groups)
	assert.Equal(t, tupleGroup, groups[at+1], "right before the tuples, whichever commands trail them: %v", groups)

	// From another section and out of the cost view, it is the diagram that shows it.
	m = pressAll(t, githubOpen(t, 141, 38), "v", "4")
	m = press(t, searching(t, m, "repo#reader"), "enter")
	assert.Equal(t, secModel, m.section)
	assert.Zero(t, m.graphView)
	assert.Contains(t, seen(m), "repo#reader ╱")
	assertWalkedInView(t, m)
}

func TestCommandBarSaysHowManyRelationsItLeavesOut(t *testing.T) {
	m := searching(t, loadedModel(t, manyRelations(3, 10)), "rel0")
	n := 0
	for _, it := range m.paletteRows() {
		if it.group == findGroup {
			n++
		}
	}
	assert.Equal(t, 30, n)
	assert.Equal(t, findRowsShown, strings.Count(seen(m), "#rel0"))
	assert.Contains(t, seen(m), "22 more types and relations match: type more")
}

func TestFindSaysThatEnterOpens(t *testing.T) {
	m := press(t, githubOpen(t, 141, 38), "/")
	assert.Contains(t, statusRow(m), "↵ open")
	assert.NotContains(t, statusRow(m), "↵ run")
}

func TestFindIsNamedAndOnlyOnTheDiagram(t *testing.T) {
	m := githubOpen(t, 141, 38)
	assert.Contains(t, statusRow(m), "/ find")
	assert.True(t, inHelp(m, "/"))
	assert.Contains(t, statusRow(readerOpen(t, 200, 49)), "/ find")
	_, ok := paletteRow(m, "Find a type or relation")
	assert.True(t, ok)

	cost := press(t, m, "v")
	assert.NotContains(t, statusRow(cost), "/ find")
	assert.Nil(t, press(t, cost, "/").pal)
}

func TestCostViewKeepsTheTypeOfTheOpenRelation(t *testing.T) {
	m := press(t, readerOpen(t, 141, 38), "v")
	assert.Equal(t, "repo", m.costFrom)
	m = press(t, m, "v")
	assert.Equal(t, "repo", m.graphSel)
	assert.False(t, m.relationOpen())
}

// manyRelations is a model of n types with each relations.
func manyRelations(n, each int) fga.Graph {
	defs := []openfga.TypeDefinition{{Type: "user"}}
	for i := range n {
		d := openfga.TypeDefinition{Type: fmt.Sprintf("type%02d", i), Relations: map[string]openfga.Userset{}, Metadata: &openfga.Metadata{Relations: map[string]openfga.RelationMetadata{}}}
		for j := range each {
			name := fmt.Sprintf("rel%02d", j)
			d.Relations[name] = openfga.This()
			d.Metadata.Relations[name] = openfga.RelationMetadata{DirectlyRelatedUserTypes: []openfga.RelationReference{openfga.DirectType("user")}}
		}
		defs = append(defs, d)
	}
	return fga.ParseModel(&openfga.AuthorizationModel{SchemaVersion: "1.1", TypeDefinitions: defs})
}

func TestFindAnswersQuicklyInALargeModel(t *testing.T) {
	m := loadedModel(t, manyRelations(58, 16)) // 928 relations
	m.section = secModel
	m.openFind()
	best := time.Hour
	for _, r := range "rel" {
		start := time.Now()
		nm, _ := m.Update(key(string(r)))
		m = nm.(Model)
		m.View()
		best = min(best, time.Since(start))
	}
	// Five times the aim, for a loaded machine and the race detector.
	assert.Less(t, best, 250*time.Millisecond)
	t.Logf("a letter took %v", best)
}
