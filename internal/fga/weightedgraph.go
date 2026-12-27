package fga

import (
	"cmp"
	"image/color"
	"maps"
	"sort"
	"strconv"
	"strings"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/style"
)

// This file renders an authorization model as a fully-expanded *weighted graph*,
// in the style of openfga/model-visualizer: relation nodes, operator nodes
// (union/intersection/exclusion), logical-direct-grouping nodes, tuple-to-userset
// targets and terminal type nodes, each annotated with per-terminal-type weights
// (1..∞). It reuses the low-level canvas and glyph helpers from diagram.go, but
// lays the graph out (Sugiyama-style, with virtual routing nodes) and paints the
// edges here so long edges travel in clean lanes rather than across the boxes.

// wgKind classifies a node, mirroring model-visualizer's NodeType.
type wgKind int

const (
	wgRelation wgKind = iota // SpecificTypeAndRelation, e.g. document#viewer
	wgType                   // SpecificType, e.g. user
	wgOperator               // OperatorNode, e.g. union
	wgGrouping               // LogicalDirectGrouping, e.g. document#direct:viewer
)

// wgEdgeKind mirrors model-visualizer's EdgeType.
type wgEdgeKind int

const (
	wgDirect wgEdgeKind = iota
	wgRewrite
	wgTTU
	wgLogical
)

type wgNode struct {
	id      string
	display string // shown label (operator nodes show "union", others show id)
	kind    wgKind
	weights map[string]int // terminal type -> cost, weightRecursive for ∞
}

type wgEdge struct {
	from, to string
	kind     wgEdgeKind
	taken    string // "but not …" on the branch an exclusion takes away
}

// weightedGraph is the expanded, weight-annotated view of an authorization model.
type weightedGraph struct {
	nodes []*wgNode
	edges []wgEdge
	index map[string]*wgNode
	opSeq int
}

