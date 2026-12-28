package fga

import (
	"cmp"
	"image/color"
	"slices"
)

// routedLine is a line with its cells, from the first cell beside the source card to the arrow.
type routedLine struct {
	line
	path [][2]int
}

// What a step costs. A cell another line shares is cheaper than a fresh one, so
// that lines from the same place, or to the same place, run together.
const (
	freshCost  = 2
	sharedCost = 1
	turnCost   = 10
	crossCost  = 6  // on top of freshCost
	forcedCost = 40 // a cell shared against the rules, when there is no other way
)

// Directions, and the arm of a glyph that points each way.
const (
	east = iota
	west
	south
	north
)

var (
	dirDX  = [4]int{1, -1, 0, 0}
	dirDY  = [4]int{0, 0, 1, -1}
	dirArm = [4]uint8{armE, armW, armS, armN}
	back   = [4]int{west, east, north, south}
)

// reach is how many columns past its ends a line is looked for: a column of
// cards and its gaps.
const reach = 60

// mixed is the tail or head of a cell whose lines do not have one in common.
const mixed = -1

// router finds the lines' ways between the cards of one drawing.
type router struct {
	w, h  int
	reach int // columns past its ends a line is looked for
	boxes map[string]*nodeBox
	// blocked are the cards and the column on either side of each, which only
	// the card's own lines have a cell in: the first of a tail, or the arrow.
	blocked []bool
	// kept is the start or the end a cell is kept for: the one next but one to a
	// card, where only the lines of that port go, so that they can part and join
	// there.
	kept []int
	// tail and head are what every line through a cell has in common, as the
	// cell it starts or ends in plus one; arms is what is drawn there.
	tail, head []int
	arms       []uint8
	// axisTail and axisHead are the same for the lines that run flat through a
	// cell and for those that run upright; a turn does both, and marks it.
	axisTail, axisHead [2][]int
	turned             []bool
	// greed is how much a way favours getting there over being cheap: 1 finds
	// the cheapest.
	greed int
	// tails and heads count the cells of the lines from and to each place.
	tails, heads map[int]int

	// The search, by cell and direction within the columns looked at. A state
	// is of this search when its stamp is gen.
	gen    uint32
	stamp  []uint32
	closed []uint32
	best   []int
	parent []int
	open   bucketQueue
}

func newRouter(boxes []*nodeBox, w, h int) *router {
	r := &router{
		w: w, h: h, reach: reach, greed: 1, boxes: indexBoxes(boxes),
		blocked: make([]bool, w*h), kept: make([]int, w*h),
		tail: make([]int, w*h), head: make([]int, w*h),
		arms: make([]uint8, w*h), turned: make([]bool, w*h),
		tails: map[int]int{}, heads: map[int]int{},
	}
	for axis := range r.axisTail {
		r.axisTail[axis], r.axisHead[axis] = make([]int, w*h), make([]int, w*h)
	}
	for _, b := range boxes {
		for y := max(0, b.y); y < min(b.y+b.h, h); y++ {
			for x := max(0, b.x-1); x <= min(b.x+b.w, w-1); x++ {
				r.blocked[y*w+x] = true
			}
		}
	}
	// Any row can be where a line ends once its relation is open, so the way
	// there is kept from the start.
	for _, b := range boxes {
		r.keep(b.x-2, b.y+1, [2]int{b.x - 1, b.y + 1})
		for _, y := range b.rowY {
			r.keep(b.x-2, y, [2]int{b.x - 1, y})
		}
	}
	return r
}

// portRow is the row of a relation on its card, or of the card's name for "".
func portRow(b *nodeBox, relation string) int {
	if y, ok := b.rowY[relation]; ok {
		return y
	}
	return b.y + 1
}

// ports is the first and the last cell of l with walked open on its card.
func (r *router) ports(l line, walked string) (from, to [2]int) {
	src, dst := r.boxes[l.from], r.boxes[l.to]
	return [2]int{src.x + src.w, portRow(src, l.fromRel)}, [2]int{dst.x - 1, portRow(dst, l.head(walked))}
}

