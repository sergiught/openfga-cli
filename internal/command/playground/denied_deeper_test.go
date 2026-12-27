package playground

import (
	"encoding/json"
	"testing"

	"github.com/openfga/language/pkg/go/transformer"
	openfga "github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
)

const deeperDSL = `model
  schema 1.1

type user

type team
  relations
    define member: [user, user with in_office_hours]

type folder
  relations
    define viewer: [user, user with in_office_hours]

type document
  relations
    define parent: [folder]
    define banned: [user]
    define owner: [user, user with in_office_hours]
    define approved: [user, user with in_office_hours]
    define paid: [user]
    define editor: [user, user with in_office_hours, team#member]
    define drafter: [user with in_office_hours] but not banned
    define can_publish: editor and approved
    define release: can_publish and owner
    define can_draft: drafter and approved
    define publisher: [user, user with in_office_hours] and editor and paid
    define exporter: (editor or viewer from parent) and paid
    define either: (editor and approved) or owner
    define inherit: viewer from parent
    define trimmed: (editor but not banned) and paid
    define nested: ((editor and approved) or owner) and paid
    define everyone: [user:* with in_office_hours]
    define grouped: [team#member with in_office_hours]
    define linked: [folder with in_office_hours]
    define by_all: everyone and paid
    define by_group: grouped and paid
    define by_link: viewer from linked and paid

condition in_office_hours(current_time: timestamp) {
  current_time < timestamp("2023-01-01T00:00:00Z")
}`

// deeperSays is what the card says about carl's denied question under
// deeperDSL.
func deeperSays(t *testing.T, rel string, keys ...openfga.TupleKey) string {
	t.Helper()
	m := deniedModel(t, [3]string{"user:carl", rel, "document:1"}, keys...)
	js, err := transformer.TransformDSLToJSON(deeperDSL)
	require.NoError(t, err)
	var am openfga.AuthorizationModel
	require.NoError(t, json.Unmarshal([]byte(js), &am))
	am.ID = "m1"
	m.graph, m.modelDSL = fga.ParseModel(&am), deeperDSL
	return sentence(m)
}

// carl is a tuple of user:carl on document:1.
func carl(rel string) openfga.TupleKey { return key3("user:carl", rel, "document:1") }

// timedKey is k under the condition.
func timedKey(k openfga.TupleKey) openfga.TupleKey {
	k.Condition = &openfga.RelationshipCondition{Name: "in_office_hours"}
	return k
}

func TestDeniedNamesTheConditionDeeper(t *testing.T) {
	parent := key3("folder:f", "parent", "document:1")
	const editor = "user:carl is an editor only while in_office_hours holds, and it does not. "
	for _, c := range []struct {
		name, rel string
		tuples    []openfga.TupleKey
		want      string
	}{
		{"one side of an and", "can_publish", []openfga.TupleKey{timedKey(carl("editor")), carl("approved")},
			editor + "can_publish needs editor."},
		{"an and inside an and", "release", []openfga.TupleKey{timedKey(carl("editor")), carl("approved"), carl("owner")},
			editor + "release needs can_publish."},
		{"a side that is a choice", "exporter", []openfga.TupleKey{timedKey(carl("editor")), carl("paid")},
			editor + "exporter needs (editor or viewer from parent)."},
		{"the side is the direct grant", "publisher", []openfga.TupleKey{timedKey(carl("publisher")), carl("editor"), carl("paid")},
			"user:carl is a publisher of document:1 only while in_office_hours holds. The condition is false for this Context."},
		{"on the parent, under an and", "exporter",
			[]openfga.TupleKey{parent, timedKey(key3("user:carl", "viewer", "folder:f")), carl("paid")},
			"user:carl is a viewer of folder:f only while in_office_hours holds, and it does not. " +
				"exporter needs (editor or viewer from parent)."},
		{"on the parent", "inherit", []openfga.TupleKey{parent, timedKey(key3("user:carl", "viewer", "folder:f"))},
			"user:carl is a viewer of folder:f only while in_office_hours holds. The condition is false for this Context."},
		{"in a group", "editor",
			[]openfga.TupleKey{key3("team:a#member", "editor", "document:1"), timedKey(key3("user:carl", "member", "team:a"))},
			"user:carl is a member of team:a only while in_office_hours holds. The condition is false for this Context."},
		// Another way is enough on its own, so the "and" is not said to be needed.
		{"one way of two", "either", []openfga.TupleKey{timedKey(carl("editor")), carl("approved")},
			"user:carl is an editor of document:1 only while in_office_hours holds. The condition is false for this Context."},
		// The "and" around the side is one way of two, so it is not needed.
		{"an and inside a choice", "nested", []openfga.TupleKey{timedKey(carl("editor")), carl("approved"), carl("paid")},
			"user:carl is an editor of document:1 only while in_office_hours holds. The condition is false for this Context."},
		// Neither condition is proven false, so neither is named.
		{"two conditions", "can_publish", []openfga.TupleKey{timedKey(carl("editor")), timedKey(carl("approved"))},
			"The check denies user:carl can_publish on document:1."},
		{"a ban deeper down", "can_draft", []openfga.TupleKey{timedKey(carl("drafter")), carl("approved"), carl("banned")},
			"The rule takes can_draft on document:1 away from user:carl: [user with in_office_hours] but not banned."},
		// The other side is missing for certain, the condition is not the news.
		{"one side missing, one under a condition", "can_publish", []openfga.TupleKey{timedKey(carl("editor"))},
			"user:carl does not have approved on document:1, and can_publish needs it: editor and approved."},
	} {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, deeperSays(t, c.rel, c.tuples...))
		})
	}
}

