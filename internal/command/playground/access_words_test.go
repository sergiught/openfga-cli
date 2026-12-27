package playground

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/language/pkg/go/transformer"
	openfga "github.com/sergiught/go-openfga/openfga"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/fga"
)

// A public tuple is about its own type only.
func TestAPublicTupleNamesTheTypeItCovers(t *testing.T) {
	path := accessPath{nodes: []pathNode{{ref: "employee:*"}, {ref: "document:1", rels: []string{"open"}}}}
	q := [3]string{"employee:zed", "open", "document:1"}
	assert.Equal(t, "Every employee has this: employee:* open document:1.", pathWords(path, q))

	path.added = true
	assert.Equal(t, "With the tuples you added, employee:* open document:1 counts for every employee.", pathWords(path, q))

	path.nodes[0].conditional = true
	assert.Equal(t, "employee:* open document:1 counts for every employee, but a condition on the way has to hold.", pathWords(path, q))

	parent := accessPath{nodes: []pathNode{{ref: "employee:*"}, {ref: "folder:f", rels: []string{"viewer"}},
		{ref: "document:1", rels: []string{"viewer"}, via: "parent"}}}
	assert.Contains(t, pathWords(parent, [3]string{"employee:*", "viewer", "document:1"}),
		"folder:f is the parent of document:1, and every employee is a viewer of folder:f.")
}

// The tree lists a group and not who is in it, so it cannot say that the user
// is in none of them.
func TestDeniedWhyWithAGroupDoesNotSayTheUserIsInNone(t *testing.T) {
	tree := readerTree(&fga.ResNode{Name: "document:roadmap#reader", Users: []string{"team:a#member"}})
	seen := plainView(deniedWhy(t, 141, 38, tree, false))
	assert.Contains(t, seen, "None of these branches gives user:zed reader.")
	assert.NotContains(t, seen, "is in none of these")
}

// Where the first side fails by itself, the check stays denied without the "but
// not", so that is not what keeps the user out.
func TestDeniedWhyBlamesAButNotOnlyWhereItDecides(t *testing.T) {
	const name = "document:roadmap#reader"
	side := func(granted bool, rel string) *fga.ResNode {
		return &fga.ResNode{Name: name, Computed: "document:roadmap#" + rel, Granted: granted}
	}
	listed := func() *fga.ResNode { return &fga.ResNode{Name: name, Users: []string{"user:zed"}} }
	op := func(op fga.ResOp, kids ...*fga.ResNode) *fga.ResNode {
		return &fga.ResNode{Name: name, Op: op, Children: kids}
	}
	for want, bases := range map[string][]*fga.ResNode{
		"None of these branches gives user:zed reader.": {
			op(fga.ResIntersection, side(true, "a"), side(false, "b")),
			op(fga.ResIntersection, listed(), side(false, "b")),
			op(fga.ResUnion, side(false, "a"), side(false, "b")),
			op(fga.ResExclusion, listed(), side(true, "b")),
		},
		// The tuple is there, and its condition may hold.
		"banned keeps reader from user:zed.": {
			listed(),
			op(fga.ResIntersection, side(true, "a"), listed()),
			op(fga.ResUnion, side(false, "a"), listed()),
			op(fga.ResExclusion, listed(), side(false, "b")),
		},
	} {
		for _, base := range bases {
			tree := op(fga.ResExclusion, base, side(true, "banned"))
			assert.Contains(t, plainView(deniedWhy(t, 141, 38, tree, false)), want)
		}
	}
}

func TestTheSuggestedTuplesOfAFailedTestAreColoured(t *testing.T) {
	for _, reason := range []string{
		"This tuple would allow it: user:eve viewer document:1",
		"These tuples would allow it: folder:example parent document:1 and user:eve viewer folder:example",
	} {
		got := paintReason("check", "✗ document:1#viewer\n"+reason)
		assert.Contains(t, ansi.Strip(got), reason)
		_, tuples, _ := strings.Cut(reason, ": ")
		for tuple := range strings.SplitSeq(tuples, " and ") {
			p := strings.Fields(tuple)
			assert.Contains(t, got, paintUser(p[0])+" "+paintRelation(p[1])+" "+paintObject(p[2]))
		}
	}
}

const twoWaysDSL = `model
  schema 1.1

type user

type document
  relations
    define banned: [user]
    define owner: [user with in_office_hours]
    define taken: [user with in_office_hours] but not banned
    define reader: [user with temporal_access] or owner
    define opener: [user with temporal_access] or taken
    define paid: [user]
    define editor: [user]
    define publisher: [user, user with in_office_hours] and editor and paid

condition in_office_hours(current_time: timestamp) {
  current_time < timestamp("2023-01-01T00:00:00Z")
}

condition temporal_access(current_time: timestamp) {
  current_time < timestamp("2023-01-01T00:00:00Z")
}`

// twoWaysSays is what the card says about carl's denied question under
// twoWaysDSL.
func twoWaysSays(t *testing.T, rel string, keys ...openfga.TupleKey) string {
	t.Helper()
	m := deniedModel(t, [3]string{"user:carl", rel, "document:1"}, keys...)
	js, err := transformer.TransformDSLToJSON(twoWaysDSL)
	require.NoError(t, err)
	var am openfga.AuthorizationModel
	require.NoError(t, json.Unmarshal([]byte(js), &am))
	am.ID = "m1"
	m.graph, m.modelDSL = fga.ParseModel(&am), twoWaysDSL
	return sentence(m)
}

// carlWhen is a tuple of user:carl on document:1 under condition.
func carlWhen(rel, condition string) openfga.TupleKey {
	k := carl(rel)
	k.Condition = &openfga.RelationshipCondition{Name: condition}
	return k
}

// With two conditions that would each be enough, neither is the only one.
func TestDeniedByTwoConditionsDoesNotSayOnly(t *testing.T) {
	const only = "user:carl is a reader of document:1 only while temporal_access holds."
	assert.Contains(t, twoWaysSays(t, "reader", carlWhen("reader", "temporal_access")), only)

	both := twoWaysSays(t, "reader", carlWhen("reader", "temporal_access"), carlWhen("owner", "in_office_hours"))
	assert.Contains(t, both, "user:carl is a reader of document:1 while temporal_access holds. The condition is false for this Context.")

	// The ban takes the other one away, so it is not a way.
	banned := twoWaysSays(t, "opener", carlWhen("opener", "temporal_access"), carlWhen("taken", "in_office_hours"), carl("banned"))
	assert.Contains(t, banned, "document:1 only while temporal_access holds.")
}

// A tuple that the model no longer accepts is in the store all the same.
func TestDeniedDoesNotSayAStoredTupleIsMissing(t *testing.T) {
	assert.Contains(t, twoWaysSays(t, "publisher", carl("paid")),
		"user:carl has neither a publisher tuple nor editor on document:1. publisher needs both.")
	assert.Contains(t, twoWaysSays(t, "publisher", carl("paid"), carlWhen("publisher", "gone")),
		"user:carl has neither a publisher tuple that fits the model nor editor on document:1. publisher needs both.")
	assert.Contains(t, twoWaysSays(t, "publisher", carl("paid"), carl("editor"), carlWhen("publisher", "gone")),
		"user:carl does not have a publisher tuple that fits the model on document:1, and publisher needs it")
}