// route gives each line its way: those of first ahead, then the short ones. It
// stops at a line that finds none and returns it, or -1. With force a line with no
// way by the rules may share cells against them, and among more than manyLines
// every line may; one that is still shut in by the cards does not stop the rest.
func (r *router) route(lines []routedLine, first []int, force bool) int {
	rank := func(i int) int {
		if k := slices.Index(first, i); k >= 0 {
			return k - len(first)
		}
		from, to := r.ports(lines[i].line, "")
		return abs(to[0]-from[0]) + abs(to[1]-from[1])
	}
	order := make([]int, len(lines))
	for i := range lines {
		order[i] = i
		from, to := r.ports(lines[i].line, "")
		r.keep(from[0]+1, from[1], from)
		r.keep(to[0]-1, to[1], to)
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(rank(a), rank(b)) })
	failed := -1
	for _, i := range order {
		from, to := r.ports(lines[i].line, "")
		var path [][2]int
		// Among very many lines looking by the rules first takes over a second,
		// and they share cells anyway.
		if !force || len(lines) <= manyLines {
			path = r.find([][2]int{from}, to, false)
		}
		if path == nil {
			if !force {
				return i
			}
			path = r.find([][2]int{from}, to, true)
			if path == nil {
				failed = i
			}
		}
		lines[i].path = path
		r.add(path)
	}
	return failed
}

// keep keeps the cell at x, y for the lines of port.
func (r *router) keep(x, y int, port [2]int) {
	if x >= 0 && x < r.w && y >= 0 && y < r.h {
		r.kept[y*r.w+x] = port[1]*r.w + port[0] + 1
	}
}

// armsAt is the arms of the i-th cell of path. A line comes out of the card on
// its left and goes into the one on its right.
func armsAt(path [][2]int, i int) uint8 {
	toward := func(p [2]int) uint8 {
		switch {
		case p[0] > path[i][0]:
			return armE
		case p[0] < path[i][0]:
			return armW
		case p[1] > path[i][1]:
			return armS
		}
		return armN
	}
	in, out := uint8(armW), uint8(armE)
	if i > 0 {
		in = toward(path[i-1])
	}
	if i < len(path)-1 {
		out = toward(path[i+1])
	}
	return in | out
}

// add notes the cells of a line that has its way.
func (r *router) add(path [][2]int) {
	if len(path) == 0 {
		return
	}
	cell := func(p [2]int) int { return p[1]*r.w + p[0] }
	tail, head := cell(path[0])+1, cell(path[len(path)-1])+1
	r.tails[tail] += len(path)
	r.heads[head] += len(path)
	note := func(at *int, end int) {
		switch *at {
		case 0:
			*at = end
		case end:
		default:
			*at = mixed
		}
	}
	for i, p := range path {
		c, arms := cell(p), armsAt(path, i)
		note(&r.tail[c], tail)
		note(&r.head[c], head)
		for axis, mask := range [2]uint8{armE | armW, armN | armS} {
			if arms&mask != 0 {
				note(&r.axisTail[axis][c], tail)
				note(&r.axisHead[axis][c], head)
			}
		}
		r.arms[c] |= arms
		r.turned[c] = r.turned[c] || arms != armE|armW && arms != armN|armS
	}
}

// turnsLeft is the fewest turns from a cell, heading dir, to a goal dx to the
// right and dy down that is entered heading east.
func turnsLeft(dx, dy, dir int) int {
	switch {
	case dir == east && dy == 0 && dx >= 0:
		return 0
	case dir == south && dx > 0 && dy >= 0, dir == north && dx > 0 && dy <= 0:
		return 1
	}
	return 2
}

