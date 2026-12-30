package playground

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/sergiught/openfga-cli/internal/fga"
)

const panelLongSources = `model
  schema 1.1
type user
type engineering_department
  relations
    define member: [user]
type organization
  relations
    define repository_administrator: [user]
type doc
  relations
    define approved: [user]
    define direct: [organization#repository_administrator with business_hours_only]
    define viewer: [user, engineering_department#member with business_hours_only, organization#repository_administrator with business_hours_only] and approved
condition business_hours_only(hour: int) {
  hour >= 9
}
`

func TestRelationRowsWrapALongSourceOfATupleInAGroup(t *testing.T) {
	rows := relationRows(explainRelation(t, panelLongSources, "doc", "viewer"), 42, 0, -1)

	assert.Equal(t, []string{
		"It needs both",
		"├ ← user",
		"│   engineering_department#member if",
		"│   business_hours_only",
		"│   organization#repository_administrator",
		"│   if business_hours_only",
		"└ = approved                          user",
	}, plainRows(rows)[2:])
	assert.Equal(t, []string{
		"engineering_department#member", "organization#repository_administrator", "doc#approved",
	}, leads(rows))
}

func TestRelationRowsWrapALongDirectSource(t *testing.T) {
	rows := relationRows(explainRelation(t, panelLongSources, "doc", "direct"), 30, 0, -1)

	assert.Equal(t, []string{
		"A tuple can give it to",
		"← organization#",
		"  repository_administrator",
		"  if business_hours_only",
	}, plainRows(rows)[2:])
	assert.Equal(t, []string{"organization#repository_administrator"}, leads(rows))

	// A condition too long for a row of its own wraps as well.
	long := fga.Explanation{Type: "doc", Relation: "v", Weight: 1, Sources: []fga.Source{
		{Type: "user", Everyone: true, Condition: "only_during_the_office_hours_of_the_week"},
	}}
	text := strings.Join(plainRows(relationRows(long, 30, 0, -1)), "\n")
	assert.NotContains(t, text, "…")
	assert.Contains(t, text, "user:*")
	assert.Contains(t, strings.ReplaceAll(text, "\n  ", ""), "only_during_the_office_hours_of_the_week")
}

// A group's own tuple has a row for each source, so that each can be followed.
func TestRelationRowsLeadFromEverySourceOfATupleInAGroup(t *testing.T) {
	const dsl = `model
  schema 1.1
type user
type team
  relations
    define member: [user]
type doc
  relations
    define approved: [user]
    define viewer: [user, team#member] and approved
`
	rows := relationRows(explainRelation(t, dsl, "doc", "viewer"), 42, 0, 0)

	assert.Equal(t, []string{
		"It needs both",
		"├ ← user",
		"│   team#member",
		"└ = approved                          user",
	}, plainRows(rows)[2:])
	assert.Equal(t, []string{"team#member", "doc#approved"}, leads(rows))

	// What is taken away is taken from every source, so it has its own row.
	e := fga.Explanation{Type: "doc", Relation: "v", Weight: 1, Needs: 2, Steps: []fga.Step{{
		Sources: []fga.Source{{Type: "user"}, {Type: "team", Relation: "member"}}, Except: "banned",
	}}}
	assert.Equal(t, []string{"└ ← user", "    team#member", "    except banned"}, plainRows(relationRows(e, 42, 0, -1))[3:])
}

func TestRelationRowsWrapALongStep(t *testing.T) {
	step := fga.Step{Type: "organization", Relation: "repository_administrator", From: "owner", Qualified: true}
	for range 3 {
		step = fga.Step{Type: "doc", Relation: "a", Kids: []fga.Step{step}}
	}
	e := fga.Explanation{Type: "doc", Relation: "v", Weight: 1, Steps: []fga.Step{step}}
	rows := relationRows(e, 42, 0, -1)

	assert.Equal(t, []string{
		"└ = a",
		"  └ = a",
		"    └ = a",
		"      └ ⇡ organization#",
		"          repository_administrator",
		"          from owner",
	}, plainRows(rows)[3:])
	assert.Equal(t, []string{"doc#a", "doc#a", "doc#a", "organization#repository_administrator"}, leads(rows))

	// The from alone moves down when the name fits.
	e.Steps = []fga.Step{{Type: "organization", Relation: "repo_admin", From: "owner", Qualified: true}}
	assert.Equal(t, []string{"└ ⇡ organization#repo_admin", "    from owner"}, plainRows(relationRows(e, 30, 0, -1))[3:])
}
