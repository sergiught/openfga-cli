package fga

import (
	"cmp"
	"image/color"
	"maps"
	"slices"
	"sort"
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
)

// DiagramOptions tunes how RenderDiagramWith draws the model.
type DiagramOptions struct {
	// Held draws the layout the cache has of this model, whatever else it was
	// made for, while the one for these options is being made.
	Held           bool
	Expanded       map[string]bool // types whose rows show cost and resolutions; nil/empty = names only
	Selected       string          // type whose border is highlighted; "" none
	ViewportHeight int             // wrap cards taller than this; 0 = never wrap
	// FocusEdges draws only the edges into or out of Selected, so a large
	// model reads as one card's neighbourhood. Cards stay where they would be
	// with every edge drawn. Ignored when Selected is "".
	FocusEdges bool
	Width      int  // cells the diagram should fit; 0 = no limit
	Plain      bool // the panel is open: rows show the name, and the cost icon where the cards still fit
	// Walked is the relation of the selected card that the panel explains, ""
	// without. It is painted and ends lines, and never moves a card.
	Walked string
	// From is the type the cost view opens on, "" its first card.
	From string
	// Anim draws one frame of the model graph's motion; nil is the static
	// diagram. It is render-time only: the cached layout and routing ignore it.
	Anim *DiagramAnim
	// Mark wraps each line of the k-th card, in bounds order, so that a caller
	// can tell where the card ended up. It must add no width.
	Mark func(k int, line string) string
	// MarkRow wraps, inside that, the cells of the i-th relation of the k-th
	// card, as RelationAt counts them. It too must add no width.
	MarkRow func(k, i int, cells string) string
}

// DiagramAnim is one frame of the diagram's motion.
type DiagramAnim struct {
	Reveal     float64             // edge brightness, 0 (background) to 1
	CardReveal func(k int) float64 // eased progress of the k-th card in bounds order; nil = 1
}

// ExpandAll returns an Expanded set naming every type of g.
func ExpandAll(g Graph) map[string]bool {
	m := make(map[string]bool, len(g.Types))
	for _, t := range g.Types {
		m[t.Name] = true
	}
	return m
}

// RenderDiagramWith draws the authorization model as a node-link diagram: one
// rounded card per object type (its name over its relations) laid out
// left→right by dependency depth, so access flows from the users on the left to
// the types that build on them, with edges routed orthogonally around the cards
// (never through them). The result is a wide, multi-line string meant to be
// shown inside a scrollable/pannable viewport. opts controls per-type
// expansion, selection highlighting and wrapping of tall cards.
func (g Graph) RenderDiagramWith(opts DiagramOptions) string {
	out, _ := g.RenderDiagramLayout(opts)
	return out
}

// CardBounds locates one type's card in the string RenderDiagramLayout returns.
// X is a column and Y a line index, both from the start of that string, so Y
// includes the header lines.
type CardBounds struct {
	Type       string
	X, Y, W, H int
	cols       string // the width of each relation column, a rune each: bounds stay comparable
}

// RenderDiagramLayout is RenderDiagramWith that also reports where each type's
// card sits, sorted by X then Y (layout order).
func (g Graph) RenderDiagramLayout(opts DiagramOptions) (string, []CardBounds) {
	return g.RenderDiagramCached(nil, opts)
}

// DiagramCache keeps the most recent layout and edge routing so a render that
// changes only DiagramOptions.Selected skips both, the costly part of drawing
// a large model. The zero value is ready to use; it is not safe for
// concurrent use.
type DiagramCache struct {
	types    []TypeNode // identifies the graph the cached layout belongs to
	expanded map[string]bool
	height   int
	width    int
	plain    bool
	focus    string // Selected when the routing drew only its edges, else ""
	theme    string // active theme name and variant: the drawn edges carry its colours
	light    bool
	routed   *routedDiagram
	weighted weightedDiagram
	layouts  int
}

// Layouts is how many layouts have been put into dc.
func (dc *DiagramCache) Layouts() int { return dc.layouts }

// Take keeps a layout made by PrepareDiagram or PrepareWeighted, beside the
// other view's.
func (dc *DiagramCache) Take(made *DiagramCache) {
	n := dc.layouts + 1
	if made.routed == nil {
		dc.weighted = made.weighted
	} else {
		weighted := dc.weighted
		*dc = *made
		dc.weighted = weighted
	}
	dc.layouts = n
}

// Holds reports whether dc already has the layout of the cost view, or else of
// the diagram with opts.
func (g Graph) Holds(dc *DiagramCache, cost bool, opts DiagramOptions) bool {
	if cost {
		w := dc.weighted
		return len(w.types) == len(g.Types) && len(w.types) > 0 && &w.types[0] == &g.Types[0] && w.theme == style.Active.Name && w.light == style.IsLight()
	}
	return dc.matches(g, opts)
}

// routedDiagram is a laid-out diagram with its edges drawn but no cards yet.
type routedDiagram struct {
	boxes  []*nodeBox
	edges  *canvas
	header string
	bounds []CardBounds
	rows   int // canvas rows the settled diagram draws on
}

// RenderDiagramCached is RenderDiagramLayout reusing cache's layout when only
// the selection changed since the last call. A nil cache always re-routes.
func (g Graph) RenderDiagramCached(cache *DiagramCache, opts DiagramOptions) (string, []CardBounds) {
	if len(g.Types) == 0 {
		return style.Faint.Render("no authorization model in this store"), nil
	}

	var r *routedDiagram
	if cache != nil && (cache.matches(g, opts) || opts.Held && cache.of(g)) {
		r = cache.routed
	} else {
		made := g.PrepareDiagram(opts)()
		r = made.routed
		if cache != nil {
			cache.Take(made)
		}
	}

	c := r.edges.clone()
	anim := opts.Anim
	if anim != nil {
		if _, _, ok := style.GradientEnds(); ok && anim.Reveal < 1 {
			fadeCanvas(c, anim.Reveal)
		}
	}
	index := make(map[string]int, len(r.bounds))
	for k, bd := range r.bounds {
		index[bd.Type] = k
	}
	cards := make([]cardSpan, 0, len(r.boxes))
	for _, b := range r.boxes {
		prog := 1.0
		if anim != nil && anim.CardReveal != nil {
			prog = anim.CardReveal(index[b.typ])
		}
		if prog < 0.15 {
			continue
		}
		bb := b
		if prog < 0.5 {
			cp := *b
			cp.y++
			bb = &cp
		}
		drawCard(c, bb, b.typ == opts.Selected)
		cards = append(cards, cardSpan{k: index[b.typ], x: bb.x, y: bb.y, w: bb.w, h: bb.h, colW: bb.colW, rels: len(bb.rels)})
		if _, _, ok := style.GradientEnds(); ok && prog < 1 {
			fadeRect(c, bb.x, bb.y, bb.w, bb.h, prog)
		}
	}
	if opts.Mark == nil {
		cards = nil
	}
	return r.header + "\n\n" + c.marked(cards, opts.Mark, opts.MarkRow), slices.Clone(r.bounds)
}

// cardSpan is where one card was drawn on the canvas.
type cardSpan struct {
	k, x, y, w, h int
	colW          []int
	rels          int
}