// find is the cheapest way that starts with lead, the first cells of a line, and
// ends at the arrow beside a card, or nil. A used cell takes a line that has its
// tail or its head in common with every line there; where lines only cross, it
// may also go straight on along those it has one in common with. Any other may
// only go straight across a straight one. With force it may go anywhere outside the
// cards, at a price.
func (r *router) find(lead [][2]int, to [2]int, force bool) [][2]int {
	from := lead[len(lead)-1]
	heading := east
	if len(lead) > 1 {
		before := lead[len(lead)-2]
		for d := range 4 {
			if before[0]+dirDX[d] == from[0] && before[1]+dirDY[d] == from[1] {
				heading = d
			}
		}
	}
	// A line never comes back over the cells it starts with.
	for _, p := range lead {
		c := p[1]*r.w + p[0]
		defer func(was bool) { r.blocked[c] = was }(r.blocked[c])
		r.blocked[c] = true
	}
	// A way that leaves this far beyond its ends is no way anyone follows, and
	// looking everywhere takes seconds on a wide model.
	left, right := max(0, min(from[0], to[0])-r.reach), min(r.w, max(from[0], to[0])+r.reach+1)
	inside := func(x, y int) bool { return x >= left && y >= 0 && x < right && y < r.h }
	if !inside(from[0], from[1]) || !inside(to[0], to[1]) {
		return nil
	}
	goal := to[1]*r.w + to[0]
	tail, head := lead[0][1]*r.w+lead[0][0]+1, goal+1
	shares := func(c int) bool { return r.arms[c] != 0 && (r.tail[c] == tail || r.head[c] == head) }
	// The estimate is never more than what is left: only the cells of the lines
	// it can share cost less than a fresh one.
	cheap := r.tails[tail] + r.heads[head]
	along := func(c, axis int) bool {
		return !r.turned[c] && (r.axisTail[axis][c] == tail || r.axisHead[axis][c] == head)
	}
	estimate := func(x, y, dir int) int {
		dx, dy := to[0]-x, to[1]-y
		n := abs(dx) + abs(dy)
		h := max(n*sharedCost, n*freshCost-cheap*(freshCost-sharedCost))
		if cheap == 0 && n > 0 {
			h += turnCost * turnsLeft(dx, dy, dir)
		}
		return h * r.greed
	}

	width := right - left
	if n := width * r.h * 4; n > len(r.stamp) {
		// Ever wider searches would otherwise build them anew each time.
		n = max(n, min(2*len(r.stamp), r.w*r.h*4))
		r.stamp, r.closed = make([]uint32, n), make([]uint32, n)
		r.best, r.parent = make([]int, n), make([]int, n)
		r.gen = 0
	}
	stateOf := func(x, y, dir int) int { return (y*width+x-left)*4 + dir }
	r.gen++
	r.open.reset()
	first := stateOf(from[0], from[1], heading)
	r.stamp[first], r.best[first], r.parent[first] = r.gen, 0, -1
	r.open.push(aStarNode{x: from[0], y: from[1], dir: heading, f: estimate(from[0], from[1], heading)})

	for r.open.n > 0 {
		cur := r.open.pop()
		c := cur.y*r.w + cur.x
		key := stateOf(cur.x, cur.y, cur.dir)
		if cur.g > r.best[key] || r.closed[key] == r.gen {
			continue
		}
		r.closed[key] = r.gen
		if c == goal {
			path := append(slices.Clone(lead[:len(lead)-1]), r.walkBack(key, left, width)...)
			short := withoutLoops(path)
			if !force && len(short) < len(path) { // to cross itself is against the rules
				return nil
			}
			return short
		}
		shared := shares(c)
		crossing := r.arms[c] != 0 && !shared
		// Straight on comes last, so it is looked at first: of two ways that
		// cost the same, the one that turns late wins.
		for i := range 4 {
			d := (cur.dir + 1 + i) % 4
			x, y := cur.x+dirDX[d], cur.y+dirDY[d]
			if d == back[cur.dir] || !inside(x, y) || crossing && d != cur.dir && !force {
				continue
			}
			n := y*r.w + x
			if n == goal && d != east || n != goal && r.blocked[n] || !force && r.kept[n] != 0 && r.kept[n] != tail && r.kept[n] != head {
				continue
			}
			step := freshCost
			switch {
			case crossing && d != cur.dir: // only with force
				step = forcedCost
			case r.arms[n] == 0:
			case shares(n), along(n, d/south):
				step = sharedCost
			case d < south && r.arms[n] == armN|armS, d >= south && r.arms[n] == armE|armW:
				step += crossCost
			case force:
				step = forcedCost
			default:
				continue
			}
			g := cur.g + step
			// A turn the shared line makes too adds nothing to the picture.
			if turn := dirArm[back[cur.dir]] | dirArm[d]; d != cur.dir && (!shared || r.arms[c]&turn != turn) {
				g += turnCost
			}
			next := stateOf(x, y, d)
			if r.stamp[next] != r.gen || g < r.best[next] && r.closed[next] != r.gen {
				r.stamp[next], r.best[next], r.parent[next] = r.gen, g, key
				r.open.push(aStarNode{x: x, y: y, dir: d, g: g, f: g + estimate(x, y, d)})
			}
		}
	}
	return nil
}

