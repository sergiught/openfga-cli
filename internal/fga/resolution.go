package fga

import (
	"slices"
	"strings"

	"github.com/sergiught/go-openfga/openfga"
)

// This file turns an OpenFGA Expand response — the userset tree that grants a
// relation — into a structured ResNode tree the playground can render. The
// Expand tree arrives as an untyped, recursive map[string]any (its shape is
// schema-dependent), so we walk it defensively.

// ResOp identifies how a resolution node combines its children.
type ResOp int

const (
	ResLeaf         ResOp = iota // a direct-users / computed / tuple-to-userset leaf
	ResUnion                     // any child grants
	ResIntersection              // all children grant
	ResExclusion                 // base grants and subtract does not (difference)
)

// ResNode is one node of a Check resolution. Each node resolves a single
// object#relation, either as a leaf (direct users, a computed userset, or a
// tuple-to-userset) or as a boolean combination of child nodes.
type ResNode struct {
	Name     string     // the "object#relation" this node resolves
	Op       ResOp      // how Children combine (ResLeaf → no children)
	Children []*ResNode // operands for union / intersection / exclusion

	// Leaf payloads — at most one is populated when Op == ResLeaf:
	Users    []string // direct users/usersets, e.g. ["user:anne", "team:eng#member"]
	Computed string   // a computed userset, e.g. "document:roadmap#owner"
	TTUFrom  string   // tuple-to-userset: the tupleset relation, e.g. "document:x#parent"
	TTUTo    []string // the computed usersets reached through that tupleset

	Granted bool // set by MarkGranted: this node reaches the queried user
	// Via is set by MarkGranted on a granted direct-users leaf: the entry of
	// Users that grants.
	Via string
	// Steps is set with a userset Via: what is drawn below that entry, the
	// usersets known to lie between it and the queried user, then the user.
	Steps []string
	// Unchecked is set by MarkGranted: a check under this node was left out or
	// could not be answered, so its not matching says nothing.
	Unchecked bool
	// NotDenied is set on the root by a caller whose engine did not answer no,
	// which the marks of a partly checked tree cannot tell.
	NotDenied bool
}

// GrantResolver supplies the live lookups MarkGranted needs. Check reports
// whether `user` has `relation` on `object`. Tupleset returns the objects
// related to `object` via `relation` — the "user" side of matching tuples —
// and may be nil to resolve only the parents the Expand tree names.
type GrantResolver struct {
	Check    func(user, relation, object string) bool
	Tupleset func(object, relation string) []string
	// CheckDirectLeaves, when true, makes a direct-user leaf defer to Check so
	// tuple conditions are honored; this requires Check to forward the request
	// context (Context/ContextualTuples) so an ABAC-conditioned direct tuple is
	// evaluated against the same context the engine used. When false (the
	// default) direct membership from the Expand tree is trusted as-is — the
	// cheap, context-free behavior a caller with no context wants, avoiding a
	// remote Check per direct leaf.
	CheckDirectLeaves bool
	// Link reports whether the tuple that links subject (the user, a listed
	// userset, a public wildcard or a parent) to object holds, so a link with a failing
	// condition grants nothing. part says the entry is only part of the
	// relation's rule, under an "and" or on the subtracted side of a "but not".
	// Nil trusts every link.
	Link func(subject, relation, object string, part bool) bool
	// Missed counts the questions Check and Link have so far left unjudged. Nil
	// says every question gets its answer.
	Missed func() int
	// Tuples are those on hand, loaded or contextual. Under an "and" or a "but
	// not" they say that a direct box grants: the Check of the whole relation
	// cannot.
	// Nil, as when none are read, keeps the server's answer.
	Tuples []openfga.TupleKey

	// narrowed says the relation being marked has an "and" or a "but not" in its
	// rule.
	narrowed bool
}

