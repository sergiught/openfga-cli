package playground

import (
	"fmt"
	"slices"

	"github.com/sergiught/openfga-cli/internal/fga"
)

// newTestFile is what a new test file holds: one test that passes as it is
// written. It takes the first relation of the open model that one plain tuple
// grants, gives it and expects "allowed". With no such relation it gives
// nothing to the first one and expects "denied".
func newTestFile(g fga.Graph) string {
	i := slices.IndexFunc(g.Types, func(t fga.TypeNode) bool { return len(t.Relations) > 0 })
	if i < 0 {
		return wbNewTemplate
	}
	for _, t := range g.Types {
		for _, rel := range t.Relations {
			userType, ok := g.PlainGrant(t.Name, rel.Name)
			if !ok {
				continue
			}
			user, object := userType+":anne", t.Name+":1"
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
	object, rel := g.Types[i].Name+":1", g.Types[i].Relations[0]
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
