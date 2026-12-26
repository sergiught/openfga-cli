package playground

import (
	"slices"
	"strings"

	openfga "github.com/sergiught/go-openfga/openfga"
)

// This file says why a check was denied, from the model and the tuples already
// on hand. A cause is named only when those prove it.

// denialSteps bounds how much of the tuples one question may walk: groups can
// nest in ways that take longer than a draw may.
const denialSteps = 2000

// denial is what a denied check's card says.
type denial struct {
	text string
	// missing is one tuple that would turn the check into allowed, nil unless
	// the model and the tuples prove it.
	missing *openfga.TupleKey
}

// facts are the tuples a denial is judged from.
type facts struct {
	m *Model
	// rows are the tuples on each "object#relation" that the model takes.
	rows map[string][]openfga.TupleKey
	// named holds every object some tuple names.
	named map[string]bool
	// all says that no tuple is missing from rows: none cut off, filtered out,
	// still loading or older than the model.
	all bool
	// reach asks only whether there is a way at all: nothing is taken away and
	// every condition holds.
	reach bool
	left  int
	seen  map[string]bool
}

// denialKey is the answer, by its number, and what else its reason rests on. A
// load replaces the tuples, so their first row and count tell them apart.
type denialKey struct {
	seq, rows              int
	first                  *openfga.Tuple
	capped, loaded, stale  bool
	filtered               bool
	modelID, graphID, text string
}

// denial is the reason for a denied check, worked out once: a big store takes
// longer than a redraw may.
func (m Model) denial(msg queryResultMsg) denial {
	key := denialKey{
		seq: msg.seq, rows: len(m.tuples), capped: m.tuplesCapped, loaded: m.tuplesLoaded,
		stale:    m.loadErr[secTuples] != nil || m.sectionLoading(secTuples),
		filtered: m.tupleFilters.applied.Active(),
		modelID:  msg.modelID, graphID: m.graph.ModelID(), text: m.modelDSL,
	}
	if len(m.tuples) > 0 {
		key.first = &m.tuples[0]
	}
	if c := m.answers; c.denialKey != key || c.denial.text == "" {
		c.denialKey, c.denial = key, m.explain(msg)
	}
	return m.answers.denial
}

// explain words a denied check: the rule, the condition or the ID that decided
// it, or no more than that it is denied.
func (m Model) explain(msg queryResultMsg) denial {
	user, relation, object := msg.vals[0], msg.vals[1], msg.vals[2]
	u, r, o := safeText(user), safeText(relation), safeText(object)
	plain := denial{text: "The check denies " + u + " " + r + " on " + o + "."}
	// Rows that a load is about to replace prove nothing.
	if !m.tuplesLoaded || m.loadErr[secTuples] != nil || m.sectionLoading(secTuples) {
		return plain
	}

	f := facts{
		m: &m, rows: map[string][]openfga.TupleKey{}, named: map[string]bool{},
		all:  !m.tuplesCapped && !m.tupleFilters.applied.Active(),
		seen: map[string]bool{},
	}
	g := m.graphFor(msg.modelID)
	keys := slices.Clone(msg.qctx.contextual)
	for _, t := range m.tuples {
		keys = append(keys, t.Key)
	}
	for _, k := range keys {
		subject, _, _ := strings.Cut(k.User, "#")
		f.named[subject], f.named[k.Object] = true, true
		if g != nil && g.Accepts(k.User, k.Relation, k.Object, conditionName(k)) {
			ref := k.Object + "#" + k.Relation
			f.rows[ref] = append(f.rows[ref], k)
		}
	}
	if asked, _, _ := strings.Cut(user, "#"); f.all && !f.named[object] && asked != object {
		// The first denial of a new store is this one, and the write is often
		// the answer to it.
		d := denial{text: "No tuple mentions " + o + ". Check the spelling."}
		if g != nil {
			d.missing = f.missing(user, object, relation, msg.qctx)
		}
		return d
	}
	// Tuples that allow what the server denied are out of date.
	if g == nil || f.eval(user, object, relation) == pathYes {
		return plain
	}

	d := plain
	d.missing = f.missing(user, object, relation, msg.qctx)
	if s := f.cause(user, object, relation); s != "" {
		d.text = s
		return d
	}
	f.reach = true
	if f.eval(user, object, relation) == pathNo {
		d.text = "No path makes " + u + " " + r + " of " + o + "."
	}
	return d
}