func TestDeniedNamesEveryMissingSide(t *testing.T) {
	// Something has to mention the document, or its spelling is asked about.
	other := key3("user:dan", "owner", "document:1")
	for _, c := range []struct {
		name, rel string
		tuples    []openfga.TupleKey
		want      string
	}{
		{"both", "can_publish", []openfga.TupleKey{other},
			"user:carl has neither editor nor approved on document:1. can_publish needs both."},
		{"all three", "publisher", []openfga.TupleKey{other},
			"user:carl has none of a publisher tuple, editor and paid on document:1. publisher needs all of them."},
		{"two of three", "publisher", []openfga.TupleKey{carl("publisher")},
			"user:carl has neither editor nor paid on document:1. publisher needs both."},
		{"a side that is a choice", "exporter", []openfga.TupleKey{other},
			"user:carl has neither (editor or viewer from parent) nor paid on document:1. exporter needs both."},
		{"one choice side alone", "exporter", []openfga.TupleKey{carl("paid")},
			"user:carl does not have (editor or viewer from parent) on document:1, and exporter needs it: " +
				"(editor or viewer from parent) and paid."},
		{"the direct side alone", "publisher", []openfga.TupleKey{carl("editor"), carl("paid")},
			"user:carl does not have a publisher tuple on document:1, and publisher needs it: " +
				"[user, user with in_office_hours] and editor and paid."},
		// A side with a "but not" of its own has no short name.
		{"a side without a name", "trimmed", []openfga.TupleKey{other},
			"user:carl does not meet the rule for trimmed on document:1: (editor but not banned) and paid."},
		{"one side without a name", "trimmed", []openfga.TupleKey{carl("paid")},
			"user:carl does not meet one side of the rule for trimmed on document:1: (editor but not banned) and paid."},
	} {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, deeperSays(t, c.rel, c.tuples...))
		})
	}
}

// The condition may sit on a tuple that is not the user's own: a public one, a
// group link or a parent link.
func TestDeniedNamesTheConditionOnTheTupleThatCarriesIt(t *testing.T) {
	everyone := timedKey(key3("user:*", "everyone", "document:1"))
	grouped := timedKey(key3("team:a#member", "grouped", "document:1"))
	linked := timedKey(key3("folder:f", "linked", "document:1"))
	member, viewer := key3("user:carl", "member", "team:a"), key3("user:carl", "viewer", "folder:f")
	const fails = " only while in_office_hours holds, and it does not. "
	const isFalse = " only while in_office_hours holds. The condition is false for this Context."
	for _, c := range []struct {
		name, rel string
		tuples    []openfga.TupleKey
		want      string
	}{
		{"public, under an and", "by_all", []openfga.TupleKey{everyone, carl("paid")},
			"Every user is an everyone of document:1" + fails + "by_all needs everyone."},
		{"public", "everyone", []openfga.TupleKey{everyone},
			"Every user is an everyone of document:1" + isFalse},
		{"group link, under an and", "by_group", []openfga.TupleKey{grouped, member, carl("paid")},
			"team:a#member is grouped of document:1" + fails + "by_group needs grouped."},
		{"group link", "grouped", []openfga.TupleKey{grouped, member},
			"team:a#member is grouped of document:1" + isFalse},
		{"parent link, under an and", "by_link", []openfga.TupleKey{linked, viewer, carl("paid")},
			"folder:f is linked of document:1" + fails + "by_link needs viewer from linked."},
		// Two conditions on one way: neither is proven false, and the side is
		// not said to be missing.
		{"group link and membership", "by_group", []openfga.TupleKey{grouped, timedKey(member), carl("paid")},
			"The check denies user:carl by_group on document:1."},
		{"parent link and grant", "by_link", []openfga.TupleKey{linked, timedKey(viewer), carl("paid")},
			"The check denies user:carl by_link on document:1."},
	} {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, deeperSays(t, c.rel, c.tuples...))
		})
	}
}
