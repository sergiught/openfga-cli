package playground

import (
	"cmp"
	"context"
	"errors"
	"image/color"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	openfga "github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

const (
	// pathRequestCap bounds the requests one path may cost: a store can hold
	// millions of tuples and a server rate limits.
	pathRequestCap = 40
	pathHopDraw    = 130 * time.Millisecond
	pathDraw       = 1500 * time.Millisecond
)

// pathNode is one object on the way from the user to the queried object, with
// the relations held on it, nearest the user first.
type pathNode struct {
	ref  string
	rels []string
	// via is the relation whose tuple links the node before to this one, its
	// "parent"; "" when this node's own relation names the step.
	via string
	// conditional marks a path from a wildcard with a condition on the way.
	conditional bool
}

type accessPath struct {
	nodes []pathNode // user first; none when no path was found
	// borrowed marks a path of one step that is not, or may not be, the asked
	// tuple's own: a wildcard's tuple or a userset's definition grants it too,
	// and the two draw the same.
	borrowed       bool
	tooBig, failed bool
	// added marks a path that goes through a tuple added to the question: that
	// part of it may not be in the store.
	added bool
	// needs holds, by "object#relation", the rules on the way that ask for more
	// than the chain shows. also holds the chains through the other sides of the
	// "and" nearest the queried object.
	needs map[string]pathNeed
	also  [][]pathNode
}

// pathNeed is what an "and" or a "but not" asks for.
type pathNeed struct {
	sides, unless []string
	// choice marks an "and" that is one side of an "or": it is enough, and not
	// needed.
	choice bool
	others []*fga.ResNode // the sides the chain does not go through
}

type pathClient struct {
	direct func(user, rel, obj string) (found, conditioned bool, err error)
	expand func(rel, obj string) (*fga.ResNode, error)
	check  func(user, rel, obj string) (bool, error)
	model  *fga.Graph // the model the check ran with, nil when unknown
}

type pathFoundMsg struct {
	storeID, modelID string
	gen              int
	path             accessPath
}

type pathHop struct {
	obj, rel string
	need     *pathNeed
	pathLink
}

// pathLink is how a hop is joined to the one below it.
type pathLink struct {
	via         string
	conditional bool // it, or the tuple itself, hangs on a condition
}

// pathTruth is what is known of one part of an answer. The order matters.
type pathTruth int

const (
	pathNo    pathTruth = iota
	pathMaybe           // it hangs on a condition
	pathYes
)

// pathVerdict judges one part, with the way down to the user when drawn, the
// queried end first.
type pathVerdict struct {
	truth pathTruth
	drawn bool
	hops  []pathHop
	need  *pathNeed // of the rule just judged, until its hop takes it
	tuple bool      // the way down is the user's own tuple on this userset
	// wildcard says the way down ends in the wildcard's tuple, not the user's.
	wildcard bool
	link     pathLink // to the userset above, until its hop takes it
	// open says that nothing is drawn yet: the userset is still being searched,
	// or came to one that was.
	open bool
}

type pathTuple struct{ found, conditioned bool }

type pathSearch struct {
	pathClient
	user, wildcard string
	asked          string // the object#relation the check was about
	left           int
	conditions     bool // links may have one, so they are read
	tooBig, failed bool

	// What was asked once already, by userset or by tuple.
	visited map[string]pathVerdict
	checked map[string]pathTruth
	loops   int      // how often the search came to an open verdict
	closed  []string // the usersets left with an open verdict
	tuples  map[[3]string]pathTuple
	// wildcarded holds the usersets that list the user's wildcard.
	wildcarded map[string]bool
	// targets holds the x of each "x from y" node, as the model writes it.
	targets map[*fga.ResNode]string
}

// findPath looks for one chain that grants user the relation on object, which a
// check has allowed. Expand judges neither conditions nor what an operator
// needs, so a chain is returned only when it is known to grant.
func findPath(c pathClient, user, relation, object string, budget int) accessPath {
	s := &pathSearch{
		pathClient: c, user: user, left: budget,
		conditions: c.model == nil || c.model.HasConditions(),
		visited:    map[string]pathVerdict{},
		checked:    map[string]pathTruth{},
		tuples:     map[[3]string]pathTuple{},
		wildcarded: map[string]bool{},
		targets:    map[*fga.ResNode]string{},
		asked:      object + "#" + relation,
	}
	// A wildcard stands for plain users only, not for usersets of the type.
	if typ, _, ok := strings.Cut(user, ":"); ok && !strings.Contains(user, "#") {
		s.wildcard = typ + ":*"
	}
	v := s.visit(object, relation)
	switch {
	case s.tooBig || s.failed:
		return accessPath{tooBig: s.tooBig, failed: s.failed}
	case !v.drawn:
		return accessPath{}
	}
	p := accessPath{nodes: s.chainNodes(v.hops, v.wildcard)}
	if len(p.nodes) == 2 && len(p.nodes[1].rels) == 1 {
		own := s.tuples[[3]string{user, relation, object}]
		p.borrowed = !own.found || (own.conditioned && s.wildcarded[object+"#"+relation])
	}
	s.addNeeds(&p, v.hops)
	return p
}

// chainNodes joins the hops, the queried end first, into nodes: the user first,
// or the wildcard when its tuple is what grants.
func (s *pathSearch) chainNodes(hops []pathHop, wildcard bool) []pathNode {
	start := pathNode{ref: s.user}
	if wildcard {
		start.ref = s.wildcard
	}
	// A wildcard can be the user asked about, too.
	if strings.HasSuffix(start.ref, ":*") {
		start.conditional = slices.ContainsFunc(hops, func(h pathHop) bool { return h.conditional })
	}
	nodes := []pathNode{start}
	for _, h := range slices.Backward(hops) {
		if last := &nodes[len(nodes)-1]; last.ref == h.obj {
			last.rels = append(last.rels, h.rel)
			continue
		}
		nodes = append(nodes, pathNode{ref: h.obj, rels: []string{h.rel}, via: h.via})
	}
	return nodes
}

// addNeeds notes what the rules on the way ask for, and walks the other sides of
// the "and" nearest the queried object. The chain is already found, so a side
// that runs out of requests is left out and nothing else.
func (s *pathSearch) addNeeds(p *accessPath, hops []pathHop) {
	walked := false
	for i, h := range hops {
		if h.need == nil {
			continue
		}
		if p.needs == nil {
			p.needs = map[string]pathNeed{}
		}
		p.needs[h.obj+"#"+h.rel] = *h.need
		if walked || len(h.need.others) == 0 {
			continue
		}
		walked = true
		for _, k := range h.need.others {
			side := s.judge(k, h.obj, h.rel, true, true)
			if s.stopped() {
				return
			}
			if side.drawn {
				for _, d := range side.hops {
					if d.need != nil {
						p.needs[d.obj+"#"+d.rel] = *d.need
					}
				}
				chain := append(slices.Clone(hops[:i+1]), side.hops...)
				chain[i].pathLink = side.link // this side's way into the "and"
				p.also = append(p.also, s.chainNodes(chain, side.wildcard))
			}
		}
	}
}

func (s *pathSearch) stopped() bool { return s.tooBig || s.failed }

// spend takes one request from the budget, and refuses once the search is over.
func (s *pathSearch) spend() bool {
	if !s.stopped() && s.left == 0 {
		s.tooBig = true
	}
	if s.stopped() {
		return false
	}
	s.left--
	return true
}

// tuple reads one tuple, once.
func (s *pathSearch) tuple(user, rel, obj string) pathTuple {
	key := [3]string{user, rel, obj}
	t, ok := s.tuples[key]
	if ok || !s.spend() {
		return t
	}
	found, conditioned, err := s.direct(user, rel, obj)
	s.failed = err != nil
	t = pathTuple{found, conditioned}
	s.tuples[key] = t
	return t
}

// link judges the tuple that joins a userset, parent or wildcard to obj. One
// that is no longer there to read may have had a condition.
func (s *pathSearch) link(user, rel, obj string) pathTruth {
	if !s.conditions {
		return pathYes
	}
	if t := s.tuple(user, rel, obj); !t.found || t.conditioned {
		return pathMaybe
	}
	return pathYes
}

// holds asks whether the user is in the userset ref, once.
func (s *pathSearch) holds(ref, obj, rel string) pathTruth {
	// One already visited, or being visited, is known to hold.
	if _, ok := s.visited[ref]; ok {
		return pathYes
	}
	truth, ok := s.checked[ref]
	if ok || !s.spend() {
		return truth
	}
	allowed, err := s.check(s.user, rel, obj)
	var refused *openfga.ValidationError
	switch {
	case errors.As(err, &refused):
		// Asking again gets the same answer: a condition on the way lacks a
		// parameter that the whole check could do without.
		truth = pathMaybe
	case err != nil:
		s.failed = true
	case allowed:
		truth = pathYes
	}
	s.checked[ref] = truth
	return truth
}

// visit finds the way to the user under object#relation, which is known to
// hold.
func (s *pathSearch) visit(obj, rel string) pathVerdict {
	ref := obj + "#" + rel
	if ref == s.user {
		return pathVerdict{truth: pathYes, drawn: true}
	}
	if v, ok := s.visited[ref]; ok {
		if v.open {
			s.loops++
			v.open = false
		}
		return v
	}
	loops, closed := s.loops, len(s.closed)
	// While it is being searched it holds, with nothing to draw.
	s.visited[ref] = pathVerdict{truth: pathYes, open: true}
	v := pathVerdict{truth: pathYes}
	own := s.tuple(s.user, rel, obj)
	typ, _, _ := strings.Cut(obj, ":")
	// Under an "and" or a "but not" the tuple is not the whole grant, and Expand
	// names the rest.
	var rule openfga.Userset
	if s.model != nil {
		rule, _ = s.model.Rule(typ, rel)
	}
	switch {
	case s.stopped():
		return v
	case own.found && !own.conditioned && s.model != nil && s.model.GrantsDirectly(typ, rel) &&
		rule.Intersection == nil && rule.Difference == nil &&
		s.model.AcceptsUnconditioned(s.user, rel, obj):
		v.drawn = true
	default:
		if !s.spend() {
			return v
		}
		tree, err := s.expand(rel, obj)
		if s.failed = err != nil; s.failed {
			return v
		}
		s.nameParents(tree, rule)
		v = s.judge(tree, obj, rel, true, true)
	}
	if v.drawn {
		v.hops = append([]pathHop{{obj, rel, v.need, v.link}}, v.hops...)
	}
	v.need, v.link = nil, pathLink{}
	// Nothing to draw may be only because the search came to a userset still
	// open. Until that one is drawn, looking again finds nothing new.
	left := v
	left.open = !v.drawn && s.loops > loops
	s.visited[ref] = left
	switch {
	case left.open:
		s.closed = append(s.closed, ref)
	case v.drawn:
		for _, r := range s.closed[closed:] {
			delete(s.visited, r)
			s.checked[r] = pathYes
		}
		s.closed = s.closed[:closed]
	}
	return v
}

// judge says what one Expand node of obj#rel is worth. known says the node is
// known to hold; walk asks for a route and not only the yes or no.
func (s *pathSearch) judge(n *fga.ResNode, obj, rel string, known, walk bool) pathVerdict {
	var v pathVerdict
	switch {
	case n.Op == fga.ResIntersection && len(n.Children) > 0:
		v = s.judgeAll(n.Children, obj, rel, known, walk)
	case n.Op == fga.ResExclusion && len(n.Children) == 2:
		v = s.judgeButNot(n.Children[0], n.Children[1], obj, rel, known, walk)
	default:
		v = s.judgeAny(n, obj, rel, known, walk)
	}
	if known {
		v.truth = pathYes // the check said so
	}
	return v
}

func (s *pathSearch) judgeAll(kids []*fga.ResNode, obj, rel string, known, walk bool) pathVerdict {
	if known {
		// They all hold: the first with a route to draw will do.
		for i, k := range kids {
			v := s.judge(k, obj, rel, true, walk)
			if v.drawn {
				v.need = s.needAll(kids, i, obj, rel, v.tuple)
			}
			if v.drawn || s.stopped() {
				return v
			}
		}
		return pathVerdict{truth: pathYes}
	}
	v := s.judge(kids[0], obj, rel, false, walk)
	for _, k := range kids[1:] {
		if v.truth == pathNo || s.stopped() {
			break
		}
		v.truth = min(v.truth, s.judge(k, obj, rel, false, false).truth)
	}
	if v.truth == pathNo {
		return pathVerdict{}
	}
	if v.drawn {
		v.need = s.needAll(kids, 0, obj, rel, v.tuple)
	}
	return v
}

// needAll is the "and" of kids, the chain going through the one at i, by the
// user's own tuple when own.
func (s *pathSearch) needAll(kids []*fga.ResNode, i int, obj, rel string, own bool) *pathNeed {
	need := &pathNeed{others: slices.Concat(kids[:i], kids[i+1:])}
	for j, k := range kids {
		need.sides = append(need.sides, s.ruleWords(k, obj, rel, own && i == j))
	}
	return need
}

// ruleWords writes one side of the rule of obj#rel the way the model language
// does. A direct side has no name there: it is "this tuple" only when the chain
// goes through it by the tuple the check asked about.
func (s *pathSearch) ruleWords(n *fga.ResNode, obj, rel string, own bool) string {
	join := map[fga.ResOp]string{fga.ResUnion: " or ", fga.ResIntersection: " and ", fga.ResExclusion: " but not "}
	if op, ok := join[n.Op]; ok {
		parts := make([]string, len(n.Children))
		for i, k := range n.Children {
			parts[i] = s.ruleWords(k, obj, rel, own)
		}
		return "(" + strings.Join(parts, op) + ")"
	}
	if _, name, ok := strings.Cut(n.Computed, "#"); ok {
		return name
	}
	_, tupleset, ok := strings.Cut(n.TTUFrom, "#")
	if !ok {
		if own && obj+"#"+rel == s.asked && slices.Contains(n.Users, s.user) {
			return "this tuple"
		}
		return "a direct grant"
	}
	// With no parent to name it, only the model knows what is taken from it.
	target := s.targets[n]
	if len(n.TTUTo) > 0 {
		_, target, _ = strings.Cut(n.TTUTo[0], "#")
	}
	if target == "" {
		target = "a grant"
	}
	return target + " from " + tupleset
}

// nameParents walks the rule beside its Expand tree, which lists the operands in
// the same order, and keeps the x of each "x from y".
func (s *pathSearch) nameParents(n *fga.ResNode, rule openfga.Userset) {
	var kids []openfga.Userset
	switch {
	case rule.TupleToUserset != nil:
		s.targets[n] = rule.TupleToUserset.ComputedUserset.Relation
	case rule.Union != nil:
		kids = rule.Union.Child
	case rule.Intersection != nil:
		kids = rule.Intersection.Child
	case rule.Difference != nil:
		kids = []openfga.Userset{rule.Difference.Base, rule.Difference.Subtract}
	}
	if len(kids) == len(n.Children) {
		for i, k := range kids {
			s.nameParents(n.Children[i], k)
		}
	}
}

func (s *pathSearch) judgeButNot(base, subtract *fga.ResNode, obj, rel string, known, walk bool) pathVerdict {
	v := s.judge(base, obj, rel, known, walk)
	if v.drawn {
		if v.need == nil {
			v.need = &pathNeed{sides: []string{s.ruleWords(base, obj, rel, v.tuple)}}
		}
		v.need.unless = append(v.need.unless, s.ruleWords(subtract, obj, rel, false))
	}
	if known || v.truth == pathNo || s.stopped() {
		return v
	}
	switch s.judge(subtract, obj, rel, false, false).truth {
	case pathYes:
		return pathVerdict{}
	case pathMaybe:
		v.truth = pathMaybe
	}
	return v
}

// judgeAny takes a union, or a leaf with its entries: the first that is certain
// and has a route, else the only one that could be it.
func (s *pathSearch) judgeAny(n *fga.ResNode, obj, rel string, known, walk bool) pathVerdict {
	var only pathVerdict
	candidates := 0
	// try says when there is no need to look further.
	try := func(v pathVerdict) bool {
		if v.truth == pathYes && (v.drawn || !walk) {
			only, candidates = v, 1
			return true
		}
		if v.truth != pathNo {
			candidates++
			v.truth = max(only.truth, v.truth)
			only = v
		}
		return s.stopped()
	}
	leaf := func() bool {
		// The tuples naming the user come first: they ask the least.
		for _, u := range n.Users {
			switch u {
			case s.user:
				truth := pathYes
				if s.tuple(u, rel, obj).conditioned {
					truth = pathMaybe
				}
				link := pathLink{conditional: truth != pathYes}
				if try(pathVerdict{truth: truth, drawn: walk, tuple: walk, link: link}) {
					return true
				}
			case s.wildcard:
				s.wildcarded[obj+"#"+rel] = true
				truth := s.link(u, rel, obj)
				link := pathLink{conditional: truth != pathYes}
				if try(pathVerdict{truth: truth, drawn: walk, wildcard: walk, link: link}) {
					return true
				}
			}
		}
		for _, u := range n.Users {
			if u != s.user && try(s.follow(u, u, rel, obj, walk)) {
				return true
			}
		}
		if try(s.follow(n.Computed, "", "", "", walk)) {
			return true
		}
		_, tupleset, _ := strings.Cut(n.TTUFrom, "#")
		for _, to := range n.TTUTo {
			parent, _, _ := strings.Cut(to, "#")
			v := s.follow(to, parent, tupleset, obj, walk)
			v.link.via = tupleset
			if try(v) {
				return true
			}
		}
		return false
	}
	if !leaf() {
		for _, k := range n.Children {
			v := s.judge(k, obj, rel, false, walk)
			if v.need != nil && n.Op == fga.ResUnion {
				v.need.choice = true
			}
			if try(v) {
				break
			}
		}
	}
	if candidates > 1 {
		only.drawn, only.hops = false, nil
	}
	return only
}

// follow goes into a userset the user may be in. link and the two after it name
// the tuple that joins it to the object; a computed relation has none.
func (s *pathSearch) follow(ref, link, linkRel, linkObj string, walk bool) pathVerdict {
	obj, rel, ok := strings.Cut(ref, "#")
	if !ok || s.stopped() {
		return pathVerdict{}
	}
	if s.model != nil {
		// A parent of a type without the relation gives nothing, and the server
		// refuses to be asked about it.
		if _, ok := s.model.Rule(typeOf(obj), rel); !ok {
			return pathVerdict{}
		}
	}
	if ref != s.user {
		if held := s.holds(ref, obj, rel); held != pathYes {
			return pathVerdict{truth: held}
		}
	}
	truth := pathYes
	if link != "" {
		truth = s.link(link, linkRel, linkObj)
	}
	v := pathVerdict{}
	if walk {
		v = s.visit(obj, rel)
	}
	v.truth, v.tuple = truth, false // a tuple further down is not this userset's
	v.link = pathLink{conditional: truth != pathYes}
	return v
}

// findPathCmd searches for what grants q (user, relation, object), against the
// store and model the check was made with.
func findPathCmd(ctx context.Context, cl *openfga.Client, storeID, modelID string, model *fga.Graph, q [3]string, qc queryCtx, gen int) tea.Cmd {
	return func() tea.Msg {
		opts := []openfga.RequestOption{openfga.WithStore(storeID), openfga.WithAuthorizationModel(modelID)}
		c := pathClient{
			model: model,
			direct: func(user, rel, obj string) (bool, bool, error) {
				for _, t := range qc.contextual {
					if t.User == user && t.Relation == rel && t.Object == obj {
						return true, t.Condition != nil, nil
					}
				}
				page, err := cl.Tuples.Read(ctx, &openfga.ReadRequest{
					TupleKey: &openfga.ReadRequestTupleKey{User: user, Relation: rel, Object: obj},
					PageSize: 1,
				}, openfga.WithStore(storeID))
				if err != nil || len(page.Tuples) == 0 {
					return false, false, err
				}
				return true, page.Tuples[0].Key.Condition != nil, nil
			},
			expand: func(rel, obj string) (*fga.ResNode, error) {
				res, err := cl.Relationships.Expand(ctx, &openfga.ExpandRequest{
					TupleKey:         openfga.CheckRequestTupleKey{Relation: rel, Object: obj},
					ContextualTuples: contextualTupleKeys(qc.contextual),
					Context:          qc.context,
				}, opts...)
				if err != nil {
					return nil, err
				}
				tree, ok := fga.ParseResolution(res.Tree)
				if !ok {
					return nil, errors.New("empty resolution tree")
				}
				return tree, nil
			},
			check: func(user, rel, obj string) (bool, error) {
				res, err := cl.Relationships.Check(ctx, &openfga.CheckRequest{
					TupleKey:         openfga.CheckRequestTupleKey{User: user, Relation: rel, Object: obj},
					ContextualTuples: contextualTupleKeys(qc.contextual),
					Context:          qc.context,
				}, opts...)
				if err != nil {
					return false, err
				}
				return res.Allowed, nil
			},
		}
		p := findPath(c, q[0], q[1], q[2], pathRequestCap)
		p.added = usesAny(append(p.also, p.nodes), qc.contextual)
		return pathFoundMsg{storeID: storeID, modelID: modelID, gen: gen, path: p}
	}
}

// usesAny reports whether a step of one of the chains is one of the tuples.
func usesAny(chains [][]pathNode, tuples []openfga.TupleKey) bool {
	for _, c := range chains {
		for i := 1; i < len(c); i++ {
			nd, below := c[i], c[i-1]
			user := below.ref
			if len(below.rels) > 0 { // a userset, not the user itself
				user += "#" + below.rels[len(below.rels)-1]
			}
			for j, rel := range nd.rels {
				if j == 0 && nd.via != "" { // the tuple links the parent
					user, rel = below.ref, nd.via
				}
				if slices.ContainsFunc(tuples, func(t openfga.TupleKey) bool {
					return t.User == user && t.Relation == rel && t.Object == nd.ref
				}) {
					return true
				}
				user = nd.ref + "#" + nd.rels[j]
			}
		}
	}
	return false
}

// startPath begins the search behind an allowed check, marking msg so the card
// says it is running. Other results cost nothing.
func (m *Model) startPath(msg *queryResultMsg) tea.Cmd {
	if msg.mode != "check" || !msg.ok || msg.err != nil {
		return nil
	}
	m.cancelPath()
	ctx, cancel := context.WithCancel(m.reqCtx)
	m.pathCancel = cancel
	msg.finding = true
	return findPathCmd(ctx, m.client, msg.storeID, msg.modelID, m.graphFor(msg.modelID), msg.vals, msg.qctx, m.pathGen)
}

// cancelPath stops the running search and disowns its answer. A path already
// found stays with its result.
func (m *Model) cancelPath() {
	if m.pathCancel != nil {
		m.pathCancel()
		m.pathCancel = nil
	}
	m.pathGen++
	m.result.finding, m.modeKept[0].res.finding = false, false
}

// dropPath also forgets what was found, for when it no longer holds.
func (m *Model) dropPath() {
	m.cancelPath()
	m.result.path, m.modeKept[0].res.path = nil, nil
}

// receivePath gives the path to the check it was found for, on screen or parked.
func (m *Model) receivePath(msg pathFoundMsg) tea.Cmd {
	if msg.gen != m.pathGen || staleStore(msg.storeID, m.storeID) || staleModel(msg.modelID, m.modelID) {
		return nil
	}
	res := &m.result
	if m.qmode != 0 {
		res = &m.modeKept[0].res
	}
	if !res.finding {
		return nil
	}
	m.cancelPath()
	res.path = &msg.path
	// A tree that landed first gains the chain's steps, where it was scrolled to.
	if res == &m.result && fga.AddChain(m.resTree, msg.path.chain(res.vals[0])) {
		x, y, wide := m.resVP.XOffset(), m.resVP.YOffset(), lipgloss.Width(m.resVP.GetContent())
		m.refreshResVP()
		// A wider tree is a new layout: it opens at its root, as on a resize.
		if lipgloss.Width(m.resVP.GetContent()) == wide {
			m.resVP.SetXOffset(x)
		}
		m.resVP.SetYOffset(y)
	}
	if len(msg.path.nodes) == 0 {
		return nil
	}
	return m.clock.Play("path", min(time.Duration(msg.path.hops())*pathHopDraw, pathDraw))
}

// chain is the path as usersets, the asked user first, also where the drawing
// starts at a wildcard.
func (p accessPath) chain(user string) []string {
	var out []string
	for i, nd := range p.nodes {
		if i == 0 {
			out = append(out, user)
		}
		for _, rel := range nd.rels {
			out = append(out, nd.ref+"#"+rel)
		}
	}
	return out
}

// hops counts the steps that light up one after another.
func (p accessPath) hops() int {
	n := 0
	for _, nd := range p.nodes {
		n += max(len(nd.rels), 1)
	}
	return n
}

// isTuple reports whether the path is nothing but the tuple of the question q
// (user, relation, object).
func (p accessPath) isTuple(q [3]string) bool {
	return !p.borrowed && len(p.nodes) == 2 && p.nodes[1].via == "" &&
		p.nodes[1].ref == q[2] && slices.Equal(p.nodes[1].rels, q[1:2])
}

// pathWords says what the drawing leaves out: what an "and" or a "but not" asks
// for, which relations of an object follow from the one a line leads to, that a
// wildcard's tuple covers every user, what links a parent, or that the path is
// one tuple. "" when the drawing says it all.
func pathWords(p accessPath, q [3]string) string {
	var out, whole []string // clauses, and sentences of their own
	add := func(list *[]string, words string) {
		if !slices.Contains(*list, words) {
			*list = append(*list, words)
		}
	}
	say := func(words string) { add(&out, words) }
	chains := append([][]pathNode{p.nodes}, p.also...)
	for _, nodes := range chains {
		for _, nd := range nodes {
			from := 0
			follows := func(to int) {
				if to > from {
					say(safeText(nd.rels[from]) + " of the " + safeText(typeOf(nd.ref)) + " also gives the user " + safeText(nd.rels[to]))
				}
			}
			for i, rel := range nd.rels {
				if need, ok := p.needs[nd.ref+"#"+rel]; ok {
					follows(i - 1)
					say(needWords(need, rel, nd.ref, q[2], p.isTuple(q)))
					from = i
				}
			}
			follows(len(nd.rels) - 1)
		}
	}
	for _, c := range chains {
		if !fromWildcard(c) {
			continue
		}
		tuple := safeText(c[0].ref + " " + c[1].rels[0] + " " + c[1].ref)
		every := "every " + safeText(typeOf(c[0].ref))
		switch {
		case c[0].conditional:
			add(&whole, tuple+" counts for "+every+", but a condition on the way has to hold.")
		case len(p.needs) > 0: // not everyone passes the rest of the rule
			add(&whole, tuple+" counts for "+every+".")
		case p.added: // nobody asking without those tuples has it
			add(&whole, "With the tuples you added, "+tuple+" counts for "+every+".")
		default:
			add(&whole, upperFirst(every)+" has this: "+tuple+".")
		}
	}
	// The line to a child is named by the link alone, so the parent's half is
	// said here.
	who := q[0]
	if _, id, ok := strings.Cut(who, ":"); ok && !strings.Contains(who, "#") {
		who = id
	}
	if who == "*" {
		who = "every " + typeOf(q[0])
	}
	for _, c := range chains {
		for i := 2; i < len(c); i++ {
			if via := c[i].via; via != "" {
				parent := safeText(c[i-1].ref)
				add(&whole, parent+" is the "+safeText(via)+" of "+safeText(c[i].ref)+", and "+
					safeText(who)+" is "+asRelation(safeText(c[i-1].rels[0]))+" of "+parent+".")
			}
		}
	}
	said := strings.Join(out, " · ")
	switch {
	case len(p.needs) == 0 && p.isTuple(q) && len(whole) == 0:
		return "Granted by this exact tuple."
	case said != "" && (len(p.needs) > 0 || len(whole) > 0):
		said += "."
	}
	// The sentences come first: a short pane cuts from the bottom.
	if said != "" {
		whole = append(whole, said)
	}
	return strings.Join(whole, " ")
}

// fromWildcard reports whether the chain starts at a wildcard's tuple.
func fromWildcard(c []pathNode) bool { return len(c) > 1 && strings.HasSuffix(c[0].ref, ":*") }

// needWords says what rel on obj asks for, without the closing period. asked is
// the queried object, and tuple says the chain is nothing but the asked tuple.
func needWords(need pathNeed, rel, obj, asked string, tuple bool) string {
	all := slices.Clone(need.sides)
	for _, u := range need.unless {
		all = append(all, "not "+u)
	}
	list := all[0]
	if last := len(all) - 1; last > 0 {
		list = strings.Join(all[:last], ", ") + " and " + all[last]
	}
	both := len(all) == 2 && len(need.unless) == 0
	rel = safeText(rel)
	if at := slices.Index(all, "this tuple"); tuple && both && at >= 0 {
		list = "This tuple and " + safeText(all[1-at]) + " of " + safeText(obj)
		if need.choice {
			return list + " together give " + rel
		}
		return list + ". " + rel + " needs both"
	}
	list = safeText(list)
	if need.choice {
		// A relation keeps its name as written; these two are plain words.
		if strings.HasPrefix(list, "this tuple") || strings.HasPrefix(list, "a direct grant") {
			list = strings.ToUpper(list[:1]) + list[1:]
		}
		return list + " together give " + rel
	}
	switch {
	case both:
		list = "both " + list
	case len(all) > 2:
		list = "all of " + list
	}
	if obj != asked {
		rel += " on " + safeText(obj)
	}
	return rel + " needs " + list
}

// checkCard is a check's verdict with what grants it or that nothing does, at
// most w by rows.
func (m Model) checkCard(w, rows int) string {
	msg := m.result
	out := []string{answerChip(msg) + "  " + style.Faint.Render(itoa(int(msg.ms))+"ms")}
	if len(msg.lines) > 1 { // the first repeats the question
		for _, l := range msg.lines[1:] {
			out = append(out, style.Faint.Render(safeText(l)))
		}
	}

	gap := []string{""}
	if rows >= roomyCard {
		gap = []string{"", ""}
	}
	wrap := func(st lipgloss.Style, s string) []string {
		lines := strings.Split(ansi.Wordwrap(s, max(w, 1), ""), "\n")
		for i, l := range lines {
			lines[i] = st.Render(l)
		}
		return lines
	}
	note := func(s string) { out = append(append(out, gap...), wrap(style.Faint, s)...) }
	switch p := msg.path; {
	case !msg.ok:
		st := lipgloss.NewStyle().Foreground(style.Muted)
		why, offer := m.deniedWords(msg)
		cut := func(s string) []string { return strings.Split(ansi.Wordwrap(s, max(w, 1), ""), "\n") }
		lines := cut(why)
		if offer != "" {
			lines = append(lines, cut(offer)...)
		}
		// The gap gives way before the tuple is cut.
		if offer != "" && rows-len(out)-len(gap) < len(cut(offer)) {
			gap = nil
		}
		if room := rows - len(out) - len(gap); room > 0 && room < len(lines) {
			whole := false
			// Short of rows, the tuple comes before the reason.
			if offer != "" {
				first := cut(offer)
				lines, whole = append(first, cut(why)...), room == len(first)
			}
			lines = lines[:room]
			// A sentence cut short must not read as whole.
			if !whole {
				lines[room-1] = ansi.Truncate(lines[room-1], max(w-1, 0), "") + "…"
			}
		}
		out = append(out, gap...)
		for _, l := range lines {
			out = append(out, st.Render(l))
		}
	case msg.finding:
		note("finding the path…")
	case p == nil: // no search was made
	case p.tooBig:
		note(notFoundWords())
	case p.failed:
		note("Could not read the way in. ctrl+s tries again.")
	case len(p.nodes) == 0:
		note("no path to draw: the answer depends on context or contextual tuples")
	default:
		// The words stay where the drawing cannot say them.
		keep := p.isTuple(msg.vals) || len(p.needs) > 0 || fromWildcard(p.nodes)
		words := []string(nil)
		if s := pathWords(*p, msg.vals); s != "" {
			words = append([]string{""}, wrap(style.Faint, s)...)
		}
		across, room := m.pathAcross(*p, w), rows-len(out)-len(gap)
		every := m.pathSides(*p, w, room-len(words))
		switch {
		case every != nil:
			out = append(append(append(out, gap...), every...), words...)
		case across != nil && room-len(words) >= len(across):
			out = append(append(append(out, gap...), across...), words...)
		// A longer path cut to size takes five rows.
		// Before the note, it takes what it needs of the note's rows.
		case room >= min(5, 2*len(p.nodes)-1):
			tail := 0
			if keep {
				tail = len(words)
			}
			out = append(append(out, gap...), m.pathRows(*p, w, max(room-tail, min(3, room)))...)
			if keep { // else the rows name every relation themselves
				out = append(out, words...)
			}
		case keep: // the note says what matters most
			out = append(out, words...)
		default:
			if across != nil && room >= 0 {
				out = append(out, "")
			}
			out = append(out, style.Faint.Render(icons.ASCII("… ")+plural(len(p.nodes)-1, "step")+" not shown"))
		}
	}
	return clip(out, w, rows)
}

// notFoundWords says that the search stopped at its limit, which is not that
// there is no path.
func notFoundWords() string { return "Not found within " + itoa(pathRequestCap) + " checks" }

// roomyCard is the rows from which a check's drawing stands well clear of its
// verdict.
const roomyCard = 14

// stepMarks are a reached step and one not reached. They differ by shape, so the
// state reads without colour.
func stepMarks() (lit, unlit string) {
	if icons.Current() == icons.ModeOff {
		return "█", "░"
	}
	return "●", "○"
}

// pathPaint is the colour of the step i of total and whether the animation has
// reached it.
func (m Model) pathPaint(total int) func(i int) (color.Color, bool) {
	progress := m.clock.Linear("path")
	return func(i int) (color.Color, bool) {
		if progress == 0 || progress*float64(total) < float64(i) {
			return style.Faintc, false
		}
		return viz.GradAt(float64(i) / float64(max(total-1, 1))), true
	}
}

// pathArrow joins two boxes of the chain drawn left to right: what stands over
// the line, and the line of n cells.
type pathArrow struct {
	label string
	line  func(n int) string
}

// arrowMost is the most cells an arrow gets where there is room for more.
const arrowMost = 22

// across puts boxes side by side with the arrows between them, at most w cells
// wide; nil when they do not fit.
func across(boxes [][3]string, arrows []pathArrow, w int) []string {
	widths, used := make([]int, len(arrows)), 0
	for _, b := range boxes {
		used += lipgloss.Width(b[0])
	}
	for i, a := range arrows {
		widths[i] = max(6, lipgloss.Width(a.label)+2)
		used += widths[i]
	}
	if used > w {
		return nil
	}
	spare := w - used
	for i := range widths {
		extra := min(spare/(len(widths)-i), max(arrowMost-widths[i], 0))
		widths[i] += extra
		spare -= extra
	}
	var rows [3]string
	add := func(cells [3]string) {
		for r := range rows {
			rows[r] += cells[r]
		}
	}
	for i, a := range arrows {
		add(boxes[i])
		n := widths[i]
		add([3]string{lipgloss.PlaceHorizontal(n, lipgloss.Center, a.label), a.line(n), strings.Repeat(" ", n)})
	}
	add(boxes[len(arrows)])
	return rows[:]
}

// pathBox is name in a box, its border in the colour border.
func pathBox(name string, border color.Color) [3]string {
	rule := strings.Repeat("─", lipgloss.Width(name)+2)
	side := viz.Fg(border, "│")
	return [3]string{viz.Fg(border, "╭"+rule+"╮"), side + " " + name + " " + side, viz.Fg(border, "╰"+rule+"╯")}
}

// pathAcross draws the chain from the user on the left, lit as far as the
// animation has got; nil when it is wider than w. Lit and unlit lines differ by
// shape.
func (m Model) pathAcross(p accessPath, w int) []string {
	paint := m.pathPaint(p.hops())
	line, faint, tip := "─", "┄", "▶"
	if icons.Current() == icons.ModeOff {
		line, faint, tip = "-", ".", ">"
	}
	var (
		boxes  [][3]string
		arrows []pathArrow
		step   int
	)
	for i, nd := range p.nodes {
		start := step
		step += max(len(nd.rels), 1)
		_, on := paint(start)
		if i > 0 {
			// The link to a child says more than the relation it then gives.
			name := safeText(cmp.Or(nd.via, nd.rels[0]))
			a := pathArrow{
				label: viz.Fg(style.Faintc, name),
				line:  func(n int) string { return viz.Fg(style.Faintc, strings.Repeat(faint, n-1)+tip) },
			}
			if on {
				a.label = viz.Fg(viz.GradAt(1), name)
				a.line = func(n int) string { return style.Gradient(strings.Repeat(line, n-1) + tip) }
			}
			arrows = append(arrows, a)
		}
		part, border := style.Fg, style.Muted // the ends are what was asked about
		switch i {
		case 0:
			part, border = style.TupleUser, style.TupleUser
		case len(p.nodes) - 1:
			part, border = style.TupleObject, style.TupleObject
		}
		name := viz.Bold(part, safeText(nd.ref))
		if !on {
			name, border = viz.Fg(style.Muted, safeText(nd.ref)), style.Faintc
		}
		boxes = append(boxes, pathBox(name, border))
	}
	return across(boxes, arrows, w)
}

// pathSides draws every side of an "and", one chain under the other; nil when
// there is one chain only or they do not all fit w by room.
func (m Model) pathSides(p accessPath, w, room int) []string {
	if len(p.also) == 0 {
		return nil
	}
	chains := append([][]pathNode{p.nodes}, p.also...)
	var out []string
	for _, c := range chains {
		out = append(out, m.pathAcross(accessPath{nodes: c}, w)...)
	}
	// Three rows each: every one fitted the width.
	if len(out) == 3*len(chains) && len(out) <= room {
		return out
	}
	out = nil
	for i, c := range chains {
		if i > 0 {
			out = append(out, "") // or two chains read as one
		}
		out = append(out, m.pathRows(accessPath{nodes: c}, w, 2*len(c)-1)...)
	}
	if len(out) > room {
		return nil
	}
	return out
}

// pathRows draws the chain from the user down, lit as far as the animation has
// got. One too long for room keeps both its ends.
func (m Model) pathRows(p accessPath, w, room int) []string {
	paint := m.pathPaint(p.hops())

	// Nodes take a line each with a rail between them.
	n, head, tail := len(p.nodes), len(p.nodes), 0
	if items := (room + 1) / 2; n > items {
		keep := max(items-1, 2) // one line says what was left out
		head, tail = (keep+1)/2, keep/2
	}
	// Names are cut only for what the mark and the widest trail need; a trail
	// that can lose its middle counts as short as that.
	refW, trailW := 0, 0
	lit, unlit := stepMarks()
	for _, nd := range p.nodes {
		refW = max(refW, lipgloss.Width(safeText(nd.ref)))
		rels := nd.rels
		if last := len(rels) - 1; last > 1 {
			rels = []string{rels[0], "…", rels[last]}
		}
		if len(rels) > 0 {
			trailW = max(trailW, 3+lipgloss.Width(relTrail(rels, func(int) color.Color { return style.Fg })))
		}
	}
	refW = min(refW, max(w-lipgloss.Width(lit)-2-trailW, w/3))

	var out []string
	step := 0
	for i, nd := range p.nodes {
		start := step
		step += max(len(nd.rels), 1)
		hidden := i >= head && i < n-tail
		if hidden && i != head {
			continue
		}
		c, on := paint(start)
		if i > 0 {
			rail := "│"
			if on {
				rail = "┃"
			}
			if nd.via != "" && !hidden {
				rail = ansi.Truncate(rail+" "+safeText(nd.via), w, "…")
			}
			out = append(out, viz.Fg(c, rail))
		}
		if hidden {
			out = append(out, style.Faint.Render("… "+itoa(n-head-tail)+" more …"))
			continue
		}
		dot, name := unlit, viz.Fg(style.Muted, padRight(ansi.Truncate(safeText(nd.ref), refW, "…"), refW))
		if on {
			part := style.Fg // the ends are the user and the object asked about
			switch i {
			case 0:
				part = style.TupleUser
			case n - 1:
				part = style.TupleObject
			}
			dot, name = lit, viz.Bold(part, padRight(ansi.Truncate(safeText(nd.ref), refW, "…"), refW))
		}
		line := viz.Fg(c, dot) + "  " + name
		if last := len(nd.rels) - 1; last >= 0 {
			at := func(k int) color.Color { rc, _ := paint(start + k); return rc }
			trail := relTrail(nd.rels, at)
			if last > 1 && lipgloss.Width(line)+3+lipgloss.Width(trail) > w {
				// Keep the two ends, the relation held on the object above all.
				trail = relTrail([]string{nd.rels[0], "…", nd.rels[last]}, func(k int) color.Color { return at(k * last / 2) })
			}
			line += "   " + trail
		}
		out = append(out, line)
	}
	return out
}