// buildWeightedGraph expands a model into its weighted graph.
func buildWeightedGraph(m *openfga.AuthorizationModel) weightedGraph {
	rules := map[string]map[string]openfga.Userset{}
	directs := map[string]map[string][]string{}
	for _, td := range m.TypeDefinitions {
		rules[td.Type] = td.Relations
		directs[td.Type] = directTypesByRelation(td.Metadata)
	}

	wc := &weightCalc{rules: rules, directs: directs, state: map[string]int{}, memo: map[string]map[string]int{}}

	g := weightedGraph{index: map[string]*wgNode{}}

	for _, td := range m.TypeDefinitions {
		if len(td.Relations) == 0 {
			// A pure subject type (user, employee) is a terminal node; it is
			// added lazily when something points at it, so skip here.
			continue
		}
		names := make([]string, 0, len(td.Relations))
		for n := range td.Relations {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, rel := range names {
			relID := td.Type + "#" + rel
			g.ensure(relID, relID, wgRelation, wc.weightsOf(td.Type, rel))
			rule := td.Relations[rel]
			if isPureThis(rule) {
				// Direct-only relation: connect straight to its assignable
				// targets (no grouping node), matching model-visualizer.
				for _, lbl := range directs[td.Type][rel] {
					g.linkDirect(relID, lbl, wc)
				}
				continue
			}
			g.expand(relID, td.Type, rel, rule, wc)
		}
	}

	return g
}

// expand connects src to the resolution of rule, creating operator / grouping /
// terminal nodes as needed.
func (g *weightedGraph) expand(src, typ, rel string, rule openfga.Userset, wc *weightCalc) {
	switch {
	case rule.This != nil:
		gid := typ + "#direct:" + rel
		g.ensure(gid, gid, wgGrouping, wc.directListWeights(typ, rel))
		g.edge(src, gid, wgLogical)
		for _, lbl := range g.directsOf(typ, rel, wc) {
			g.linkDirect(gid, lbl, wc)
		}
	case rule.ComputedUserset != nil && rule.ComputedUserset.Relation != "":
		to := typ + "#" + rule.ComputedUserset.Relation
		g.ensure(to, to, wgRelation, wc.weightsOf(typ, rule.ComputedUserset.Relation))
		g.edge(src, to, wgRewrite)
	case rule.TupleToUserset != nil && rule.TupleToUserset.ComputedUserset.Relation != "":
		via := rule.TupleToUserset.Tupleset.Relation
		target := rule.TupleToUserset.ComputedUserset.Relation
		for _, plbl := range wc.directs[typ][via] {
			pt := typePart(plbl)
			if _, ok := wc.rules[pt][target]; !ok {
				continue
			}
			to := pt + "#" + target
			g.ensure(to, to, wgRelation, wc.weightsOf(pt, target))
			g.edge(src, to, wgTTU)
		}
	case rule.Union != nil, rule.Intersection != nil, rule.Difference != nil:
		opName, children := operatorParts(rule)
		g.opSeq++
		opID := "op:" + strconv.Itoa(g.opSeq) + ":" + src
		// The operator's own cost, which inside another operator can be less
		// than the relation's.
		weights := wc.ruleWeights(typ, rel, rule)
		resolveRecursion(weights)
		g.ensure(opID, opName, wgOperator, weights)
		g.edge(src, opID, wgRewrite)
		for i, child := range children {
			first := len(g.edges)
			g.expand(opID, typ, rel, child, wc)
			if rule.Difference == nil || i == 0 {
				continue
			}
			for j := first; j < len(g.edges); j++ {
				if g.edges[j].from == opID {
					g.edges[j].taken = takenAway(child)
				}
			}
		}
	}
}

// takenAway says what an exclusion takes away, in the model's own words where
// they are short.
func takenAway(rule openfga.Userset) string {
	name := ""
	if cu := rule.ComputedUserset; cu != nil {
		name = cu.Relation
	}
	if ttu := rule.TupleToUserset; ttu != nil {
		name = ttu.ComputedUserset.Relation + " from " + ttu.Tupleset.Relation
	}
	return strings.TrimSpace("but not " + style.SanitizeTerminal(name))
}

// linkDirect adds a DirectEdge from src to the terminal type or userset relation
// named by a directly-related-user-type label ("user", "user:*", "group#member").
func (g *weightedGraph) linkDirect(src, label string, wc *weightCalc) {
	if i := strings.IndexAny(label, "#"); i >= 0 {
		t, r := label[:i], label[i+1:]
		to := t + "#" + r
		g.ensure(to, to, wgRelation, wc.weightsOf(t, r))
		g.edge(src, to, wgDirect)
		return
	}
	t := typePart(label) // strips ":*" wildcard
	g.ensure(t, t, wgType, nil)
	g.edge(src, t, wgDirect)
}

func (g *weightedGraph) directsOf(typ, rel string, wc *weightCalc) []string {
	return wc.directs[typ][rel]
}

func (g *weightedGraph) ensure(id, display string, kind wgKind, weights map[string]int) {
	if n, ok := g.index[id]; ok {
		if n.weights == nil && weights != nil {
			n.weights = weights
		}
		return
	}
	n := &wgNode{id: id, display: display, kind: kind, weights: weights}
	g.index[id] = n
	g.nodes = append(g.nodes, n)
}

func (g *weightedGraph) edge(from, to string, kind wgEdgeKind) {
	g.edges = append(g.edges, wgEdge{from: from, to: to, kind: kind})
}

// --- weight calculation (per terminal type) ---

const wgRecursiveKey = "" // sentinel key: recursion of an as-yet-unknown terminal type

type weightCalc struct {
	rules   map[string]map[string]openfga.Userset
	directs map[string]map[string][]string
	state   map[string]int // 0 unvisited, 1 in-progress, 2 done
	memo    map[string]map[string]int
}

// weightsOf returns the per-terminal-type cost map for a relation node.
func (wc *weightCalc) weightsOf(typ, rel string) map[string]int {
	key := typ + "#" + rel
	switch wc.state[key] {
	case 2:
		return cloneW(wc.memo[key])
	case 1:
		return map[string]int{wgRecursiveKey: weightRecursive} // back-edge
	}
	rule, ok := wc.rules[typ][rel]
	if !ok {
		return map[string]int{}
	}
	wc.state[key] = 1
	m := wc.ruleWeights(typ, rel, rule)
	resolveRecursion(m)
	wc.state[key] = 2
	wc.memo[key] = m
	return cloneW(m)
}

// directListWeights is the weight of a relation's [...] direct list alone.
func (wc *weightCalc) directListWeights(typ, rel string) map[string]int {
	res := map[string]int{}
	for _, lbl := range wc.directs[typ][rel] {
		if i := strings.IndexAny(lbl, "#"); i >= 0 {
			mergeMaxW(res, incW(wc.weightsOf(lbl[:i], lbl[i+1:])))
		} else {
			mergeMaxW(res, map[string]int{typePart(lbl): 1})
		}
	}
	resolveRecursion(res)
	return res
}

func (wc *weightCalc) ruleWeights(typ, rel string, rule openfga.Userset) map[string]int {
	res := map[string]int{}
	if rule.This != nil {
		mergeMaxW(res, wc.directListWeights(typ, rel))
	}
	if cu := rule.ComputedUserset; cu != nil && cu.Relation != "" {
		mergeMaxW(res, wc.weightsOf(typ, cu.Relation)) // rewrite: no extra hop
	}
	if ttu := rule.TupleToUserset; ttu != nil && ttu.ComputedUserset.Relation != "" {
		via, target := ttu.Tupleset.Relation, ttu.ComputedUserset.Relation
		for _, plbl := range wc.directs[typ][via] {
			pt := typePart(plbl)
			if _, ok := wc.rules[pt][target]; ok {
				mergeMaxW(res, incW(wc.weightsOf(pt, target)))
			}
		}
	}
	for _, set := range []*openfga.Usersets{rule.Union, rule.Intersection} {
		if set == nil {
			continue
		}
		for _, child := range set.Child {
			mergeMaxW(res, wc.ruleWeights(typ, rel, child))
		}
	}
	if diff := rule.Difference; diff != nil {
		mergeMaxW(res, wc.ruleWeights(typ, rel, diff.Base))
		mergeMaxW(res, wc.ruleWeights(typ, rel, diff.Subtract))
	}
	return res
}

// resolveRecursion turns the recursion sentinel into ∞ on the node's concrete
// terminal types (so team#member = user:∞, not a bare marker).
func resolveRecursion(m map[string]int) {
	if _, rec := m[wgRecursiveKey]; !rec {
		return
	}
	concrete := false
	for k := range m {
		if k != wgRecursiveKey {
			concrete = true
			break
		}
	}
	if concrete {
		for k := range m {
			if k != wgRecursiveKey {
				m[k] = weightRecursive
			}
		}
		delete(m, wgRecursiveKey)
	}
}

func mergeMaxW(dst, src map[string]int) {
	for k, v := range src {
		if cur, ok := dst[k]; !ok {
			dst[k] = v
		} else {
			dst[k] = maxW(cur, v)
		}
	}
}

func maxW(a, b int) int {
	if a == weightRecursive || b == weightRecursive {
		return weightRecursive
	}
	if a > b {
		return a
	}
	return b
}

func incW(m map[string]int) map[string]int {
	out := make(map[string]int, len(m))
	for k, v := range m {
		if v == weightRecursive {
			out[k] = weightRecursive
		} else {
			out[k] = v + 1
		}
	}
	return out
}

func cloneW(m map[string]int) map[string]int {
	out := make(map[string]int, len(m))
	maps.Copy(out, m)
	return out
}

// --- rule shape helpers ---

func isPureThis(rule openfga.Userset) bool {
	return rule.This != nil && rule.ComputedUserset == nil && rule.TupleToUserset == nil &&
		rule.Union == nil && rule.Intersection == nil && rule.Difference == nil
}

func operatorParts(rule openfga.Userset) (name string, children []openfga.Userset) {
	switch {
	case rule.Union != nil:
		return "union", rule.Union.Child
	case rule.Intersection != nil:
		return "intersection", rule.Intersection.Child
	case rule.Difference != nil:
		return "exclusion", []openfga.Userset{rule.Difference.Base, rule.Difference.Subtract}
	}
	return "operator", nil
}

// --- rendering ---
//
// Reuses diagram.go's low-level canvas, card frame and glyph helpers, but colors
// names per node kind and lays out and routes its own edges.

func (g weightedGraph) render() string {
	out, _ := g.prepare()()("")
	return out
}

// prepare reads from the theme all that the drawing takes, and returns the rest
// of the work, which may run off the main loop while the theme changes: the
// layout, which hands back the drawing marked for a type.
func (g weightedGraph) prepare() func() costMark {
	if len(g.nodes) == 0 {
		empty := style.Faint.Render("no authorization model in this store")
		return func() costMark {
			return func(string) (string, CardBounds) { return empty, CardBounds{} }
		}
	}
	boxes, styles, edges := g.toBoxes()
	header := g.header()
	colors := map[string]color.Color{}
	for _, kind := range []wgEdgeKind{wgDirect, wgRewrite, wgTTU, wgLogical} {
		colors[kind.routeKind()] = wgEdgeColor(kind.routeKind())
	}
	look := costLook{subtle: style.Subtle, primary: style.Primary, mono: style.Active.Name == "mono"}
	// The surfaces of the model's cards; without colour there is none.
	if !look.mono {
		look.fill, look.marked = style.BgPanel, style.Blend(style.BgBase, style.Primary, 0.1)
	}
	return func() costMark { return drawCost(boxes, styles, edges, colors, header, look) }
}

// costMark is a laid-out cost view marked for the type from, with where the card
// it opens on sits: see opensOn. It is cheap beside the layout.
type costMark func(from string) (string, CardBounds)

// costLook is what the cards take from the theme.
type costLook struct {
	subtle, primary, fill, marked color.Color
	mono                          bool
}

// opensOn is the card the view opens on: the first relation by name of the type
// from, the type's own card when it has none, else the leftmost, topmost card.
func opensOn(boxes []*nodeBox, from string) *nodeBox {
	var rel, typ, first *nodeBox
	for _, b := range boxes {
		// A direct group's and an operator's ids hold a ":", a relation's none.
		if strings.HasPrefix(b.typ, from+"#") && !strings.Contains(b.typ, ":") && (rel == nil || b.typ < rel.typ) {
			rel = b
		}
		if b.typ == from {
			typ = b
		}
		if first == nil || b.x < first.x || b.x == first.x && b.y < first.y {
			first = b
		}
	}
	return cmp.Or(rel, typ, first)
}

func drawCost(boxes []*nodeBox, styles map[string]wgBoxStyle, edges []DiagramEdge, colors map[string]color.Color,
	header string, look costLook) costMark {
	lay := newLayered(boxes, edges)
	lay.order()
	w, h := lay.position()
	c := newCanvas(w, h)
	marks := lay.route(c, func(kind string) color.Color { return colors[kind] })
	for _, b := range boxes {
		drawWeightedBox(c, b, styles[b.typ], look.subtle, look.mono)
	}
	// What follows depends on the type, so it goes on a copy.
	return func(from string) (string, CardBounds) {
		c := c.clone()
		first := opensOn(boxes, from)
		for y := first.y; y < first.y+first.h; y++ {
			for x := first.x; x < first.x+first.w; x++ {
				if cell := &c.cells[y][x]; cell.fg == look.subtle {
					cell.fg = look.primary
				}
			}
		}
		if look.mono {
			thickenFrame(c, first)
		}
		// Ports and arrowheads sit on box borders, so stamp them after the boxes.
		for _, mk := range marks {
			c.set(mk.x, mk.y, scell{r: mk.r, fg: mk.col})
		}
		// Last, as the ports stamped on the borders are part of the surface too.
		for _, b := range boxes {
			fill := look.fill
			if b == first && !look.mono {
				fill = look.marked
			}
			for y := b.y; y < b.y+b.h; y++ {
				for x := b.x; x < b.x+b.w; x++ {
					c.cells[y][x].bg = fill
				}
			}
		}
		return header + "\n\n" + c.String(), CardBounds{Type: first.typ, X: first.x, Y: first.y, W: first.w, H: first.h}
	}
}

// costNote says what the numbers in the cost view count.
const costNote = "The number is how many lookups deep a check goes. ∞ grows with your data; normal for nested groups."

// wgLine is the flat and the upright glyph of each kind of line but the solid
// direct one, so that the kinds differ without colour too.
var wgLine = map[string][2]rune{
	"rewrite": {'┄', '┆'},
	"ttu":     {'━', '┃'},
	"logical": {'═', '║'},
}

// CostShort stands for the legend and its note in a short pane.
const CostShort = "cost view · lookups deep · ∞ grows with your data"

// header is the legend, and under it the note on the numbers.
func (g weightedGraph) header() string {
	item := func(r rune, fg color.Color, label string) string {
		return colorRune(r, fg) + " " + style.Faint.Render(label)
	}
	// The words the diagram's legend uses for the same kinds. The last one is
	// every line into and out of an and, or and but-not box.
	line := func(glyph rune, kind, label string) string { return item(glyph, wgEdgeColor(kind), label) }
	parts := []string{style.Faint.Render("cost view")}
	// The node entries share a dot, which only colour tells apart; the cards'
	// names say their kind without it.
	if style.Active.Name != "mono" {
		parts = append(parts, strings.Join([]string{
			item('●', style.Primary, "relation"),
			item('●', style.Violet, "direct group"),
			item('●', style.Green, "type"),
		}, "  "))
	}
	parts = append(parts, strings.Join([]string{
		line('─', "direct", "assigned"),
		line(wgLine["rewrite"][0], "rewrite", "implied"),
		line(wgLine["ttu"][0], "ttu", "inherited"),
		line(wgLine["logical"][0], "logical", "part of a rule"),
	}, "  "))
	// Two spaces throughout: with them the line fits a pane of 100 columns.
	return strings.Join(parts, "  ") + "\n" + style.Faint.Render(costNote)
}

// wgBoxStyle is how a node kind colors its card's name; the border is the same
// for all, since the ports stamped on it take the line's color.
type wgBoxStyle struct {
	name color.Color
	bold bool
}

func styleFor(kind wgKind) wgBoxStyle {
	switch kind {
	case wgOperator:
		return wgBoxStyle{name: style.Muted}
	case wgGrouping:
		return wgBoxStyle{name: style.Violet, bold: true}
	case wgType:
		return wgBoxStyle{name: style.Green, bold: true}
	default: // wgRelation
		return wgBoxStyle{name: style.Primary, bold: true}
	}
}

func wgEdgeColor(kind string) color.Color {
	return lineColor(wgEdgeTint(kind))
}

func wgEdgeTint(kind string) color.Color {
	switch kind {
	case "rewrite":
		return style.Cyan
	case "ttu":
		return style.Amber
	case "logical":
		return style.Violet
	default: // direct
		return style.Green
	}
}

func (g weightedGraph) toBoxes() ([]*nodeBox, map[string]wgBoxStyle, []DiagramEdge) {
	boxes := make([]*nodeBox, 0, len(g.nodes))
	styles := make(map[string]wgBoxStyle, len(g.nodes))
	taken := map[string]string{}
	for _, e := range g.edges {
		if e.taken != "" {
			taken[e.from] = e.taken
		}
	}
	for _, n := range g.nodes {
		b := &nodeBox{typ: n.id}
		b.title = styledRunes(n.display, nil) // colored by drawWeightedBox
		// The label + color carry the node kind, so the verbose type line is
		// dropped; only the weights remain in the body (terminals have none).
		if wtext := formatWeights(n.weights); wtext != "" {
			b.rows = append(b.rows, weightRow(wtext, n.weights))
		}
		b.innerW = len(b.title) + 2 // room for the inset name and a trailing dash
		for _, row := range b.rows {
			b.innerW = max(b.innerW, len(row))
		}
		b.w = b.innerW + 4
		b.h = 3 // a card with no weights keeps one empty row for its ports
		// The branch taken away leaves from a row of its own, which names it.
		if b.taken = taken[n.id]; b.taken != "" {
			b.innerW = max(b.innerW, len([]rune(b.taken))+1)
			b.w, b.h = b.innerW+4, 5
		}
		boxes = append(boxes, b)
		styles[n.id] = styleFor(n.kind)
	}
	edges := make([]DiagramEdge, 0, len(g.edges))
	for _, e := range g.edges {
		edges = append(edges, DiagramEdge{From: e.from, To: e.to, Kind: e.kind.routeKind(), Via: e.taken})
	}
	return boxes, styles, edges
}

func (k wgEdgeKind) routeKind() string {
	switch k {
	case wgRewrite:
		return "rewrite"
	case wgTTU:
		return "ttu"
	case wgLogical:
		return "logical"
	default:
		return "direct"
	}
}

// drawWeightedBox draws a card like the model diagram's, its name colored by
// kind and the weights directly under it.
func drawWeightedBox(c *canvas, b *nodeBox, st wgBoxStyle, border color.Color, mono bool) {
	drawFrame(c, b, border, st.name, st.bold, mono)
	for j, row := range b.rows {
		for i, s := range row {
			c.set(b.x+2+i, b.y+1+j, s)
		}
	}
}

// portMark is a glyph stamped onto a box border after the boxes are drawn: a
// source port, a target port, or a single arrowhead per target.
type portMark struct {
	x, y int
	r    rune
	col  color.Color
}

// --- layered layout (Sugiyama-style with virtual routing nodes) ---
//
// The primary diagram's A* router lets long edges span many columns, so their
// trunks run alongside boxes and every box exit crosses them (the ├┼┼ mess).
// Here each edge that spans more than one column is broken into unit-length
// segments through virtual nodes, one per intermediate column. Virtual nodes
// reserve their own row slot, so a long edge travels in a clear lane and never
// runs adjacent to a box.

type lnode struct {
	id    string   // real node id, or "" for a virtual routing node
	box   *nodeBox // nil for virtual nodes
	col   int
	order int
	x, y  int
	w, h  int
}

type eroute struct {
	nodes []*lnode // real source, virtual nodes…, real target
	kind  string
	taken string // the "but not" of the line's row, "" for any other line
}

type layered struct {
	real   map[string]*lnode
	byCol  map[int][]*lnode
	routes []eroute
	maxCol int
	colX   []int
	colW   []int
}

func newLayered(boxes []*nodeBox, edges []DiagramEdge) *layered {
	adj := map[string][]string{}
	for _, e := range edges {
		adj[e.From] = append(adj[e.From], e.To)
	}
	memo := map[string]int{}
	var depthOf func(t string, stack map[string]bool) int
	depthOf = func(t string, stack map[string]bool) int {
		if d, ok := memo[t]; ok {
			return d
		}
		if stack[t] {
			return 0
		}
		stack[t] = true
		best := 0
		for _, to := range adj[t] {
			if d := depthOf(to, stack) + 1; d > best {
				best = d
			}
		}
		stack[t] = false
		memo[t] = best
		return best
	}
	maxDepth := 0
	for _, b := range boxes {
		if d := depthOf(b.typ, map[string]bool{}); d > maxDepth {
			maxDepth = d
		}
	}

	// The roots, cards nothing leads to, all stand in the first column, so that
	// no other tree's line runs past them. The rest keep to the right of it.
	led := map[string]bool{}
	for _, e := range edges {
		led[e.To] = true
	}
	shift := 0
	for _, b := range boxes {
		if led[b.typ] && depthOf(b.typ, map[string]bool{}) == maxDepth {
			shift = 1
		}
	}
	column := func(t string) int {
		if !led[t] {
			return 0
		}
		return maxDepth - depthOf(t, map[string]bool{}) + shift
	}

	l := &layered{real: map[string]*lnode{}, byCol: map[int][]*lnode{}}
	add := func(n *lnode) {
		n.order = len(l.byCol[n.col])
		l.byCol[n.col] = append(l.byCol[n.col], n)
		if n.col > l.maxCol {
			l.maxCol = n.col
		}
	}
	for _, b := range boxes {
		n := &lnode{id: b.typ, box: b, col: column(b.typ), w: b.w, h: b.h}
		l.real[b.typ] = n
		add(n)
	}
	for _, e := range edges {
		a, b := l.real[e.From], l.real[e.To]
		if a == nil || b == nil {
			continue
		}
		r := eroute{kind: e.Kind, taken: e.Via, nodes: []*lnode{a}}
		if a.col > b.col {
			// A line going back leaves where this card's lines arrive and
			// arrives where they leave, so both ends need a second row.
			a.h = max(a.h, 4)
			b.h = max(b.h, 4)
			a.box.h, b.box.h = a.h, b.h
		}
		if a.col != b.col {
			step := 1
			if b.col < a.col {
				step = -1
			}
			for col := a.col + step; col != b.col; col += step {
				vn := &lnode{col: col, w: 1, h: 1}
				add(vn)
				r.nodes = append(r.nodes, vn)
			}
		}
		r.nodes = append(r.nodes, b)
		l.routes = append(l.routes, r)
	}
	return l
}

// order reduces edge crossings with a few barycenter sweeps over the columns.
func (l *layered) order() {
	succ := map[*lnode][]*lnode{}
	pred := map[*lnode][]*lnode{}
	for _, r := range l.routes {
		for i := 0; i+1 < len(r.nodes); i++ {
			u, v := r.nodes[i], r.nodes[i+1]
			if u.col < v.col {
				succ[u] = append(succ[u], v)
				pred[v] = append(pred[v], u)
			} else {
				succ[v] = append(succ[v], u)
				pred[u] = append(pred[u], v)
			}
		}
	}
	pos := func() {
		for c := 0; c <= l.maxCol; c++ {
			for i, n := range l.byCol[c] {
				n.order = i
			}
		}
	}
	pos()
	bary := func(ns []*lnode) float64 {
		if len(ns) == 0 {
			return -1
		}
		sum := 0
		for _, n := range ns {
			sum += n.order
		}
		return float64(sum) / float64(len(ns))
	}
	for sweep := range 6 {
		forward := sweep%2 == 0
		for step := 0; step <= l.maxCol; step++ {
			c := step
			if !forward {
				c = l.maxCol - step
			}
			nbr := pred
			if !forward {
				nbr = succ
			}
			list := l.byCol[c]
			sort.SliceStable(list, func(i, j int) bool {
				bi, bj := bary(nbr[list[i]]), bary(nbr[list[j]])
				if bi < 0 || bj < 0 {
					return false
				}
				return bi < bj
			})
			pos()
		}
	}
}

// position assigns pixel coordinates: columns left-to-right, nodes stacked and
// vertically centred within each column, virtual nodes taking a 1-row slot.
func (l *layered) position() (int, int) {
	l.colX = make([]int, l.maxCol+1)
	l.colW = make([]int, l.maxCol+1)
	x := margin
	for c := 0; c <= l.maxCol; c++ {
		cw := 3 // minimum for a virtual-only column
		for _, n := range l.byCol[c] {
			if n.box != nil && n.w > cw {
				cw = n.w
			}
		}
		l.colX[c], l.colW[c] = x, cw
		x += cw + hgap
	}
	canvasH := 0
	colH := make([]int, l.maxCol+1)
	for c := 0; c <= l.maxCol; c++ {
		h := 0
		for i, n := range l.byCol[c] {
			h += n.h
			if i < len(l.byCol[c])-1 {
				h += vgap
			}
		}
		colH[c] = h
		if h > canvasH {
			canvasH = h
		}
	}
	maxX := 0
	for c := 0; c <= l.maxCol; c++ {
		y := margin + (canvasH-colH[c])/2
		for _, n := range l.byCol[c] {
			n.x, n.y = l.colX[c], y
			if n.box != nil {
				n.box.x, n.box.y = n.x, n.y
			} else {
				n.w = l.colW[c] // virtual node spans its column for a clean pass-through
			}
			if r := n.x + n.w; r > maxX {
				maxX = r
			}
			y += n.h + vgap
		}
	}
	return maxX + margin, canvasH + 2*margin
}

// route paints every edge as a clean orthogonal polyline through its virtual
// nodes and returns the border marks (source ports + one arrowhead per target).
// Lines enter a card on its first inner row and leave from its last.
func (l *layered) route(c *canvas, colorOf func(kind string) color.Color) []portMark {
	var marks []portMark
	seenArrow := map[*lnode]int{} // bitmask: 1 = right entry drawn, 2 = left entry drawn
	for i := range l.routes {
		r := &l.routes[i]
		col := colorOf(r.kind)
		src, dst := r.nodes[0], last(*r)
		entryRow, exitRow := dst.y+1, src.y+src.h-2
		// The other branches of an exclusion leave above the one taken away.
		if src.box.taken != "" && r.taken == "" {
			exitRow--
		}

		pts := l.polyline(r, exitRow, entryRow)
		paintPolyline(c, pts, col, r.kind)

		for i, ch := range []rune(r.taken) {
			x := src.x + src.w - 2 - len([]rune(r.taken)) + i
			if dst.col < src.col {
				x = src.x + 2 + i
			}
			marks = append(marks, portMark{x, exitRow, ch, col})
		}

		if dst.col >= src.col { // rightward: exit right, enter left
			marks = append(marks, portMark{src.x + src.w - 1, exitRow, '├', col})
			if seenArrow[dst]&1 == 0 {
				seenArrow[dst] |= 1
				marks = append(marks,
					portMark{dst.x - 1, entryRow, '▸', col},
					portMark{dst.x, entryRow, '┤', col},
				)
			}
		} else { // leftward back-edge: exit left, enter right
			marks = append(marks, portMark{src.x, exitRow, '┤', col})
			if seenArrow[dst]&2 == 0 {
				seenArrow[dst] |= 2
				marks = append(marks,
					portMark{dst.x + dst.w, entryRow, '◂', col},
					portMark{dst.x + dst.w - 1, entryRow, '├', col},
				)
			}
		}
	}
	return marks
}

// polyline builds the orthogonal cell path for one edge. For a rightward edge it
// exits the source's right side and enters each node from the left; for a
// leftward (back) edge — e.g. the recursion union → group#member — it mirrors
// onto the opposite sides so the line never runs back through the boxes.
func (l *layered) polyline(r *eroute, startRow, entryRow int) [][2]int {
	src, dst := r.nodes[0], last(*r)
	dir := 1
	if dst.col < src.col {
		dir = -1
	}
	pts := [][2]int{}
	x := src.x + src.w // exit right…
	if dir < 0 {
		x = src.x - 1 // …or left for a back-edge
	}
	y := startRow
	pts = append(pts, [2]int{x, y})
	push := func(nx, ny int) {
		for x != nx {
			if nx > x {
				x++
			} else {
				x--
			}
			pts = append(pts, [2]int{x, y})
		}
		for y != ny {
			if ny > y {
				y++
			} else {
				y--
			}
			pts = append(pts, [2]int{x, y})
		}
	}
	for i := 1; i < len(r.nodes); i++ {
		n := r.nodes[i]
		lastNode := i == len(r.nodes)-1
		row := n.y
		if lastNode {
			row = entryRow
		}
		var bendX, endX int
		if dir > 0 {
			bendX = n.x - 2
			if bendX <= x {
				bendX = x + 1
			}
			endX = n.x + n.w
			if lastNode {
				endX = n.x - 1
			}
		} else {
			bendX = n.x + n.w + 1
			if bendX >= x {
				bendX = x - 1
			}
			endX = n.x - 1
			if lastNode {
				endX = n.x + n.w
			}
		}
		push(bendX, y)
		push(bendX, row)
		push(endX, row)
	}
	return pts
}

func last(r eroute) *lnode { return r.nodes[len(r.nodes)-1] }

// paintPolyline stamps a cell path with line/corner glyphs. Wherever a cell
// already holds a line, the two are unioned by their arms (diagram.go's
// mergeGlyph), so trunks, T-branches, corners and crossings all resolve to the
// correct box-drawing glyph instead of one line overwriting another.
func paintPolyline(c *canvas, path [][2]int, col color.Color, kind string) {
	dirOf := func(a, b [2]int) int {
		switch {
		case b[0] > a[0]:
			return 0
		case b[0] < a[0]:
			return 1
		case b[1] > a[1]:
			return 2
		default:
			return 3
		}
	}
	for i, p := range path {
		var r rune
		switch {
		case len(path) == 1:
			r = '─'
		case i == len(path)-1:
			in := dirOf(path[i-1], p)
			r = glyphFor(in, in)
		case i == 0:
			r = lineFor(dirOf(p, path[i+1]))
		default:
			r = glyphFor(dirOf(path[i-1], p), dirOf(p, path[i+1]))
		}
		r = mergeGlyph(c.at(p[0], p[1]), r)
		// Only straight runs take the kind's glyph; corners and junctions have
		// none in every weight.
		if glyphs, ok := wgLine[kind]; ok && r == '─' {
			r = glyphs[0]
		} else if ok && r == '│' {
			r = glyphs[1]
		}
		c.set(p[0], p[1], scell{r: r, fg: col})
	}
}

// formatWeights renders "user: 2, employee: ∞" with terminal types sorted.
func formatWeights(m map[string]int) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		name := k
		if name == wgRecursiveKey {
			name = "*"
		}
		v := "∞"
		if m[k] != weightRecursive {
			v = strconv.Itoa(m[k])
		}
		parts = append(parts, name+": "+v)
	}
	return strings.Join(parts, ", ")
}

// weightIcon marks the resolution-weight row. A scales glyph ("weight"); it is
// width-1 (like the heat dots) so it keeps the boxes aligned — a true anchor
// emoji (⚓) is double-width and would shift the borders.
const weightIcon = '⚖'

// weightRow renders the per-terminal-type weights behind a scales icon, colored
// amber when any weight is ∞ (a hot/recursive resolution) else cyan.
func weightRow(text string, m map[string]int) []scell {
	fg := style.Cyan
	for _, v := range m {
		if v == weightRecursive {
			fg = style.Amber
			break
		}
	}
	cells := []scell{{r: weightIcon, fg: fg}, {r: ' '}}
	return append(cells, styledRunes(text, fg)...)
}
