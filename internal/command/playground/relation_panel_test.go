package playground

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
)

const panelDocsModel = `model
  schema 1.1

type user

type group
  relations
    define member: [user, group#member]

type folder
  relations
    define parent: [folder]
    define owner: [user]
    define viewer: [user, user:*, group#member] or owner or viewer from parent

type document
  relations
    define parent: [folder]
    define approved: [user]
    define banned: [user]
    define editor: [user, user with in_office_hours, group#member with in_office_hours]
    define viewer: ([user, user:*] or editor or viewer from parent) but not banned
    define can_share: [user] and editor
    define can_publish: editor and approved

condition in_office_hours(hour: int) {
  hour >= 9 && hour < 17
}
`

func explainRelation(t *testing.T, dsl, typ, relation string) fga.Explanation {
	t.Helper()
	js, err := transformer.TransformDSLToJSON(dsl)
	require.NoError(t, err)
	var model openfga.AuthorizationModel
	require.NoError(t, json.Unmarshal([]byte(js), &model))
	e, ok := fga.ParseModel(&model).Explain(typ, relation)
	require.True(t, ok, "%s#%s", typ, relation)
	return e
}

func githubModel(t *testing.T) string {
	t.Helper()
	dsl, err := os.ReadFile("../../sandbox/samples/github/model.fga")
	require.NoError(t, err)
	return string(dsl)
}

// plainRows is the rows as a person reads them without colour.
func plainRows(rows []panelRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = strings.TrimRight(ansi.Strip(r.text), " ")
	}
	return out
}

func leads(rows []panelRow) (to []string) {
	for _, r := range rows {
		if r.to != "" {
			to = append(to, r.to)
		}
	}
	return to
}

func TestRelationRowsOfARepositoryReader(t *testing.T) {
	rows := relationRows(explainRelation(t, githubModel(t), "repo", "reader"), 42, 30, -1)

	assert.Equal(t, []string{
		"∞ grows with your data       team#member ↻",
		"",
		"A tuple can give it to",
		"← user",
		"← team#member",
		"",
		"It also comes with",
		"├ = triager              user, team#member",
		"│ └ = writer             user, team#member",
		"│   ├ = maintainer       user, team#member",
		"│   │ └ = admin          user, team#member",
		"│   │   └ ⇡ repo_admin from owner",
		"│   │            user, organization#member",
		"│   └ ⇡ repo_writer from owner",
		"│                user, organization#member",
		"└ ⇡ repo_reader from owner",
		"                 user, organization#member",
	}, plainRows(rows))
	assert.Equal(t, []string{
		"team#member", "team#member", "repo#triager", "repo#writer", "repo#maintainer", "repo#admin",
		"organization#repo_admin", "organization#repo_writer", "organization#repo_reader",
	}, leads(rows))
}

func TestRelationRowsOfADocumentViewer(t *testing.T) {
	rows := relationRows(explainRelation(t, panelDocsModel, "document", "viewer"), 42, 30, -1)

	assert.Equal(t, []string{
		"∞ grows with your data     folder#viewer ↻",
		"",
		"A tuple can give it to",
		"← user",
		"← every user                        user:*",
		"",
		"It also comes with",
		"├ = editor                            user",
		"│                  user if in_office_hours",
		"│          group#member if in_office_hours",
		"└ ⇡ viewer from parent",
		"  │         user, every user, group#member",
		"  ├ = owner                           user",
		"  └ ⇡ viewer from parent      and so on up",
		"",
		"But never with",
		"└ banned                              user",
	}, plainRows(rows))
	assert.Equal(t, []string{
		"folder#viewer", "document#editor", "folder#viewer", "folder#owner", "folder#viewer", "document#banned",
	}, leads(rows))
}

