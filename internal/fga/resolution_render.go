package fga

import (
	"image/color"
	"slices"
	"strconv"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// This file renders a Check resolution as a top-down node-link diagram: the
// queried relation on top, what it resolves through below, and in each box that
// lists users, the tuples' users as rows. A box says in words how its children
// combine ("any of", "all of", "but not"). Rows and connectors on the branch
// that reaches the queried user are drawn in the success accent, and what takes
// a grant away in the error one.

// --- display tree ---
//
// The logical ResNode tree mirrors the raw Expand response, where a relation is
// a bare union/leaf and computed / tuple-to-userset references are dead-end
// leaves. For display, a relation is named where it changes, a reference folds
// into what it points at, and the users of a leaf are rows of its box.

// dbMembers is how many users a box lists before it counts the rest.
const dbMembers = 8

// dtext is one run of a box's line, in one colour.
type dtext struct {
	s   string
	col color.Color
}

type dline []dtext

func (l dline) width() int {
	w := 0
	for _, t := range l {
		w += lipgloss.Width(t.s)
	}
	return w
}

// ditem is one user a box lists.
type ditem struct {
	line    dline
	granted bool
}

type dispNode struct {
	rows  []dline // centred: the relation, where it comes from, how it combines
	items []ditem // left-aligned under a rule
	// granted says this node matches the queried user.
	granted bool
	// lit is set on the boxes that take the success border: the root and those
	// listing the match.
	lit bool
	// blocks marks the subtracted branch that takes a grant away, missing the
	// base that would have given one.
	blocks, missing bool
	// parts names a box that has no relation of its own by its operands.
	parts string
	// unnamed marks such a box whose operands have no names either.
	unnamed bool
	kids    []*dispNode
}

func words(s string) dline { return dline{{s, style.Muted}} }

// relationLine says "type:id#relation" as "relation of type:id". An id may hold
// "#", so the relation follows the last one.
func relationLine(ref string) dline {
	at := strings.LastIndex(ref, "#")
	if at < 0 {
		return dline{{ref, style.TupleRelation}}
	}
	return dline{{ref[at+1:], style.TupleRelation}, {" of ", style.Muted}, {ref[:at], style.TupleObject}}
}

// userLine names a listed user; a userset is one the user may come through.
func userLine(u string) dline {
	if strings.Contains(u, "#") {
		return dline{{"through ", style.Muted}, {u, style.TupleUser}}
	}
	return dline{{u, style.TupleUser}}
}

// buildDisplay turns a resolution tree (rooted at object#relation) into the
// boxes to draw.
func buildDisplay(root *ResNode, user, object, relation string) *dispNode {
	d := dispFromRes(root, "", user, true, !root.Granted && !root.NotDenied, false)
	if len(d.rows) == 0 {
		d.rows = []dline{relationLine(object + "#" + relation)}
	}
	d.lit = d.lit || root.Granted
	return d
}

// dispFromRes maps one resolution node to a box. The box names the node's
// relation unless it is parent, the one the box above already named. onPath
// says every node above grants, so a userset that grants here goes on to the
// user. denial says this node's failing to match is part of why the answer is
// no, which it never is when allowed, under a node that holds, or on the
// subtracted side of a "but not".
func dispFromRes(n *ResNode, parent, user string, onPath, denial, subtracted bool) *dispNode {
	onPath = onPath && n.Granted
	// Nothing under a node that holds is why the answer is no.
	denial = denial && !n.Granted
	var head []dline
	if n.Name != parent && n.Name != "" {
		head = []dline{relationLine(n.Name)}
	}
	d := &dispNode{rows: head, granted: n.Granted}
	switch {
	case n.Op != ResLeaf:
		if head == nil {
			d.parts = partNames(n)
			d.unnamed = d.parts == ""
		}
		// The granting path keeps one operand of an "any of" or a "but not",
		// where the word would have nothing to combine.
		if len(n.Children) > 1 {
			word := map[ResOp]string{ResUnion: "any of", ResIntersection: "all of", ResExclusion: "but not"}[n.Op]
			// A subtracted box of parts has no relation of its own to be named
			// after, so the parts name it.
			if subtracted && d.parts != "" {
				word = d.parts
			}
			d.rows = append(d.rows, words(word))
		}
		for i, c := range n.Children {
			takes := n.Op == ResExclusion && i > 0
			// The subtracted side of a "but not" grants nothing.
			kid := dispFromRes(c, n.Name, user, onPath && !takes, denial && !takes, takes)
			switch {
			case takes:
				// It decided only when there was something to take away.
				base := n.Children[0]
				markSubtracted(kid, denial && c.Granted && base.Granted && checked(c))
			case n.Op == ResExclusion && denial && !c.Granted && len(n.Children) > 1 && checked(c):
				kid.missing = true
				kid.rows = append(kid.rows, dline{{"missing", style.Red}})
			}
			d.kids = append(d.kids, kid)
		}
		// The box says the outcome itself: the branch that decided may be
		// out of the pane.
		if n.Op == ResExclusion {
			for _, kid := range d.kids {
				switch {
				case kid.blocks:
					d.rows = append(d.rows, decidedLine("blocked by ", kid))
				case kid.missing:
					d.rows = append(d.rows, decidedLine("missing ", kid))
				}
				if kid.blocks || kid.missing {
					break
				}
			}
		}
	case n.Computed != "":
		if len(n.Children) == 0 {
			line := relationLine(n.Computed)
			// Under the box's own name, a word says how the two are related.
			if head != nil {
				line = append(words("through "), line...)
			}
			d.rows = append(d.rows, line)
			return d
		}
		kid := dispFromRes(n.Children[0], n.Name, user, onPath, denial, subtracted)
		if head == nil {
			kid.granted = n.Granted
			return kid
		}
		d.kids = []*dispNode{kid}
	case n.TTUFrom != "":
		return dispFromTTU(n, d, head == nil, user, onPath, denial)
	default:
		dispUsers(n, d, user, onPath)
	}
	return d
}

// partName is a short name for what an operand resolves, or "" for none.
func partName(n *ResNode) string {
	switch {
	case n.Op != ResLeaf:
		if names := partNames(n); names != "" {
			return "(" + names + ")"
		}
		return ""
	case n.Computed != "":
		return n.Computed[strings.LastIndex(n.Computed, "#")+1:]
	case n.TTUFrom != "":
		return "from " + n.TTUFrom[strings.LastIndex(n.TTUFrom, "#")+1:]
	}
	return "its direct users"
}

// partNames says the operands of n in the words that combine them, or "" when
// one of them has no name.
func partNames(n *ResNode) string {
	join := map[ResOp]string{ResUnion: " or ", ResIntersection: " and ", ResExclusion: " but not "}[n.Op]
	var names []string
	for _, c := range n.Children {
		name := partName(c)
		if name == "" {
			return ""
		}
		names = append(names, name)
	}
	return strings.Join(names, join)
}

// checked says nothing under n was left out, so what it shows is all there is.
func checked(n *ResNode) bool { return !n.Unchecked && !AnyUnopened(n) }

// dispUsers lists a direct-users leaf's users, the first few of a long list,
// and the granting one among them.
func dispUsers(n *ResNode, d *dispNode, user string, onPath bool) {
	d.rows = append(d.rows, words("direct"))
	d.lit = n.Granted
	shown := n.Users[:min(len(n.Users), dbMembers)]
	if n.Via != "" && !slices.Contains(shown, n.Via) && slices.Contains(n.Users, n.Via) {
		shown = append(slices.Clone(shown[:dbMembers-1]), n.Via)
	}
	for _, u := range shown {
		granted := n.Via != "" && u == n.Via
		d.items = append(d.items, ditem{line: userLine(u), granted: granted})
		if !onPath || !granted {
			continue
		}
		for i, step := range n.Steps {
			line := append(words(strings.Repeat("  ", i+1)), userLine(step)...)
			d.items = append(d.items, ditem{line: line, granted: true})
		}
	}
	if more := len(n.Users) - len(shown); more > 0 {
		d.items = append(d.items, ditem{line: words("and " + grouped(more) + " more")})
	}
	// Said only when the list settles it: a userset or a wildcard in it may
	// hold the user.
	switch {
	case len(n.Users) == 0:
		d.rows = append(d.rows, words("no tuple"))
	case !n.Granted && !slices.ContainsFunc(n.Users, func(u string) bool {
		return u == user || strings.Contains(u, "#") || u == publicWildcard(user)
	}):
		d.rows = append(d.rows, dline{{"no tuple for ", style.Muted}, {user, style.TupleUser}})
	}
}

// dispFromTTU draws a tuple-to-userset leaf: one parent folds into one box
// ("viewer from parent folder:x"), more hang below "viewer from parent".
func dispFromTTU(n *ResNode, d *dispNode, folded bool, user string, onPath, denial bool) *dispNode {
	via := n.TTUFrom[strings.LastIndex(n.TTUFrom, "#")+1:]
	var rels []string
	for _, to := range n.TTUTo {
		if _, rel, ok := splitUserset(to); ok {
			to = rel
		}
		if !slices.Contains(rels, to) {
			rels = append(rels, to)
		}
	}
	from := func(rel, object string) dline {
		var l dline
		if rel != "" {
			l = dline{{rel, style.TupleRelation}, {" ", style.Muted}}
		}
		l = append(l, dtext{"from ", style.Muted}, dtext{via, style.TupleRelation})
		if object != "" {
			l = append(l, dtext{" ", style.Muted}, dtext{object, style.TupleObject})
		}
		return l
	}
	all := strings.Join(rels, ", ")
	if len(n.Children) == 0 {
		// Expand named no parent, or the parents were not looked into.
		if len(n.TTUTo) == 0 {
			d.rows = append(d.rows, from(all, ""), words("no tuple"))
			return d
		}
		for _, to := range n.TTUTo[:min(len(n.TTUTo), dbMembers)] {
			if object, rel, ok := splitUserset(to); ok {
				d.rows = append(d.rows, from(rel, object))
			} else {
				d.rows = append(d.rows, from(to, ""))
			}
		}
		if more := len(n.TTUTo) - dbMembers; more > 0 {
			d.rows = append(d.rows, words("and "+grouped(more)+" more"))
		}
		return d
	}
	missing := Unopened(n)
	one := len(n.Children) == 1 && len(missing) == 0
	for _, c := range n.Children {
		kid := dispFromRes(c, c.Name, user, onPath, denial, false)
		object, rel, _ := splitUserset(c.Name)
		if !one {
			rel = ""
		}
		kid.rows = append([]dline{from(rel, object)}, kid.rows...)
		kid.granted = c.Granted
		d.kids = append(d.kids, kid)
	}
	switch {
	case !one:
		d.rows = append(d.rows, from(all, ""), words("any of"))
		for _, to := range missing[:min(len(missing), dbMembers)] {
			object, _, _ := splitUserset(to)
			d.rows = append(d.rows, append(from("", object), dtext{", not opened", style.Muted}))
		}
		if more := len(missing) - dbMembers; more > 0 {
			d.rows = append(d.rows, words("and "+grouped(more)+" more, not opened"))
		}
	case folded:
		d.kids[0].granted = n.Granted
		return d.kids[0]
	}
	return d
}

// markSubtracted says a box is what its "but not" takes away, and whether it
// did.
func markSubtracted(d *dispNode, blocks bool) {
	d.blocks = blocks
	word, col := "subtracted", style.Muted
	if blocks {
		word, col = "blocks", style.Red
	}
	d.rows = append(d.rows, dline{{word, col}})
}

// dbDecided is the widest a row saying what decided may be.
const dbDecided = 48

// decidedLine names, after said, the branch kid draws: by the first row of its
// box, or as its direct users when that row only says "direct".
func decidedLine(said string, kid *dispNode) dline {
	name := ""
	// Its first row would be the word that combines its parts, which names
	// nothing.
	if kid.parts == "" && len(kid.rows) > 0 {
		for _, t := range kid.rows[0] {
			name += t.s
		}
	}
	switch {
	case kid.parts != "":
		name = kid.parts
	case kid.unnamed:
		name = "a part of this rule"
	case name == "direct":
		name = "its direct users"
	}
	return dline{{said, style.Red}, {ansi.Truncate(name, dbDecided-len(said), "…"), style.Red}}
}

// grouped writes n with a comma every three digits.
func grouped(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// --- layout ---

const (
	dbSiblings = 3 // horizontal gap between sibling subtrees
	dbEdge     = 1 // connector rows between a box and its children
)

type dbox struct {
	node *dispNode
	boxW int
	boxH int
	subW int
	kids []*dbox
	x, y int
	cx   int
}

// itemMark stands before the row that matches the queried user, so a theme
// without colour still shows it.
func itemMark() string {
	if icons.Current() == icons.ModeOff {
		return "* "
	}
	return style.IconCheck + " "
}

// markWidth is the room the list keeps for itemMark, when a row carries one.
func markWidth(items []ditem) int {
	if slices.ContainsFunc(items, func(i ditem) bool { return i.granted }) {
		return 2
	}
	return 0
}

func layoutDBox(n *dispNode) *dbox {
	wide := 0
	for _, l := range n.rows {
		wide = max(wide, l.width())
	}
	mark := markWidth(n.items)
	for _, i := range n.items {
		wide = max(wide, mark+i.line.width())
	}
	// An odd width gives every box a middle cell for its bus to meet. Odd
	// boxes also keep every subtree odd, so centring never rounds.
	b := &dbox{node: n, boxW: (wide + 4) | 1, boxH: 2 + len(n.rows)}
	if len(n.items) > 0 {
		b.boxH += len(n.items)
		if len(n.rows) > 0 {
			b.boxH++ // the rule
		}
	}
	for _, k := range n.kids {
		b.kids = append(b.kids, layoutDBox(k))
	}
	b.subW = max(childrenWidth(b), b.boxW)
	return b
}

func childrenWidth(b *dbox) int {
	total := 0
	for i, k := range b.kids {
		if i > 0 {
			total += dbSiblings
		}
		total += k.subW
	}
	return total
}

func placeDBox(b *dbox, leftX, topY int) {
	b.y = topY
	b.x = leftX + (b.subW-b.boxW)/2
	b.cx = b.x + b.boxW/2
	cx := leftX + (b.subW-childrenWidth(b))/2
	for _, k := range b.kids {
		placeDBox(k, cx, topY+b.boxH+dbEdge)
		cx += k.subW + dbSiblings
	}
}

func dboxHeight(b *dbox) int {
	ch := 0
	for _, k := range b.kids {
		ch = max(ch, dboxHeight(k))
	}
	if len(b.kids) == 0 {
		return b.boxH
	}
	return b.boxH + dbEdge + ch
}

// RenderResolution draws the resolution rooted at object#relation as a
// node-link diagram. The granting branch, as MarkGranted left it, is tinted;
// user is the queried user.
func RenderResolution(root *ResNode, user, object, relation string) string {
	drawing, _, _ := DrawResolution(root, user, object, relation)
	return drawing
}

// DrawResolution is RenderResolution with, from the same layout, the columns of
// the box ResolutionFocus names, 0 0 for none.
func DrawResolution(root *ResNode, user, object, relation string) (drawing string, from, to int) {
	if root == nil {
		return "", 0, 0
	}
	b := layout(root, user, object, relation)
	c := newCanvas(b.subW+1, dboxHeight(b))
	drawDTree(c, b, false)
	from, to, _ = focusColumns(b, root.Granted)
	return c.String(), from, to
}

// ResolutionLaidOut, when set, is called each time a tree is laid out, so a
// test can count it.
var ResolutionLaidOut func()

// layout places the boxes of the resolution rooted at object#relation.
func layout(root *ResNode, user, object, relation string) *dbox {
	if ResolutionLaidOut != nil {
		ResolutionLaidOut()
	}
	d := buildDisplay(root, user, object, relation)
	sanitizeDisplay(d)
	b := layoutDBox(d)
	placeDBox(b, 0, 0)
	return b
}

// ResolutionFocus gives the columns, in RenderResolution's drawing, of the box
// that shows why the answer is what it is: the first that blocks or is missing,
// or else the first at the end of the granting path. ok is false for none.
func ResolutionFocus(root *ResNode, user, object, relation string) (from, to int, ok bool) {
	if root == nil {
		return 0, 0, false
	}
	return focusColumns(layout(root, user, object, relation), root.Granted)
}

// focusColumns is ResolutionFocus over a tree already laid out.
func focusColumns(b *dbox, granted bool) (from, to int, ok bool) {
	var find func(b *dbox, want func(*dbox) bool) *dbox
	find = func(b *dbox, want func(*dbox) bool) *dbox {
		if want(b) {
			return b
		}
		for _, k := range b.kids {
			if found := find(k, want); found != nil {
				return found
			}
		}
		return nil
	}
	at := find(b, func(b *dbox) bool { return b.node.blocks })
	if at == nil {
		at = find(b, func(b *dbox) bool { return b.node.missing })
	}
	if at == nil && granted {
		at = find(b, func(b *dbox) bool {
			return b.node.lit && slices.ContainsFunc(b.node.items, func(i ditem) bool { return i.granted })
		})
	}
	if at == nil {
		return 0, 0, false
	}
	return at.x, at.x + at.boxW, true
}

func sanitizeDisplay(n *dispNode) {
	lines := slices.Clone(n.rows)
	for _, i := range n.items {
		lines = append(lines, i.line)
	}
	for _, l := range lines {
		for i := range l {
			l[i].s = style.SanitizeTerminal(l[i].s)
		}
	}
	for _, child := range n.kids {
		sanitizeDisplay(child)
	}
}

// --- drawing ---

// drawDTree draws b and everything below. blocked says b hangs under a branch
// that takes a grant away, where a match is why the answer is no.
func drawDTree(c *canvas, b *dbox, blocked bool) {
	blocked = blocked || b.node.blocks
	drawDBox(c, b, blocked)
	for _, k := range b.kids {
		drawDTree(c, k, blocked)
	}
	if len(b.kids) > 0 {
		drawBus(c, b, blocked)
	}
}

// matchColor tints what matches the queried user: success, or error where the
// match takes the grant away.
func matchColor(blocked bool) color.Color {
	if blocked {
		return style.Red
	}
	return style.Green
}

func drawDBox(c *canvas, b *dbox, blocked bool) {
	edge := style.Subtle
	switch {
	case b.node.blocks, b.node.missing:
		edge = style.Red
	case b.node.lit:
		edge = matchColor(blocked)
	}
	l, r := b.x, b.x+b.boxW-1
	t, bot := b.y, b.y+b.boxH-1
	for y := t; y <= bot; y++ {
		for x := l + 1; x < r; x++ {
			c.set(x, y, scell{r: ' '})
		}
		c.set(l, y, scell{r: '│', fg: edge})
		c.set(r, y, scell{r: '│', fg: edge})
	}
	rule := func(y int, left, right rune) {
		c.set(l, y, scell{r: left, fg: edge})
		c.set(r, y, scell{r: right, fg: edge})
		for x := l + 1; x < r; x++ {
			c.set(x, y, scell{r: '─', fg: edge})
		}
	}
	rule(t, '╭', '╮')
	rule(bot, '╰', '╯')
	write := func(x, y int, line dline, col color.Color, bold bool) {
		for _, part := range line {
			for _, rr := range part.s {
				fg := part.col
				if col != nil {
					fg = col
				}
				c.set(x, y, scell{r: rr, fg: fg, bold: bold})
				x++
			}
		}
	}
	y := t + 1
	for _, line := range b.node.rows {
		write(l+1+(b.boxW-2-line.width())/2, y, line, nil, false)
		y++
	}
	if len(b.node.items) == 0 {
		return
	}
	if len(b.node.rows) > 0 {
		rule(y, '├', '┤')
		y++
	}
	mark := markWidth(b.node.items)
	for _, item := range b.node.items {
		if item.granted {
			write(l+2, y, dline{{itemMark(), nil}}, matchColor(blocked), true)
		}
		write(l+2+mark, y, item.line, nil, item.granted)
		y++
	}
}

// drawBus connects a parent to several children through a horizontal bus, one
// row below the parent, dropping into each child's top border. Only the stretch
// between the parent and a granting child is tinted.
func drawBus(c *canvas, b *dbox, blocked bool) {
	px := b.cx
	busY := b.y + b.boxH
	centers := make([]int, len(b.kids))
	minC, maxC := px, px
	for i, k := range b.kids {
		centers[i] = k.cx
		minC, maxC = min(minC, k.cx), max(maxC, k.cx)
	}
	c.set(px, busY-1, scell{r: '┬', fg: connColor(b.node, blocked)})
	for x := minC; x <= maxC; x++ {
		up := x == px
		down := slices.Contains(centers, x)
		fg := style.Subtle
		for _, k := range b.kids {
			toKid := x >= min(px, k.cx) && x <= max(px, k.cx)
			if toKid && k.node.granted && (b.node.granted || k.node.blocks) {
				fg = matchColor(blocked || k.node.blocks)
			}
		}
		c.set(x, busY, scell{r: busRune(up, down, x > minC, x < maxC), fg: fg})
	}
	for i, k := range b.kids {
		c.set(centers[i], k.y, scell{r: '┴', fg: connColor(k.node, blocked)})
	}
}

// connColor tints a connector when it leads to a node that matches.
func connColor(n *dispNode, blocked bool) color.Color {
	if n.granted {
		return matchColor(blocked || n.blocks)
	}
	return style.Subtle
}

// busRune picks the box-drawing glyph for a bus cell from which sides it links to.
func busRune(up, down, left, right bool) rune {
	switch {
	case up && down && left && right:
		return '┼'
	case up && down && right:
		return '├'
	case up && down && left:
		return '┤'
	case down && left && right:
		return '┬'
	case up && left && right:
		return '┴'
	case up && down:
		return '│'
	case down && right:
		return '╭'
	case down && left:
		return '╮'
	case up && right:
		return '╰'
	case up && left:
		return '╯'
	case left || right:
		return '─'
	default:
		return '│'
	}
}
