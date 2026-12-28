package modeltest

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"github.com/openfga/openfga/pkg/typesystem"
	protojson "google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/sergiught/openfga-cli/internal/fga"
)

// Recursive resolution safety bounds mirror the playground: how deep the tree
// recurses and how many extra Expand calls it may make, so a deep or cyclic
// model can't fan the tree out without limit.
const (
	traceMaxDepth = 8
	traceMaxNodes = 64
)

// Checks and expansions for the search below a granting userset: enough for
// some hundred groups side by side, few enough that a clique of groups costs
// tens of milliseconds.
// A test lowers it.
var traceSearchBudget = 128

type traceCache struct {
	expands    map[string]*openfgav1.UsersetTree
	reads      map[string][]string
	conditions map[string]map[string]*openfgav1.RelationshipCondition
	types      *typesystem.TypeSystem // the model's conditions, compiled
}

func newTraceCache() *traceCache {
	return &traceCache{
		expands:    map[string]*openfgav1.UsersetTree{},
		reads:      map[string][]string{},
		conditions: map[string]map[string]*openfgav1.RelationshipCondition{},
	}
}

// conditionHolds evaluates cond as OpenFGA does, with the tuple's own context
// over the request's. known is false when it cannot be evaluated, as for want of
// a parameter.
func (c *traceCache) conditionHolds(ctx context.Context, lm *LoadedModel, cond *openfgav1.RelationshipCondition, request map[string]any) (holds, known bool) {
	if c.types == nil {
		types, err := typesystem.New(lm.Proto)
		if err != nil {
			return false, false
		}
		c.types = types
	}
	compiled, ok := c.types.GetCondition(cond.GetName())
	if !ok {
		return false, false
	}
	given, err := toStruct(request)
	if err != nil {
		return false, false
	}
	params := map[string]*structpb.Value{}
	maps.Copy(params, given.GetFields())
	maps.Copy(params, cond.GetContext().GetFields())
	result, err := compiled.Evaluate(ctx, params)
	if err != nil || len(result.MissingParameters) > 0 {
		return false, false
	}
	return result.ConditionMet, true
}

// trace produces a resolution narrative for a Check assertion. It fetches the
// engine's Expand (userset) tree, runs it through internal/fga's proven
// resolution pipeline — the same one the playground uses — and renders the
// resulting tree as an ExplainNode. The verdict comes from the engine's own
// Check so it always matches the assertion outcome.
//
// The tree is faithful to the engine: it re-expands computed-userset and
// tuple-to-userset leaves via fresh Expand calls (bounded by traceMaxDepth /
// traceMaxNodes) and marks the branch that grants the queried user with live
// engine Checks.
func trace(ctx context.Context, lm *LoadedModel, eng Resolver, sc Scope, r CheckReq) (*Explain, error) {
	verdict, err := eng.Check(ctx, sc, r)
	if err != nil {
		return nil, fmt.Errorf("trace verdict check: %w", err)
	}
	return traceWithVerdict(ctx, lm, eng, sc, r, verdict, true, newTraceCache())
}

