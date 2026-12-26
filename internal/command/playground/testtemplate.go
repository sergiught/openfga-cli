package playground

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sergiught/openfga-cli/internal/fga"
)

// newTestFile is what a new test file holds: one test of the first relation of
// the open model that passes as it is written. Where the relation can be given
// straight to a type, the test gives it and expects "allowed"; otherwise it
// gives nothing and expects "denied".
func newTestFile(g fga.Graph) string {
	i := slices.IndexFunc(g.Types, func(t fga.TypeNode) bool { return len(t.Relations) > 0 })
	if i < 0 {
		return wbNewTemplate
	}
	object, rel := g.Types[i].Name+":1", g.Types[i].Relations[0]
	// A label with "#", ":" or a space is a userset, a wildcard or has a
	// condition, none of which one plain tuple can stand for.
	for _, e := range rel.Edges {
		if e.Kind == "direct" && !strings.ContainsAny(e.Label, "#: ") {
			user := e.Label + ":anne"
			return fmt.Sprintf(`tests:
  - name: my-test
    tuples:
      - user: %s
        relation: %s
        object: %s
    check:
      - user: %s
        object: %s
        assertions:
          %s: true
`, user, rel.Name, object, user, object, rel.Name)
		}
	}
	userType := g.Types[0].Name
	if j := slices.IndexFunc(g.Types, func(t fga.TypeNode) bool { return len(t.Relations) == 0 }); j >= 0 {
		userType = g.Types[j].Name
	}
	return fmt.Sprintf(`tests:
  - name: my-test
    check:
      - user: %s:anne
        object: %s
        assertions:
          %s: false
`, userType, object, rel.Name)
}