// of reports whether dc has a diagram of this model.
func (dc *DiagramCache) of(g Graph) bool {
	return dc.routed != nil && len(dc.types) == len(g.Types) && &dc.types[0] == &g.Types[0]
}

// HeldView reports whether dc has any layout of this model in the cost view,
// or else in the diagram.
func (g Graph) HeldView(dc *DiagramCache, cost bool) bool {
	if cost {
		w := dc.weighted.types
		return len(w) == len(g.Types) && len(w) > 0 && &w[0] == &g.Types[0]
	}
	return dc.of(g)
}

// HeldWeighted is the cost view as dc last drew it.
func (dc *DiagramCache) HeldWeighted() string { return dc.weighted.out }

func (dc *DiagramCache) matches(g Graph, opts DiagramOptions) bool {
	if !dc.of(g) || dc.height != opts.ViewportHeight || dc.width != opts.Width || dc.plain != opts.Plain || dc.focus != focusOf(opts) || dc.theme != style.Active.Name || dc.light != style.IsLight() {
		return false
	}
	for _, t := range g.Types {
		if dc.expanded[t.Name] != opts.Expanded[t.Name] {
			return false
		}
	}
	return true
}

// focusOf returns the type whose edges alone are drawn, or "" for all edges.
func focusOf(opts DiagramOptions) string {
	if opts.FocusEdges {
		return opts.Selected
	}
	return ""
}

// PrepareDiagram does here all of a layout that reads the theme, and returns
// the rest of it, to be called once. The rest reads nothing the program writes
// to, so it may run off the main loop while the theme changes.
//
// The layout does not depend on the selection, beyond which edges FocusEdges
// keeps.
func (g Graph) PrepareDiagram(opts DiagramOptions) func() *DiagramCache {
	// Layout always sees every edge, so cards keep their place as the
	// focused selection moves.
	edges := g.diagramEdges()
	boxes, w, h := g.placeBoxes(opts, edges)

	shown := edges
	if focus := focusOf(opts); focus != "" {
		shown = nil
		for _, e := range edges {
			if e.From == focus || e.To == focus {
				shown = append(shown, e)
			}
		}
	}

	header := g.DiagramHeader(opts)
	col := edgeColor()
	made := &DiagramCache{types: g.Types, expanded: maps.Clone(opts.Expanded), height: opts.ViewportHeight, width: opts.Width, plain: opts.Plain, focus: focusOf(opts), theme: style.Active.Name, light: style.IsLight()}

	return func() *DiagramCache {
		c := newCanvas(w, h)
		routeEdges(c, boxes, shown, col)
		mirror(c, boxes)

		headerLines := strings.Count(header, "\n") + 2
		bounds := make([]CardBounds, 0, len(boxes))
		for _, b := range boxes {
			bounds = append(bounds, CardBounds{Type: b.typ, X: b.x, Y: b.y + headerLines, W: b.w, H: b.h, cols: widthString(b.colW)})
		}
		sort.Slice(bounds, func(i, j int) bool {
			if bounds[i].X != bounds[j].X {
				return bounds[i].X < bounds[j].X
			}
			return bounds[i].Y < bounds[j].Y
		})
		// The lowest drawn row is an edge's or a card's bottom border.
		rows := c.h
		for rows > 0 && !slices.ContainsFunc(c.cells[rows-1], func(s scell) bool { return s.r != ' ' }) {
			rows--
		}
		for _, b := range boxes {
			rows = max(rows, b.y+b.h)
		}
		made.routed = &routedDiagram{boxes: boxes, edges: c, header: header, bounds: bounds, rows: rows}
		return made
	}
}

// Rows is how many rows, under its legend, the diagram last drawn through dc
// takes once the card rise is over, trailing blank ones aside.
func (dc *DiagramCache) Rows() int {
	if dc.routed == nil {
		return 0
	}
	return dc.routed.rows
}

// CardOrder is the types in the order their cards are drawn (RenderDiagramLayout's
// order), from placing them alone: no line is routed.
func (g Graph) CardOrder(opts DiagramOptions) []string {
	if len(g.Types) == 0 {
		return nil
	}
	boxes, w, h := g.placeBoxes(opts, g.diagramEdges())
	mirror(newCanvas(w, h), boxes)
	slices.SortFunc(boxes, func(a, b *nodeBox) int { return cmp.Or(cmp.Compare(a.x, b.x), cmp.Compare(a.y, b.y)) })
	order := make([]string, len(boxes))
	for i, b := range boxes {
		order[i] = b.typ
	}
	return order
}

// DiagramHeader is the legend: the marks this model uses, what relations cost
// on one row with how they are given, or on a row each where opts.Width is too
// narrow for both. It also says that only one type's lines are drawn.
func (g Graph) DiagramHeader(opts DiagramOptions) string {
	var costs [bucketRecursive + 1]bool
	ways := kinds()
	used := make([]bool, len(ways))
	own := false
	for _, t := range g.Types {
		all, _ := g.read(t.Name)
		for _, r := range all {
			f := r.Fact
			costs[Relation{Weight: f.Weight, Recursive: f.Recursive}.bucket()] = true
			own = own || f.OwnType
			for i, k := range ways {
				used[i] = used[i] || k.has(f)
			}
		}
		if !opts.Expanded[t.Name] {
			continue
		}
		// An expanded row also marks what "but not" takes away.
		for _, r := range t.Relations {
			for _, e := range r.Edges {
				mark := map[string]rune{"computed": '=', "ttu": '⇡'}[e.Kind]
				if i := slices.IndexFunc(ways, func(k kind) bool { return k.mark == mark }); i >= 0 {
					used[i] = true
				}
			}
		}
	}

	var cost, marks []string
	for b, ok := range costs {
		if ok {
			cost = append(cost, weightLegend(costBucket(b)))
		}
	}
	if cost != nil {
		cost = append([]string{style.Subtitle.Render("cost")}, cost...)
	}
	for i, k := range ways {
		if used[i] {
			marks = append(marks, colorRune(k.mark, k.fg)+" "+style.Faint.Render(k.word))
		}
	}
	if own {
		marks = append(marks, colorRune(ownMark, style.Amber)+" "+style.Faint.Render("takes its own type"))
	}
	if focus := focusOf(opts); focus != "" {
		marks = append(marks, style.Faint.Render("lines of "+style.SanitizeTerminal(focus)+" only · a all"))
	}

	first, second := strings.Join(cost, "  "), strings.Join(marks, "  ")
	switch {
	case first == "":
		return second
	case second == "":
		return first
	case opts.Width > 0 && lipgloss.Width(first)+3+lipgloss.Width(second) > opts.Width:
		return first + "\n" + second
	}
	return first + "   " + second
}