// traceWithVerdict reuses the assertion's authoritative Check result and
// test-scoped Expand/Read caches, avoiding a duplicate verdict RPC and repeated
// resolution reads when coverage traces several assertions in one test. follow
// says the explanation will be shown, so a grant through a userset is worth the
// calls that lead it down to the user.
func traceWithVerdict(ctx context.Context, lm *LoadedModel, eng Resolver, sc Scope, r CheckReq, verdict, follow bool, cache *traceCache) (*Explain, error) {
	if cache == nil {
		cache = newTraceCache()
	}
	var traceErr error
	recordErr := func(err error) {
		if traceErr == nil {
			traceErr = err
		}
	}
	// tupleset lists the "user" side of tuples for object#relation, used to
	// expand and resolve tuple-to-userset branches.
	read := func(object, relation string) ([]string, error) {
		key := object + "#" + relation
		if xs, ok := cache.reads[key]; ok {
			return xs, nil
		}
		xs, err := eng.Read(ctx, sc, object, relation)
		if err == nil {
			cache.reads[key] = xs
		}
		return xs, err
	}
	tupleset := func(object, relation string) []string {
		xs, err := read(object, relation)
		if err != nil {
			recordErr(fmt.Errorf("read %s#%s: %w", object, relation, err))
			return nil
		}
		return xs
	}

	// expand fetches one level of resolution for object#relation and parses it
	// into a ResNode, so ExpandTree can splice nested branches in place of
	// dead-end leaves.
	expand := func(object, relation string) *fga.ResNode {
		key := object + "#" + relation
		tree, ok := cache.expands[key]
		if !ok {
			var eerr error
			tree, eerr = eng.Expand(ctx, sc, object, relation)
			if eerr != nil {
				recordErr(fmt.Errorf("expand %s: %w", key, eerr))
				return nil
			}
			cache.expands[key] = tree
		}
		m, merr := protoTreeToMap(tree)
		if merr != nil {
			recordErr(fmt.Errorf("decode expansion %s: %w", key, merr))
			return nil
		}
		sub, ok := fga.ParseResolution(m)
		if !ok {
			return nil
		}
		return sub
	}

	root := expand(r.Object, r.Relation)
	if root == nil {
		if traceErr != nil {
			return nil, traceErr
		}
		// No resolution tree (e.g. relation not expandable); still return the
		// engine verdict so callers have a faithful outcome.
		return &Explain{Verdict: verdict}, nil
	}

	bounded := fga.ExpandTree(root, r.Object+"#"+r.Relation, expand, tupleset, traceMaxDepth, traceMaxNodes)
	if traceErr != nil {
		return nil, traceErr
	}

	// check forwards the original request's Context and ContextualTuples so nested
	// resolution is condition-aware — a directly-assigned tuple guarded by an ABAC
	// condition must be evaluated against the same context the engine's Check used,
	// or the tree would grant a branch the engine denies. It backs both MarkGranted
	// and the userset-value attribution in computeArmGrants.
	ask := func(user, relation, object string) (bool, error) {
		return eng.Check(ctx, sc, CheckReq{
			User:             user,
			Relation:         relation,
			Object:           object,
			Context:          r.Context,
			ContextualTuples: r.ContextualTuples,
		})
	}
	check := func(user, relation, object string) bool {
		ok, cerr := ask(user, relation, object)
		if cerr != nil {
			recordErr(fmt.Errorf("check %s#%s for %s: %w", object, relation, user, cerr))
		}
		return cerr == nil && ok
	}

	// conditions is the condition on each user's tuple to object#relation. Reads
	// are memoized since a tree can revisit the same node.
	conditions := func(object, relation string) (map[string]*openfgav1.RelationshipCondition, error) {
		key := object + "#" + relation
		if byUser, ok := cache.conditions[key]; ok {
			return byUser, nil
		}
		byUser, err := eng.ReadConditions(ctx, sc, object, relation)
		if err == nil {
			cache.conditions[key] = byUser
		}
		return byUser, err
	}
	// condition is the one on the tuple subject -> object#relation, if any.
	condition := func(subject, relation, object string) (cond *openfgav1.RelationshipCondition, known bool) {
		// A tuple sent with the request replaces the stored one.
		sent := slices.IndexFunc(r.ContextualTuples, func(t *openfgav1.TupleKey) bool {
			return t.GetUser() == subject && t.GetRelation() == relation && t.GetObject() == object
		})
		if sent >= 0 {
			return r.ContextualTuples[sent].GetCondition(), true
		}
		byUser, err := conditions(object, relation)
		if err != nil {
			recordErr(fmt.Errorf("read conditions %s#%s: %w", object, relation, err))
			return nil, false
		}
		return byUser[subject], true
	}
	// certain judges the tuple subject -> object#relation alone, which no Check
	// of the whole relation can: it holds, it does not, or (known false) there is
	// no telling.
	certain := func(subject, relation, object string) (holds, known bool) {
		cond, known := condition(subject, relation, object)
		if !known || cond.GetName() == "" {
			return known, known
		}
		return cache.conditionHolds(ctx, lm, cond, r.Context)
	}

	resolver := fga.GrantResolver{
		// Opt into condition-aware direct-leaf checking: an ABAC-conditioned direct
		// tuple must be evaluated against the request context, not trusted as bare
		// membership, or the tree would disagree with the engine's verdict.
		CheckDirectLeaves: true,
		Check:             check,
		Tupleset:          tupleset,
		Link: func(subject, relation, object string, _ bool) bool {
			holds, _ := certain(subject, relation, object)
			return holds
		},
	}
	fga.MarkGranted(root, r.User, resolver)

	// condFor reports the ABAC condition name(s) on the direct tuple(s) that make
	// the user a member of object#relation — reading both the literal user and the
	// public wildcard for its type — whose outcome is held, so coverage can credit
	// the specific condition branch exercised.
	condFor := func(object, relation string, held bool) []string {
		var names []string
		for _, u := range []string{r.User, idType(r.User) + ":*"} {
			cond, _ := condition(u, relation, object)
			if name := cond.GetName(); name != "" {
				if holds, known := certain(u, relation, object); known && holds == held {
					names = append(names, name)
				}
			}
		}
		return names
	}

	arms, subtract := computeArmGrants(root, r.User, resolver)
	// The search below only adds to what is shown: a lookup that fails there
	// ends a path early and must not cost the explanation or the coverage.
	failed := traceErr
	search := newUsersetSearch(r, resolver, expand, ask, read, certain)
	followUsersets(root, verdict && follow, bounded || search.short, search)
	traceErr = failed
	linked := func(subject, relation, object string) bool { return resolver.Link(subject, relation, object, false) }
	tree := toExplainNode(root, r.User, linked, condFor)
	if traceErr != nil {
		return nil, traceErr
	}

	return &Explain{
		Verdict:      verdict,
		Tree:         tree,
		Bounded:      bounded,
		grantedArms:  arms,
		subtractRels: subtract,
	}, nil
}

