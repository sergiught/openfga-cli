package modeltest

import (
	"testing"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
)

// The nearest miss is only offered when the check really passes with it: a
// missing side of "and" is named, a ban is never suggested as a grant, and no
// line is shown when no one tuple would do.
func TestNearestMissAndAndButNot(t *testing.T) {
	lm := loadModelDSL(t, "model\n  schema 1.1\n\ntype user\n\ntype document\n  relations\n"+
		"    define editor: [user]\n"+
		"    define approver: [user]\n"+
		"    define banned: [user]\n"+
		"    define publish: editor and approver\n"+
		"    define viewer: editor but not banned\n")
	eng, err := NewEmbeddedEngine(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = eng.Close() }()

	for name, tc := range map[string]struct {
		tuples   []string
		relation string
		want     string
	}{
		"and, one side missing":    {[]string{"editor"}, "publish", "This tuple would allow it: user:anne approver document:1"},
		"and, both sides missing":  {nil, "publish", ""},
		"but not, banned":          {[]string{"editor", "banned"}, "viewer", ""},
		"but not, base is missing": {nil, "viewer", "This tuple would allow it: user:anne editor document:1"},
		// Adding editor looks like the fix until it is checked against the ban.
		"but not, base missing and banned": {[]string{"banned"}, "viewer", ""},
	} {
		t.Run(name, func(t *testing.T) {
			var tuples []*openfgav1.TupleKey
			for _, rel := range tc.tuples {
				tuples = append(tuples, &openfgav1.TupleKey{User: "user:anne", Relation: rel, Object: "document:1"})
			}
			sc, err := setupScope(t, eng, lm.Proto, tuples)
			if err != nil {
				t.Fatal(err)
			}
			got, err := nearestMiss(t.Context(), lm, eng, sc, CheckReq{User: "user:anne", Relation: tc.relation, Object: "document:1"})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("nearest miss = %q, want %q", got, tc.want)
			}
		})
	}
}