// placeBoxes builds the cards and places them, spread to suit opts.Width and
// opts.ViewportHeight. w and h are the canvas they need.
//
// Everything up to mirror works right to left: the types nothing depends on
// come first and the users last, which is the order the edges run in.
func (g Graph) placeBoxes(opts DiagramOptions, edges []DiagramEdge) (boxes []*nodeBox, w, h int) {
	facts := make(map[string][]Fact, len(g.Types))
	for _, t := range g.Types {
		facts[t.Name] = g.Facts(t.Name)
	}
	place := func(look cardLook) {
		boxes, w, h = g.buildBoxes(opts, facts, look), 0, 0
		side := layoutBoxes(boxes, edges, opts.Width, opts.ViewportHeight)
		for _, b := range boxes {
			w = max(w, b.x+b.w+side)
			h = max(h, b.y+b.h+margin)
		}
	}
	look := cardLook{longExcept: true, cost: true}
	place(look)
	wide := opts.Width > 0 && w > opts.Width
	switch {
	case opts.Plain && wide:
		look.cost = false
		place(look)
	case !opts.Plain && (wide || slices.ContainsFunc(boxes, func(b *nodeBox) bool { return b.overlong })):
		look.longExcept = false
		place(look)
	}
	return boxes, w, h
}

// --- node boxes ---

type scell struct {
	r    rune
	fg   color.Color
	bg   color.Color
	bold bool
	ul   bool // underline: the mono card title's stand-in for the accent colour
}

type nodeBox struct {
	typ    string
	title  []scell
	rows   [][]scell
	tails  [][]scell   // parallel to rows: what stands at the column's right edge
	rels   []string    // relation names, parallel to rows
	taken  string      // cost view: the branch an exclusion takes away
	cols   [][][]scell // rows arranged into interior columns
	colW   []int
	rowY   map[string]int // relation name -> absolute canvas row; title keyed by ""
	innerW int
	w, h   int
	x, y   int
	lane   int // columns between the card and the lane its edges share
	col    int
	order  int // position within its column
	// overlong: a row is wider than a card should be with "except" spelled out.
	overlong bool
}

const (
	hgap         = 10 // horizontal space between columns
	minGap       = 6  // the least, when the pane is narrow
	tightGap     = 5  // one less, where that alone keeps the drawing in the pane
	maxGap       = 28 // the most, when it is wide
	vgap         = 3  // vertical space between stacked boxes (edge lanes)
	maxVgap      = 6  // the most, when the pane is tall
	cardMaxInner = 40 // longest relation row before it is cut with an ellipsis
	cardChrome   = 4  // a card's rows that are not relations: borders, name, rule
	roomyCard    = 28 // least card width where the pane is wide
	roomyLeaf    = 20 // the same for a column of types without relations
	margin       = 1  // free border around the whole canvas for detours

	noRelations = "no relations"
)

func (g Graph) buildBoxes(opts DiagramOptions, facts map[string][]Fact, look cardLook) []*nodeBox {
	boxes := make([]*nodeBox, 0, len(g.Types))
	for _, t := range g.Types {
		b := &nodeBox{typ: t.Name}
		b.title = styledRunes(t.Name, nil) // coloured by drawCard
		fillRows(b, t, facts[t.Name], opts, look)

		// Arrange rows into interior columns so a tall card fits the viewport.
		ncols := 1
		if maxRows := opts.ViewportHeight - cardChrome - 2; maxRows >= 1 && len(b.rows) > maxRows {
			ncols = (len(b.rows) + maxRows - 1) / maxRows
		}
		perCol := len(b.rows)
		if ncols > 1 {
			perCol = (len(b.rows) + ncols - 1) / ncols
		}
		for i := 0; i < len(b.rows); i += max(perCol, 1) {
			b.cols = append(b.cols, b.rows[i:min(i+perCol, len(b.rows))])
		}
		b.colW = make([]int, len(b.cols))
		b.innerW = 0
		k := 0
		for i, col := range b.cols {
			for _, row := range col {
				w := len(row)
				if tail := b.tails[k]; len(tail) > 0 {
					w += 1 + len(tail)
				}
				b.colW[i] = max(b.colW[i], w)
				k++
			}
			b.innerW += b.colW[i]
		}
		if len(b.cols) > 1 {
			b.innerW += 2 * (len(b.cols) - 1)
		}
		// Cards fit their widest content; long rows and names were already cut
		// with an ellipsis.
		if len(b.rows) == 0 {
			b.innerW = len(noRelations)
		}
		b.innerW = max(b.innerW, len(b.title)+3) // the name keeps air beside it
		b.w = b.innerW + 4                       // borders + one space of padding each side
		b.h = cardChrome + max(1, perCol)
		boxes = append(boxes, b)
	}
	return boxes
}

// ownMark follows a relation that takes its own type: no line is drawn from a
// card back to itself.
const ownMark = '↻'

// takesOwnType reports whether typ, or a userset of it, is assignable to r.
func takesOwnType(typ string, r Relation) bool {
	return slices.ContainsFunc(r.Edges, func(e RelationEdge) bool {
		return e.Kind == "direct" && typePart(e.Label) == typ
	})
}

func ownMarkCells(own bool) []scell {
	if !own {
		return nil
	}
	return []scell{{r: ' '}, {r: ownMark, fg: style.Amber}}
}

// firstRow is a card's first relation, under its top border, name and rule.
const firstRow = 3

// fillRowIndex records the absolute canvas row of every relation, and under ""
// the first of them, where an edge naming no relation docks, as do those of a
// card without any. b.y must already be known.
func fillRowIndex(b *nodeBox) {
	b.rowY = map[string]int{"": b.y + firstRow}
	i := 0
	for _, col := range b.cols {
		for j := range col {
			b.rowY[b.rels[i]] = b.y + firstRow + j
			i++
		}
	}
}

// relationRow renders one relation line: the relation name followed by compact,
// colored markers for each of its resolution edges.
func relationRow(r Relation, own bool) []scell {
	gr, gc := r.heatGlyph()
	cells := []scell{{r: gr, fg: gc}, {r: ' '}}
	cells = append(cells, styledRunes(r.Name, style.Cyan)...)
	cells = append(cells, ownMarkCells(own)...)
	for _, e := range r.Edges {
		cells = append(cells, scell{r: ' '})
		switch e.Kind {
		case "direct":
			cells = append(cells, scell{r: '←', fg: style.Green})
			cells = append(cells, styledRunes(e.Label, style.Fg)...)
		case "computed":
			cells = append(cells, scell{r: '=', fg: style.Cyan})
			cells = append(cells, styledRunes(e.Label, style.Fg)...)
		case "ttu":
			cells = append(cells, scell{r: '⇡', fg: style.Amber})
			cells = append(cells, styledRunes(e.Label, style.Fg)...)
		}
	}
	return cells
}

func styledRunes(s string, fg color.Color) []scell {
	s = style.SanitizeTerminal(s)
	rs := []rune(s)
	out := make([]scell, len(rs))
	for i, r := range rs {
		out[i] = scell{r: r, fg: fg}
	}
	return out
}

// --- layout ---