// usersetSearch finds the usersets that lie between a granting userset and the
// queried user, which the resolution tree does not reliably hold. It draws a
// step only when the step's own tuple is certain to hold (see certain).
type usersetSearch struct {
	user     string
	resolver fga.GrantResolver // a copy with budgeted checks and judged links
	expand   fga.Expander
	ask      func(user, relation, object string) (bool, error)
	// certain judges one tuple by itself.
	certain func(subject, relation, object string) (holds, known bool)
	answers map[[3]string]bool
	budget  int // checks and expansions left, shared by the whole explanation
	// short is set, for good, once a lookup is refused for want of budget or
	// fails, and from the start when tuples came with the request, which no
	// expansion holds. From then on no chain goes through a "but not": whatever
	// was not seen there may be what shuts the user out.
	short bool
	// unsure is set when the resolver reads something as not granting only for
	// want of a sure answer (see judge).
	unsure bool
}

func newUsersetSearch(
	r CheckReq,
	resolver fga.GrantResolver,
	expand fga.Expander,
	ask func(user, relation, object string) (bool, error),
	read func(object, relation string) ([]string, error),
	certain func(subject, relation, object string) (holds, known bool),
) *usersetSearch {
	s := &usersetSearch{
		user: r.User, resolver: resolver, expand: expand, ask: ask, answers: map[[3]string]bool{},
		budget: traceSearchBudget, short: len(r.ContextualTuples) > 0,
	}
	s.certain = func(subject, relation, object string) (holds, known bool) {
		holds, known = certain(subject, relation, object)
		s.short = s.short || !known
		return holds, known
	}
	s.resolver.Check = func(user, relation, object string) bool {
		ok, known := s.check(user, relation, object)
		s.unsure = s.unsure || !known
		return known && ok
	}
	s.resolver.Link = func(subject, relation, object string, _ bool) bool {
		holds, known := s.certain(subject, relation, object)
		s.unsure = s.unsure || !known
		return holds
	}
	s.resolver.Tupleset = func(object, relation string) []string {
		xs, err := read(object, relation)
		s.short = s.short || err != nil
		return xs
	}
	return s
}

// check asks the engine, within the budget. known is false when there is no
// answer, which callers must not read as "no".
func (s *usersetSearch) check(user, relation, object string) (ok, known bool) {
	key := [3]string{user, relation, object}
	if ok, known = s.answers[key]; known {
		return ok, true
	}
	if s.budget <= 0 {
		s.short = true
		return false, false
	}
	s.budget--
	ok, err := s.ask(user, relation, object)
	if err != nil {
		s.short = true
		return false, false
	}
	s.answers[key] = ok
	return ok, true
}

// expandWithin is expand within the budget.
func (s *usersetSearch) expandWithin(object, relation string) *fga.ResNode {
	if s.budget <= 0 {
		s.short = true
		return nil
	}
	s.budget--
	n := s.expand(object, relation)
	s.short = s.short || n == nil
	return n
}

