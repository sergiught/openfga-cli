package fga

import (
	"image/color"
	"slices"
	"strconv"

	"github.com/sergiught/openfga-cli/internal/style"
)

// cardLook is what the rows of every card show besides the name. The cards are
// built with all of it, and with less where that is too wide for the pane.
type cardLook struct {
	longExcept bool // "except banned", not just "except"
	cost       bool // the cost icon, on rows that show only the name
}

// minName is the least a long name is cut to, however much stands beside it.
const minName = 12

// kind is one of the ways a relation is given.
type kind struct {
	mark rune
	word string
	fg   color.Color
	has  func(Fact) bool
}

// kinds are in the order their icons stand on a card and in the legend. It is
// a function because the colours change with the theme.
func kinds() []kind {
	return []kind{
		{'←', "assigned", style.Green, func(f Fact) bool { return f.Assigned }},
		{'=', "implied", style.Cyan, func(f Fact) bool { return f.Implied }},
		{'⇡', "inherited", style.Amber, func(f Fact) bool { return f.Inherited }},
	}
}

// fillRows gives b a row for each of t's relations, in the order of facts.
func fillRows(b *nodeBox, t TypeNode, facts []Fact, opts DiagramOptions, look cardLook) {
	// A card has a column only for the kinds its relations use.
	used := slices.DeleteFunc(kinds(), func(k kind) bool { return !slices.ContainsFunc(facts, k.has) })
	for _, f := range facts {
		r := t.Relations[slices.IndexFunc(t.Relations, func(r Relation) bool { return r.Name == f.Name })]
		var row, tail []scell
		switch {
		case opts.Expanded[t.Name]:
			row = relationRow(r, f.OwnType)
			if len(row) > cardMaxInner {
				row = cut(row, cardMaxInner, style.Muted)
			}
		case opts.Plain:
			row = plainRow(r, f, look.cost)
		default:
			row, tail = factRow(r, f, used, look.longExcept)
			// What is taken away is spelled out only on a row that stays a card's width.
			b.overlong = b.overlong || look.longExcept && f.Except != "" && len(row)+1+len(tail) > cardMaxInner
		}
		b.rows = append(b.rows, row)
		b.tails = append(b.tails, tail)
		b.rels = append(b.rels, f.Name)
	}
}

// nameCells is a relation's name, white when a tuple can name the relation,
// and that colour: a name can have nothing to print.
func nameCells(f Fact) ([]scell, color.Color) {
	fg := style.Muted
	if f.Assigned {
		fg = style.Fg
	}
	return asName(styledRunes(f.Name, fg)), fg
}

// cut shortens cells to n, the last of them "…".
func cut(cells []scell, n int, fg color.Color) []scell {
	if len(cells) <= n {
		return cells
	}
	return append(slices.Clip(cells[:n-1]), scell{r: '…', fg: fg})
}

func costCells(r Relation) []scell {
	mark, fg := r.heatGlyph()
	return []scell{{r: mark, fg: fg}, {r: ' '}}
}

// plainRow is a row beside an open panel, which says the rest.
func plainRow(r Relation, f Fact, cost bool) []scell {
	name, fg := nameCells(f)
	// The same cut with and without the icon.
	name = cut(name, cardMaxInner-2, fg)
	if !cost {
		return name
	}
	return append(costCells(r), name...)
}

// factRow is a compact row: the cost, the name and ↻ on the left; the words
// and the kind icons, which stand at the card's right edge, in tail.
func factRow(r Relation, f Fact, used []kind, longExcept bool) (row, tail []scell) {
	var icons []scell
	for i, k := range used {
		if i > 0 {
			icons = append(icons, scell{r: ' '})
		}
		if k.has(f) {
			icons = append(icons, scell{r: k.mark, fg: k.fg})
		} else {
			icons = append(icons, scell{r: ' '})
		}
	}
	join := func(words []scell) []scell {
		if len(words) == 0 {
			return icons
		}
		return slices.Concat(words, []scell{{r: ' '}, {r: ' '}}, icons)
	}
	tail = join(factWords(f, longExcept))

	row = costCells(r)
	own := ownMarkCells(f.OwnType)
	// The name is cut as if "except" stood alone: naming what is taken away
	// widens the card and never shortens a name.
	room := cardMaxInner - len(row) - len(own) - 1 - len(join(factWords(f, false)))
	name, fg := nameCells(f)
	name = cut(name, max(room, minName), fg)
	return append(append(row, name...), own...), tail
}

// factWords says what is special about a relation, and only what is always
// true of it.
func factWords(f Fact, longExcept bool) []scell {
	var out []scell
	add := func(word string, fg color.Color) {
		if len(out) > 0 {
			out = append(out, scell{r: ' '}, scell{r: ' '})
		}
		out = append(out, styledRunes(word, fg)...)
	}
	if f.Public {
		add("public", style.Amber)
	}
	if f.Condition {
		add("condition", style.Violet)
	}
	if f.Except != "" {
		word := "except"
		if longExcept {
			word += " " + f.Except
		}
		add(word, style.Amber)
	}
	switch {
	case f.Needs == 2:
		add("needs both", style.Violet)
	case f.Needs > 2:
		add("needs all "+strconv.Itoa(f.Needs), style.Violet)
	}
	return out
}

// RowY is the line of the card's i-th relation, counted as Facts lists them. A
// tall card has them in columns.
func (b CardBounds) RowY(i int) int { return b.Y + firstRow + i%(b.H-cardChrome) }

// RelationAt is RowY the other way: the place of the relation drawn at x, y, -1
// outside the card's rows. In the last column of a tall card it can be past the
// last relation.
func (b CardBounds) RelationAt(x, y int) int {
	j, per := y-b.Y-firstRow, b.H-cardChrome
	if j < 0 || j >= per || x <= b.X || x >= b.X+b.W-1 {
		return -1
	}
	widths := []rune(b.cols)
	col, left := 0, b.X+2
	for col < len(widths)-1 && x >= left+int(widths[col])+1 {
		left += int(widths[col]) + 2
		col++
	}
	return col*per + j
}

// widthString is column widths as CardBounds keeps them.
func widthString(widths []int) string {
	out := make([]rune, len(widths))
	for i, w := range widths {
		out[i] = rune(w) //nolint:gosec // a column is a few dozen cells wide
	}
	return string(out)
}