// layoutBoxes puts the cards in columns, spread over width cells and height
// rows where those are known (0 = not), and returns the free columns left on
// either side of them.
func layoutBoxes(boxes []*nodeBox, edges []DiagramEdge, width, height int) (side int) {
	adj := map[string][]string{}
	for _, e := range edges {
		adj[e.From] = append(adj[e.From], e.To)
	}

	// Dependency depth (longest path along From→To), cycle-guarded.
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

	// A cycle can leave a depth that no type has, which gets no column.
	var depths []int
	for _, b := range boxes {
		depths = append(depths, depthOf(b.typ, map[string]bool{}))
	}
	used := slices.Compact(slices.Sorted(slices.Values(depths)))
	for i, b := range boxes {
		b.col = len(used) - 1 - slices.Index(used, depths[i])
	}

	cols := map[int][]*nodeBox{}
	maxCol := 0
	for _, b := range boxes {
		b.order = len(cols[b.col])
		cols[b.col] = append(cols[b.col], b)
		if b.col > maxCol {
			maxCol = b.col
		}
	}

	orderColumns(cols, maxCol, edges)

	gap := setWidths(cols, maxCol, width)
	total := gap * maxCol
	for c := 0; c <= maxCol; c++ {
		total += cols[c][0].w
	}
	side = max(margin, (width-total)/2)
	colX := make([]int, maxCol+1)
	for c, x := 0, side; c <= maxCol; c++ {
		colX[c] = x
		x += cols[c][0].w + gap
	}
	vg := stackGap(cols, maxCol, height)

	// Vertically center each column.
	canvasH := 0
	for c := 0; c <= maxCol; c++ {
		if ch := columnHeight(cols[c], vg); ch > canvasH {
			canvasH = ch
		}
	}
	for c := 0; c <= maxCol; c++ {
		y := margin + (canvasH-columnHeight(cols[c], vg))/2
		for _, b := range cols[c] {
			b.x = colX[c]
			b.y = y
			b.lane = max(2, min(gap/2, gap-4))
			y += b.h + vg
			fillRowIndex(b)
		}
	}
	return side
}

// setWidths gives the cards of each column one width and returns the gap
// between the columns. In a pane with the room the cards are roomier than their
// text and the gap is what is left over, within its limits.
func setWidths(cols map[int][]*nodeBox, maxCol, width int) (gap int) {
	widths := func(roomy bool) (ws []int, room int) {
		room = width - 2*margin
		for c := 0; c <= maxCol; c++ {
			w := 0
			for _, b := range cols[c] {
				w = max(w, b.w)
				switch {
				case roomy && len(b.rows) > 0:
					w = max(w, roomyCard)
				case roomy:
					w = max(w, roomyLeaf)
				}
			}
			ws, room = append(ws, w), room-w
		}
		return ws, room
	}
	ws, room := widths(true)
	if room < hgap*maxCol {
		ws, room = widths(false)
	}
	for c, w := range ws {
		for _, b := range cols[c] {
			b.w = w
		}
	}
	switch {
	case width == 0:
		return hgap
	case maxCol == 0:
		return minGap
	case room+margin < minGap*maxCol && room+margin >= tightGap*maxCol:
		// The margin at the right may go too: nothing is drawn there.
		return tightGap
	}
	return min(max(room/maxCol, minGap), maxGap)
}

// stackGap is the rows between the cards of a column: as many as keep the
// tallest column within two thirds of height, within its limits.
func stackGap(cols map[int][]*nodeBox, maxCol, height int) int {
	gap := maxVgap
	for c := 0; c <= maxCol; c++ {
		if n := len(cols[c]) - 1; n > 0 {
			gap = min(gap, (height*2/3-2*margin-columnHeight(cols[c], 0))/n)
		}
	}
	return max(gap, vgap)
}

// orderColumns reduces edge crossings with a few barycenter sweeps, ordering
// each column by the average position of its neighbors in the prior column.
func orderColumns(cols map[int][]*nodeBox, maxCol int, edges []DiagramEdge) {
	pos := map[string]int{}
	refresh := func() {
		for c := 0; c <= maxCol; c++ {
			for i, b := range cols[c] {
				b.order = i
				pos[b.typ] = i
			}
		}
	}
	refresh()

	preds := map[string][]string{} // box -> neighbors in the column to its left
	succs := map[string][]string{}
	colOf := map[string]int{}
	for c := 0; c <= maxCol; c++ {
		for _, b := range cols[c] {
			colOf[b.typ] = c
		}
	}
	for _, e := range edges {
		// Edges run From (smaller col) → To (larger col) in the common case.
		if colOf[e.From] < colOf[e.To] {
			succs[e.From] = append(succs[e.From], e.To)
			preds[e.To] = append(preds[e.To], e.From)
		} else if colOf[e.To] < colOf[e.From] {
			succs[e.To] = append(succs[e.To], e.From)
			preds[e.From] = append(preds[e.From], e.To)
		}
	}

	bary := func(neighbors []string) float64 {
		if len(neighbors) == 0 {
			return -1
		}
		sum := 0
		for _, n := range neighbors {
			sum += pos[n]
		}
		return float64(sum) / float64(len(neighbors))
	}

	for sweep := 0; sweep < 4; sweep++ {
		forward := sweep%2 == 0
		for step := 0; step <= maxCol; step++ {
			c := step
			if !forward {
				c = maxCol - step
			}
			nbr := preds
			if !forward {
				nbr = succs
			}
			list := cols[c]
			sort.SliceStable(list, func(i, j int) bool {
				bi, bj := bary(nbr[list[i].typ]), bary(nbr[list[j].typ])
				if bi < 0 || bj < 0 {
					return false // keep relative order for unconstrained nodes
				}
				return bi < bj
			})
			refresh()
		}
	}
}

func columnHeight(boxes []*nodeBox, gap int) int {
	h := 0
	for i, b := range boxes {
		h += b.h
		if i < len(boxes)-1 {
			h += gap
		}
	}
	return h
}

// mirrored maps the glyphs of a line to what they are seen from the other side.
var mirrored = map[rune]rune{'╭': '╮', '╮': '╭', '╰': '╯', '╯': '╰', '├': '┤', '┤': '├', '◀': '▶'}

// mirror turns the drawn edges and the boxes left to right, so that the users
// come first and the lines run from them.
func mirror(c *canvas, boxes []*nodeBox) {
	for _, row := range c.cells {
		slices.Reverse(row)
		for x := range row {
			if r, ok := mirrored[row[x].r]; ok {
				row[x].r = r
			}
		}
	}
	for _, b := range boxes {
		b.x = c.w - b.x - b.w
	}
}

// --- canvas ---

type canvas struct {
	w, h  int
	cells [][]scell
}

func newCanvas(w, h int) *canvas {
	c := &canvas{w: w, h: h, cells: make([][]scell, h)}
	for y := range c.cells {
		row := make([]scell, w)
		for x := range row {
			row[x] = scell{r: ' '}
		}
		c.cells[y] = row
	}
	return c
}

func (c *canvas) clone() *canvas {
	out := &canvas{w: c.w, h: c.h, cells: make([][]scell, c.h)}
	for y, row := range c.cells {
		out.cells[y] = slices.Clone(row)
	}
	return out
}

func (c *canvas) set(x, y int, s scell) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	c.cells[y][x] = s
}

func (c *canvas) at(x, y int) rune {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return ' '
	}
	return c.cells[y][x].r
}

func (c *canvas) String() string { return c.marked(nil, nil, nil) }

