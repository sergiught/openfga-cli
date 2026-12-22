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
	nodes          []pathNode // user first; none when no path was found
	tooBig, failed bool
}

type pathClient struct {
	direct func(user, rel, obj string) (found, conditioned bool, err error)
	expand func(rel, obj string) (*fga.ResNode, error)
	check  func(user, rel, obj string) (bool, error)
}

type pathFoundMsg struct {
	storeID, modelID string
	gen              int
	path             accessPath
}

type pathHop struct{ obj, rel string }

// pathRoute is the way down to the user, the queried end first.
type pathRoute struct {
	hops        []pathHop
	conditioned bool // it ends on a tuple with a condition
}

type pathSearch struct {
	pathClient
	user, wildcard string
	left           int
	seen           map[string]bool
	tooBig, failed bool
}

// findPath looks for one chain that grants user the relation on object, asking
// the cheapest question first at every step.
func findPath(c pathClient, user, relation, object string, budget int) accessPath {
	s := &pathSearch{pathClient: c, user: user, left: budget, seen: map[string]bool{}}
	// A wildcard stands for plain users only, not for usersets of the type.
	if typ, _, ok := strings.Cut(user, ":"); ok && !strings.Contains(user, "#") {
		s.wildcard = typ + ":*"
	}
	r, ok := s.visit(object, relation)
	switch {
	case s.tooBig || s.failed:
		return accessPath{tooBig: s.tooBig, failed: s.failed}
	case !ok:
		return accessPath{}
	}
	p := accessPath{nodes: []pathNode{{ref: user}}}
	for _, h := range slices.Backward(r.hops) {
		if last := &p.nodes[len(p.nodes)-1]; last.ref == h.obj {
			last.rels = append(last.rels, h.rel)
			continue
		}
		p.nodes = append(p.nodes, pathNode{ref: h.obj, rels: []string{h.rel}})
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

// visit finds the user under object#relation. A conditioned tuple is kept
// aside and used only when nothing else grants.
func (s *pathSearch) visit(obj, rel string) (pathRoute, bool) {
	if obj+"#"+rel == s.user {
		return pathRoute{}, true
	}
	s.seen[obj+"#"+rel] = true
	if !s.spend() {
		return pathRoute{}, false
	}
	found, conditioned, err := s.direct(s.user, rel, obj)
	if s.failed = err != nil; s.failed {
		return pathRoute{}, false
	}
	here := pathRoute{hops: []pathHop{{obj, rel}}, conditioned: conditioned}
	if found && !conditioned {
		return here, true
	}
	if !s.spend() {
		return pathRoute{}, false
	}
	tree, err := s.expand(rel, obj)
	if s.failed = err != nil; s.failed {
		return pathRoute{}, false
	}
	below, ok := s.walk(tree, conditioned)
	if ok && (!below.conditioned || !found) {
		return pathRoute{hops: append(here.hops, below.hops...), conditioned: below.conditioned}, true
	}
	return here, found
}

// walk follows one Expand node. ownConditioned says the user's own tuple here
// has a condition, so being listed is not enough to end on.
func (s *pathSearch) walk(n *fga.ResNode, ownConditioned bool) (best pathRoute, found bool) {
	for _, u := range n.Users {
		if u == s.wildcard || (u == s.user && !ownConditioned) {
			return pathRoute{}, true
		}
	}
	// try keeps the first conditioned route and says when an unconditioned one
	// ends the looking.
	try := func(r pathRoute, ok bool) bool {
		if ok && (!found || !r.conditioned) {
			best, found = r, true
		}
		return s.stopped() || (ok && !r.conditioned)
	}
	refs := slices.Concat(n.Users, []string{n.Computed}, n.TTUTo)
	for _, ref := range refs {
		if try(s.follow(ref)) {
			return best, found
		}
	}
	kids := n.Children
	if n.Op == fga.ResExclusion && len(kids) > 0 {
		kids = kids[:1] // what is subtracted grants nothing
	}
	for _, k := range kids {
		if try(s.walk(k, ownConditioned)) {
			break
		}
	}
	return best, found
}

// follow goes into a userset the user turns out to be in.
func (s *pathSearch) follow(ref string) (pathRoute, bool) {
	obj, rel, ok := strings.Cut(ref, "#")
	if !ok || s.seen[ref] {
		return pathRoute{}, false
	}
	if ref == s.user {
		return pathRoute{}, true
	}
	s.seen[ref] = true
	if !s.spend() {
		return pathRoute{}, false
	}
	allowed, err := s.check(s.user, rel, obj)
	if s.failed = err != nil; s.failed || !allowed {
		return pathRoute{}, false
	}
	return s.visit(obj, rel)
}

// findPathCmd searches for what grants q (user, relation, object), against the
// store and model the check was made with.
func findPathCmd(ctx context.Context, cl *openfga.Client, storeID, modelID string, q [3]string, qc queryCtx, gen int) tea.Cmd {
	return func() tea.Msg {
		opts := []openfga.RequestOption{openfga.WithStore(storeID), openfga.WithAuthorizationModel(modelID)}
		c := pathClient{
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
	return findPathCmd(ctx, m.client, msg.storeID, msg.modelID, msg.vals, msg.qctx, m.pathGen)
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
	if len(msg.path.nodes) == 0 {
		return nil
	}
	return m.clock.Play("path", min(time.Duration(msg.path.hops())*pathHopDraw, pathDraw))
}

// hops counts the steps that light up one after another.
func (p accessPath) hops() int {
	n := 0
	for _, nd := range p.nodes {
		n += max(len(nd.rels), 1)
	}
	return n
}

// checkCard is a check's verdict with what grants or withholds it, no wider
// than the pane and short enough to leave the query mode and summary above it.
func (m Model) checkCard() string {
	msg := m.result
	w, h := m.contentSize()
	rows := h - 3 // the mode strip, the form's summary and the Result label
	user, rel, obj := safeText(msg.vals[0]), safeText(msg.vals[1]), safeText(msg.vals[2])

	verdict := style.Chip(" "+icons.I().Cross+" DENIED ", style.OnAccent, style.Red)
	link := " does not have "
	if msg.ok {
		verdict = style.Chip(" "+icons.I().Check+" ALLOWED ", style.OnAccent, style.Green)
		link = " has "
	}
	said := viz.Bold(style.Fg, user) + viz.Fg(style.Muted, link) + viz.Bold(style.Fg, rel) +
		viz.Fg(style.Muted, " on ") + viz.Bold(style.Fg, obj)
	meta := style.Faint.Render(itoa(int(msg.ms)) + "ms")
	var out []string
	if head := verdict + "  " + said; lipgloss.Width(head)+1+lipgloss.Width(meta) <= w {
		out = []string{viz.Spread(head, meta, w)}
	} else {
		out = []string{viz.Spread(verdict, meta, w), said}
	}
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
		out = append(out, "")
		out = append(out, deniedRows(user, rel, obj)...)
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
		out = append(out, "")
		out = append(out, m.pathRows(*p, w, rows-len(out))...)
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
		viz.Fg(style.Fg, lit+" "+user),
		gap,
		viz.Fg(style.Red, refused+" no path"),
		gap,
		viz.Fg(style.Faintc, unlit+" ") + viz.Fg(style.Muted, obj+"  "+rel),
	}
}

// pathRows draws the chain from the user down, lit as far as the animation has
// got. One too long for room keeps both its ends.
func (m Model) pathRows(p accessPath, w, room int) []string {
	progress, total := m.clock.Linear("path"), p.hops()
	paint := func(i int) (color.Color, bool) {
		if progress == 0 || progress*float64(total) < float64(i) {
			return style.Faintc, false
		}
		return viz.GradAt(float64(i) / float64(max(total-1, 1))), true
	}

	// Nodes take a line each with a rail between them.
	n, head, tail := len(p.nodes), len(p.nodes), 0
	if items := (room + 1) / 2; n > items {
		keep := max(items-1, 2) // one line says what was left out
		head, tail = (keep+1)/2, keep/2
	}
	refW := 0
	for _, nd := range p.nodes {
		refW = max(refW, lipgloss.Width(safeText(nd.ref)))
	}
	refW = min(refW, w/2)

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
		lit, unlit, _ := stepMarks()
		dot, name := unlit, viz.Fg(style.Muted, padRight(ansi.Truncate(safeText(nd.ref), refW, "…"), refW))
		if on {
			dot, name = lit, viz.Bold(style.Fg, padRight(ansi.Truncate(safeText(nd.ref), refW, "…"), refW))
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
