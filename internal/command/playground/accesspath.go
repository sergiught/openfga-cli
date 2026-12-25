package playground

import (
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
	"github.com/sergiught/openfga-cli/internal/ui/shell"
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
}

type accessPath struct {
	nodes []pathNode // user first; none when no path was found
	// borrowed marks a path of one step that is not, or may not be, the asked
	// tuple's own: a wildcard's tuple or a userset's definition grants it too,
	// and the two draw the same.
	borrowed       bool
	tooBig, failed bool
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

type pathHop struct{ obj, rel string }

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
}

type pathTuple struct{ found, conditioned bool }

type pathSearch struct {
	pathClient
	user, wildcard string
	left           int
	conditions     bool // links may have one, so they are read
	tooBig, failed bool

	// What was asked once already, by userset or by tuple.
	visited map[string]pathVerdict
	checked map[string]bool
	tuples  map[[3]string]pathTuple
	// wildcarded holds the usersets that list the user's wildcard.
	wildcarded map[string]bool
}

// findPath looks for one chain that grants user the relation on object, which a
// check has allowed. Expand judges neither conditions nor what an operator
// needs, so a chain is returned only when it is known to grant.
func findPath(c pathClient, user, relation, object string, budget int) accessPath {
	s := &pathSearch{
		pathClient: c, user: user, left: budget,
		conditions: c.model == nil || c.model.HasConditions(),
		visited:    map[string]pathVerdict{},
		checked:    map[string]bool{},
		tuples:     map[[3]string]pathTuple{},
		wildcarded: map[string]bool{},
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
	p := accessPath{nodes: []pathNode{{ref: user}}}
	for _, h := range slices.Backward(v.hops) {
		if last := &p.nodes[len(p.nodes)-1]; last.ref == h.obj {
			last.rels = append(last.rels, h.rel)
			continue
		}
		p.nodes = append(p.nodes, pathNode{ref: h.obj, rels: []string{h.rel}})
	}
	if len(p.nodes) == 2 && len(p.nodes[1].rels) == 1 {
		own := s.tuples[[3]string{user, relation, object}]
		p.borrowed = !own.found || (own.conditioned && s.wildcarded[object+"#"+relation])
	}
	return p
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
func (s *pathSearch) holds(ref, obj, rel string) bool {
	// One already visited, or being visited, is known to hold.
	if _, ok := s.visited[ref]; ok {
		return true
	}
	allowed, ok := s.checked[ref]
	if ok || !s.spend() {
		return allowed
	}
	allowed, err := s.check(s.user, rel, obj)
	s.failed = err != nil
	s.checked[ref] = allowed
	return allowed
}

// visit finds the way to the user under object#relation, which is known to
// hold.
func (s *pathSearch) visit(obj, rel string) pathVerdict {
	ref := obj + "#" + rel
	if ref == s.user {
		return pathVerdict{truth: pathYes, drawn: true}
	}
	if v, ok := s.visited[ref]; ok {
		return v
	}
	// While it is being searched it holds, with nothing to draw.
	s.visited[ref] = pathVerdict{truth: pathYes}
	v := pathVerdict{truth: pathYes}
	own := s.tuple(s.user, rel, obj)
	typ, _, _ := strings.Cut(obj, ":")
	switch {
	case s.stopped():
		return v
	case own.found && !own.conditioned && s.model != nil && s.model.GrantsDirectly(typ, rel) &&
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
		v = s.judge(tree, obj, rel, true, true)
	}
	if v.drawn {
		v.hops = append([]pathHop{{obj, rel}}, v.hops...)
	}
	s.visited[ref] = v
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
		for _, k := range kids {
			if v := s.judge(k, obj, rel, true, walk); v.drawn || s.stopped() {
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
	return v
}

func (s *pathSearch) judgeButNot(base, subtract *fga.ResNode, obj, rel string, known, walk bool) pathVerdict {
	v := s.judge(base, obj, rel, known, walk)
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
			only = pathVerdict{truth: max(only.truth, v.truth), drawn: v.drawn, hops: v.hops}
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
				if try(pathVerdict{truth: truth, drawn: walk}) {
					return true
				}
			case s.wildcard:
				s.wildcarded[obj+"#"+rel] = true
				if try(pathVerdict{truth: s.link(u, rel, obj), drawn: walk}) {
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
			if try(s.follow(to, parent, tupleset, obj, walk)) {
				return true
			}
		}
		return false
	}
	if !leaf() {
		for _, k := range n.Children {
			if try(s.judge(k, obj, rel, false, walk)) {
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
	if !ok || s.stopped() || (ref != s.user && !s.holds(ref, obj, rel)) {
		return pathVerdict{}
	}
	truth := pathYes
	if link != "" {
		truth = s.link(link, linkRel, linkObj)
	}
	v := pathVerdict{}
	if walk {
		v = s.visit(obj, rel)
	}
	v.truth = truth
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
		return pathFoundMsg{storeID: storeID, modelID: modelID, gen: gen, path: findPath(c, q[0], q[1], q[2], pathRequestCap)}
	}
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
	if res == &m.result && fga.AddChain(m.resTree, msg.path.chain()) {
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

// chain is the path as usersets, the user first.
func (p accessPath) chain() []string {
	var out []string
	for i, nd := range p.nodes {
		if i == 0 {
			out = append(out, nd.ref)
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
	return !p.borrowed && len(p.nodes) == 2 && p.nodes[1].ref == q[2] && slices.Equal(p.nodes[1].rels, q[1:2])
}

// deniedWords says in two columns that nothing grants a check, and names the
// key that shows why, when one does.
func (m Model) deniedWords(user, rel string, w int) []string {
	say := func(s string) string { return viz.Fg(style.Muted, s) }
	lines := []string{say("Nothing gives ") + viz.Fg(style.TupleUser, user) + " " +
		viz.Fg(style.TupleRelation, rel) + say(" on this object.")}
	if m.focus != shell.FocusSidebar {
		k := "w"
		if m.editing {
			k = "ctrl+w"
		}
		lines = append(lines, say("Press ")+style.Key.Render(k)+say(" to see where it stops."))
	}
	return strings.Split(lipgloss.Wrap(strings.Join(lines, "\n"), max(w, 1), ""), "\n")
}

// checkCard is a check's verdict with what grants or withholds it, at most w by
// rows. said puts the answer in words beside the chip, for one column; without
// it the drawing above asks the question.
func (m Model) checkCard(w, rows int) string {
	msg := m.result
	user, rel, obj := safeText(msg.vals[0]), safeText(msg.vals[1]), safeText(msg.vals[2])

	verdict := answerChip(msg)
	out := []string{verdict + "  " + style.Faint.Render(itoa(int(msg.ms))+"ms")}
	if len(msg.lines) > 1 { // the first repeats the question
		for _, l := range msg.lines[1:] {
			out = append(out, style.Faint.Render(safeText(l)))
		}
	}

	note := func(s string) {
		out = append(out, "")
		for _, l := range strings.Split(ansi.Wordwrap(s, max(w, 1), ""), "\n") {
			out = append(out, style.Faint.Render(l))
		}
	}
	switch p := msg.path; {
	case !msg.ok:
		// The words come whole; the drawing takes what they leave.
		words := m.deniedWords(user, rel, w)
		room := rows - len(out) - len(words) - 2
		across := deniedAcross(user, rel, obj, w)
		switch {
		case across != nil && room >= len(across):
			out = append(append(out, ""), across...)
		case room >= len(deniedRows(user, rel, obj)):
			out = append(append(out, ""), deniedRows(user, rel, obj)...)
		}
		out = append(append(out, ""), words...)
	case msg.finding:
		note("finding the path…")
	case p == nil: // no search was made
	case p.tooBig:
		note("the path is too big to draw")
	case p.failed:
		note("the path could not be read")
	case len(p.nodes) == 0:
		note("no path to draw: the answer depends on context or contextual tuples")
	default:
		direct := p.isTuple(msg.vals)
		across, room := m.pathAcross(*p, w), rows-len(out)-1
		tail := 0
		if direct {
			tail = 2 // the note and the blank row over it
		}
		switch {
		case across != nil && room-tail >= len(across):
			out = append(append(out, ""), across...)
		// A longer path cut to size takes five rows.
		// Before the note, it takes what it needs of the note's rows.
		case room >= min(5, 2*len(p.nodes)-1):
			out = append(append(out, ""), m.pathRows(*p, w, max(room-tail, min(3, room)))...)
		case !direct: // the note says all there is of a direct grant
			if across != nil && room >= 0 {
				out = append(out, "")
			}
			out = append(out, style.Faint.Render(icons.ASCII("… ")+plural(len(p.nodes)-1, "step")+" not shown"))
		}
		if direct {
			note("Granted by this exact tuple.")
		}
	}
	return clip(out, w, rows)
}

// stepMarks are a reached step, one not reached, and a refused one. Lit and
// unlit differ by shape, so the state reads without colour.
func stepMarks() (lit, unlit, refused string) {
	if icons.Current() == icons.ModeOff {
		return "█", "░", icons.I().Cross
	}
	return "●", "○", "✗"
}

func deniedRows(user, rel, obj string) []string {
	lit, unlit, refused := stepMarks()
	gap := viz.Fg(style.Blend(style.BgBase, style.Red, 0.8), "╎")
	return []string{
		viz.Fg(style.Fg, lit+" ") + viz.Fg(style.TupleUser, user),
		gap,
		viz.Fg(style.Red, refused+" no path"),
		gap,
		viz.Fg(style.Faintc, unlit+" ") + viz.Fg(style.TupleObject, obj) + viz.Fg(style.Muted, "  "+rel),
	}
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
// the line, the fewest cells it takes, and the line of n cells.
type pathArrow struct {
	label string
	min   int
	line  func(n int) string
}

// across puts boxes side by side with the arrows between them, spread over w
// cells; nil when they do not fit.
func across(boxes [][3]string, arrows []pathArrow, w int) []string {
	widths, used := make([]int, len(arrows)), 0
	for _, b := range boxes {
		used += lipgloss.Width(b[0])
	}
	for i, a := range arrows {
		widths[i] = max(a.min, lipgloss.Width(a.label)+2)
		used += widths[i]
	}
	if used > w {
		return nil
	}
	spare := w - used
	for i := range widths {
		extra := spare / (len(widths) - i)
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
		c, on := paint(start)
		if i > 0 {
			shape := faint
			if on {
				shape = line
			}
			arrows = append(arrows, pathArrow{
				label: relTrail(nd.rels, func(k int) color.Color { rc, _ := paint(start + k); return rc }),
				min:   6,
				line:  func(n int) string { return " " + viz.Fg(c, strings.Repeat(shape, n-3)+tip) + " " },
			})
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

// deniedAcross is deniedRows left to right; nil when it is wider than w.
func deniedAcross(user, rel, obj string, w int) []string {
	_, _, refused := stepMarks()
	gap := "╌"
	if icons.Current() == icons.ModeOff {
		gap = "-"
	}
	mark := " " + refused + " no path "
	red := style.Blend(style.BgBase, style.Red, 0.8)
	return across(
		[][3]string{
			pathBox(viz.Bold(style.TupleUser, user), style.TupleUser),
			pathBox(viz.Bold(style.TupleObject, obj), style.TupleObject),
		},
		[]pathArrow{{
			label: viz.Fg(style.TupleRelation, rel),
			min:   lipgloss.Width(mark) + 6,
			line: func(n int) string {
				left := n - 2 - lipgloss.Width(mark)
				return " " + viz.Fg(red, strings.Repeat(gap, left/2)) + viz.Fg(style.Red, mark) +
					viz.Fg(red, strings.Repeat(gap, left-left/2)) + " "
			},
		}},
		w)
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
	lit, unlit, _ := stepMarks()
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
