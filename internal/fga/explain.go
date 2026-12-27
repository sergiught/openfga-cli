package fga

import (
	"cmp"
	"slices"
	"strings"

	"github.com/sergiught/go-openfga/openfga"
)

// Fact is what a card's row says about one relation.
type Fact struct {
	Name                         string
	Assigned, Implied, Inherited bool   // ← = ⇡, only from what gives access, not from what "but not" takes away
	Public, Condition            bool   // some directly accepted type is type:* / has a condition
	OwnType                      bool   // ↻, as takesOwnType says today
	Needs                        int    // sides of an "and" it always needs, 0 without
	Except                       string // what "but not" always takes away: "banned", "banned from parent"; "" without
	Weight                       int
	Recursive                    bool
}

// ruled is a relation being placed on its card.
type ruled struct {
	Fact
	group int
	on    []string // the relations of the same type it is computed from
}

// Facts says what each relation of typ is, in the order the cards show them:
// those another relation reaches through "x from y", then those a tuple can
// name, then the rest. It is nil for an unknown type.
func (g Graph) Facts(typ string) []Fact {
	if g.src == nil {
		return nil
	}
	i := slices.IndexFunc(g.Types, func(t TypeNode) bool { return t.Name == typ })
	j := slices.IndexFunc(g.src.TypeDefinitions, func(td openfga.TypeDefinition) bool { return td.Type == typ })
	if i < 0 || j < 0 {
		return nil
	}
	td := g.src.TypeDefinitions[j]

	links := map[string]bool{}
	all := make([]*ruled, 0, len(g.Types[i].Relations))
	for _, r := range g.Types[i].Relations {
		var refs []openfga.RelationReference
		if td.Metadata != nil {
			refs = td.Metadata.Relations[r.Name].DirectlyRelatedUserTypes
		}
		rel := &ruled{Fact: Fact{Name: r.Name, OwnType: takesOwnType(typ, r), Weight: r.Weight, Recursive: r.Recursive}}
		rel.read(td.Relations[r.Name], refs, false, links)

		var excepts []openfga.Userset
		if n := alwaysNeeds(td.Relations[r.Name], &excepts); n > 1 {
			rel.Needs = n
		}
		taken := make([]string, len(excepts))
		for k, u := range excepts {
			taken[k] = ruleText(u, refs, len(excepts) > 1)
		}
		rel.Except = strings.Join(taken, " or ")
		all = append(all, rel)
	}

	for _, r := range all {
		switch {
		case links[r.Name]:
			r.group = 0
		case r.Assigned:
			r.group = 1
		default:
			r.group = 2
		}
	}
	slices.SortFunc(all, func(a, b *ruled) int { return compareNames(a.Name, b.Name) })

	facts := make([]Fact, 0, len(all))
	for group := range 3 {
		facts = append(facts, inOrder(slices.DeleteFunc(slices.Clone(all), func(r *ruled) bool { return r.group != group }))...)
	}
	return facts
}

// read takes from a rule what gives access, and which relations it is computed
// from and links through. taken is true in what a "but not" takes away, which
// gives nothing.
func (r *ruled) read(rule openfga.Userset, refs []openfga.RelationReference, taken bool, links map[string]bool) {
	if rule.This != nil && !taken {
		r.Assigned = true
		for _, ref := range refs {
			r.Public = r.Public || ref.Wildcard != nil
			r.Condition = r.Condition || ref.Condition != ""
		}
	}
	if cu := rule.ComputedUserset; cu != nil && cu.Relation != "" {
		r.on = append(r.on, cu.Relation)
		r.Implied = r.Implied || !taken
	}
	if ttu := rule.TupleToUserset; ttu != nil {
		links[ttu.Tupleset.Relation] = true
		r.Inherited = r.Inherited || !taken
	}
	for _, set := range []*openfga.Usersets{rule.Union, rule.Intersection} {
		if set == nil {
			continue
		}
		for _, child := range set.Child {
			r.read(child, refs, taken, links)
		}
	}
	if diff := rule.Difference; diff != nil {
		r.read(diff.Base, refs, taken, links)
		r.read(diff.Subtract, refs, true, links)
	}
}

