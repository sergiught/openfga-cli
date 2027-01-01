package playground

import (
	"slices"
	"strings"

	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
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
	// takenAway says the tuples give the relation and a "but not" takes it away.
	takenAway bool
}

// facts are the tuples a denial is judged from.
type facts struct {
	m *Model
	// rows are the tuples on each "object#relation" that the model takes.
	rows map[string][]openfga.TupleKey
	// unfit marks each "object#relation" where a tuple names the user and the
	// model no longer takes it.
	unfit map[string]bool
	// named holds every object some tuple names.
	named map[string]bool
	// all says that no tuple is missing from rows: none cut off, filtered out,
	// still loading or older than the model.
	all bool
	// reach asks only whether there is a way at all: nothing is taken away and
	// every condition holds.
	reach bool
	// given is the context of the question while a tuple is tried out. A tuple
	// whose condition lacks a parameter then makes "no" a "maybe": the server
	// refuses the check when it needs that one.
	given map[string]any
	left  int
	seen  map[string]bool
	// takenAway is denial.takenAway, as cause finds it.
	takenAway bool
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
	if !m.tuplesRead() {
		return plain
	}

	f := facts{
		m: &m, rows: map[string][]openfga.TupleKey{}, named: map[string]bool{},
		all:  !m.tuplesCapped && !m.tupleFilters.applied.Active(),
		seen: map[string]bool{}, unfit: map[string]bool{},
	}
	g := m.graphFor(msg.modelID)
	for _, k := range m.knownTuples(msg.qctx.contextual) {
		subject, _, _ := strings.Cut(k.User, "#")
		f.named[subject], f.named[k.Object] = true, true
		ref := k.Object + "#" + k.Relation
		if g != nil && g.Accepts(k.User, k.Relation, k.Object, conditionName(k)) {
			f.rows[ref] = append(f.rows[ref], k)
		} else if fga.Names(k.User, user) {
			f.unfit[ref] = true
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
		d.text, d.takenAway = s, f.takenAway
		return d
	}
	f.reach = true
	if f.eval(user, object, relation) == pathNo {
		d.text = "No path makes " + u + " " + r + " of " + o + "."
	}
	return d
}

// tuplesRead reports whether the loaded rows prove anything: rows that a load
// is about to replace do not.
func (m Model) tuplesRead() bool {
	return m.tuplesLoaded && m.loadErr[secTuples] == nil && !m.sectionLoading(secTuples)
}

// knownTuples are the tuples on hand for a question: those that go with it and,
// where they can be trusted, the loaded ones.
func (m Model) knownTuples(contextual []openfga.TupleKey) []openfga.TupleKey {
	keys := slices.Clone(contextual)
	if m.tuplesRead() {
		for _, t := range m.tuples {
			keys = append(keys, t.Key)
		}
	}
	return keys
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
			case fga.Names(k.User, user):
				v = max(v, f.link(k))
			case strings.Contains(k.User, "#"):
				group, member, _ := strings.Cut(k.User, "#")
				v = max(v, f.through(k, f.eval(user, group, member)))
			}
		}
		return v
	case rule.ComputedUserset != nil:
		return f.eval(user, object, rule.ComputedUserset.Relation)
	case rule.TupleToUserset != nil:
		v := absent
		for _, k := range f.rows[object+"#"+rule.TupleToUserset.Tupleset.Relation] {
			v = max(v, f.through(k, f.eval(user, k.User, rule.TupleToUserset.ComputedUserset.Relation)))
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

// through is what a userset or a parent is worth over the tuple k that joins it.
func (f *facts) through(k openfga.TupleKey, held pathTruth) pathTruth {
	if f.given != nil && k.Condition != nil && f.m.graph.Lacks(*k.Condition, f.given) {
		// The server passes over this tuple when another of its kind on the
		// same relation has no condition.
		if slices.ContainsFunc(f.rows[k.Object+"#"+k.Relation], func(s openfga.TupleKey) bool {
			return s.Condition == nil && kindOf(s.User) == kindOf(k.User)
		}) {
			return pathNo
		}
		if held == pathNo {
			return pathMaybe
		}
	}
	return min(f.link(k), held)
}

// kindOf is a subject without its ID: "team#member" for "team:a#member".
func kindOf(subject string) string {
	name, relation, _ := strings.Cut(subject, "#")
	return typeOf(name) + "#" + relation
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
			f.takenAway = true
			if def := definition(f.m.modelDSL, typeOf(object), b.relation); def != "" {
				return u + " is given " + r + " on " + o + ", but the rule takes it away: " + safeText(def) + "."
			}
		}
	}
	if len(branches) == 1 && branches[0].rule.Intersection != nil {
		if s, behind := f.lacking(user, object, branches[0]); s != "" || behind {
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
			return u + " is " + asRelation(safeText(k.Relation)) + " of " + o + ", not " + r + "."
		}
	}
	return ""
}