// MarkGranted annotates each node with whether it grants `user`. Direct-user
// leaves match the user string exactly, computed usersets resolve via a Check,
// and tuple-to-userset leaves Check the computed relation on each parent. It
// returns the root's grant status.
func MarkGranted(root *ResNode, user string, r GrantResolver) bool {
	r.narrowed = hasNarrowing(root)
	granted := markGranted(root, user, r, false)
	// The tree itself may list a group within a group, when the outer one's own
	// rule was expanded elsewhere on the way.
	below := map[string]string{}
	walkGranted(root, func(n *ResNode) {
		if len(n.Steps) > 0 {
			below[n.Name] = n.Via
		}
	})
	addSteps(root, below, nil)
	return granted
}

// hasNarrowing reports whether the rule of n's own relation has an "and" or a
// "but not", so that one side of it can grant while the relation does not. What
// a leaf expands into belongs to other relations.
func hasNarrowing(n *ResNode) bool {
	return n != nil && n.Op != ResLeaf &&
		(n.Op == ResExclusion || n.Op == ResIntersection || slices.ContainsFunc(n.Children, hasNarrowing))
}

// Names reports whether entry, the user of a tuple, stands for user: the user
// itself, or the public wildcard of its type.
func Names(entry, user string) bool {
	return entry == user || entry != "" && entry == publicWildcard(user)
}

// given reports whether a tuple without a condition gives user relation on
// object in so many words.
func (r GrantResolver) given(user, relation, object string) bool {
	return slices.ContainsFunc(r.Tuples, func(k openfga.TupleKey) bool {
		return k.Condition == nil && k.Relation == relation && k.Object == object && Names(k.User, user)
	})
}

// AddChain adds the usersets that lie between a granting userset and the queried
// user, from a chain the caller already found: the user first, then each
// userset on the way up. It reports whether the tree changed. Call MarkGranted
// first. A chain for another user than the marked one changes nothing.
func AddChain(root *ResNode, chain []string) bool {
	below := map[string]string{}
	for i := 1; i < len(chain); i++ {
		below[chain[i]] = chain[i-1]
	}
	return addSteps(root, below, chain)
}

// addSteps follows each granting userset down through below, which maps a
// userset to the one inside it.
func addSteps(root *ResNode, below map[string]string, chain []string) bool {
	changed := false
	walkGranted(root, func(n *ResNode) {
		if len(n.Steps) == 0 {
			return
		}
		user := n.Steps[len(n.Steps)-1]
		if len(chain) > 0 && chain[0] != user {
			return
		}
		var steps []string
		seen := map[string]bool{n.Via: true}
		for at := n.Via; ; {
			next, ok := below[at]
			if !ok || next == user || seen[next] {
				break
			}
			steps = append(steps, next)
			seen[next], at = true, next
		}
		if len(steps) == 0 {
			return
		}
		if steps = append(steps, user); !slices.Equal(steps, n.Steps) {
			n.Steps, changed = steps, true
		}
	})
	return changed
}

// walkGranted visits the nodes that grant, leaving out the subtracted side of a
// "but not".
func walkGranted(n *ResNode, visit func(*ResNode)) {
	if n == nil || !n.Granted {
		return
	}
	visit(n)
	for i, c := range n.Children {
		if n.Op == ResExclusion && i > 0 {
			break
		}
		walkGranted(c, visit)
	}
}