// followUsersets sets Via and Steps on each direct-users leaf of the granting
// path that grants through a userset, when the whole way down to the user was
// found. Every other node loses the Steps MarkGranted guessed, so nothing
// unproven is drawn. partial says the tree may lack part of what a "but not"
// takes away, so nothing is added under one.
func followUsersets(n *fga.ResNode, onPath, partial bool, s *usersetSearch) {
	onPath = onPath && n.Granted
	n.Steps = nil
	if onPath && n.Via != s.user && strings.Contains(n.Via, "#") {
		if chain := s.below(n, 0, map[string]bool{n.Name: true}); chain != nil {
			n.Via, n.Steps = chain[0], chain[1:]
		}
	}
	for i, c := range n.Children {
		// The subtracted side of a "but not" grants nothing.
		follow := onPath && (n.Op != fga.ResExclusion || i == 0 && !partial)
		// Nothing is added under a parent that may not be one.
		if follow && c.Granted && n.TTUFrom != "" {
			parent, _, _ := strings.Cut(c.Name, "#")
			object, relation, _ := strings.Cut(n.TTUFrom, "#")
			follow, _ = s.certain(parent, relation, object)
		}
		followUsersets(c, follow, partial, s)
	}
}

// below returns what leads from a granting direct-users leaf to the user: the
// usersets, then the user or the wildcard that admits them. Nil means the way
// was not found. seen holds the usersets on the way here, so loops end.
func (s *usersetSearch) below(leaf *fga.ResNode, depth int, seen map[string]bool) []string {
	object, relation, _ := strings.Cut(leaf.Name, "#")
	// The entry that grants first; the others in case it leads nowhere.
	// Once each: a second try of the same dead end would double at every level.
	for i, entry := range append([]string{leaf.Via}, leaf.Users...) {
		if i > 0 && entry == leaf.Via {
			continue
		}
		memberOf, rel, ok := strings.Cut(entry, "#")
		if entry == s.user || (!strings.Contains(s.user, "#") && entry == idType(s.user)+":*") {
			if holds, _ := s.certain(entry, relation, object); holds {
				return []string{entry}
			}
			continue
		}
		if !ok || seen[entry] {
			continue
		}
		// Both halves of the step: the user is in the userset, and the userset
		// is in this one.
		if in, known := s.check(s.user, rel, memberOf); !known || !in {
			continue
		}
		if holds, _ := s.certain(entry, relation, object); !holds {
			continue
		}
		seen[entry] = true
		rest := s.members(entry, depth+1, seen)
		delete(seen, entry)
		if rest != nil {
			return append([]string{entry}, rest...)
		}
	}
	return nil
}

// members returns what leads from userset down to the user. A userset reached
// through a computed userset or a parent is named on the way.
func (s *usersetSearch) members(userset string, depth int, seen map[string]bool) []string {
	if depth >= traceMaxDepth {
		return nil
	}
	object, relation, _ := strings.Cut(userset, "#")
	root := s.expandWithin(object, relation)
	if root == nil {
		return nil
	}
	// A cut tree may lack part of what a "but not" takes away.
	cut := fga.ExpandTree(root, userset, s.expandWithin, s.resolver.Tupleset, traceMaxDepth-depth, s.budget)
	closed := map[*fga.ResNode]bool{}
	s.judge(root, closed)
	fga.MarkGranted(root, s.user, s.resolver)

	var find func(n *fga.ResNode) []string
	find = func(n *fga.ResNode) []string {
		if !n.Granted || n.Op == fga.ResExclusion && (cut || s.short || closed[n]) {
			return nil
		}
		if n.Via != "" {
			rest := s.below(n, depth, seen)
			if rest != nil && n.Name != userset {
				rest = append([]string{n.Name}, rest...)
			}
			return rest
		}
		for i, c := range n.Children {
			if n.Op == fga.ResExclusion && i > 0 {
				break
			}
			if rest := find(c); rest != nil {
				return rest
			}
		}
		return nil
	}
	return find(root)
}

// judge takes the verdict on each "but not" under n, once. It closes those whose
// subtracted side grants, or could not be judged: a "no" there lets the user
// through, so no chain may rest on a doubtful one, and marking the tree again
// must not reopen it. The sides are asked about one by one: an expanded computed
// userset is no longer marked as part of a rule, so Link's part would not tell
// them apart.
func (s *usersetSearch) judge(n *fga.ResNode, closed map[*fga.ResNode]bool) {
	if n.Op == fga.ResExclusion && len(n.Children) > 1 {
		s.unsure = false
		granted := fga.MarkGranted(n.Children[1], s.user, s.resolver)
		closed[n] = granted || s.unsure
	}
	for _, c := range n.Children {
		s.judge(c, closed)
	}
}

