package fga

import (
	"cmp"
	"math"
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
	all, links := g.read(typ)
	if all == nil {
		return nil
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

// exceptText writes what several "but not" take away.
func exceptText(excepts []openfga.Userset, refs []openfga.RelationReference) string {
	return orTaken(addTaken(nil, refs, excepts...))
}

// addTaken writes what each rule takes away and adds it to texts, a rule of
// several parts in brackets, and nothing twice.
func addTaken(texts []string, refs []openfga.RelationReference, rules ...openfga.Userset) []string {
	for _, rule := range rules {
		if text := ruleText(rule, refs, true); !slices.Contains(texts, text) {
			texts = append(texts, text)
		}
	}
	return texts
}

// orTaken says texts as one. A single one needs no brackets.
func orTaken(texts []string) string {
	if len(texts) == 1 {
		return strings.TrimSuffix(strings.TrimPrefix(texts[0], "("), ")")
	}
	return strings.Join(texts, " or ")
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

// read is what Facts tells, in no particular order, and the relations that
// link typ to another one. The order costs time the legend need not spend.
func (g Graph) read(typ string) (all []*ruled, links map[string]bool) {
	if g.src == nil {
		return nil, nil
	}
	i := slices.IndexFunc(g.Types, func(t TypeNode) bool { return t.Name == typ })
	j := slices.IndexFunc(g.src.TypeDefinitions, func(td openfga.TypeDefinition) bool { return td.Type == typ })
	if i < 0 || j < 0 {
		return nil, nil
	}
	td := g.src.TypeDefinitions[j]

	links = map[string]bool{}
	all = make([]*ruled, 0, len(g.Types[i].Relations))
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
		rel.Except = exceptText(excepts, refs)
		all = append(all, rel)
	}
	return all, links
}

// inOrder places one group's relations, given by name: each after those it is
// computed from, and right after it those that were only waiting for it. In a
// circle none is free, so one on the circle goes in.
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
		if i := slices.IndexFunc(left, func(r *ruled) bool { _, free := since(r); return free }); i >= 0 {
			place(left[i])
			continue
		}
		// None is free. Going from one to what it waits for ends on the circle,
		// and starting there puts it before those that only depend on it.
		r := left[0]
		for seen := map[*ruled]bool{}; !seen[r]; {
			seen[r] = true
			r = left[slices.IndexFunc(left, func(o *ruled) bool { return o != r && slices.Contains(r.on, o.Name) })]
		}
		place(r)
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

// Source is something a tuple can name: a type, a userset, or everyone of a type.
type Source struct {
	Type, Relation string // "team", "member" for team#member
	Everyone       bool   // user:*
	Condition      string
}

// Step is one way to a relation.
type Step struct {
	Type, Relation string   // the relation it leads through; empty on a group and on the rule's own tuple
	From           string   // the y of "x from y", "" when it is the same object
	Qualified      bool     // y may be of several types, so the type has to be named
	Sources        []Source // what a tuple can name there
	Needs          int      // Kids are all needed, this many; 0 when any one is enough
	Except         string
	Again          bool // it is already on the way here: "and so on up"
	Above          bool // it was opened out before: "as above"
	Kids           []Step
	taken          []string // the parts of Except
}

// RelationRef names a relation of a type.
type RelationRef struct{ Type, Relation string }

func (r RelationRef) key() string { return r.Type + "#" + r.Relation }

// Explanation is what leads to one relation.
type Explanation struct {
	Type, Relation string
	Weight         int
	Recursive      bool
	Cause          string   // the nearest relation on a circle, "team#member"; "" without one
	Sources        []Source // what a tuple can name directly
	Steps          []Step
	Needs          int    // the steps are all needed, this many
	Never          []Step // what "but not" takes away
	UsedBy         []RelationRef
}

// explainer follows the rules of a model.
type explainer struct {
	types         map[string]openfga.TypeDefinition
	onWay, opened map[string]bool // relations, by key, of the tree being built
}

func (g Graph) explainer() explainer {
	x := explainer{types: map[string]openfga.TypeDefinition{}, onWay: map[string]bool{}, opened: map[string]bool{}}
	if g.src != nil {
		for _, td := range g.src.TypeDefinitions {
			x.types[td.Type] = td
		}
	}
	return x
}

func (x explainer) has(r RelationRef) bool {
	_, ok := x.types[r.Type].Relations[r.Relation]
	return ok
}

// refs is what a tuple on r can name.
func (x explainer) refs(r RelationRef) []openfga.RelationReference {
	if meta := x.types[r.Type].Metadata; meta != nil {
		return meta.Relations[r.Relation].DirectlyRelatedUserTypes
	}
	return nil
}

// parents is the types the tupleset of an "x from y" can name, each once.
func (x explainer) parents(tupleset RelationRef) []string {
	var types []string
	for _, ref := range x.refs(tupleset) {
		if !slices.Contains(types, ref.Type) {
			types = append(types, ref.Type)
		}
	}
	return types
}

// Explain says what leads to typ#relation, false when the model has no such
// relation. Each relation on the way is opened out once.
func (g Graph) Explain(typ, relation string) (Explanation, bool) {
	x, root := g.explainer(), RelationRef{typ, relation}
	if !x.has(root) {
		return Explanation{}, false
	}
	e := Explanation{Type: typ, Relation: relation, UsedBy: x.usedBy(root)}
	for _, t := range g.Types {
		for _, r := range t.Relations {
			if t.Name == typ && r.Name == relation {
				e.Weight, e.Recursive = r.Weight, r.Recursive
			}
		}
	}
	if e.Recursive {
		e.Cause = x.cause(root)
	}
	x.onWay[root.key()], x.opened[root.key()] = true, true
	var never []openfga.Userset
	e.Sources, e.Steps, e.Needs, never = x.comesFrom(root)
	var said []string
	for _, rule := range never {
		if text := ruleText(rule, x.refs(root), true); !slices.Contains(said, text) {
			said = append(said, text)
			e.Never = append(e.Never, x.ways(root, rule, false, nil)...)
		}
	}
	return e, true
}

// comesFrom is the tree of one relation: what a tuple can name on it, the steps
// to it, how many of them are needed, and what it always takes away.
func (x explainer) comesFrom(r RelationRef) (sources []Source, steps []Step, needs int, never []openfga.Userset) {
	ways := x.ways(r, x.types[r.Type].Relations[r.Relation], true, &never)
	if len(ways) == 1 && ways[0].Relation == "" && ways[0].Needs > 0 {
		return nil, ways[0].Kids, ways[0].Needs, never
	}
	for _, s := range ways {
		if s.Relation == "" && s.Kids == nil && s.Except == "" {
			sources = append(sources, s.Sources...)
		} else {
			steps = append(steps, s)
		}
	}
	return sources, steps, 0, never
}

// ways lists the steps of a rule of r, any one of which is enough. always is
// true while the rule holds for the whole of r: what is taken away there is
// added to never, and elsewhere it is said on the step.
func (x explainer) ways(r RelationRef, rule openfga.Userset, always bool, never *[]openfga.Userset) []Step {
	switch {
	case rule.This != nil:
		var sources []Source
		for _, ref := range x.refs(r) {
			sources = append(sources, Source{Type: ref.Type, Relation: ref.Relation, Everyone: ref.Wildcard != nil, Condition: ref.Condition})
		}
		return []Step{{Sources: sources}}
	case rule.ComputedUserset != nil:
		return []Step{x.step(RelationRef{r.Type, rule.ComputedUserset.Relation})}
	case rule.TupleToUserset != nil:
		from := rule.TupleToUserset.Tupleset.Relation
		parents := x.parents(RelationRef{r.Type, from})
		var steps []Step
		for _, parent := range parents {
			if to := (RelationRef{parent, rule.TupleToUserset.ComputedUserset.Relation}); x.has(to) {
				s := x.step(to)
				s.From, s.Qualified = from, len(parents) > 1
				steps = append(steps, s)
			}
		}
		return steps
	case rule.Union != nil:
		var steps []Step
		for _, child := range rule.Union.Child {
			steps = append(steps, x.ways(r, child, always && len(rule.Union.Child) == 1, never)...)
		}
		return steps
	case rule.Intersection != nil:
		group := Step{}
		for _, child := range rule.Intersection.Child {
			switch ways := x.ways(r, child, always, never); {
			case len(ways) != 1:
				group.Kids = append(group.Kids, Step{Kids: ways})
			case ways[0].Relation == "" && ways[0].Needs > 0 && ways[0].Except == "":
				group.Kids = append(group.Kids, ways[0].Kids...) // an "and" in an "and"
			default:
				group.Kids = append(group.Kids, ways[0])
			}
		}
		group.Needs = len(group.Kids)
		return []Step{group}
	case rule.Difference != nil:
		steps := x.ways(r, rule.Difference.Base, always, never)
		if always {
			*never = append(*never, rule.Difference.Subtract)
			return steps
		}
		if len(steps) != 1 {
			steps = []Step{{Kids: steps}}
		}
		steps[0].taken = addTaken(steps[0].taken, x.refs(r), rule.Difference.Subtract)
		steps[0].Except = orTaken(steps[0].taken)
		return steps
	}
	return nil
}

// step leads through r, and opens it out the first time.
func (x explainer) step(r RelationRef) Step {
	s := Step{Type: r.Type, Relation: r.Relation}
	switch key := r.key(); {
	case x.onWay[key]:
		s.Again = true
	case x.opened[key]:
		s.Above = true
	default:
		x.onWay[key], x.opened[key] = true, true
		var never []openfga.Userset
		s.Sources, s.Kids, s.Needs, never = x.comesFrom(r)
		s.taken = addTaken(nil, x.refs(r), never...)
		s.Except = orTaken(s.taken)
		x.onWay[key] = false
	}
	return s
}

// links calls relation for every relation the rule of r leads to, and, when
// given, tupleset for the y of every "x from y" and typ for every type a tuple
// can name on the way to r: on r itself, or as a y that has x. taken includes
// what "but not" takes away.
func (x explainer) links(r RelationRef, taken bool, relation, tupleset func(RelationRef), typ func(string)) {
	var walk func(rule openfga.Userset)
	walk = func(rule openfga.Userset) {
		if rule.This != nil {
			for _, ref := range x.refs(r) {
				if typ != nil {
					typ(ref.Type)
				}
				if ref.Relation != "" {
					relation(RelationRef{ref.Type, ref.Relation})
				}
			}
		}
		if cu := rule.ComputedUserset; cu != nil {
			relation(RelationRef{r.Type, cu.Relation})
		}
		if ttu := rule.TupleToUserset; ttu != nil {
			from := RelationRef{r.Type, ttu.Tupleset.Relation}
			if tupleset != nil {
				tupleset(from)
			}
			for _, parent := range x.parents(from) {
				if to := (RelationRef{parent, ttu.ComputedUserset.Relation}); x.has(to) {
					if typ != nil {
						typ(parent)
					}
					relation(to)
				}
			}
		}
		for _, set := range []*openfga.Usersets{rule.Union, rule.Intersection} {
			if set != nil {
				for _, child := range set.Child {
					walk(child)
				}
			}
		}
		if diff := rule.Difference; diff != nil {
			walk(diff.Base)
			if taken {
				walk(diff.Subtract)
			}
		}
	}
	walk(x.types[r.Type].Relations[r.Relation])
}

// reached is from and every relation it leads to, the nearest first. The y of
// an "x from y" is not one of them: it only says where to go.
func (x explainer) reached(from []RelationRef, taken bool) []RelationRef {
	seen := map[RelationRef]bool{}
	var all []RelationRef
	add := func(r RelationRef) {
		if !seen[r] {
			seen[r] = true
			all = append(all, r)
		}
	}
	for _, r := range from {
		add(r)
	}
	for i := 0; i < len(all); i++ {
		x.links(all[i], taken, add, nil, nil)
	}
	return all
}

// cause is the nearest relation r leads to, itself first, that leads back to
// itself: why the cost of r grows with the data.
func (x explainer) cause(r RelationRef) string {
	circled := x.onCircle(r)
	for _, near := range x.reached([]RelationRef{r}, true) {
		if circled[near] {
			return near.key()
		}
	}
	return ""
}

// onCircle is which of the relations r leads to lead back to themselves. It is
// Tarjan's search for strongly connected components, which walks the model
// once: the panel asks on every move of the cursor.
func (x explainer) onCircle(r RelationRef) map[RelationRef]bool {
	circled := map[RelationRef]bool{}
	at := map[RelationRef]int{} // the order of the visit, MaxInt once its component is known
	var stack []RelationRef
	var visit func(RelationRef) int
	visit = func(r RelationRef) int {
		n, from := len(at), len(stack)
		at[r], stack = n, append(stack, r)
		low, self := n, false // low is the earliest relation r gets back to
		x.links(r, true, func(next RelationRef) {
			self = self || next == r
			i, seen := at[next]
			if !seen {
				i = visit(next)
			}
			low = min(low, i)
		}, nil, nil)
		if low == n { // the rest of the stack from r on is one component
			for _, member := range stack[from:] {
				circled[member] = self || len(stack)-from > 1
				at[member] = math.MaxInt
			}
			stack = stack[:from]
		}
		return low
	}
	visit(r)
	return circled
}

// usedBy lists the relations whose rule names r, by type and name.
func (x explainer) usedBy(r RelationRef) []RelationRef {
	var by []RelationRef
	for typ, td := range x.types {
		for name := range td.Relations {
			user, names := RelationRef{typ, name}, false
			named := func(n RelationRef) { names = names || n == r }
			x.links(user, true, named, named, nil)
			if names && user != r {
				by = append(by, user)
			}
		}
	}
	slices.SortFunc(by, func(a, b RelationRef) int {
		// level1 and level01 compare as equal, and the map has no order.
		return cmp.Or(compareNames(a.Type, b.Type), compareNames(a.Relation, b.Relation), cmp.Compare(a.key(), b.key()))
	})
	return by
}

// Path lists what leads to a relation as "type" and "type#relation", itself
// included, without what "but not" takes away. A type is in it when a tuple on
// the way can name it.
func (g Graph) Path(typ, relation string) map[string]bool {
	x, root := g.explainer(), RelationRef{typ, relation}
	path := map[string]bool{}
	if !x.has(root) {
		return path
	}
	mark := func(r RelationRef) { path[r.key()] = true }
	for _, r := range x.reached([]RelationRef{root}, false) {
		mark(r)
		x.links(r, false, func(RelationRef) {}, mark, func(t string) { path[t] = true })
	}
	return path
}