// walkBack is the cells of the way that ends in the state key.
func (r *router) walkBack(key, left, width int) [][2]int {
	var path [][2]int
	for ; key >= 0; key = r.parent[key] {
		c := key / 4
		path = append(path, [2]int{left + c%width, c / width})
	}
	slices.Reverse(path)
	return path
}

// moveDown moves a card and the rows its lines go to.
func moveDown(b *nodeBox, rows int) {
	b.y += rows
	for name := range b.rowY {
		b.rowY[name] += rows
	}
}

// widen moves the columns of cards two cells further apart and leaves rows more
// above and below, and a column more at each side, without building the cards
// again.
func widen(boxes []*nodeBox, w, h, rows int) (int, int) {
	var columns []int
	for _, b := range boxes {
		columns = append(columns, b.x)
	}
	slices.Sort(columns)
	columns = slices.Compact(columns)
	for _, b := range boxes {
		b.x += 2*slices.Index(columns, b.x) + 1
		moveDown(b, rows)
	}
	return w + 2*len(columns), h + 2*rows
}

// trim takes off the rows above and below that neither a card nor a line needed.
func trim(boxes []*nodeBox, lines []routedLine, h int) int {
	top, bottom := h, 0
	for _, b := range boxes {
		top, bottom = min(top, b.y), max(bottom, b.y+b.h)
	}
	for _, l := range lines {
		for _, p := range l.path {
			top, bottom = min(top, p[1]), max(bottom, p[1]+1)
		}
	}
	up := top - margin
	for _, b := range boxes {
		moveDown(b, -up)
	}
	for _, l := range lines {
		for i := range l.path {
			l.path[i][1] -= up
		}
	}
	return bottom - up + margin
}

// A line that finds no way is tried again: first ahead of the others, which can
// be all it takes, and then with the cards moved apart. A model with more lines
// than manyLines is a tangle either way, and shares where it must from the start.
const (
	maxReorders  = 2
	maxWidenings = 4
	manyLines    = 100
	// Among that many lines the cheapest way takes seconds to find, and a way
	// found fast looks no worse.
	manyGreed = 100
)

// routeDiagram gives every line its way. No line is left out.
func routeDiagram(boxes []*nodeBox, w, h int, lines []line) ([]routedLine, int, int) {
	var first []int
	for reorders, widened := 0, 0; ; {
		r := newRouter(boxes, w, h)
		var out []routedLine
		for _, l := range lines {
			// A broken model can name a type it does not define.
			if r.boxes[l.from] != nil && r.boxes[l.to] != nil {
				out = append(out, routedLine{line: l})
			}
		}
		if len(out) > manyLines {
			r.greed = manyGreed
		}
		force := widened >= maxWidenings || len(out) > manyLines
		failed := r.route(out, first, force)
		// Room beside the cards is all a line can still lack when forced, and
		// moving them apart makes it.
		if failed < 0 || widened == 2*maxWidenings {
			if widened > 0 {
				h = trim(boxes, out, h)
			}
			return out, w, h
		}
		first = append([]int{failed}, slices.DeleteFunc(first, func(i int) bool { return i == failed })...)
		if !force && reorders < maxReorders {
			reorders++
			continue
		}
		reorders, widened = 0, widened+1
		w, h = widen(boxes, w, h, 1+len(out)/8)
	}
}

// routeAlone gives lines ways of their own past the cards, which stay.
func routeAlone(boxes []*nodeBox, w, h int, lines []routedLine) []routedLine {
	var first []int
	for tries := 0; ; tries++ {
		r := newRouter(boxes, w, h)
		if len(lines) > manyLines {
			r.greed = manyGreed
		}
		out := slices.Clone(lines)
		force := tries == maxReorders || len(lines) > manyLines
		failed := r.route(out, first, force)
		if failed < 0 {
			return out
		}
		if force {
			return lines
		}
		first = append([]int{failed}, slices.DeleteFunc(first, func(i int) bool { return i == failed })...)
	}
}