// marked is String with each line of each card passed through mark.
func (c *canvas) marked(cards []cardSpan, mark func(k int, line string) string, markRow func(k, i int, cells string) string) string {
	// Cards never overlap, so left to right they cut a row into pieces.
	slices.SortFunc(cards, func(a, b cardSpan) int { return a.x - b.x })
	var b strings.Builder
	for y := 0; y < c.h; y++ {
		row := c.cells[y]
		end := c.w
		for end > 0 && row[end-1].r == ' ' && row[end-1].bg == nil {
			end--
		}
		x := 0
		for _, s := range cards {
			if y < s.y || y >= s.y+s.h || s.x < x || s.x+s.w > end {
				continue
			}
			writeCells(&b, row[x:s.x])
			var card strings.Builder
			writeCard(&card, row[s.x:s.x+s.w], s, y-s.y-firstRow, markRow)
			b.WriteString(mark(s.k, card.String()))
			x = s.x + s.w
		}
		writeCells(&b, row[x:end])
		if y < c.h-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// writeCard renders one line of a card, marking each relation on it where it
// is the j-th line of the card's rows.
func writeCard(b *strings.Builder, row []scell, s cardSpan, j int, markRow func(k, i int, cells string) string) {
	x, per := 0, s.h-cardChrome
	if markRow != nil && j >= 0 && j < per {
		left := 2
		for col, width := range s.colW {
			i := col*per + j
			if i >= s.rels {
				break
			}
			// The cells RelationAt gives this column: one either side of it,
			// and in the last one all up to the border.
			from, to := left-1, left+width+1
			if col == len(s.colW)-1 {
				to = s.w - 1
			}
			writeCells(b, row[x:from])
			var cells strings.Builder
			writeCells(&cells, row[from:to])
			b.WriteString(markRow(s.k, i, cells.String()))
			x, left = to, left+width+2
		}
	}
	writeCells(b, row[x:])
}

// writeCells renders a run of cells, one escape sequence per change of style.
func writeCells(b *strings.Builder, row []scell) {
	x, end := 0, len(row)
	for x < end {
		s := row[x]
		j := x
		var seg []rune
		for j < end && row[j].fg == s.fg && row[j].bg == s.bg && row[j].bold == s.bold && row[j].ul == s.ul {
			seg = append(seg, row[j].r)
			j++
		}
		st := lipgloss.NewStyle()
		if s.fg != nil {
			st = st.Foreground(s.fg)
		}
		if s.bg != nil {
			st = st.Background(s.bg)
		}
		if s.bold {
			st = st.Bold(true)
		}
		if s.ul {
			st = st.Underline(true)
		}
		if s.fg == nil && s.bg == nil && !s.bold && !s.ul {
			b.WriteString(string(seg))
		} else {
			b.WriteString(st.Render(string(seg)))
		}
		x = j
	}
}

// --- box drawing ---

// fadeCanvas blends every colored cell toward the background by 1-k.
func fadeCanvas(c *canvas, k float64) {
	fadeRect(c, 0, 0, c.w, c.h, k)
}

// fadeRect blends the colors of the cells in the rectangle k of the way from
// the background to themselves.
func fadeRect(c *canvas, x0, y0, w, h int, k float64) {
	for y := max(y0, 0); y < min(y0+h, c.h); y++ {
		row := c.cells[y]
		for x := max(x0, 0); x < min(x0+w, c.w); x++ {
			if row[x].fg != nil {
				row[x].fg = style.Blend(style.BgBase, row[x].fg, k)
			}
			if row[x].bg != nil {
				row[x].bg = style.Blend(style.BgBase, row[x].bg, k)
			}
		}
	}
}

// drawCard draws a type's card: its name and how many relations it has over a
// rule, then the relations, on a surface of its own.
func drawCard(c *canvas, b *nodeBox, selected bool) {
	mono := style.Active.Name == "mono"
	border, fill := style.Subtle, style.BgPanel
	if selected {
		border, fill = style.Primary, style.Blend(style.BgBase, style.Primary, 0.1)
	}
	left, right, bottom := b.x, b.x+b.w-1, b.y+b.h-1
	for y := b.y; y <= bottom; y++ {
		for x := left; x <= right; x++ {
			s := scell{r: ' ', fg: border}
			switch {
			case y == b.y || y == bottom, y == b.y+2 && x > left+1 && x < right-1:
				s.r = '─'
				if y == b.y+2 {
					s.fg = style.Subtle
				}
			case x == left || x == right:
				s.r = '│'
			default:
				s.fg = nil
			}
			c.set(x, y, s)
		}
	}
	c.set(left, b.y, scell{r: '╭', fg: border})
	c.set(right, b.y, scell{r: '╮', fg: border})
	c.set(left, bottom, scell{r: '╰', fg: border})
	c.set(right, bottom, scell{r: '╯', fg: border})

	x0 := left + 2
	put := func(x, y int, cells []scell) {
		for i, s := range cells {
			c.set(x+i, y, s)
		}
	}
	start, end, ok := style.GradientEnds()
	title := slices.Clone(b.title)
	for i := range title {
		title[i].bold, title[i].ul = true, mono
		title[i].fg = style.Fg
		if selected && ok {
			title[i].fg = style.Blend(start, end, float64(i)/float64(max(1, len(title)-1)))
		}
	}
	put(x0, b.y+1, title)
	if len(b.rows) == 0 {
		put(x0, b.y+firstRow, styledRunes(noRelations, style.Faintc))
	}
	off, k := 0, 0
	for ci, col := range b.cols {
		// The last column takes what a widened card has to spare.
		width := b.colW[ci]
		if ci == len(b.cols)-1 {
			width = b.w - 4 - off
		}
		for j, row := range col {
			put(x0+off, b.y+firstRow+j, row)
			if k < len(b.tails) {
				put(x0+off+width-len(b.tails[k]), b.y+firstRow+j, b.tails[k])
			}
			k++
		}
		off += b.colW[ci] + 2
	}

	// Without colour neither the border nor the surface can tell the selected
	// card, so the frame's weight does.
	if mono {
		if selected {
			thickenFrame(c, b)
		}
		return
	}
	for y := max(0, b.y); y <= bottom && y < c.h; y++ {
		for x := max(0, left); x <= right && x < c.w; x++ {
			c.cells[y][x].bg = fill
		}
	}
}

// drawFrame draws a card's rounded border, clears its inside of any line that
// runs behind it, and insets the name in the top border as " name ".
func drawFrame(c *canvas, b *nodeBox, border, name color.Color, bold, mono bool) {
	left, right := b.x, b.x+b.w-1
	top := b.y
	bottom := b.y + b.h - 1

	c.set(left, top, scell{r: '╭', fg: border})
	c.set(right, top, scell{r: '╮', fg: border})
	c.set(left, bottom, scell{r: '╰', fg: border})
	c.set(right, bottom, scell{r: '╯', fg: border})
	for x := left + 1; x < right; x++ {
		c.set(x, top, scell{r: '─', fg: border})
		c.set(x, bottom, scell{r: '─', fg: border})
	}
	for y := top + 1; y < bottom; y++ {
		c.set(left, y, scell{r: '│', fg: border})
		c.set(right, y, scell{r: '│', fg: border})
		for x := left + 1; x < right; x++ {
			c.set(x, y, scell{r: ' '})
		}
	}

	x := left + 2
	c.set(x, top, scell{r: ' '})
	x++
	for i := 0; i < len(b.title) && x < right-2; i++ {
		c.set(x, top, scell{r: b.title[i].r, fg: name, bold: bold, ul: mono})
		x++
	}
	c.set(x, top, scell{r: ' '})
}

// heavyFrame maps each glyph of a card's frame to its heavy form.
var heavyFrame = map[rune]rune{'╭': '┏', '╮': '┓', '╰': '┗', '╯': '┛', '─': '━', '│': '┃'}

// thickenFrame redraws a card's border with heavy lines, leaving the name.
func thickenFrame(c *canvas, b *nodeBox) {
	right, bottom := b.x+b.w-1, b.y+b.h-1
	for y := b.y; y <= bottom; y++ {
		for x := b.x; x <= right; x++ {
			if x != b.x && x != right && y != b.y && y != bottom {
				continue
			}
			if r, ok := heavyFrame[c.cells[y][x].r]; ok {
				c.cells[y][x].r = r
			}
		}
	}
}

// --- edge routing (A* around the boxes) ---

// routeEdges draws the edges onto c; edges that cannot be routed are skipped.
func routeEdges(c *canvas, boxes []*nodeBox, edges []DiagramEdge, col color.Color) {
	grid := newRouteGrid(c, boxes)
	search := newAStarScratch(c.w * c.h)
	byType := indexBoxes(boxes)
	ids := make(map[string]int32, len(boxes))
	for i, b := range boxes {
		ids[b.typ] = int32(i + 1)
	}

	// Stable order so port assignment is deterministic. Grouping by target
	// (To) first lets edges that converge on the same node bundle onto a shared
	// trunk instead of fanning into parallel lanes.
	sorted := routableEdges(edges, byType)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].To != sorted[j].To {
			return sorted[i].To < sorted[j].To
		}
		return sorted[i].From < sorted[j].From
	})

	// The gutter left of every card is reserved: its trunk lane only carries
	// edges bound for that card, and nothing but their last steps enters the
	// columns between the two. So is the column right of a card, which holds the
	// arrowheads (the lines run from the users, so an edge ends where its route
	// starts). Through traffic to other cards routes further out (even the
	// narrowest gap leaves two free columns), so a card's bundle reads as one
	// trunk branching and never crosses another bundle.
	for _, b := range boxes {
		for y := b.y; y < b.y+b.h && y < c.h; y++ {
			for x := max(0, b.x-b.lane+1); x < b.x; x++ {
				grid.blocked[y*c.w+x] = true
			}
			if x := b.x - b.lane; x >= 0 {
				grid.lane[y*c.w+x] = ids[b.typ]
			}
			if x := b.x + b.w; x < c.w {
				grid.blocked[y*c.w+x] = true
			}
		}
	}

	for _, e := range sorted {
		src, dst := byType[e.From], byType[e.To]
		if src == nil || dst == nil || dst.x < dst.lane {
			continue
		}
		arrow := [2]int{src.x + src.w, sourcePortRow(src, e)} // gutter cell right of source
		start := [2]int{arrow[0] + 1, arrow[1]}
		ty := targetPortRow(dst, e)
		if oob(c, dst.x-1, ty) {
			continue
		}
		// Phase one: find the cheapest way onto the target's trunk lane.
		// Phase two: ride the lane to the port row and step across to the
		// card. Every edge into a card therefore shares the one trunk.
		laneX := dst.x - dst.lane
		path := routeAStar(grid, search, ids[dst.typ], start, laneX, dst.y, dst.y+dst.h-1)
		if path == nil {
			continue
		}
		for y := path[len(path)-1][1]; y != ty; {
			y += sign(ty - y)
			path = append(path, [2]int{laneX, y})
		}
		for x := laneX + 1; x < dst.x; x++ {
			path = append(path, [2]int{x, ty})
		}
		paintPath(c, append([][2]int{arrow}, path...), grid.usedBy, ids[dst.typ], col)
	}
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

