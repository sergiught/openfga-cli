package fga

import (
	"strings"

	"github.com/sergiught/go-openfga/openfga"
)

// Rule is the rewrite rule of typ#relation, false when the model has none.
func (g Graph) Rule(typ, relation string) (openfga.Userset, bool) {
	if g.src == nil {
		return openfga.Userset{}, false
	}
	for _, td := range g.src.TypeDefinitions {
		if td.Type == typ {
			rule, ok := td.Relations[relation]
			return rule, ok
		}
	}
	return openfga.Userset{}, false
}

// Accepts reports whether the model takes a tuple of subject's shape on
// relation of object's type with this condition, "" for none. A stored tuple it
// no longer takes counts for nothing in a check.
func (g Graph) Accepts(subject, relation, object, condition string) bool {
	if g.src == nil {
		return false
	}
	typ, _, _ := strings.Cut(object, ":")
	name, member, _ := strings.Cut(subject, "#")
	subjectType, id, _ := strings.Cut(name, ":")
	for _, td := range g.src.TypeDefinitions {
		if td.Type != typ || td.Metadata == nil {
			continue
		}
		for _, ref := range td.Metadata.Relations[relation].DirectlyRelatedUserTypes {
			if ref.Type == subjectType && ref.Relation == member && (ref.Wildcard != nil) == (id == "*") && ref.Condition == condition {
				return true
			}
		}
	}
	return false
}

// Lacks reports whether neither the condition on a tuple nor the context of a
// question gives a value to some parameter of the condition.
func (g Graph) Lacks(cond openfga.RelationshipCondition, context map[string]any) bool {
	if g.src == nil {
		return false
	}
	for name := range g.src.Conditions[cond.Name].Parameters {
		_, own := cond.Context[name]
		if _, given := context[name]; !own && !given {
			return true
		}
	}
	return false
}