// markGranted is MarkGranted for a node that is, when part is set, only part of
// its relation's rule.
func markGranted(root *ResNode, user string, r GrantResolver, part bool) bool {
	if root == nil {
		return false
	}
	before := 0
	if r.Missed != nil {
		before = r.Missed()
	}
	defer func() { root.Unchecked = r.Missed != nil && r.Missed() > before || unjudged(root, r) }()
	switch root.Op {
	case ResLeaf:
		if len(root.Children) > 0 {
			// An expanded computed-userset / tuple-to-userset leaf (see
			// ExpandTree): it grants when any reference it expands into grants.
			root.Granted = false
			for _, c := range root.Children {
				// An expanded subtree resolves another relation, so part
				// and narrowed start again.
				other := r
				other.narrowed = hasNarrowing(c)
				if !markGranted(c, user, other, false) {
					continue
				}
				if obj, _, ok := splitUserset(c.Name); ok && root.TTUFrom != "" && !linkHolds(r, obj, root.TTUFrom, false) {
					unmark(c)
					continue
				}
				root.Granted = true
			}
		} else {
			root.Granted = leafGrants(root, user, r, part)
		}
	case ResUnion:
		root.Granted = false
		for _, c := range root.Children {
			if markGranted(c, user, r, part) {
				root.Granted = true
			}
		}
	case ResIntersection:
		root.Granted = len(root.Children) > 0
		for _, c := range root.Children {
			if !markGranted(c, user, r, true) {
				root.Granted = false
			}
		}
	case ResExclusion:
		base, sub := false, false
		if len(root.Children) > 1 {
			sub = markGranted(root.Children[1], user, r, true)
		}
		// Where the second side takes it away, a no for the whole relation
		// does not judge the first.
		if len(root.Children) > 0 {
			base = markGranted(root.Children[0], user, r, part || sub)
		}
		root.Granted = base && !sub
	}
	return root.Granted
}

// unjudged reports whether the mark of n, its children marked, rests on something
// r was not set up to look into: a listed group, or a reference with no Check.
func unjudged(n *ResNode, r GrantResolver) bool {
	if len(n.Children) == 0 {
		group := slices.ContainsFunc(n.Users, func(u string) bool { return strings.Contains(u, "#") })
		return n.Op == ResLeaf && !n.Granted &&
			(group && (!r.CheckDirectLeaves || r.Check == nil) || (n.Computed != "" || n.TTUFrom != "") && r.Check == nil)
	}
	// One child that surely grants, or surely denies, can settle it.
	settles := func(i int, c *ResNode) bool {
		switch n.Op {
		case ResIntersection:
			return !n.Granted && !c.Granted
		case ResExclusion:
			return !n.Granted && c.Granted == (i > 0)
		}
		return n.Granted && c.Granted
	}
	doubt := false
	for i, c := range n.Children {
		if !c.Unchecked && settles(i, c) {
			return false
		}
		doubt = doubt || c.Unchecked
	}
	return doubt
}

// linkHolds reports whether subject is linked to target ("object#relation"),
// trusting it when the resolver judges no links.
func linkHolds(r GrantResolver, subject, target string, part bool) bool {
	if r.Link == nil {
		return true
	}
	obj, rel, ok := splitUserset(target)
	return !ok || r.Link(subject, rel, obj, part)
}

// unmark clears a subtree that turned out to hang off a link that does not hold.
func unmark(n *ResNode) {
	n.Granted, n.Via, n.Steps = false, "", nil
	for _, c := range n.Children {
		unmark(c)
	}
}

// GrantedPath returns a pruned copy of the tree keeping only the branch(es)
// that reach the user — the ACL resolution path — and, in a direct-users leaf,
// only the entry that grants. It returns nil when nothing
// grants (e.g. a denied check). Call MarkGranted first.
func GrantedPath(n *ResNode) *ResNode {
	if n == nil || !n.Granted {
		return nil
	}
	c := *n
	c.Children = nil
	if c.Via != "" {
		c.Users = []string{c.Via}
	}
	for _, k := range n.Children {
		if g := GrantedPath(k); g != nil {
			c.Children = append(c.Children, g)
		}
	}
	// The parents left are those of the subtrees kept: the others are not
	// unopened, they are off the path.
	if c.TTUFrom != "" && len(c.Children) > 0 {
		c.TTUTo = nil
		for _, k := range c.Children {
			c.TTUTo = append(c.TTUTo, k.Name)
		}
	}
	return &c
}

// Expander resolves an object#relation to its (single-level) Expand subtree,
// or nil when it can't be expanded (API error, or no such resolution).
type Expander func(object, relation string) *ResNode