// protoTreeToMap converts a proto UsersetTree into the untyped map shape that
// fga.ParseResolution expects, reusing protojson so the JSON matches the shape
// the SDK-backed playground pipeline consumes.
func protoTreeToMap(tree *openfgav1.UsersetTree) (map[string]any, error) {
	b, err := protojson.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("marshal userset tree: %w", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("unmarshal userset tree: %w", err)
	}
	return m, nil
}

// toExplainNode converts a resolved fga.ResNode tree into an ExplainNode tree.
// user is the queried subject, used to mark direct-member leaves (see
// ExplainNode.DirectMember) so coverage can distinguish a condition denial
// from a plain no-tuple denial. linked judges a parent link: below one that does
// not hold, condFor is not asked for conditions.
func toExplainNode(n *fga.ResNode, user string, linked func(subject, relation, object string) bool, condFor func(object, relation string, held bool) []string) *ExplainNode {
	if n == nil {
		return nil
	}
	rel, _ := relKey(n.Name)
	directMember := isDirectMember(n, user)
	node := &ExplainNode{
		Label:        nodeLabel(n),
		Rel:          rel,
		Result:       n.Granted,
		Reason:       nodeReason(n),
		DirectMember: directMember,
	}
	if directMember && condFor != nil {
		if obj, relation, ok := strings.Cut(n.Name, "#"); ok {
			node.Conditions = condFor(obj, relation, n.Granted)
		}
	}
	from, tupleset, _ := strings.Cut(n.TTUFrom, "#")
	for _, c := range n.Children {
		below := condFor
		if parent, _, ok := strings.Cut(c.Name, "#"); ok && n.TTUFrom != "" && !linked(parent, tupleset, from) {
			below = nil // No condition there decided anything.
		}
		node.Children = append(node.Children, toExplainNode(c, user, linked, below))
	}
	// A grant through a userset goes on to the user (see followUsersets). These
	// nodes carry no Rel, so coverage does not see them.
	if len(n.Steps) > 0 {
		at := node
		for _, label := range append([]string{n.Via}, n.Steps...) {
			next := &ExplainNode{Label: label, Result: true}
			at.Children = append(at.Children, next)
			at = next
		}
	}
	return node
}

// isDirectMember reports whether user is a direct member of n's own direct-user
// leaf: either listed literally (e.g. "user:anne") or admitted by a public
// wildcard for the user's type (e.g. "user:*"). This mirrors the direct-leaf
// match in fga.leafGrants, so a false Result on such a node can only come from
// a failed ABAC condition — the signal a condition:<c>=false branch needs.
func isDirectMember(n *fga.ResNode, user string) bool {
	if user == "" {
		return false
	}
	wildcard := idType(user) + ":*"
	for _, u := range n.Users {
		if u == user || u == wildcard {
			return true
		}
	}
	return false
}

// nodeLabel builds a human-readable label for a resolution node, surfacing the
// computed userset or tuple-to-userset reference when present so the resolution
// path (e.g. "document:1#owner") is visible in the tree.
func nodeLabel(n *fga.ResNode) string {
	switch {
	case n.Computed != "":
		return n.Computed
	case n.TTUFrom != "":
		if len(n.TTUTo) > 0 {
			return n.TTUFrom + " → " + strings.Join(n.TTUTo, ", ")
		}
		return n.TTUFrom
	case len(n.Users) > 0 && n.Name != "":
		return n.Name + " [" + strings.Join(n.Users, ", ") + "]"
	case len(n.Users) > 0:
		return strings.Join(n.Users, ", ")
	default:
		return n.Name
	}
}

// Resolution reason labels for ExplainNode.Reason. Shared constants so the
// producer (nodeReason) and consumers (the explain/coverage walkers) can't
// drift apart on a bare string.
const (
	reasonUnion        = "union"
	reasonIntersection = "intersection"
	reasonExclusion    = "exclusion"
)

