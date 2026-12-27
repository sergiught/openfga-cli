package fga

import (
	"cmp"
	"slices"

	"github.com/sergiught/go-openfga/openfga"
)

// TakesAway lists the relations of typ whose rule has a "but not" that relation
// is enough to set off, itself or through a relation that follows from it.
// whole are those whose whole rule is then lost, partly those that may still be
// reached another way. Only relations with the "but not" in their own rule are
// named, not what is built on them. The shortest name comes first: the plain
// relation before those named after it.
func (g Graph) TakesAway(typ, relation string) (whole, partly []string) {
	if g.src == nil {
		return nil, nil
	}
	follows, _ := g.BuiltOn(typ, relation)
	held := append(follows, relation)
	for _, td := range g.src.TypeDefinitions {
		if td.Type != typ {
			continue
		}
		for name, rule := range td.Relations {
			switch {
			case losesAll(rule, held):
				whole = append(whole, name)
			case excludesOneOf(rule, held):
				partly = append(partly, name)
			}
		}
	}
	shortest := func(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) }
	slices.SortFunc(whole, shortest)
	slices.SortFunc(partly, shortest)
	return whole, partly
}

// losesAll reports whether holding held leaves no way through rule: a "but not"
// is set off on one side of an "and", or on every side of an "or".
func losesAll(rule openfga.Userset, held []string) bool {
	lost := func(u openfga.Userset) bool { return losesAll(u, held) }
	switch {
	case rule.Union != nil:
		return !slices.ContainsFunc(rule.Union.Child, func(u openfga.Userset) bool { return !lost(u) })
	case rule.Intersection != nil:
		return slices.ContainsFunc(rule.Intersection.Child, lost)
	case rule.Difference != nil:
		return namesOneOf(rule.Difference.Subtract, held, true) || lost(rule.Difference.Base)
	}
	return false
}

// excludesOneOf reports whether a "but not" anywhere in rule names one of held
// where that is enough to set it off.
func excludesOneOf(rule openfga.Userset, held []string) bool {
	below := func(u openfga.Userset) bool { return excludesOneOf(u, held) }
	switch {
	case rule.Union != nil:
		return slices.ContainsFunc(rule.Union.Child, below)
	case rule.Intersection != nil:
		return slices.ContainsFunc(rule.Intersection.Child, below)
	case rule.Difference != nil:
		return namesOneOf(rule.Difference.Subtract, held, true) || below(rule.Difference.Base)
	}
	return false
}