// asRelation is a relation as a sentence says someone is it: "an owner". A
// "can_view" or a "banned" is not a thing to be one of, so it stands bare.
func asRelation(relation string) string {
	if strings.HasPrefix(relation, "can_") || strings.HasSuffix(relation, "ed") {
		return relation
	}
	return withArticle(relation)
}

// conditionedRoute is a way to a tuple that has a condition and that the user
// would pass by, with the "but not" rules it has to pass. Everything else on the way is proven.
type conditionedRoute struct {
	object, relation, condition string
	// subject is who the tuple with the condition names: the user, everyone of
	// the type, a group or a parent.
	subject string
	unless  []objectBranch
	// needs says which side of the asked relation's "and" the tuple is for,
	// "" when the way goes through none.
	needs string
	// choice says that the way went through an "or", so no "and" further on
	// is one the asked relation needs.
	choice bool
}

// objectBranch is a branch and the object it is judged on.
type objectBranch struct {
	object string
	branch
}

// conditional is the sentence for a tuple that would be enough, were its condition true. held says there is such a tuple; the
// sentence is "" when neither the condition nor what takes it away is proven.
func (f *facts) conditional(user, object, relation string) (sentence string, held bool) {
	var routes []conditionedRoute
	on := map[string]bool{}
	steps := denialSteps
	top := f.branches(object, relation)
	var walk func(openfga.Userset, conditionedRoute)
	follow := func(way conditionedRoute) {
		ref := way.object + "#" + way.relation
		if rule, ok := f.rule(way.object, way.relation); ok && !on[ref] && steps > 0 {
			steps--
			on[ref] = true
			walk(rule, way)
			delete(on, ref)
		}
	}
	// keep records a way that ends at the condition of k.
	keep := func(way conditionedRoute, k openfga.TupleKey) {
		way.subject, way.condition = k.User, k.Condition.Name
		routes = append(routes, way)
	}
	walk = func(rule openfga.Userset, way conditionedRoute) {
		switch {
		case rule.This != nil:
			for _, k := range f.rows[way.object+"#"+way.relation] {
				group, member, isGroup := strings.Cut(k.User, "#")
				switch {
				case fga.Names(k.User, user) && k.Condition != nil:
					keep(way, k)
				case isGroup && k.Condition == nil:
					next := way
					next.object, next.relation = group, member
					follow(next)
				case isGroup && f.eval(user, group, member) == pathYes:
					keep(way, k)
				}
			}
		case rule.ComputedUserset != nil:
			next := way
			next.relation = rule.ComputedUserset.Relation
			follow(next)
		case rule.TupleToUserset != nil:
			for _, k := range f.rows[way.object+"#"+rule.TupleToUserset.Tupleset.Relation] {
				switch rel := rule.TupleToUserset.ComputedUserset.Relation; {
				case k.Condition == nil:
					next := way
					next.object, next.relation = k.User, rel
					follow(next)
				case f.eval(user, k.User, rel) == pathYes:
					link := way
					link.relation = rule.TupleToUserset.Tupleset.Relation
					keep(link, k)
				}
			}
		case rule.Union != nil:
			way.choice = true
			for _, c := range rule.Union.Child {
				walk(c, way)
			}
		case rule.Intersection != nil:
			// The condition decides only when every other side holds.
			kids := rule.Intersection.Child
			var unmet []int
			for i, c := range kids {
				if f.judge(user, way.object, way.relation, c) != pathYes {
					unmet = append(unmet, i)
				}
			}
			for i, c := range kids {
				if len(unmet) > 1 || len(unmet) == 1 && unmet[0] != i {
					continue
				}
				next := way
				// Only an "and" that is the one way to the asked relation is
				// needed. A direct side would read as "x needs x".
				if next.needs == "" && !way.choice && len(top) == 1 && way.object == object && way.relation == top[0].relation && c.This == nil {
					if side := sideName(c); side != "" {
						next.needs = safeText(way.relation) + " needs " + side + "."
					}
				}
				walk(c, next)
			}
		case rule.Difference != nil:
			next := way
			next.unless = append(slices.Clip(way.unless), objectBranch{way.object, branch{way.relation, rule}})
			walk(rule.Difference.Base, next)
		}
	}
	follow(conditionedRoute{object: object, relation: relation})

	u, o := safeText(user), safeText(object)
	var taken string
	for _, route := range routes {
		alone := true
		for _, b := range route.unless {
			d := b.rule.Difference
			switch f.judge(user, b.object, b.relation, d.Subtract) {
			case pathYes:
				alone = false
				if def := definition(f.m.modelDSL, typeOf(b.object), b.relation); def != "" && taken == "" {
					// A condition may be false, so only a grant without one
					// is said to be given.
					r := safeText(relation)
					taken = "The rule takes " + r + " on " + o + " away from " + u + ": " + safeText(def) + "."
					if f.judge(user, b.object, b.relation, d.Base) == pathYes {
						taken = u + " is given " + r + " on " + o + ", but the rule takes it away: " + safeText(def) + "."
					}
				}
			case pathMaybe:
				alone = false
			}
		}
		if !alone {
			continue
		}
		// The check is denied and nothing takes it away: the condition is false.
		// It is not said to be the only way in: not every other one is known.
		rel, cond := safeText(route.relation), safeText(route.condition)
		who, of := safeText(route.subject), " of "+safeText(route.object)
		if typ, public := strings.CutSuffix(who, ":*"); public && route.subject != user {
			who = "Every " + typ
		}
		if route.needs == "" {
			return who + " is " + asRelation(rel) + of + " while " + cond + " holds. The condition is false for this Context.", true
		}
		if route.object == object && route.subject == user {
			of = ""
		}
		return who + " is " + asRelation(rel) + of + " while " + cond + " holds, and it does not. " + route.needs, true
	}
	return taken, len(routes) > 0
}