func TestRelationRowsFirstRowSaysTheCost(t *testing.T) {
	const dsl = `model
  schema 1.1
type user
type org
  relations
    define member: [user]
type doc
  relations
    define org: [org]
    define owner: [user]
    define reader: member from org
`
	first := func(typ, relation string) string {
		return plainRows(relationRows(explainRelation(t, dsl, typ, relation), 42, 30, -1))[0]
	}
	assert.Equal(t, "◦ cheap, 1 lookup", first("doc", "owner"))
	assert.Equal(t, "◉ moderate, 2 lookups in a row", first("doc", "reader"))

	costly := relationRows(fga.Explanation{Type: "doc", Relation: "x", Weight: 4}, 42, 30, -1)
	assert.Equal(t, []string{"● costly, 4 lookups in a row"}, plainRows(costly))

	// The cause goes below the cost when both do not fit on a row.
	narrow := relationRows(explainRelation(t, githubModel(t), "repo", "reader"), 30, 30, -1)
	assert.Equal(t, []string{"∞ grows with your data", "                 team#member ↻"}, plainRows(narrow)[:2])
}

func TestRelationRowsNameGroupsAndRepeats(t *testing.T) {
	const dsl = `model
  schema 1.1
type user
type doc
  relations
    define a: [user]
    define b: [user]
    define c: [user]
    define both: a and b
    define every: [user] and b and c
    define either: (a or b) and c
    define mixed: c or (a and b)
    define twice: both or a
    define but: a or (b but not c)
`
	rows := func(relation string) []string {
		e := explainRelation(t, dsl, "doc", relation)
		e.UsedBy = nil
		return plainRows(relationRows(e, 42, 0, -1))[2:]
	}
	assert.Equal(t, []string{
		"It needs both",
		"├ = a                                 user",
		"└ = b                                 user",
	}, rows("both"))
	assert.Equal(t, []string{
		"It needs all of",
		"├ ← user",
		"├ = b                                 user",
		"└ = c                                 user",
	}, rows("every"))
	assert.Equal(t, []string{
		"It needs both",
		"├ any of these",
		"│ ├ = a                               user",
		"│ └ = b                               user",
		"└ = c                                 user",
	}, rows("either"))
	assert.Equal(t, []string{
		"It comes with",
		"├ = c                                 user",
		"└ needs both",
		"  ├ = a                               user",
		"  └ = b                               user",
	}, rows("mixed"))
	assert.Equal(t, []string{
		"It comes with",
		"├ = both                        needs both",
		"│ ├ = a                               user",
		"│ └ = b                               user",
		"└ = a                             as above",
	}, rows("twice"))
	assert.Equal(t, []string{
		"It comes with",
		"├ = a                                 user",
		"└ = b except c                        user",
	}, rows("but"))
}

func TestRelationRowsFitTheirWidth(t *testing.T) {
	const long = `model
  schema 1.1
type user
type organisation_with_a_long_name
  relations
    define member_with_a_very_long_name: [user with during_the_office_hours_only, organisation_with_a_long_name#member_with_a_very_long_name]
type doc
  relations
    define parent: [organisation_with_a_long_name]
    define banned_from_this_document: [user]
    define viewer: [user:*, organisation_with_a_long_name#member_with_a_very_long_name] or (member_with_a_very_long_name from parent but not banned_from_this_document)
condition during_the_office_hours_only(hour: int) {
  hour >= 9
}
`
	cases := []fga.Explanation{
		explainRelation(t, long, "doc", "viewer"),
		explainRelation(t, githubModel(t), "repo", "reader"),
		explainRelation(t, panelDocsModel, "document", "viewer"),
	}
	for _, e := range cases {
		for _, w := range []int{30, 42, 78} {
			for _, r := range relationRows(e, w, 40, 0) {
				assert.LessOrEqual(t, ansi.StringWidth(r.text), w, "%s at %d: %q", e.Type, w, ansi.Strip(r.text))
			}
		}
	}

	// Sources that do not fit at the right go to rows below, under the name.
	assert.Equal(t, []string{
		"It also comes with",
		"├ = editor                      user",
		"│            user if in_office_hours",
		"│    group#member if in_office_hours",
	}, plainRows(relationRows(cases[2], 36, 40, -1))[7:11])

	// One that does not fit a row of its own wraps, so nothing of it is lost.
	narrow := strings.Join(plainRows(relationRows(cases[2], 30, 40, -1)), "\n")
	assert.NotContains(t, narrow, "…")
	assert.Contains(t, narrow, " group#member if\n")
}