// ExpandTree recursively expands computed-userset and tuple-to-userset leaves
// in place, attaching each reference's own resolution subtree so nested
// branches appear instead of dead-end leaves — e.g. a `viewer` node that
// resolves through `owner` gains `owner`'s subtree (and, in turn, its users)
// as a child.
//
// OpenFGA's Expand API resolves only one level, so this issues a fresh expand
// per referenced relation via the `expand` callback; `tupleset` lists the
// objects a tuple-to-userset points at. rootRef ("object#relation" of root)
// seeds cycle detection. maxDepth bounds recursion depth and maxNodes bounds
// the total number of expansions (i.e. extra API calls), so a deep or cyclic
// model can't fan out unbounded. Call this before MarkGranted.
// ExpandTree returns whether it was truncated: an expandable arm (a computed or
// tuple-to-userset leaf) was left unexpanded because the depth or node budget
// ran out. A cycle stop does NOT count as truncation (it is correct). A caller
// computing coverage from the tree should treat a truncated tree as partial —
// arms below the cut were never evaluated and so can't be credited.
func ExpandTree(root *ResNode, rootRef string, expand Expander, tupleset func(object, relation string) []string, maxDepth, maxNodes int) bool {
	if root == nil || expand == nil {
		return false
	}
	budget := maxNodes
	truncated := false
	expandNode(root, expand, tupleset, maxDepth, map[string]bool{rootRef: true}, &budget, &truncated)
	return truncated
}

func expandNode(n *ResNode, expand Expander, tupleset func(string, string) []string, depth int, path map[string]bool, budget *int, truncated *bool) {
	if n == nil {
		return
	}
	// Descend into existing structural children (union / intersection / difference).
	for _, c := range n.Children {
		expandNode(c, expand, tupleset, depth, path, budget, truncated)
	}
	if n.Op != ResLeaf || len(n.Children) > 0 {
		return
	}
	// Only an unexpanded leaf gets expanded, and only while depth remains. If
	// depth ran out on a leaf that COULD have expanded, the tree is truncated.
	expandable := n.Computed != "" || (n.TTUFrom != "" && len(n.TTUTo) > 0)
	if depth <= 0 {
		if expandable {
			*truncated = true
		}
		return
	}
	switch {
	case n.Computed != "":
		attachExpansion(n, n.Computed, expand, tupleset, depth, path, budget, truncated)
	case n.TTUFrom != "" && len(n.TTUTo) > 0:
		for _, ref := range parentUsersets(n, tupleset) {
			attachExpansion(n, ref, expand, tupleset, depth, path, budget, truncated)
		}
	}
}

