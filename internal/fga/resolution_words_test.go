package fga

import (
	"fmt"
	"strings"
	"testing"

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
	x, y := find(t, c, "blocks")
	left := x
	for left >= 0 && c.cells[y][left].r != '│' {
		left--
	}
	if got := c.cells[y][left].fg; got != style.Red {
		t.Errorf("blocker's border = %v, want red\n%s", got, out)
	}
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
		out := ansi.Strip(RenderResolution(root, tc.user, doc, "viewer"))
		// The work of a drawing is its cells: a box of eight rows, not 5,000.
		if n := strings.Count(out, "\n") + 1; n > 20 {
			t.Errorf("%s: %d lines drawn", tc.user, n)
		}
		if n := len(buildDisplay(root, tc.user, doc, "viewer").items); n > 9 {
			t.Errorf("%s: %d rows built for the box", tc.user, n)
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

// computed is an operand of relation rel that names another relation of the
// document, expanded to the users it holds, as Expand and ExpandTree leave it.
func computed(rel, to string, users ...string) *ResNode {
	return &ResNode{Name: doc + "#" + rel, Computed: doc + "#" + to, Children: []*ResNode{direct(to, users...)}}
}

func TestOnlyWhatDecidedADenialIsSaidToBlock(t *testing.T) {
	// The base did not match, so taking the ban away would not allow the user.
	out := shown(combine("can_read", ResExclusion, computed("can_read", "viewer"), computed("can_read", "banned", "user:anne")))
	wantAll(t, out, "missing", "subtracted")
	if strings.Contains(out, "block") {
		t.Errorf("claims the ban blocks:\n%s", out)
	}

	// Allowed: exempt takes anne out of the banned, which blocks nothing.
	inner := combine("can_read", ResExclusion, computed("can_read", "banned", "user:anne"), computed("can_read", "exempt", "user:anne"))
	out = shown(combine("can_read", ResExclusion, computed("can_read", "viewer", "user:anne"), inner))
	wantAll(t, out, "banned but not exempt")
	if strings.Contains(out, "block") || strings.Contains(out, "missing") {
		t.Errorf("an allowed answer names a blocker:\n%s", out)
	}
}

func TestTheExclusionBoxSaysWhatDecided(t *testing.T) {
	blocked := combine("can_read", ResExclusion, computed("can_read", "viewer", "user:anne"), computed("can_read", "banned", "user:anne"))
	wantAll(t, shown(blocked), "blocked by banned of "+doc)
	missing := combine("can_read", ResExclusion, computed("can_read", "viewer"), computed("can_read", "banned"))
	wantAll(t, shown(missing), "missing viewer of "+doc)

	// A long name is cut, so the row does not widen the box without end.
	long := strings.Repeat("banned_for_a_very_long_reason_", 3)
	out := shown(combine("can_read", ResExclusion, computed("can_read", "viewer", "user:anne"), computed("can_read", long, "user:anne")))
	for _, row := range strings.Split(out, "\n") {
		if strings.Contains(row, "blocked by") {
			if at := strings.Index(row, "blocked by"); !strings.Contains(row[at:], "…") || ansi.StringWidth(strings.TrimRight(row[at:], " │")) > 48 {
				t.Errorf("want the row cut: %q", row)
			}
			return
		}
	}
	t.Errorf("no blocked row:\n%s", out)
}

// threeParents is viewer from parent over folder:a, b and c.
func threeParents() *ResNode {
	return &ResNode{Name: doc + "#viewer", TTUFrom: doc + "#parent", TTUTo: []string{"folder:a#viewer", "folder:b#viewer", "folder:c#viewer"}}
}

func TestParentsNotOpenedAreListed(t *testing.T) {
	leaf := func(obj, _ string) *ResNode { return &ResNode{Name: obj + "#viewer"} }
	root := threeParents()
	if !ExpandTree(root, doc+"#viewer", leaf, nil, 8, 1) {
		t.Fatal("setup: want the cap to cut the tree")
	}
	out := shown(root)
	wantAll(t, out, "any of", "from parent folder:a", "from parent folder:b, not opened", "from parent folder:c, not opened")

	// A long list is counted.
	root = &ResNode{Name: doc + "#viewer", TTUFrom: doc + "#parent", Children: []*ResNode{{Name: "folder:0#viewer"}}}
	for i := range 21 {
		root.TTUTo = append(root.TTUTo, fmt.Sprintf("folder:%d#viewer", i))
	}
	wantAll(t, shown(root), "from parent folder:8, not opened", "and 12 more, not opened")
}

// The granting path keeps only the parent that grants, and says nothing about
// the others.
func TestTheGrantingPathNamesNoUnopenedParent(t *testing.T) {
	root := threeParents()
	root.Children = []*ResNode{{Name: "folder:a#viewer"}, {Name: "folder:b#viewer", Users: []string{"user:anne"}}, {Name: "folder:c#viewer"}}
	MarkGranted(root, "user:anne", GrantResolver{})
	out := ansi.Strip(RenderResolution(GrantedPath(root), "user:anne", doc, "viewer"))
	wantAll(t, out, "viewer from parent folder:b")
	if strings.Contains(out, "folder:a") || strings.Contains(out, "not opened") {
		t.Errorf("names another parent:\n%s", out)
	}
}

func TestAnUnopenedReferenceIsJoinedToItsBox(t *testing.T) {
	leaf := &ResNode{Name: doc + "#viewer", Computed: doc + "#owner"}
	out := shown(&ResNode{Name: doc + "#editor", Computed: doc + "#viewer", Children: []*ResNode{leaf}})
	wantAll(t, out, "viewer of "+doc, "through owner of "+doc)
}

// A wildcard entry that did not grant, its own tuple failing, may still be read
// as holding the user: nothing is claimed about it.
func TestAPublicEntryLeavesNoTupleUnsaid(t *testing.T) {
	root := direct("viewer", "user:*")
	if MarkGranted(root, "user:anne", GrantResolver{Link: func(string, string, string, bool) bool { return false }}) {
		t.Fatal("setup: want a denied tree")
	}
	if out := ansi.Strip(RenderResolution(root, "user:anne", doc, "viewer")); strings.Contains(out, "no tuple") {
		t.Errorf("claims no tuple beside user:*:\n%s", out)
	}
}

// What holds is no part of why the answer is no, whatever lies under it.
func TestABranchThatHoldsNamesNoBlocker(t *testing.T) {
	held := combine("can_read", ResUnion, computed("can_read", "owner", "user:anne"),
		combine("can_read", ResExclusion, computed("can_read", "viewer", "user:anne"), computed("can_read", "banned", "user:anne")))
	root := combine("viewer", ResIntersection, held, computed("viewer", "approved"))
	out := shown(root)
	if root.Granted {
		t.Fatal("setup: want a denied tree")
	}
	if strings.Contains(out, "block") || strings.Contains(out, "missing") {
		t.Errorf("blames a branch that holds:\n%s", out)
	}
	if _, _, to := DrawResolution(root, "user:anne", doc, "viewer"); to != 0 {
		t.Error("opens on a blocker under a branch that holds")
	}
}

// A missing base with no relation of its own is named by what it is made of.
func TestAMissingBoxOfPartsIsNamedByThem(t *testing.T) {
	banned := computed("can_read", "banned", "user:anne")
	part := func(to string) *ResNode { return computed("can_read", to) }
	but := func(base *ResNode) string { return shown(combine("can_read", ResExclusion, base, banned)) }
	for _, c := range []struct {
		base *ResNode
		want string
	}{
		{combine("can_read", ResUnion, part("owner"), part("editor")), "missing owner or editor"},
		{combine("can_read", ResIntersection, part("owner"), part("editor")), "missing owner and editor"},
		{combine("can_read", ResExclusion, part("owner"), part("editor")), "missing owner but not editor"},
		{combine("can_read", ResUnion, direct("can_read"), part("editor")), "missing its direct users or editor"},
		{combine("can_read", ResIntersection, combine("can_read", ResUnion, part("owner"), part("editor")), part("admin")), "missing (owner or editor) and admin"},
		{combine("can_read", ResUnion, &ResNode{Name: doc + "#can_read", Op: ResUnion}, part("editor")), "missing a part of this rule"},
	} {
		wantAll(t, but(c.base), c.want)
	}
}

// With nothing read below them, only so many parents are listed.
func TestALongListOfParentsIsCounted(t *testing.T) {
	leaf := &ResNode{Name: doc + "#viewer", Op: ResLeaf, TTUFrom: doc + "#parent"}
	for i := range dbMembers + 3 {
		leaf.TTUTo = append(leaf.TTUTo, fmt.Sprintf("folder:f%d#viewer", i))
	}
	out := shown(leaf)
	wantAll(t, out, "folder:f0", fmt.Sprintf("folder:f%d", dbMembers-1), "and 3 more")
	if strings.Contains(out, fmt.Sprintf("folder:f%d", dbMembers)) {
		t.Errorf("lists past the cap:\n%s", out)
	}
}

// A base that holds needs no more looking: the ban decided, whatever parent
// was left shut.
func TestABlockerIsNamedBesideAnUnopenedParent(t *testing.T) {
	base := &ResNode{
		Name: doc + "#viewer", TTUFrom: doc + "#parent",
		TTUTo:    []string{"folder:a#viewer", "folder:b#viewer"},
		Children: []*ResNode{{Name: "folder:a#viewer", Users: []string{"user:anne"}}},
	}
	root := combine("can_read", ResExclusion, base, computed("can_read", "banned", "user:anne"))
	out := shown(root)
	if root.Granted || !base.Granted || !AnyUnopened(base) {
		t.Fatalf("setup: want a denied tree over a granting, partly opened base: %v %v", root.Granted, base.Granted)
	}
	wantAll(t, out, "blocked by banned of "+doc)
}