// routeGrid is the routing state over the canvas, flattened row-major
// (cell = y*w + x). Types are identified by a nonzero id; 0 means none.
type routeGrid struct {
	w, h    int
	blocked []bool  // card cells and the gutters beside them
	lane    []int32 // trunk-lane owner: only edges into that type may enter
	usedBy  []int32 // destination type of the edge already drawn there
}

func newRouteGrid(c *canvas, boxes []*nodeBox) *routeGrid {
	g := &routeGrid{
		w: c.w, h: c.h,
		blocked: make([]bool, c.w*c.h),
		lane:    make([]int32, c.w*c.h),
		usedBy:  make([]int32, c.w*c.h),
	}
	for _, b := range boxes {
		for y := max(0, b.y); y < b.y+b.h && y < c.h; y++ {
			for x := max(0, b.x); x < b.x+b.w && x < c.w; x++ {
				g.blocked[y*c.w+x] = true
			}
		}
	}
	return g
}

// passable reports whether an edge into dst may enter (x, y).
func (g *routeGrid) passable(x, y int, dst int32) bool {
	if x < 0 || y < 0 || x >= g.w || y >= g.h {
		return false
	}
	i := y*g.w + x
	return !g.blocked[i] && (g.lane[i] == 0 || g.lane[i] == dst)
}

// sourcePortRow is the row an edge leaves its source box from: the source
// relation's row, else the card's first interior row.
func sourcePortRow(b *nodeBox, e DiagramEdge) int {
	if y, ok := b.rowY[e.Via]; ok && e.Via != "" {
		return y
	}
	return b.rowY[""]
}

// targetPortRow is the row an edge arrives on: the target relation's row when
// the edge names one, else the card's first interior row.
func targetPortRow(b *nodeBox, e DiagramEdge) int {
	if y, ok := b.rowY[e.ToRelation]; ok && e.ToRelation != "" {
		return y
	}
	return b.rowY[""]
}

// diagramEdges is g.Edges with each direct edge that routableEdges would drop
// (its relation is the tupleset of a ttu edge to the same type) moved to
// another relation of From that assigns the same type directly. ParseModel
// keeps one direct edge per target, from the first relation that assigns it,
// so a tupleset sorting first would otherwise hide every other relation's
// direct assignment of that type. g.Edges, the CLI's JSON, stays aggregated.
func (g Graph) diagramEdges() []DiagramEdge {
	type key struct{ from, to, via string }
	ttu := map[key]bool{}
	for _, e := range g.Edges {
		if e.Kind == "ttu" {
			ttu[key{e.From, e.To, e.Via}] = true
		}
	}
	out := slices.Clone(g.Edges)
	for i, e := range out {
		if e.Kind != "direct" || !ttu[key{e.From, e.To, e.Via}] {
			continue
		}
		if via, ok := g.directAssigner(e, func(rel string) bool { return ttu[key{e.From, e.To, rel}] }); ok {
			out[i].Via = via
		}
	}
	return out
}