// alwaysNeeds counts the sides rule cannot do without and collects what it
// always takes away. It stops at an "or" of more than one side: what is inside
// one of them is not always true of the relation.
func alwaysNeeds(rule openfga.Userset, excepts *[]openfga.Userset) int {
	switch {
	case rule.Intersection != nil:
		n := 0
		for _, child := range rule.Intersection.Child {
			n += alwaysNeeds(child, excepts)
		}
		return n
	case rule.Difference != nil:
		n := alwaysNeeds(rule.Difference.Base, excepts)
		*excepts = append(*excepts, rule.Difference.Subtract)
		return n
	case rule.Union != nil && len(rule.Union.Child) == 1:
		return alwaysNeeds(rule.Union.Child[0], excepts)
	}
	return 1
}

// ruleText writes a rule as the model language does. refs are what "[...]"
// lists; inner puts brackets around a rule of several parts.
func ruleText(rule openfga.Userset, refs []openfga.RelationReference, inner bool) string {
	var parts []openfga.Userset
	var word string
	switch {
	case rule.This != nil:
		names := make([]string, len(refs))
		for i, ref := range refs {
			names[i] = ref.Type
			switch {
			case ref.Relation != "":
				names[i] += "#" + ref.Relation
			case ref.Wildcard != nil:
				names[i] += ":*"
			}
			if ref.Condition != "" {
				names[i] += " with " + ref.Condition
			}
		}
		return "[" + strings.Join(names, ", ") + "]"
	case rule.ComputedUserset != nil:
		return rule.ComputedUserset.Relation
	case rule.TupleToUserset != nil:
		return rule.TupleToUserset.ComputedUserset.Relation + " from " + rule.TupleToUserset.Tupleset.Relation
	case rule.Union != nil:
		parts, word = rule.Union.Child, " or "
	case rule.Intersection != nil:
		parts, word = rule.Intersection.Child, " and "
	case rule.Difference != nil:
		parts, word = []openfga.Userset{rule.Difference.Base, rule.Difference.Subtract}, " but not "
	}
	texts := make([]string, len(parts))
	for i, part := range parts {
		texts[i] = ruleText(part, refs, true)
	}
	if inner && len(texts) > 1 {
		return "(" + strings.Join(texts, word) + ")"
	}
	return strings.Join(texts, word)
}

// inOrder places one group's relations, given by name: each after those it is
// computed from, and right after it those that were only waiting for it. In a
// circle none is free, so the first by name goes in.
func inOrder(group []*ruled) []Fact {
	at := map[string]int{} // where each relation was placed, -1 before that
	for _, r := range group {
		at[r.Name] = -1
	}
	// since is where the first placed relation r builds on was placed, and
	// whether nothing r builds on is still to come.
	since := func(r *ruled) (first int, free bool) {
		first = len(group)
		for _, name := range r.on {
			i, same := at[name]
			switch {
			case !same || name == r.Name:
			case i < 0:
				return first, false
			default:
				first = min(first, i)
			}
		}
		return first, true
	}
	out := make([]Fact, 0, len(group))
	var place func(r *ruled)
	place = func(r *ruled) {
		at[r.Name] = len(out)
		out = append(out, r.Fact)
		var next []*ruled
		for _, o := range group {
			if _, free := since(o); free && at[o.Name] < 0 && slices.Contains(o.on, r.Name) {
				next = append(next, o)
			}
		}
		// The one that has waited longest goes first.
		slices.SortStableFunc(next, func(a, b *ruled) int {
			i, _ := since(a)
			j, _ := since(b)
			return cmp.Compare(i, j)
		})
		for _, o := range next {
			if at[o.Name] < 0 {
				place(o)
			}
		}
	}
	for len(out) < len(group) {
		var left []*ruled
		for _, r := range group {
			if at[r.Name] < 0 {
				left = append(left, r)
			}
		}
		i := slices.IndexFunc(left, func(r *ruled) bool { _, free := since(r); return free })
		place(left[max(i, 0)])
	}
	return out
}

// compareNames compares names with their numbers as numbers: rel2 before rel10.
func compareNames(a, b string) int {
	for a != "" && b != "" {
		m, n := digits(a), digits(b)
		if m == 0 || n == 0 {
			if a[0] != b[0] {
				return cmp.Compare(a[0], b[0])
			}
			a, b = a[1:], b[1:]
			continue
		}
		x, y := strings.TrimLeft(a[:m], "0"), strings.TrimLeft(b[:n], "0")
		if c := cmp.Or(cmp.Compare(len(x), len(y)), cmp.Compare(x, y)); c != 0 {
			return c
		}
		a, b = a[m:], b[n:]
	}
	return cmp.Compare(len(a), len(b))
}

// digits is how many digits s starts with.
func digits(s string) int {
	return len(s) - len(strings.TrimLeft(s, "0123456789"))
}