func conditionName(k openfga.TupleKey) string {
	if k.Condition == nil {
		return ""
	}
	return k.Condition.Name
}

func (f *facts) rule(object, relation string) (openfga.Userset, bool) {
	// facts are only asked once a graph is known.
	return f.m.graph.Rule(typeOf(object), relation)
}

// eval says whether user has relation on object by the tuples on hand.
func (f *facts) eval(user, object, relation string) pathTruth {
	ref := object + "#" + relation
	if ref == user {
		return pathYes
	}
	rule, ok := f.rule(object, relation)
	if !ok || f.seen[ref] {
		return pathNo
	}
	if len(f.seen) == 0 {
		f.left = denialSteps
	}
	if f.left == 0 {
		return pathMaybe
	}
	f.left--
	f.seen[ref] = true
	defer delete(f.seen, ref)
	return f.judge(user, object, relation, rule)
}

func (f *facts) judge(user, object, relation string, rule openfga.Userset) pathTruth {
	absent := pathNo
	if !f.all {
		absent = pathMaybe
	}
	switch {
	case rule.This != nil:
		v := absent
		for _, k := range f.rows[object+"#"+relation] {
			switch {
			case k.User == user || isWildcardFor(k.User, user):
				v = max(v, f.link(k))
			case strings.Contains(k.User, "#"):
				group, member, _ := strings.Cut(k.User, "#")
				v = max(v, min(f.link(k), f.eval(user, group, member)))
			}
		}
		return v
	case rule.ComputedUserset != nil:
		return f.eval(user, object, rule.ComputedUserset.Relation)
	case rule.TupleToUserset != nil:
		v := absent
		for _, k := range f.rows[object+"#"+rule.TupleToUserset.Tupleset.Relation] {
			v = max(v, min(f.link(k), f.eval(user, k.User, rule.TupleToUserset.ComputedUserset.Relation)))
		}
		return v
	case rule.Union != nil:
		v := pathNo
		for _, c := range rule.Union.Child {
			v = max(v, f.judge(user, object, relation, c))
		}
		return v
	case rule.Intersection != nil:
		v := pathYes
		for _, c := range rule.Intersection.Child {
			v = min(v, f.judge(user, object, relation, c))
		}
		return v
	case rule.Difference != nil:
		v := f.judge(user, object, relation, rule.Difference.Base)
		if v == pathNo || f.reach {
			return v
		}
		switch f.judge(user, object, relation, rule.Difference.Subtract) {
		case pathYes:
			return pathNo
		case pathMaybe:
			return pathMaybe
		}
		return v
	}
	return pathMaybe
}

// link judges a tuple by its condition, which only the server can evaluate.
func (f *facts) link(k openfga.TupleKey) pathTruth {
	if k.Condition != nil && !f.reach {
		return pathMaybe
	}
	return pathYes
}

// isWildcardFor reports whether entry is the public wildcard of user's type.
func isWildcardFor(entry, user string) bool {
	typ, _, ok := strings.Cut(user, ":")
	return ok && !strings.Contains(user, "#") && entry == typ+":*"
}

// branch is one rule that would be enough on its own, and the relation of the
// object it belongs to.
type branch struct {
	relation string
	rule     openfga.Userset
}

// branches takes apart what relation of object is made of on that object:
// unions, and the relations it takes over whole.
func (f *facts) branches(object, relation string) []branch {
	var out []branch
	seen := map[string]bool{}
	var walk func(string, openfga.Userset)
	follow := func(rel string) {
		if rule, ok := f.rule(object, rel); ok && !seen[rel] {
			seen[rel] = true
			walk(rel, rule)
		}
	}
	walk = func(rel string, rule openfga.Userset) {
		switch {
		case rule.Union != nil:
			for _, c := range rule.Union.Child {
				walk(rel, c)
			}
		case rule.ComputedUserset != nil:
			follow(rule.ComputedUserset.Relation)
		default:
			out = append(out, branch{rel, rule})
		}
	}
	follow(relation)
	return out
}

