package playground

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/fga"
)

// This file holds the parsers that turn the free-text condition / contextual-
// tuple form fields into the typed values the OpenFGA requests expect. All
// inputs are optional: empty text parses to a nil value.

// parseContextJSON parses a JSON object of condition parameters (the request
// `context`). Empty input yields nil.
func parseContextJSON(s string) (map[string]any, error) {
	return fga.ParseJSONObject("context", s)
}

// parseContextualTuples parses `;`-separated `user relation object` tuples into
// contextual tuple keys. Empty input yields nil.
func parseContextualTuples(s string) ([]openfga.TupleKey, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	var out []openfga.TupleKey
	parts := slices.DeleteFunc(strings.Split(s, ";"), func(p string) bool { return strings.TrimSpace(p) == "" })
	for i, part := range parts {
		var k openfga.TupleKey
		err := errContextualShape
		if f := strings.Fields(part); len(f) == 3 {
			k, err = fga.ParseTuple(f[0], f[1], f[2])
		}
		if err != nil {
			if len(parts) > 1 {
				err = fmt.Errorf("Tuple %d (%s) is wrong. %w", i+1, safeText(strings.TrimSpace(part)), err) //nolint:staticcheck // drawn on screen as it stands
			}
			return nil, err
		}
		out = append(out, k)
	}
	return out, nil
}

// queryCtx bundles the optional condition context and contextual tuples a
// relationship query runs with.
type queryCtx struct {
	context    map[string]any
	contextual []openfga.TupleKey
	// fresh asks the server not to answer from its cache.
	fresh bool
	// known are the tuples on hand when a Why tree is asked for.
	known []openfga.TupleKey
}

// parseQueryCtx parses the query form's optional context (JSON) and contextual
// tuples fields into a queryCtx.
func parseQueryCtx(contextJSON, contextual string) (queryCtx, error) {
	cm, err := parseContextJSON(contextJSON)
	if err != nil {
		return queryCtx{}, err
	}
	ct, err := parseContextualTuples(contextual)
	if err != nil {
		return queryCtx{}, err
	}
	return queryCtx{context: cm, contextual: ct}, nil
}

// formContext is the context a run sends with the query form holding vals, of
// which the first n are the question: none while the context switch is off.
func (m Model) formContext(vals []string, n int) (queryCtx, error) {
	if !m.qShowContext || len(vals) < n+3 {
		return queryCtx{}, nil
	}
	return parseQueryCtx(vals[n+1], vals[n+2])
}

// sameContext reports whether two queries send the same context: an empty one
// is none.
func sameContext(a, b queryCtx) bool {
	return (len(a.context) == 0 && len(b.context) == 0 || reflect.DeepEqual(a.context, b.context)) &&
		(len(a.contextual) == 0 && len(b.contextual) == 0 || reflect.DeepEqual(a.contextual, b.contextual))
}

// contextualTupleKeys wraps contextual tuples for a request, or nil when empty.
func contextualTupleKeys(tuples []openfga.TupleKey) *openfga.ContextualTupleKeys {
	if len(tuples) == 0 {
		return nil
	}
	return &openfga.ContextualTupleKeys{TupleKeys: tuples}
}

// formatContextualTuples renders contextual tuples back into the `;`-separated
// form the parser accepts, for editing.
func formatContextualTuples(tuples []openfga.TupleKey) string {
	if len(tuples) == 0 {
		return ""
	}
	parts := make([]string, len(tuples))
	for i, t := range tuples {
		parts[i] = t.User + " " + t.Relation + " " + t.Object
	}
	return strings.Join(parts, "; ")
}

// keepConditions gives each tuple in edited the condition it had in before: the
// text formatContextualTuples makes for the form leaves it out. A tuple is the
// one at the same place with the same text, or else any with the same text. One
// tuple with one part retyped where it stands, all else unchanged, is still
// itself. It returns the tuples
// whose condition could not be carried over, which a removed tuple's is not.
func keepConditions(edited, before []openfga.TupleKey) (lost []openfga.TupleKey) {
	from := make([]int, len(edited)) // 1 + the index in before; 0 = no match
	used := make([]bool, len(before))
	match := func(i, j int) {
		from[i], used[j] = j+1, true
		edited[i].Condition = before[j].Condition
	}
	for i := range min(len(edited), len(before)) {
		if sharedParts(edited[i], before[i]) == 3 {
			match(i, i)
		}
	}
	for i := range edited {
		for j := range before {
			if from[i] == 0 && !used[j] && sharedParts(edited[i], before[j]) == 3 {
				match(i, j)
			}
		}
	}
	if i := slices.Index(from, 0); i >= 0 && len(edited) == len(before) && sharedParts(edited[i], before[i]) == 2 {
		inPlace := true
		for k, j := range from {
			inPlace = inPlace && (k == i || j == k+1)
		}
		if inPlace {
			match(i, i)
		}
	}
	retyped := slices.Contains(from, 0)
	for j, b := range before {
		if used[j] || b.Condition == nil {
			continue
		}
		// One of several alike was removed, and they can't be told apart.
		twin := slices.ContainsFunc(edited, func(e openfga.TupleKey) bool {
			return sharedParts(e, b) == 3 && !reflect.DeepEqual(e.Condition, b.Condition)
		})
		if retyped || twin {
			lost = append(lost, b)
		}
	}
	return lost
}

// sharedParts counts the user, relation and object two tuples have in common.
func sharedParts(a, b openfga.TupleKey) int {
	n := 0
	for _, same := range []bool{a.User == b.User, a.Relation == b.Relation, a.Object == b.Object} {
		if same {
			n++
		}
	}
	return n
}

// conditionsLost says what a save is about to drop, before it does.
func conditionsLost(lost []openfga.TupleKey) string {
	first := lost[0]
	on := safeText(first.User + " " + first.Relation + " " + first.Object)
	if len(lost) == 1 {
		return fmt.Sprintf("Saving drops the condition %s on %s. Save again to save without it.", safeText(first.Condition.Name), on)
	}
	return fmt.Sprintf("Saving drops %d conditions, the first on %s. Save again to save without them.", len(lost), on)
}

// formatContextJSON renders a context map back to compact JSON for editing.
func formatContextJSON(m map[string]any) string {
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}

var errContextualShape = errors.New("Write it as: user relation object, e.g. user:anne member team:eng") //nolint:staticcheck // drawn on screen as it stands

var errContextWithoutCondition = errors.New("This context needs a condition: pick one, or empty the context") //nolint:staticcheck // drawn on screen as it stands

// parseCondition builds a tuple's ABAC condition from a name and optional JSON
// context. No name and no context yields nil (an unconditioned tuple). A
// context without a name is refused: dropping it would write a tuple that was
// meant to be limited as one that always holds.
func parseCondition(name, contextJSON string) (*openfga.RelationshipCondition, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		if strings.TrimSpace(contextJSON) != "" {
			return nil, errContextWithoutCondition
		}
		return nil, nil
	}
	ctx, err := parseContextJSON(contextJSON)
	if err != nil {
		return nil, err
	}
	return &openfga.RelationshipCondition{Name: name, Context: ctx}, nil
}
