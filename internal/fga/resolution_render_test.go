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
	kid := func(granted bool) *dispNode { return &dispNode{label: "user:anne", granted: granted} }
	for granting := range 3 {
		parent := &dispNode{label: "viewer", granted: true, kids: []*dispNode{kid(false), kid(false), kid(false)}}
		parent.kids[granting].granted = true
		b := layoutDBox(parent)
		placeDBox(b, 0, 0)
		c := newCanvas(b.subW+1, dboxHeight(b))
		drawBus(c, b)

		from, to := min(b.cx, b.kids[granting].cx), max(b.cx, b.kids[granting].cx)
		for x := b.kids[0].cx; x <= b.kids[2].cx; x++ {
			want := style.Subtle
			if x >= from && x <= to {
				want = style.Green
			}
			if got := c.cells[b.y+dbBoxH][x].fg; got != want {
				t.Errorf("child %d grants: column %d = %v, want %v", granting, x, got, want)
			}
		}
	}
}

func TestTTULabelWithoutParents(t *testing.T) {
	if got := ttuLabel(&ResNode{TTUFrom: "document:1#parent"}); got != "from document:1#parent" {
		t.Errorf("label = %q", got)
	}
}

// drawn lays a display tree out and draws it, keeping the cells inspectable.
func drawn(root *dispNode) (*dbox, *canvas) {
	b := layoutDBox(root)
	placeDBox(b, 0, 0)
	c := newCanvas(b.subW+1, dboxHeight(b))
	drawDTree(c, b)
	return b, c
}

// labelCells returns the label's cells, without the box's padding.
func labelCells(c *canvas, b *dbox) []scell {
	row := c.cells[b.y+1][b.x+1 : b.x+b.boxW-1]
	from, to := 0, len(row)
	for from < to && row[from].r == ' ' && row[from].fg == nil {
		from++
	}
	for to > from && row[to-1].r == ' ' && row[to-1].fg == nil {
		to--
	}
	return row[from:to]
}

// Each part of a tuple keeps its colour in the tree; only a granted endpoint
// gets the green border and bold.
func TestResolutionPartColours(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kind    dispKind
		label   string
		granted bool
		edge    color.Color
		bold    bool
		parts   []color.Color // one per rune
	}{
		{"object", dispObject, "repo:x", false, style.Subtle, false, each("repo:x", style.TupleObject)},
		{"granted object", dispObject, "repo:x", true, style.Green, true, each("repo:x", style.TupleObject)},
		{"user", dispUser, "user:anne", false, style.Subtle, false, each("user:anne", style.TupleUser)},
		{"granted user", dispUser, "user:anne", true, style.Green, true, each("user:anne", style.TupleUser)},
		{"userset user", dispUser, "team:core#member", false, style.Subtle, false, each("team:core#member", style.TupleUser)},
		{"relation", dispRelation, "repo:x#admin", true, style.Subtle, false,
			append(each("repo:x", style.TupleObject), each("#admin", style.TupleRelation)...)},
		{"relation without #", dispRelation, "reader, writer from owner", false, style.Subtle, false,
			each("reader, writer from owner", style.TupleRelation)},
		{"group", dispGroup, "admin: direct users", true, style.Subtle, false, each("admin: direct users", style.Muted)},
	} {
		b, c := drawn(&dispNode{label: tc.label, kind: tc.kind, granted: tc.granted})
		if got := c.cells[b.y][b.x].fg; got != tc.edge {
			t.Errorf("%s: border = %v, want %v", tc.name, got, tc.edge)
		}
		cells := labelCells(c, b)
		if len(cells) != len(tc.parts) {
			t.Fatalf("%s: %d label cells, want %d", tc.name, len(cells), len(tc.parts))
		}
		for i, s := range cells {
			if s.fg != tc.parts[i] || s.bold != tc.bold {
				t.Errorf("%s: %q at %d = fg %v bold %v, want %v %v", tc.name, s.r, i, s.fg, s.bold, tc.parts[i], tc.bold)
			}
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
		t.Fatalf("%q: no box at %d..%d", b.node.label, l, r)
	}
	if (l+r)%2 != 0 {
		t.Errorf("%q: borders %d and %d have no middle column", b.node.label, l, r)
	}
	return (l + r) / 2
}