// sideName is the short name of one side of a rule, "" when it has none.
func sideName(c openfga.Userset) string {
	switch {
	case c.ComputedUserset != nil:
		return safeText(c.ComputedUserset.Relation)
	case c.TupleToUserset != nil:
		return safeText(c.TupleToUserset.ComputedUserset.Relation + " from " + c.TupleToUserset.Tupleset.Relation)
	case c.Union != nil:
		var names []string
		for _, kid := range c.Union.Child {
			name := sideName(kid)
			if name == "" {
				return ""
			}
			names = append(names, name)
		}
		return "(" + strings.Join(names, " or ") + ")"
	}
	return ""
}

// lacking names every side of an "and" that is not met: those proven so, or the
// only one not proven to hold, as the check is denied. behind says that the one
// has its tuples and waits on a condition, so it is not missing.
func (f *facts) lacking(user, object string, b branch) (sentence string, behind bool) {
	def := definition(f.m.modelDSL, typeOf(object), b.relation)
	if def == "" {
		return "", false
	}
	kids := b.rule.Intersection.Child
	var absent, open []int
	for i, c := range kids {
		switch f.judge(user, object, b.relation, c) {
		case pathNo:
			absent, open = append(absent, i), append(open, i)
		case pathMaybe:
			open = append(open, i)
		}
	}
	if len(absent) == 0 && len(open) == 1 {
		f.reach = true
		behind = f.judge(user, object, b.relation, kids[open[0]]) == pathYes
		f.reach = false
		if !behind {
			absent = open
		}
	}
	if len(absent) == 0 {
		return "", behind
	}
	u, rel, o := safeText(user), safeText(b.relation), safeText(object)
	var sides []string
	for _, i := range absent {
		side := sideName(kids[i])
		if kids[i].This != nil {
			side = "a " + rel + " tuple"
			if f.unfit[object+"#"+b.relation] {
				side += " that fits the model"
			}
		}
		if side == "" {
			part := "the rule"
			if len(absent) == 1 {
				part = "one side of the rule"
			}
			return u + " does not meet " + part + " for " + rel + " on " + o + ": " + safeText(def) + ".", false
		}
		sides = append(sides, side)
	}
	switch last := len(sides) - 1; last {
	case 0:
		return u + " does not have " + sides[0] + " on " + o + ", and " + rel + " needs it: " + safeText(def) + ".", false
	case 1:
		return u + " has neither " + sides[0] + " nor " + sides[1] + " on " + o + ". " + rel + " needs both.", false
	default:
		return u + " has none of " + strings.Join(sides[:last], ", ") + " and " + sides[last] + " on " + o + ". " +
			rel + " needs all of them.", false
	}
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
	f.given = qc.context
	if f.given == nil {
		f.given = map[string]any{}
	}
	defer func() { f.given = nil }()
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
