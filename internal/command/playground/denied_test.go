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

const deniedDSL = `model
  schema 1.1

type user

type team
  relations
    define member: [user, team#member]

type folder
  relations
    define viewer: [user]

type document
  relations
    define parent: [folder]
    define banned: [user, team#member]
    define editor: [user]
    define approved: [user]
    define viewer: [user] but not banned
    define can_view: viewer
    define can_publish: editor and approved
    define timed: [user with temporal_access]
    define reader: [user, team#member, team#member with temporal_access] or viewer from parent
    define writer: [user]

condition temporal_access(current_time: timestamp) {
  current_time < timestamp("2023-01-01T00:00:00Z")
}`

func key3(user, rel, obj string) openfga.TupleKey {
	return openfga.TupleKey{User: user, Relation: rel, Object: obj}
}

// deniedModel holds deniedDSL and all of keys, and has just been denied the
// question (user, relation, object).
func deniedModel(t *testing.T, q [3]string, keys ...openfga.TupleKey) Model {
	t.Helper()
	js, err := transformer.TransformDSLToJSON(deniedDSL)
	require.NoError(t, err)
	var am openfga.AuthorizationModel
	require.NoError(t, json.Unmarshal([]byte(js), &am))
	am.ID = "m1"
	m := pathModel(t, &pathStub{}, 150, 45)
	m.graph, m.modelDSL = fga.ParseModel(&am), deniedDSL
	m.tuples, m.tuplesLoaded = nil, true
	for _, k := range keys {
		m.tuples = append(m.tuples, openfga.Tuple{Key: k})
	}
	msg := checkResult(m, false)
	msg.vals, msg.lines = q, nil
	m, _ = send(t, m, msg)
	return m
}

// sentence is the card's text under the verdict, unwrapped.
func sentence(m Model) string {
	_, said, _ := strings.Cut(card(m), "\n")
	return strings.Join(strings.Fields(said), " ")
}

func TestDeniedNamesTheReason(t *testing.T) {
	anne := func(rel, obj string) [3]string { return [3]string{"user:anne", rel, obj} }
	held := func(rel string) openfga.TupleKey { return key3("user:anne", rel, "document:1") }
	timed := held("timed")
	timed.Condition = &openfga.RelationshipCondition{Name: "temporal_access"}
	for _, c := range []struct {
		name    string
		q       [3]string
		tuples  []openfga.TupleKey
		want    string
		missing string
	}{
		{"banned", anne("viewer", "document:1"), []openfga.TupleKey{held("viewer"), held("banned")},
			"user:anne is given viewer on document:1, but the rule takes it away: [user] but not banned.", ""},
		{"banned through a computed relation", anne("can_view", "document:1"), []openfga.TupleKey{held("viewer"), held("banned")},
			"user:anne is given can_view on document:1, but the rule takes it away: [user] but not banned.", ""},
		{"and", anne("can_publish", "document:1"), []openfga.TupleKey{held("editor")},
			"user:anne does not have approved on document:1, and can_publish needs it: editor and approved.", "approved"},
		{"condition", anne("timed", "document:1"), []openfga.TupleKey{timed},
			"user:anne is timed of document:1 only while temporal_access holds, and it does not with this Context.", ""},
		{"nothing mentions the object", anne("reader", "document:7"), []openfga.TupleKey{held("writer")},
			"No tuple mentions document:7. Check the spelling.", ""},
		{"another relation", anne("writer", "document:1"), []openfga.TupleKey{held("editor")},
			"user:anne is editor of document:1, not writer.", "writer"},
		{"the other relation is the blocker", anne("viewer", "document:1"), []openfga.TupleKey{held("banned")},
			"No path makes user:anne viewer of document:1.", ""},
		{"nothing known", [3]string{"user:zed", "reader", "document:1"}, []openfga.TupleKey{held("writer")},
			"No path makes user:zed reader of document:1.", "reader"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := deniedModel(t, c.q, c.tuples...)
			assert.Equal(t, c.want, sentence(m))
			got := ""
			if k := m.denial(m.result).missing; k != nil {
				assert.Equal(t, key3(c.q[0], k.Relation, c.q[2]), *k)
				got = k.Relation
			}
			assert.Equal(t, c.missing, got)
		})
	}
}

// What is not all on hand is never said to be absent.
func TestDeniedWithPartOfTheTuples(t *testing.T) {
	q := [3]string{"user:anne", "reader", "document:7"}
	plain := "The check denies user:anne reader on document:7."
	for name, spoil := range map[string]func(*Model){
		"cut at the cap": func(m *Model) { m.tuplesCapped = true },
		"filtered":       func(m *Model) { m.tupleFilters.applied = tupleFilter{Object: "document:"} },
		"not loaded":     func(m *Model) { m.tuplesLoaded = false },
		"other model":    func(m *Model) { m.graph = fga.Graph{} },
	} {
		t.Run(name, func(t *testing.T) {
			m := deniedModel(t, q, key3("user:bob", "reader", "document:7"))
			if name == "not loaded" {
				m.tuples = nil
			}
			spoil(&m)
			assert.Equal(t, plain, sentence(m))
			assert.Nil(t, m.denial(m.result).missing)
		})
	}
	// What the loaded rows do prove is still said.
	m := deniedModel(t, [3]string{"user:anne", "can_publish", "document:1"}, key3("user:anne", "editor", "document:1"))
	m.tuplesCapped = true
	m.tuples = append(m.tuples, openfga.Tuple{Key: key3("user:anne", "viewer", "document:1")}, openfga.Tuple{Key: key3("user:anne", "banned", "document:1")})
	assert.Contains(t, sentence(m), "does not have approved on document:1")
}

// A link with a condition is not judged, so no path is not claimed.
func TestDeniedThroughAConditionedLink(t *testing.T) {
	link := key3("team:a#member", "reader", "document:1")
	link.Condition = &openfga.RelationshipCondition{Name: "temporal_access"}
	m := deniedModel(t, [3]string{"user:anne", "reader", "document:1"}, key3("user:anne", "member", "team:a"), link)
	assert.NotContains(t, sentence(m), "No path")
}

func TestCutSearchNeverSaysNoPath(t *testing.T) {
	m := pathModel(t, &pathStub{}, 150, 45)
	m, _ = send(t, m, checkResult(m, true))
	m, _ = send(t, m, answer(m, accessPath{tooBig: true}))
	assert.Contains(t, card(m), "Not found within 40 checks")
	m.openRes(&fga.ResNode{Name: "document:roadmap#viewer"}, true)
	m.setResPathOnly(true)
	said := strings.Join(strings.Fields(ansi.Strip(m.resVP.GetContent())), " ")
	assert.Equal(t, "Not found within 40 checks", said)
}