// parentUsersets lists the usersets a tuple-to-userset leaf points at, each
// once: the ones Expand names in full ("folder:x#viewer"), then the same
// relations on whatever tupleset (which may be nil) adds.
func parentUsersets(n *ResNode, tupleset func(object, relation string) []string) []string {
	var refs, rels []string
	add := func(ref string) {
		if !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	for _, cu := range n.TTUTo {
		obj, rel, ok := splitUserset(cu)
		if !ok {
			rel = cu
		} else if strings.Contains(obj, ":") {
			add(cu)
		}
		rels = append(rels, rel)
	}
	if obj, rel, ok := splitUserset(n.TTUFrom); ok && tupleset != nil {
		for _, x := range tupleset(obj, rel) {
			for _, to := range rels {
				add(x + "#" + to)
			}
		}
	}
	return refs
}

// Unopened lists the parents a tuple-to-userset leaf names that have no subtree
// beside those of the others: over the budget, a failed Expand or a cycle. A
// leaf with no subtree at all has none, as its parents were never looked into.
func Unopened(n *ResNode) []string {
	if n.TTUFrom == "" || len(n.Children) == 0 {
		return nil
	}
	var missing []string
	for _, ref := range n.TTUTo {
		object, _, ok := splitUserset(ref)
		if ok && strings.Contains(object, ":") && !slices.Contains(missing, ref) &&
			!slices.ContainsFunc(n.Children, func(c *ResNode) bool { return c.Name == ref }) {
			missing = append(missing, ref)
		}
	}
	return missing
}

// AnyUnopened says whether some leaf of the tree has an unopened parent.
func AnyUnopened(n *ResNode) bool {
	return len(Unopened(n)) > 0 || slices.ContainsFunc(n.Children, AnyUnopened)
}

// attachExpansion expands the object#relation `ref` and, on success, appends its
// (recursively expanded) subtree as a child of `parent`. It is a no-op on a
// cycle (ref already on the ancestry path) or an exhausted budget; the latter
// sets *truncated so the caller knows the tree is partial.
func attachExpansion(parent *ResNode, ref string, expand Expander, tupleset func(string, string) []string, depth int, path map[string]bool, budget *int, truncated *bool) {
	if path[ref] {
		return // cycle — correct termination, not truncation
	}
	if *budget <= 0 {
		*truncated = true
		return
	}
	obj, rel, ok := splitUserset(ref)
	if !ok {
		return
	}
	*budget--
	sub := expand(obj, rel)
	if sub == nil {
		return
	}
	next := make(map[string]bool, len(path)+1)
	for k := range path {
		next[k] = true
	}
	next[ref] = true
	expandNode(sub, expand, tupleset, depth-1, next, budget, truncated)
	parent.Children = append(parent.Children, sub)
}

func leafGrants(n *ResNode, user string, r GrantResolver, part bool) bool {
	n.Via, n.Steps = "", nil
	switch {
	case len(n.Users) > 0:
		// The user is directly assigned here — either listed literally or
		// admitted by the typed public wildcard for its type (e.g. "user:*"
		// admits "user:anne"), mirroring the engine's direct-membership
		// semantics. Without the wildcard match a concrete query returned false
		// even though the engine grants, corrupting --explain narration and
		// --coverage attribution.
		entries := slices.DeleteFunc([]string{user, publicWildcard(user)}, func(e string) bool {
			return e == "" || !slices.Contains(n.Users, e)
		})
		if len(entries) > 0 {
			obj, rel, named := splitUserset(n.Name)
			if r.narrowed && named && r.given(user, rel, obj) {
				n.Via = entries[0]
				return true
			}
			// The assignment may carry
			// an ABAC condition the Expand tree doesn't evaluate. A resolver that
			// opts into CheckDirectLeaves (and forwards the request context)
			// defers to Check so a conditioned direct tuple only grants when the
			// condition holds against the same context the engine used. A
			// resolver that does not opt in — the default — trusts the direct
			// membership from the Expand tree and skips the extra Check, keeping
			// the cheap, context-free behavior.
			// That Check covers the whole relation, so under an "and" or a "but
			// not" its no does not judge the tuple: Link does.
			no := r.CheckDirectLeaves && r.Check != nil && named && !r.Check(user, rel, obj)
			if no && (!part || r.Link == nil) {
				return false
			}
			// Nor does its yes: another way in may be what grants. When no entry
			// holds, a group listed beside them may still grant.
			for _, entry := range entries {
				if linkHolds(r, entry, n.Name, part) {
					n.Via = entry
					return true
				}
			}
		}
		// The user isn't listed literally, but a userset value here
		// (type:id#relation, e.g. "organization:acme#member") admits every user
		// that holds that relation on that object. Resolving that membership
		// needs a live Check, so — like the conditioned direct-leaf deferral
		// above — it's gated behind CheckDirectLeaves: context-aware callers
		// (the runner) resolve the arm so intermediate nodes match the engine,
		// while the context-free default keeps its cheap literal-only matching
		// and never issues a per-leaf Check.
		if r.CheckDirectLeaves && r.Check != nil {
			for _, u := range n.Users {
				obj, rel, ok := splitUserset(u)
				if !ok || rel == "" {
					continue // a literal user or public wildcard, not a userset
				}
				// Membership first: the link is asked only for a group that holds.
				if r.Check(user, rel, obj) && linkHolds(r, u, n.Name, part) {
					n.Via, n.Steps = u, []string{user}
					return true
				}
			}
		}
		return false
	case n.Computed != "":
		// A computed userset can only be resolved by a live Check; without one,
		// treat the branch as not granting rather than dereferencing a nil Check.
		if r.Check == nil {
			return false
		}
		if obj, rel, ok := splitUserset(n.Computed); ok {
			return r.Check(user, rel, obj)
		}
	case n.TTUFrom != "" && r.Check != nil:
		// The object relates to some X via the tupleset; the user is granted if
		// they hold one of the computed relations on any such X. Needs a live
		// Check to resolve the computed relation, so a nil Check skips it (not
		// granted) instead of panicking.
		for _, ref := range parentUsersets(n, r.Tupleset) {
			if obj, rel, ok := splitUserset(ref); ok && r.Check(user, rel, obj) && linkHolds(r, obj, n.TTUFrom, false) {
				return true
			}
		}
	}
	return false
}

func splitUserset(s string) (object, relation string, ok bool) {
	return strings.Cut(s, "#")
}

// publicWildcard returns the typed public wildcard for a user id
// (e.g. "user:anne" → "user:*"), or "" when user carries no type. Usersets
// (type:id#relation) return "": a typed public wildcard admits only concrete
// subjects of that type, never a userset value.
func publicWildcard(user string) string {
	if strings.IndexByte(user, '#') >= 0 {
		return ""
	}
	if i := strings.IndexByte(user, ':'); i >= 0 {
		return user[:i] + ":*"
	}
	return ""
}

// ParseResolution builds a ResNode tree from an Expand response's untyped tree
// (openfga.ExpandResponse.Tree). It returns false when the tree has no root.
func ParseResolution(tree map[string]any) (*ResNode, bool) {
	root, ok := resMap(tree["root"])
	if !ok {
		return nil, false
	}
	return parseResNode(root), true
}

func parseResNode(m map[string]any) *ResNode {
	n := &ResNode{Name: resStr(m["name"])}
	switch {
	case resHas(m, "leaf"):
		n.Op = ResLeaf
		parseResLeaf(n, resMapK(m, "leaf"))
	case resHas(m, "union"):
		n.Op = ResUnion
		n.Children = parseResNodes(resMapK(m, "union"))
	case resHas(m, "intersection"):
		n.Op = ResIntersection
		n.Children = parseResNodes(resMapK(m, "intersection"))
	case resHas(m, "difference"):
		n.Op = ResExclusion
		d := resMapK(m, "difference")
		if b, ok := resMap(d["base"]); ok {
			n.Children = append(n.Children, parseResNode(b))
		}
		if s, ok := resMap(d["subtract"]); ok {
			n.Children = append(n.Children, parseResNode(s))
		}
	}
	return n
}

func parseResNodes(m map[string]any) []*ResNode {
	list, _ := m["nodes"].([]any)
	out := make([]*ResNode, 0, len(list))
	for _, it := range list {
		if cm, ok := resMap(it); ok {
			out = append(out, parseResNode(cm))
		}
	}
	return out
}

func parseResLeaf(n *ResNode, leaf map[string]any) {
	if u, ok := resMap(leaf["users"]); ok {
		for _, x := range resSlice(u["users"]) {
			if s := resStr(x); s != "" {
				n.Users = append(n.Users, s)
			}
		}
		return
	}
	if c, ok := resMap(leaf["computed"]); ok {
		n.Computed = resStr(c["userset"])
		return
	}
	if t, ok := resMap(leaf["tupleToUserset"]); ok {
		n.TTUFrom = resStr(t["tupleset"])
		for _, x := range resSlice(t["computed"]) {
			if cm, ok := resMap(x); ok {
				n.TTUTo = append(n.TTUTo, resStr(cm["userset"]))
			}
		}
	}
}

// --- defensive accessors for the untyped tree ---

func resMap(v any) (map[string]any, bool) { m, ok := v.(map[string]any); return m, ok }
func resMapK(m map[string]any, k string) map[string]any {
	r, _ := resMap(m[k])
	return r
}
func resHas(m map[string]any, k string) bool { _, ok := m[k]; return ok }
func resStr(v any) string                    { s, _ := v.(string); return s }
func resSlice(v any) []any                   { s, _ := v.([]any); return s }
