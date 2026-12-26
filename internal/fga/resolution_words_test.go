package fga

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

const doc = "document:1"

func direct(rel string, users ...string) *ResNode {
	return &ResNode{Name: doc + "#" + rel, Users: users}
}

func combine(rel string, op ResOp, kids ...*ResNode) *ResNode {
	return &ResNode{Name: doc + "#" + rel, Op: op, Children: kids}
}

// shown marks root for user:anne and draws it.
func shown(root *ResNode) string {
	MarkGranted(root, "user:anne", GrantResolver{})
	return ansi.Strip(RenderResolution(root, "user:anne", doc, "viewer"))
}

func wantAll(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q\n%s", w, out)
		}
	}
}

func TestTreeNamesHowItsPartsCombine(t *testing.T) {
	for op, word := range map[ResOp]string{ResUnion: "any of", ResIntersection: "all of", ResExclusion: "but not"} {
		out := shown(combine("viewer", op, direct("viewer", "user:anne"), direct("viewer", "user:bob")))
		wantAll(t, out, "viewer of "+doc, word, "direct")
		if strings.Contains(out, "#") {
			t.Errorf("%s: names a relation with #\n%s", word, out)
		}
	}
}

func TestTreeSpellsOutWhereAGrantComesFrom(t *testing.T) {
	ttu := &ResNode{Name: doc + "#viewer", TTUFrom: doc + "#parent", TTUTo: []string{"folder:x#viewer"},
		Children: []*ResNode{{Name: "folder:x#viewer", Users: []string{"group:eng#member"}}}}
	wantAll(t, shown(ttu), "viewer from parent folder:x", "through group:eng#member")

	two := &ResNode{Name: doc + "#viewer", TTUFrom: doc + "#parent", TTUTo: []string{"folder:x#viewer", "folder:y#viewer"},
		Children: []*ResNode{{Name: "folder:x#viewer"}, {Name: "folder:y#viewer"}}}
	wantAll(t, shown(two), "viewer from parent", "any of", "from parent folder:x", "from parent folder:y")

	wantAll(t, shown(&ResNode{Name: doc + "#viewer", TTUFrom: doc + "#parent"}), "from parent", "no tuple")
}

func TestTreeSaysWhatALeafDidNotFind(t *testing.T) {
	wantAll(t, shown(direct("viewer")), "no tuple")
	wantAll(t, shown(direct("viewer", "user:bob")), "no tuple for user:anne")
	// A group beside the user may hold it, so nothing is claimed.
	if out := shown(direct("viewer", "team:a#member")); strings.Contains(out, "no tuple") {
		t.Errorf("claims no tuple:\n%s", out)
	}
}

// drawnCells lays root out as RenderResolution does.
func drawnCells(root *ResNode) *canvas {
	d := buildDisplay(root, "user:anne", doc, "viewer")
	sanitizeDisplay(d)
	_, c := drawn(d)
	return c
}

// find returns the first cell of text in the drawing.
func find(t *testing.T, c *canvas, text string) (x, y int) {
	t.Helper()
	for y, row := range c.cells {
		var s []rune
		for _, cell := range row {
			s = append(s, cell.r)
		}
		if at := strings.Index(string(s), text); at >= 0 {
			return len([]rune(string(s)[:at])), y
		}
	}
	t.Fatalf("%q not drawn:\n%s", text, ansi.Strip(c.String()))
	return 0, 0
}

func TestTreeMarksWhatBlocksADeniedExclusion(t *testing.T) {
	root := combine("viewer", ResExclusion, direct("viewer", "user:anne"), direct("banned", "user:anne"))
	if MarkGranted(root, "user:anne", GrantResolver{}) {
		t.Fatal("setup: want a denied tree")
	}
	c := drawnCells(root)
	out := ansi.Strip(c.String())
	wantAll(t, out, "but not", "blocks")
	x, y := find(t, c, "banned of")
	left := x
	for left >= 0 && c.cells[y][left].r != '│' {
		left--
	}
	if got := c.cells[y][left].fg; got != style.Red {
		t.Errorf("blocker's border = %v, want red\n%s", got, out)
	}
	x, y = find(t, c, "blocks")
	if got := c.cells[y][x].fg; got != style.Red {
		t.Errorf("the word is %v, want red", got)
	}
	for _, row := range c.cells {
		for i := left; i < len(row); i++ {
			if row[i].fg == style.Green {
				t.Fatalf("something is green under the blocker:\n%s", out)
			}
		}
	}

	// A subtracted branch that did not match blocks nothing.
	root = combine("viewer", ResExclusion, direct("viewer", "user:anne"), direct("banned", "user:bob"))
	if out := shown(root); strings.Contains(out, "blocks") || !strings.Contains(out, "subtracted") {
		t.Errorf("want the branch named subtracted, not blocking:\n%s", out)
	}
}

func TestAGrantedRowIsMarkedWithoutColour(t *testing.T) {
	wantAll(t, shown(direct("viewer", "user:bob", "user:anne")), "✓ user:anne")
	prev := icons.Current()
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(prev) })
	wantAll(t, shown(direct("viewer", "user:bob", "user:anne")), "* user:anne")
}

func TestBigGroupDrawsItsFirstMembersAndCountsTheRest(t *testing.T) {
	users := make([]string, 5000)
	for i := range users {
		users[i] = fmt.Sprintf("user:m%04d", i)
	}
	for _, tc := range []struct {
		user string
		last string
	}{{"user:m4321", "user:m4321"}, {"user:nobody", "user:m0007"}} {
		root := direct("viewer", users...)
		MarkGranted(root, tc.user, GrantResolver{})
		start := time.Now()
		out := ansi.Strip(RenderResolution(root, tc.user, doc, "viewer"))
		if d := time.Since(start); d > 100*time.Millisecond {
			t.Errorf("drawing took %v", d)
		}
		wantAll(t, out, "user:m0000", tc.last, "and 4,992 more")
		if n := strings.Count(out, "user:m"); n != 8 {
			t.Errorf("%s: %d members drawn, want 8", tc.user, n)
		}
	}
}

func TestParentAndChildAreOneRowApart(t *testing.T) {
	root := &ResNode{Name: doc + "#viewer", Computed: doc + "#owner", Children: []*ResNode{direct("owner", "user:anne")}}
	rows := strings.Split(shown(root), "\n")
	for i, r := range rows {
		if strings.Contains(r, "╰") && i+1 < len(rows) {
			if !strings.Contains(rows[i+2], "╭") {
				t.Errorf("row %d: more than one line to the child\n%s", i, strings.Join(rows, "\n"))
			}
		}
	}
}
