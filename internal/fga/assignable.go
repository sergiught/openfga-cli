package fga

import (
	"slices"

	openfga "github.com/sergiught/go-openfga/openfga"
)

// PlainGrant returns a type whose user gets relation on an object of
// objectType from one tuple and nothing else: no condition, and no other
// relation that has to hold too.
func (g Graph) PlainGrant(objectType, relation string) (userType string, ok bool) {
	if g.src == nil {
		return "", false
	}
	for _, td := range g.src.TypeDefinitions {
		if td.Type != objectType || td.Metadata == nil || !oneTupleGrants(td.Relations[relation]) {
			continue
		}
		for _, ref := range td.Metadata.Relations[relation].DirectlyRelatedUserTypes {
			if ref.Relation == "" && ref.Wildcard == nil && ref.Condition == "" {
				return ref.Type, true
			}
		}
	}
	return "", false
}

// oneTupleGrants reports whether a tuple written on a relation is enough by
// itself to satisfy its rewrite. Nothing else is written, so what "but not"
// takes away is empty.
func oneTupleGrants(rule openfga.Userset) bool {
	switch {
	case rule.This != nil:
		return true
	case rule.Union != nil:
		return slices.ContainsFunc(rule.Union.Child, oneTupleGrants)
	case rule.Intersection != nil:
		return !slices.ContainsFunc(rule.Intersection.Child, func(c openfga.Userset) bool { return !oneTupleGrants(c) })
	case rule.Difference != nil:
		return oneTupleGrants(rule.Difference.Base)
	}
	return false
}