// directAssigner finds a relation of e.From, other than one skip rejects,
// that directly assigns e.To (as e.ToRelation's userset when set).
func (g Graph) directAssigner(e DiagramEdge, skip func(rel string) bool) (string, bool) {
	for _, t := range g.Types {
		if t.Name != e.From {
			continue
		}
		for _, r := range t.Relations {
			if skip(r.Name) {
				continue
			}
			for _, re := range r.Edges {
				toRel := ""
				if i := strings.Index(re.Label, "#"); i >= 0 {
					toRel = re.Label[i+1:]
				}
				if re.Kind == "direct" && typePart(re.Label) == e.To && toRel == e.ToRelation {
					return r.Name, true
				}
			}
		}
	}
	return "", false
}

// routableEdges drops edges to types absent from the layout and direct edges
// made redundant by a ttu edge over the same tupleset. Edges into relation-less
// leaf types (such as user) are kept and land on the leaf card's first interior row.
func routableEdges(edges []DiagramEdge, byType map[string]*nodeBox) []DiagramEdge {
	type key struct{ from, to, via string }
	ttu := map[key]bool{}
	for _, e := range edges {
		if e.Kind == "ttu" {
			ttu[key{e.From, e.To, e.Via}] = true
		}
	}
	out := make([]DiagramEdge, 0, len(edges))
	for _, e := range edges {
		if byType[e.To] == nil {
			continue
		}
		if e.Kind == "direct" && ttu[key{e.From, e.To, e.Via}] {
			continue
		}
		out = append(out, e)
	}
	return out
}

// dirs: 0=E 1=W 2=S 3=N
var dirDX = [4]int{1, -1, 0, 0}
var dirDY = [4]int{0, 0, 1, -1}

func opposite(d int) int {
	switch d {
	case 0:
		return 1
	case 1:
		return 0
	case 2:
		return 3
	default:
		return 2
	}
}

type aStarNode struct {
	x, y, dir int
	g, f      int
}

// bucketQueue is a monotone priority queue for A*: costs are small integers
// and the heuristic is consistent (every step costs at least 1 and moves the
// Manhattan estimate by at most 1), so popped f values never decrease and a
// bucket per f gives O(1) push and pop. Within a bucket the newest state pops
// first, which favours the deeper of equally promising states.
type bucketQueue struct {
	buckets [][]aStarNode
	cur, n  int
}

func (q *bucketQueue) reset() {
	for i := range q.buckets {
		q.buckets[i] = q.buckets[i][:0]
	}
	q.cur, q.n = 0, 0
}

func (q *bucketQueue) push(n aStarNode) {
	for n.f >= len(q.buckets) {
		q.buckets = append(q.buckets, nil)
	}
	if n.f < q.cur { // cannot happen with a consistent heuristic; stay safe
		q.cur = n.f
	}
	q.buckets[n.f] = append(q.buckets[n.f], n)
	q.n++
}

func (q *bucketQueue) pop() aStarNode {
	for len(q.buckets[q.cur]) == 0 {
		q.cur++
	}
	b := q.buckets[q.cur]
	n := b[len(b)-1]
	q.buckets[q.cur] = b[:len(b)-1]
	q.n--
	return n
}

// aStarScratch holds the per-search state, indexed by (cell, direction) and
// reused across every edge's search. A state belongs to the current search
// only when its stamp matches gen, so starting a search costs no clearing.
type aStarScratch struct {
	gen    uint32
	stamp  []uint32
	closed []uint32
	best   []int
	parent []int // -1 for the start state
	open   bucketQueue
	// dist[cell] is the fewest steps from cell to the current target's trunk
	// lane through free cells, the obstacle-aware part of the A* estimate.
	// It depends only on static obstacles, so it is computed once per target.
	dist     []int32
	distFor  int32
	frontier []int
}

func newAStarScratch(cells int) *aStarScratch {
	return &aStarScratch{
		stamp:  make([]uint32, cells*4),
		closed: make([]uint32, cells*4),
		best:   make([]int, cells*4),
		parent: make([]int, cells*4),
		dist:   make([]int32, cells),
	}
}

const (
	stepCost     = 2
	siblingCost  = 1 // cell already carrying an edge into the same card
	turnPenalty  = 10
	reusePenalty = 6
)

// fillDist runs a breadth-first search back from dstType's trunk lane over the
// cells an edge into dstType may use, recording each cell's step count.
func (s *aStarScratch) fillDist(g *routeGrid, dst int32, laneX, y0, y1 int) {
	s.distFor = dst
	for i := range s.dist {
		s.dist[i] = -1
	}
	q := s.frontier[:0]
	for y := max(0, y0); y <= y1 && y < g.h; y++ {
		if laneX >= 0 && laneX < g.w {
			s.dist[y*g.w+laneX] = 0
			q = append(q, y*g.w+laneX)
		}
	}
	for i := 0; i < len(q); i++ {
		cell := q[i]
		x, y := cell%g.w, cell/g.w
		for d := 0; d < 4; d++ {
			nx, ny := x+dirDX[d], y+dirDY[d]
			if !g.passable(nx, ny, dst) {
				continue
			}
			if n := ny*g.w + nx; s.dist[n] < 0 {
				s.dist[n] = s.dist[cell] + 1
				q = append(q, n)
			}
		}
	}
	s.frontier = q
}

// minTurns is a lower bound on the turns a path heading dir from (x, y) needs
// to reach column laneX between rows y0 and y1, so the A* estimate can charge
// turnPenalty for them and stay admissible.
func minTurns(x, y, dir, laneX, y0, y1 int) int {
	h, v := -1, -1 // direction still required on each axis, -1 when none
	switch {
	case laneX > x:
		h = 0
	case laneX < x:
		h = 1
	}
	switch {
	case y < y0:
		v = 2
	case y > y1:
		v = 3
	}
	switch {
	case h < 0 && v < 0:
		return 0
	case h >= 0 && v >= 0:
		if dir == h || dir == v {
			return 1
		}
		return 2
	}
	need := max(h, v)
	switch {
	case dir == need:
		return 0
	case dir == opposite(need):
		return 2
	default:
		return 1
	}
}