func TestRelationRowsListWhoUsesTheRelation(t *testing.T) {
	e := fga.Explanation{Type: "doc", Relation: "owner", Weight: 1, UsedBy: []fga.RelationRef{{Type: "folder", Relation: "owner"}}}
	for i := range 7 {
		e.UsedBy = append(e.UsedBy, fga.RelationRef{Type: "doc", Relation: "r" + strconv.Itoa(i)})
	}
	at := func(height int) []panelRow { return relationRows(e, 42, height, -1) }

	// The cost row, a blank one and the heading leave three rows.
	assert.Equal(t, []string{"◦ cheap, 1 lookup", "", "Used by", "  folder#owner", "  r0", "  6 more"}, plainRows(at(6)))
	assert.Equal(t, []string{"folder#owner", "doc#r0"}, leads(at(6)))
	assert.Len(t, at(30), 11)
	// With no room left it is under the fold, where the panel scrolls to.
	least := []string{"◦ cheap, 1 lookup", "", "Used by", "  folder#owner", "  7 more"}
	assert.Equal(t, least, plainRows(at(1)))
	assert.Equal(t, least, plainRows(at(3)))
	e.UsedBy = e.UsedBy[:1]
	assert.Equal(t, least[:4], plainRows(at(1)))
}

func TestRelationRowsTakeAnExceptFromEverySource(t *testing.T) {
	e := explainRelation(t, `model
  schema 1.1
type user
type employee
type group
  relations
    define member: [user]
    define a: [user]
    define b: [user]
    define g: ([user, group#member, employee:*] but not b) or a
`, "group", "g")
	assert.Equal(t, []string{
		"It comes with",
		"├ ← user",
		"│   group#member",
		"│   every employee",
		"│   except b",
		"└ = a                                 user",
	}, plainRows(relationRows(e, 42, 30, -1))[2:8])
}

func TestRelationRowsMakeNamesSafeToShow(t *testing.T) {
	evil := "a\x1b]0;x\x07b\u202ec"
	e := fga.Explanation{
		Type: "doc", Relation: "v", Cause: evil + "#" + evil, Weight: 1, Recursive: true,
		Sources: []fga.Source{{Type: evil, Relation: evil, Condition: evil}},
		Steps:   []fga.Step{{Type: evil, Relation: evil, From: evil, Qualified: true, Except: evil, Sources: []fga.Source{{Type: evil, Everyone: true}}}},
		UsedBy:  []fga.RelationRef{{Type: evil, Relation: evil}},
	}
	text := strings.Join(plainRows(relationRows(e, 78, 30, -1)), "\n")
	assert.NotContains(t, text, "\x1b")
	assert.NotContains(t, text, "\x07")
	assert.NotContains(t, text, "\u202e")
	assert.Contains(t, text, "ab<U+202E>c")
}

func TestRelationRowsShowTheChosenRow(t *testing.T) {
	e := explainRelation(t, panelDocsModel, "document", "viewer")
	plain := relationRows(e, 42, 30, -1)
	chosen := relationRows(e, 42, 30, 1) // = editor, with its two rows of sources
	require.Len(t, chosen, len(plain))

	fill, _, _ := strings.Cut(style.TintRows("x", 1, style.SelectionTint(true)), "x")
	for i, r := range chosen {
		if i >= 7 && i <= 9 {
			assert.True(t, strings.HasPrefix(r.text, fill), "row %d has the fill", i)
			assert.Equal(t, 42, ansi.StringWidth(r.text), "row %d is filled to the edge", i)
			continue
		}
		assert.Equal(t, plain[i].text, r.text, "row %d", i)
	}
}

func TestRelationRowsKeepEverySourceOfATupleInAGroup(t *testing.T) {
	const dsl = `model
  schema 1.1
type user
type department
  relations
    define member: [user]
type doc
  relations
    define approved: [user]
    define viewer: [user, department#member] and approved
`
	rows := relationRows(explainRelation(t, dsl, "doc", "viewer"), 24, 30, -1)
	assert.Equal(t, []string{
		"It needs both",
		"├ ← user",
		"│   department#member",
		"└ = approved        user",
	}, plainRows(rows)[2:])
	assert.Equal(t, []string{"department#member", "doc#approved"}, leads(rows))
}