// A chain of odd and even labels is one straight column through the middle of
// every box.
func TestResolutionArrowsAreCentred(t *testing.T) {
	root := &dispNode{label: "ab"}
	n := root
	for _, label := range []string{"abc", "a much longer relation", "d", "efgh"} {
		kid := &dispNode{label: label}
		n.kids = []*dispNode{kid}
		n = kid
	}
	root.kids[0].edge = "owner from"
	b, c := drawn(root)
	col := middle(t, c, b)
	for ; len(b.kids) > 0; b = b.kids[0] {
		kid := b.kids[0]
		if got := middle(t, c, kid); got != col {
			t.Errorf("%q: middle column %d, the chain runs down %d", kid.node.label, got, col)
		}
		for y := b.y + dbBoxH; y < kid.y; y++ {
			if r := c.cells[y][col].r; kid.node.edge == "" && r != '↑' && r != '│' {
				t.Errorf("row %d under %q: %q in column %d, want the line", y, b.node.label, r, col)
			}
		}
		if r := c.cells[b.y+dbBoxH][col].r; r != '↑' {
			t.Errorf("under %q: %q in column %d, want the arrow", b.node.label, r, col)
		}
	}
}

// The bus meets the middle column of the parent and of every child.
func TestResolutionBusMeetsBoxMiddles(t *testing.T) {
	for _, labels := range [][]string{{"ab", "abc"}, {"abcd", "ab", "a longer one"}, {"a", "bb"}} {
		root := &dispNode{label: "a parent wider than its two children together"}
		for _, l := range labels {
			root.kids = append(root.kids, &dispNode{label: l})
		}
		for _, parent := range []*dispNode{root, {label: "ab", kids: root.kids}} {
			b, c := drawn(parent)
			if got := c.cells[b.y+2][middle(t, c, b)].r; got != '┬' {
				t.Errorf("%v under %q: parent's middle = %q", labels, parent.label, got)
			}
			for _, k := range b.kids {
				if got := c.cells[k.y][middle(t, c, k)].r; got != '┴' {
					t.Errorf("%v under %q: middle of %q = %q", labels, parent.label, k.node.label, got)
				}
			}
		}
	}
}

// A tuple-to-userset label names several "type:id#relation" references: each
// is coloured on its own and the words joining them are muted.
func TestResolutionColoursEveryReference(t *testing.T) {
	obj := func(s string) []color.Color { return each(s, style.TupleObject) }
	rel := func(s string) []color.Color { return each(s, style.TupleRelation) }
	say := func(s string) []color.Color { return each(s, style.Muted) }
	for _, tc := range []struct {
		name  string
		node  ResNode
		label string
		parts [][]color.Color
	}{
		{
			"one target",
			ResNode{TTUTo: []string{"organization:openfga#repo_admin"}, TTUFrom: "repo:openfga/openfga#owner"},
			"organization:openfga#repo_admin from repo:openfga/openfga#owner",
			[][]color.Color{
				obj("organization:openfga"), rel("#repo_admin"), say(" from "),
				obj("repo:openfga/openfga"), rel("#owner"),
			},
		},
		{
			// An id may hold a comma, a second colon or a "#"; non-ASCII runes
			// pin the colours to runes rather than bytes.
			"two targets",
			ResNode{TTUTo: []string{"org:zoë,a:b#admin", "org:ü#x#member"}, TTUFrom: "repo:né#owner"},
			"org:zoë,a:b#admin, org:ü#x#member from repo:né#owner",
			[][]color.Color{
				obj("org:zoë,a:b"), rel("#admin"), say(", "), obj("org:ü#x"), rel("#member"),
				say(" from "), obj("repo:né"), rel("#owner"),
			},
		},
		{
			"no targets",
			ResNode{TTUFrom: "document:1#parent"},
			"from document:1#parent",
			[][]color.Color{say("from "), obj("document:1"), rel("#parent")},
		},
	} {
		label := ttuLabel(&tc.node)
		if label != tc.label {
			t.Fatalf("%s: label = %q, want %q", tc.name, label, tc.label)
		}
		b, c := drawn(&dispNode{label: label, kind: dispRelation})
		cells, want := labelCells(c, b), slices.Concat(tc.parts...)
		if len(cells) != len(want) {
			t.Fatalf("%s: %d label cells, want %d", tc.name, len(cells), len(want))
		}
		for i, s := range cells {
			if s.fg != want[i] {
				t.Errorf("%s: %q at %d = %v, want %v", tc.name, s.r, i, s.fg, want[i])
			}
		}
	}
}