// routeAStar finds an orthogonal path from start onto the trunk lane at column
// laneX between rows laneY0 and laneY1, avoiding blocked cells and lanes
// reserved for other destination types. It prefers straight runs (turn
// penalty) and avoids already-drawn edge cells (reuse penalty) so parallel
// edges fan out into separate channels.
func routeAStar(g *routeGrid, s *aStarScratch, dst int32, start [2]int, laneX, laneY0, laneY1 int) [][2]int {
	if start[0] < 0 || start[1] < 0 || start[0] >= g.w || start[1] >= g.h || laneX < 0 || laneX >= g.w || laneY0 < 0 || laneY0 >= g.h {
		return nil
	}
	if s.distFor != dst {
		s.fillDist(g, dst, laneX, laneY0, laneY1)
	}
	if s.dist[start[1]*g.w+start[0]] < 0 {
		return nil // walled off from the lane
	}
	// Admissible and consistent: every remaining step costs at least
	// siblingCost and every remaining turn turnPenalty.
	h := func(x, y, dir int) int {
		return siblingCost*int(s.dist[y*g.w+x]) + turnPenalty*minTurns(x, y, dir, laneX, laneY0, laneY1)
	}
	key := func(x, y, dir int) int { return (y*g.w+x)*4 + dir }
	s.gen++
	s.open.reset()

	startDir := 0 // bias toward exiting east
	sk := key(start[0], start[1], startDir)
	s.stamp[sk], s.best[sk], s.parent[sk] = s.gen, 0, -1
	s.open.push(aStarNode{x: start[0], y: start[1], dir: startDir, g: 0, f: h(start[0], start[1], startDir)})

	goal := -1
	for s.open.n > 0 {
		cur := s.open.pop()
		ck := key(cur.x, cur.y, cur.dir)
		if cur.g > s.best[ck] || s.closed[ck] == s.gen {
			continue
		}
		s.closed[ck] = s.gen
		if cur.x == laneX && cur.y >= laneY0 && cur.y <= laneY1 {
			goal = ck
			break
		}
		for d := 0; d < 4; d++ {
			if d == opposite(cur.dir) {
				continue
			}
			nx, ny := cur.x+dirDX[d], cur.y+dirDY[d]
			// dist < 0 also covers every impassable cell: the BFS that
			// filled it uses the same passability rule.
			if !g.passable(nx, ny, dst) || s.dist[ny*g.w+nx] < 0 {
				continue
			}
			step := stepCost
			if by := g.usedBy[ny*g.w+nx]; by != 0 {
				if by == dst {
					// A sibling edge heading to the same card already passes
					// here; riding its feeder is cheaper than a fresh cell so
					// siblings merge, but not free, so an edge joins the trunk
					// lane where the feeder first meets it instead of riding
					// on and branching into the lane a second time.
					step = siblingCost
				} else {
					step += reusePenalty
				}
			}
			ng := cur.g + step
			if d != cur.dir {
				ng += turnPenalty
			}
			nk := key(nx, ny, d)
			if s.stamp[nk] != s.gen || (ng < s.best[nk] && s.closed[nk] != s.gen) {
				s.stamp[nk], s.best[nk], s.parent[nk] = s.gen, ng, ck
				s.open.push(aStarNode{x: nx, y: ny, dir: d, g: ng, f: ng + h(nx, ny, d)})
			}
		}
	}
	if goal < 0 {
		return nil
	}
	var path [][2]int
	for k := goal; k >= 0; k = s.parent[k] {
		cell := k / 4
		path = append(path, [2]int{cell % g.w, cell / g.w})
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path
}

// paintPath stamps a routed path with rounded corners, crossing glyphs, and an
// arrowhead on its first cell. Where the path shares a cell with an edge already drawn,
// it unions the two glyphs so a trunk ridden by a sibling edge reads as one
// line branching and an unrelated crossing keeps both lines intact.
func paintPath(c *canvas, path [][2]int, usedBy []int32, dst int32, col color.Color) {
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
		case i == 0:
			r = '◀'
		case i == len(path)-1:
			r = '─' // runs into the card on its right
		default:
			in := dirOf(path[i-1], p)
			out := dirOf(p, path[i+1])
			r = glyphFor(in, out)
		}
		// Overlapping edges, bundled or merely crossing, union their arms so
		// neither line is cut: a sibling trunk becomes a T-junction, a plain
		// crossing becomes ┼, and a corner landing on a trunk keeps the trunk.
		r = mergeGlyph(c.at(p[0], p[1]), r)
		usedBy[p[1]*c.w+p[0]] = dst
		c.set(p[0], p[1], scell{r: r, fg: col})
	}
}

// Line-glyph arms, used to union overlapping edge segments into junctions.
const (
	armN = 1 << iota
	armS
	armE
	armW
)

func armsOf(r rune) (int, bool) {
	switch r {
	case '─', '┄', '━', '═':
		return armE | armW, true
	case '│', '┆', '┃', '║':
		return armN | armS, true
	case '╭':
		return armS | armE, true
	case '╮':
		return armS | armW, true
	case '╰':
		return armN | armE, true
	case '╯':
		return armN | armW, true
	case '├':
		return armN | armS | armE, true
	case '┤':
		return armN | armS | armW, true
	case '┬':
		return armS | armE | armW, true
	case '┴':
		return armN | armE | armW, true
	case '┼':
		return armN | armS | armE | armW, true
	}
	return 0, false
}

func glyphOfArms(a int) rune {
	switch a {
	case armE | armW:
		return '─'
	case armN | armS:
		return '│'
	case armS | armE:
		return '╭'
	case armS | armW:
		return '╮'
	case armN | armE:
		return '╰'
	case armN | armW:
		return '╯'
	case armN | armS | armE:
		return '├'
	case armN | armS | armW:
		return '┤'
	case armS | armE | armW:
		return '┬'
	case armN | armE | armW:
		return '┴'
	case armN | armS | armE | armW:
		return '┼'
	}
	return 0
}

// mergeGlyph unions the arms of two line glyphs into a single junction, falling
// back to the incoming glyph when either side is not a plain line (e.g. an
// arrowhead terminal keeps its shape).
func mergeGlyph(cur, next rune) rune {
	ca, ok1 := armsOf(cur)
	na, ok2 := armsOf(next)
	if !ok1 || !ok2 {
		return next
	}
	if g := glyphOfArms(ca | na); g != 0 {
		return g
	}
	return next
}

func lineFor(dir int) rune {
	if dir == 0 || dir == 1 {
		return '─'
	}
	return '│'
}

func glyphFor(in, out int) rune {
	if in == out {
		return lineFor(out)
	}
	switch {
	case (in == 0 && out == 2) || (in == 3 && out == 1):
		return '╮'
	case (in == 0 && out == 3) || (in == 2 && out == 1):
		return '╯'
	case (in == 1 && out == 2) || (in == 3 && out == 0):
		return '╭'
	case (in == 1 && out == 3) || (in == 2 && out == 0):
		return '╰'
	}
	return lineFor(out)
}

// --- helpers ---

func indexBoxes(boxes []*nodeBox) map[string]*nodeBox {
	m := map[string]*nodeBox{}
	for _, b := range boxes {
		m[b.typ] = b
	}
	return m
}

// edgeColor is the lines' colour, dimmed so that the cards stand in front.
func edgeColor() color.Color { return lineColor(style.Blend(style.BgBase, style.Green, 0.55)) }

func colorRune(r rune, fg color.Color) string {
	return lipgloss.NewStyle().Foreground(fg).Render(string(r))
}

func oob(c *canvas, x, y int) bool { return x < 0 || y < 0 || x >= c.w || y >= c.h }

// WrapLegend wraps a legend line to w columns between items only. Items are
// separated by two or more spaces; a single space joins a glyph to its label,
// so it does not break while wrapping.
func WrapLegend(s string, w int) string {
	const nbsp = "\u00a0"
	b := []byte(s)
	var out strings.Builder
	for i := 0; i < len(b); i++ {
		if b[i] == ' ' && i > 0 && i < len(b)-1 && b[i-1] != ' ' && b[i+1] != ' ' {
			out.WriteString(nbsp)
			continue
		}
		out.WriteByte(b[i])
	}
	return strings.ReplaceAll(ansi.Wrap(out.String(), w, ""), nbsp, " ")
}