// cause is the sentence for what keeps a denied check denied, "" when nothing
// on hand proves one.
func (f *facts) cause(user, object, relation string) string {
	u, r, o := safeText(user), safeText(relation), safeText(object)
	branches := f.branches(object, relation)
	if s, held := f.conditional(user, object, relation); held {
		return s
	}
	// The check is denied, so a base that holds was taken away.
	for _, b := range branches {
		if d := b.rule.Difference; d != nil && f.judge(user, object, b.relation, d.Base) == pathYes {
			if def := definition(f.m.modelDSL, typeOf(object), b.relation); def != "" {
				return u + " is given " + r + " on " + o + ", but the rule takes it away: " + safeText(def) + "."
			}
		}
	}
	if len(branches) == 1 && branches[0].rule.Intersection != nil {
		if s := f.lacking(user, object, branches[0]); s != "" {
			return s
		}
	}
	// Another relation the user plainly has, unless it is what takes away.
	taken := f.blockers(object)
	for _, t := range f.m.tuples {
		k := t.Key
		if k.User != user || k.Object != object || k.Relation == relation || k.Condition != nil || taken[k.Relation] {
			continue
		}
		if f.eval(user, object, k.Relation) == pathYes {
			return u + " is " + safeText(k.Relation) + " of " + o + ", not " + r + "."
		}
	}
	return ""
}

// conditionedRoute is a way to a tuple of the user's own that has a condition,
// with the "but not" rules it has to pass.
type conditionedRoute struct {
	relation, condition string
	unless              []branch
}

// conditional is the sentence for a tuple of the user's own that would be
// enough, were its condition true. held says there is such a tuple; the
// sentence is "" when neither the condition nor what takes it away is proven.
func (f *facts) conditional(user, object, relation string) (sentence string, held bool) {
	var routes []conditionedRoute
	on := map[string]bool{}
	var walk func(string, openfga.Userset, []branch)
	follow := func(rel string, unless []branch) {
		if rule, ok := f.rule(object, rel); ok && !on[rel] {
			on[rel] = true
			walk(rel, rule, unless)
			delete(on, rel)
		}
	}
	walk = func(rel string, rule openfga.Userset, unless []branch) {
		switch {
		case rule.This != nil:
			for _, k := range f.rows[object+"#"+rel] {
				if k.User == user && k.Condition != nil {
					routes = append(routes, conditionedRoute{rel, k.Condition.Name, unless})
				}
			}
		case rule.ComputedUserset != nil:
			follow(rule.ComputedUserset.Relation, unless)
		case rule.Union != nil:
			for _, c := range rule.Union.Child {
				walk(rel, c, unless)
			}
		case rule.Difference != nil:
			walk(rel, rule.Difference.Base, append(slices.Clip(unless), branch{rel, rule}))
		}
	}
	follow(relation, nil)

	u, o := safeText(user), safeText(object)
	var taken string
	for _, route := range routes {
		alone := true
		for _, b := range route.unless {
			d := b.rule.Difference
			switch f.judge(user, object, b.relation, d.Subtract) {
			case pathYes:
				alone = false
				if def := definition(f.m.modelDSL, typeOf(object), b.relation); def != "" && taken == "" {
					// A condition may be false, so only a grant without one
					// is said to be given.
					r := safeText(relation)
					taken = "The rule takes " + r + " on " + o + " away from " + u + ": " + safeText(def) + "."
					if f.judge(user, object, b.relation, d.Base) == pathYes {
						taken = u + " is given " + r + " on " + o + ", but the rule takes it away: " + safeText(def) + "."
					}
				}
			case pathMaybe:
				alone = false
			}
		}
		// The check is denied and nothing takes it away: the condition is false.
		if alone {
			return u + " is " + safeText(route.relation) + " of " + o + " only while " +
				safeText(route.condition) + " holds, and it does not with this Context.", true
		}
	}
	return taken, len(routes) > 0
}

