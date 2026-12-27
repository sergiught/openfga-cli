package fga

import (
	"cmp"
	"slices"

	"github.com/sergiught/go-openfga/openfga"
)

// TakesAway lists the relations of typ whose rule has a "but not" that relation
// is enough to set off, itself or through a relation that follows from it. The
// shortest name comes first: the plain relation before those named after it.
func (g Graph) TakesAway(typ, relation string) []string {
	if g.src == nil {
		return nil
	}
	follows, _ := g.BuiltOn(typ, relation)
	held := append(follows, relation)
	var out []string
	for _, td := range g.src.TypeDefinitions {
		if td.Type != typ {
			continue
		}
		for name, rule := range td.Relations {
			if excludesOneOf(rule, held) {
				out = append(out, name)
			}
		}
	}
	slices.SortFunc(out, func(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) })
	return out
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
