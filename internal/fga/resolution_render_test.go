package fga

import (
	"image/color"
	"slices"
	"testing"

	"github.com/sergiught/openfga-cli/internal/style"
)

// Only the way from a parent to the children that grant is coloured; the rest
// of the line between siblings granted nothing.
func TestBusColoursOnlyTheWayToTheGrantingChildren(t *testing.T) {
	kid := func(granted bool) *dispNode { n := named("user:anne"); n.granted = granted; return n }
	for granting := range 3 {
		parent := named("viewer")
		parent.granted, parent.kids = true, []*dispNode{kid(false), kid(false), kid(false)}
		parent.kids[granting].granted = true
		b := layoutDBox(parent)
		placeDBox(b, 0, 0)
		c := newCanvas(b.subW+1, dboxHeight(b))
		drawBus(c, b, false)

		from, to := min(b.cx, b.kids[granting].cx), max(b.cx, b.kids[granting].cx)
		for x := b.kids[0].cx; x <= b.kids[2].cx; x++ {
			want := style.Subtle
			if x >= from && x <= to {
				want = style.Green
			}
			if got := c.cells[b.y+b.boxH][x].fg; got != want {
				t.Errorf("child %d grants: column %d = %v, want %v", granting, x, got, want)
			}
		}
	}
}

// named is a box that says label and nothing else.
func named(label string) *dispNode { return &dispNode{rows: []dline{words(label)}} }

// drawn lays a display tree out and draws it, keeping the cells inspectable.
func drawn(root *dispNode) (*dbox, *canvas) {
	b := layoutDBox(root)
	placeDBox(b, 0, 0)
	c := newCanvas(b.subW+1, dboxHeight(b))
	drawDTree(c, b, false)
	return b, c
}

// colours reads the colour of each rune of text where it is drawn.
func colours(t *testing.T, c *canvas, text string) (cols []color.Color) {
	t.Helper()
	x, y := find(t, c, text)
	for i := range []rune(text) {
		cols = append(cols, c.cells[y][x+i].fg)
	}
	return cols
}

// Each part of a tuple keeps its colour in the tree.
func TestResolutionPartColours(t *testing.T) {
	root := &ResNode{Name: "repo:né#x#admin", TTUFrom: "repo:né#x#owner", TTUTo: []string{"org:zoë,a:b#member"},
		Children: []*ResNode{{Name: "org:zoë,a:b#member", Users: []string{"user:anne", "team:core#member"}}}}
	MarkGranted(root, "user:anne", GrantResolver{})
	d := buildDisplay(root, "user:anne", "repo:né#x", "admin")
	_, c := drawn(d)
	obj := func(s string) []color.Color { return each(s, style.TupleObject) }
	rel := func(s string) []color.Color { return each(s, style.TupleRelation) }
	say := func(s string) []color.Color { return each(s, style.Muted) }
	for text, want := range map[string][]color.Color{
		"admin of repo:né#x":            slices.Concat(rel("admin"), say(" of "), obj("repo:né#x")),
		"member from owner org:zoë,a:b": slices.Concat(rel("member"), say(" from "), rel("owner"), say(" "), obj("org:zoë,a:b")),
		"user:anne":                     each("user:anne", style.TupleUser),
		"through team:core#member":      slices.Concat(say("through "), each("team:core#member", style.TupleUser)),
		"direct":                        say("direct"),
	} {
		if got := colours(t, c, text); !slices.Equal(got, want) {
			t.Errorf("%q = %v, want %v", text, got, want)
		}
	}
}

func each(label string, col color.Color) []color.Color {
	return slices.Repeat([]color.Color{col}, len([]rune(label)))
}

// middle is the one column halfway between a box's borders, read off the canvas.
func middle(t *testing.T, c *canvas, b *dbox) int {
	t.Helper()
	l, r := b.x, b.x+b.boxW-1
	if c.cells[b.y][l].r != '╭' || c.cells[b.y][r].r != '╮' {
		t.Fatalf("%q: no box at %d..%d", b.node.rows, l, r)
	}
	if (l+r)%2 != 0 {
		t.Errorf("%q: borders %d and %d have no middle column", b.node.rows, l, r)
	}
	return (l + r) / 2
}

// A chain of odd and even labels is one straight column through the middle of
// every box.
func TestResolutionEdgesAreCentred(t *testing.T) {
	root := named("ab")
	n := root
	for _, label := range []string{"abc", "a much longer relation", "d", "efgh"} {
		kid := named(label)
		n.kids = []*dispNode{kid}
		n = kid
	}
	b, c := drawn(root)
	col := middle(t, c, b)
	for ; len(b.kids) > 0; b = b.kids[0] {
		kid := b.kids[0]
		if got := middle(t, c, kid); got != col {
			t.Errorf("%q: middle column %d, the chain runs down %d", kid.node.rows, got, col)
		}
		if r := c.cells[b.y+b.boxH][col].r; r != '│' || kid.y != b.y+b.boxH+1 {
			t.Errorf("under %q: %q in column %d, want one row of line", b.node.rows, r, col)
		}
	}
}

// The bus meets the middle column of the parent and of every child.
func TestResolutionBusMeetsBoxMiddles(t *testing.T) {
	for _, labels := range [][]string{{"ab", "abc"}, {"abcd", "ab", "a longer one"}, {"a", "bb"}} {
		root := named("a parent wider than its two children together")
		for _, l := range labels {
			root.kids = append(root.kids, named(l))
		}
		narrow := named("ab")
		narrow.kids = root.kids
		for _, parent := range []*dispNode{root, narrow} {
			b, c := drawn(parent)
			if got := c.cells[b.y+b.boxH-1][middle(t, c, b)].r; got != '┬' {
				t.Errorf("%v under %q: parent's middle = %q", labels, parent.rows, got)
			}
			for _, k := range b.kids {
				if got := c.cells[k.y][middle(t, c, k)].r; got != '┴' {
					t.Errorf("%v under %q: middle of %q = %q", labels, parent.rows, k.node.rows, got)
				}
			}
		}
	}
}