// lacking names the side of an "and" that is not met: one proven so, or the only
// one not proven to hold, as the check is denied.
func (f *facts) lacking(user, object string, b branch) string {
	def := definition(f.m.modelDSL, typeOf(object), b.relation)
	if def == "" {
		return ""
	}
	kids := b.rule.Intersection.Child
	truths := make([]pathTruth, len(kids))
	open := 0
	for i, c := range kids {
		if truths[i] = f.judge(user, object, b.relation, c); truths[i] != pathYes {
			open++
		}
	}
	i := slices.Index(truths, pathNo)
	if i < 0 && open == 1 {
		i = slices.Index(truths, pathMaybe)
	}
	if i < 0 {
		return ""
	}
	u, rel, o := safeText(user), safeText(b.relation), safeText(object)
	var side string
	switch c := kids[i]; {
	case c.ComputedUserset != nil:
		side = safeText(c.ComputedUserset.Relation)
	case c.TupleToUserset != nil:
		side = safeText(c.TupleToUserset.ComputedUserset.Relation + " from " + c.TupleToUserset.Tupleset.Relation)
	default:
		return u + " does not meet one side of the rule for " + rel + " on " + o + ": " + safeText(def) + "."
	}
	return u + " does not have " + side + " on " + o + ", and " + rel + " needs it: " + safeText(def) + "."
}

// blockers holds the relations of object that take away from some relation of
// its type.
func (f *facts) blockers(object string) map[string]bool {
	out, seen := map[string]bool{}, map[string]bool{}
	var walk func(openfga.Userset, bool)
	follow := func(rel string, taking bool) {
		if taking {
			out[rel] = true
		}
		key := rel
		if taking {
			key = "-" + rel
		}
		if rule, ok := f.rule(object, rel); ok && !seen[key] {
			seen[key] = true
			walk(rule, taking)
		}
	}
	walk = func(rule openfga.Userset, taking bool) {
		switch {
		case rule.ComputedUserset != nil:
			follow(rule.ComputedUserset.Relation, taking)
		case rule.Difference != nil:
			walk(rule.Difference.Base, taking)
			walk(rule.Difference.Subtract, true)
		default:
			for _, set := range []*openfga.Usersets{rule.Union, rule.Intersection} {
				if set == nil {
					continue
				}
				for _, c := range set.Child {
					walk(c, taking)
				}
			}
		}
	}
	for _, t := range f.m.graph.Types {
		if t.Name == typeOf(object) {
			for _, rel := range t.Relations {
				follow(rel.Name, false)
			}
		}
	}
	return out
}

// missing is the first tuple of the user on object that the model takes and that
// would allow the check: the relation asked, then what its rule is made of. It
// needs every tuple, or one of them might be there already.
func (f *facts) missing(user, object, relation string, qc queryCtx) *openfga.TupleKey {
	// With contextual tuples the proof would hold for this question only.
	if !f.all || len(qc.contextual) > 0 {
		return nil
	}
	var rels []string
	var walk func(openfga.Userset, string)
	follow := func(rel string) {
		if rule, ok := f.rule(object, rel); ok && !slices.Contains(rels, rel) {
			rels = append(rels, rel)
			walk(rule, rel)
		}
	}
	walk = func(rule openfga.Userset, rel string) {
		switch {
		case rule.ComputedUserset != nil:
			follow(rule.ComputedUserset.Relation)
		case rule.Difference != nil:
			walk(rule.Difference.Base, rel)
		default:
			for _, set := range []*openfga.Usersets{rule.Union, rule.Intersection} {
				if set == nil {
					continue
				}
				for _, c := range set.Child {
					walk(c, rel)
				}
			}
		}
	}
	follow(relation)
	for _, rel := range rels {
		// A stored tuple can't be written again, even one the model no longer takes.
		stored := slices.ContainsFunc(f.m.tuples, func(t openfga.Tuple) bool {
			return t.Key.User == user && t.Key.Relation == rel && t.Key.Object == object
		})
		if stored || !f.m.graph.Accepts(user, rel, object, "") {
			continue
		}
		ref := object + "#" + rel
		held := f.rows[ref]
		k := openfga.TupleKey{User: user, Relation: rel, Object: object}
		f.rows[ref] = append(held, k)
		allowed := f.eval(user, object, relation) == pathYes
		f.rows[ref] = held
		if allowed {
			return &k
		}
	}
	return nil
}

// definition is the right-hand side of relation's define line under typ, "" when
// the model text does not hold it.
func definition(dsl, typ, relation string) string {
	in := false
	for _, line := range strings.Split(dsl, "\n") {
		line = strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(line, "type "); ok {
			in = strings.TrimSpace(name) == typ
			continue
		}
		if def, ok := strings.CutPrefix(line, "define "); ok && in {
			if name, rule, ok := strings.Cut(def, ":"); ok && strings.TrimSpace(name) == relation {
				return strings.TrimSpace(rule)
			}
		}
	}
	return ""
}