// lead is how far before its card a line that is walked to another row is
// routed anew from. Up to there it stays as it was, so little moves on screen.
const lead = 8

// prefix is the cells a line keeps of its way when it now ends at to: up to
// near the card, and no further than the lines there let it stay.
func (r *router) prefix(path [][2]int, to [2]int) [][2]int {
	cell := func(p [2]int) int { return p[1]*r.w + p[0] }
	tail, head := cell(path[0])+1, cell(to)+1
	free := func(i int) bool {
		c := cell(path[i])
		return r.arms[c] == 0 || r.tail[c] == tail || r.head[c] == head
	}
	crosses := func(i int) bool {
		a, b := r.arms[cell(path[i])], armsAt(path, i)
		return a == armN|armS && b == armE|armW || a == armE|armW && b == armN|armS
	}
	n := 1
	for n < len(path) && path[n][0] <= to[0]-lead && (free(n) || crosses(n)) {
		n++
	}
	// The new way may turn where the old one is left, which a crossing cannot.
	for n > 1 && !free(n-1) {
		n--
	}
	return path[:n]
}

// withoutLoops is the way with what lies between two visits of a cell left out.
func withoutLoops(path [][2]int) [][2]int {
	last := make(map[[2]int]int, len(path))
	for i, p := range path {
		last[p] = i
	}
	out := make([][2]int, 0, len(path))
	// What follows the last visit cannot come back before it.
	for i := 0; i < len(path); i++ {
		i = last[path[i]]
		out = append(out, path[i])
	}
	return out
}

// walkedLines are the lines with those into typ that accept the walked relation
// ending at its row. The cards and all other lines stay, and so does each moved
// line up to near the card: walking must stay quick on any model.
func (r *routedDiagram) walkedLines(typ, walked string) []routedLine {
	moves := func(l routedLine) bool { return l.to == typ && l.head(walked) != l.head("") }
	if !slices.ContainsFunc(r.lines, moves) {
		return r.lines
	}
	if r.walk.typ != typ || r.walk.relation != walked {
		router := newRouter(r.boxes, r.w, r.h)
		lines := slices.Clone(r.lines)
		for _, l := range lines {
			if !moves(l) {
				router.add(l.path)
			}
		}
		for i, l := range lines {
			if !moves(l) {
				continue
			}
			_, to := router.ports(l.line, walked)
			router.reach = lead
			path := router.find(router.prefix(l.path, to), to, false)
			if path == nil {
				// Nothing tidy from there: the whole line is routed anew.
				router.reach = reach
				path = router.find(l.path[:1], to, false)
				if path == nil {
					path = router.find(l.path[:1], to, true)
				}
				if path == nil {
					path = l.path
				}
			}
			lines[i].path = path
			router.add(path)
		}
		r.walk.typ, r.walk.relation, r.walk.lines = typ, walked, lines
	}
	return r.walk.lines
}

// lineLook is how bright a line is painted; a higher level goes over a lower one.
type lineLook struct {
	level int
	fg    color.Color
	bold  bool
	// straight is the flat and the upright glyph in place of ─ and │, or none.
	straight [2]rune
}

// paintLines draws the lines, the dim ones first. Lines in one cell join.
func paintLines(c *canvas, lines []routedLine, look func(line) lineLook) {
	looks := make([]lineLook, len(lines))
	order := make([]int, len(lines))
	for i, l := range lines {
		looks[i], order[i] = look(l.line), i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(looks[a].level, looks[b].level) })
	arms := make([]uint8, c.w*c.h)
	for _, i := range order {
		path := lines[i].path
		for j, p := range path {
			at := p[1]*c.w + p[0]
			arms[at] |= armsAt(path, j)
			glyph := glyphOfArms(int(arms[at]))
			// Corners and junctions have no glyph in every weight.
			switch s := looks[i].straight; {
			case glyph == '─' && s[0] != 0:
				glyph = s[0]
			case glyph == '│' && s[1] != 0:
				glyph = s[1]
			}
			if j == len(path)-1 {
				glyph = '▶'
			}
			c.set(p[0], p[1], scell{r: glyph, fg: looks[i].fg, bold: looks[i].bold})
		}
	}
}

func abs(n int) int { return max(n, -n) }