// computeArmGrants walks the marked resolution tree and records, per
// "type#relation", the arm branch labels shown to GRANT the queried user
// (grant-based coverage), plus the relations whose difference ("but not") arm
// was actually exercised. An arm is credited only when its node granted, so a
// branch counts covered only when a test demonstrated it can grant. The labels
// produced here mirror those enumerateBranches emits (see branchWalker) so
// branchCovered can match them.
func computeArmGrants(root *fga.ResNode, user string, resolver fga.GrantResolver) (arms map[string]map[string]bool, subtract map[string]bool) {
	arms = map[string]map[string]bool{}
	subtract = map[string]bool{}
	userType := idType(user)

	credit := func(key, label string) {
		if arms[key] == nil {
			arms[key] = map[string]bool{}
		}
		arms[key][label] = true
	}

	// skip is the relation whose "but not" side is being walked: what grants
	// there takes access away from it, so it is no arm of that relation.
	var visit func(n *fga.ResNode, skip string)
	visit = func(n *fga.ResNode, skip string) {
		if n == nil {
			return
		}
		key, hasKey := relKey(n.Name)
		hasKey = hasKey && key != skip

		switch n.Op {
		case fga.ResExclusion:
			// children[0] is the base (its arms belong to this relation); the rest
			// are the subtracted ("but not") arms. The but-not branch is exercised
			// when a subtract arm actually granted — the user is in the excluded set,
			// so the exclusion did work. enumerateBranches models the whole
			// subtracted expression as one difference-subtract branch of this
			// relation, but the relations it resolves through (the ban itself) did
			// grant, and are credited as their own.
			if len(n.Children) > 0 {
				visit(n.Children[0], skip)
				own, _ := relKey(n.Name)
				for _, s := range n.Children[1:] {
					if hasKey && s.Granted {
						subtract[key] = true
					}
					visit(s, own)
				}
			}
			return
		case fga.ResLeaf:
			if hasKey && n.Granted {
				switch {
				case n.Computed != "":
					credit(key, "computed:"+relPart(n.Computed))
				case n.TTUFrom != "":
					for _, t := range n.TTUTo {
						credit(key, "ttu:"+relPart(n.TTUFrom)+"/"+relPart(t))
					}
				case len(n.Users) > 0:
					creditDirectLeaf(n, user, userType, key, credit, resolver)
				}
			}
		}
		// Recurse into arms (union/intersection children) and spliced expansions
		// (a computed/ttu leaf's resolved subtree).
		for _, c := range n.Children {
			visit(c, skip)
		}
	}
	visit(root, "")
	return arms, subtract
}

// creditDirectLeaf credits the direct/wildcard branch(es) a granting direct-users
// leaf exercised for the queried user: a literal match credits direct:<type>, a
// public-wildcard match credits wildcard:<type>, and a grant reached only through
// a userset value (type:id#relation) credits direct:<type>#<relation>. A leaf may
// list several entries of which only some admit the user: an entry is credited
// when the condition on its own tuple holds and, for a userset value, when the
// user is in it.
func creditDirectLeaf(n *fga.ResNode, user, userType, key string, credit func(key, label string), resolver fga.GrantResolver) {
	object, relation, _ := strings.Cut(n.Name, "#")
	matched := false
	for _, u := range n.Users {
		switch {
		case u == user && resolver.Link(u, relation, object, true):
			credit(key, "direct:"+idType(u))
			matched = true
		case u == userType+":*" && resolver.Link(u, relation, object, true):
			credit(key, "wildcard:"+userType)
			matched = true
		}
	}
	if matched {
		return
	}
	// Granted but not via a literal/wildcard entry — the grant came through a
	// userset value; credit only the value(s) that actually admit the user.
	for _, u := range n.Users {
		if i := strings.IndexByte(u, '#'); i >= 0 {
			obj, rel := u[:i], u[i+1:]
			if resolver.Check(user, rel, obj) && resolver.Link(u, relation, object, true) {
				credit(key, "direct:"+idType(obj)+"#"+rel)
			}
		}
	}
}

// relPart returns the relation name from a "type:id#relation" or
// "type#relation" string (the part after '#'), or the string unchanged when it
// has no '#'.
func relPart(s string) string {
	if i := strings.IndexByte(s, '#'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// nodeReason describes how a node combines its children.
func nodeReason(n *fga.ResNode) string {
	switch n.Op {
	case fga.ResUnion:
		return reasonUnion
	case fga.ResIntersection:
		return reasonIntersection
	case fga.ResExclusion:
		return reasonExclusion
	default:
		return ""
	}
}
