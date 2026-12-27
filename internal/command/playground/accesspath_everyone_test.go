package playground

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/fga"
)

const publicModel = `type team
  relations
    define member: [user, user:*, team#member]
type folder
  relations
    define owner: [user, user:*]
    define viewer: owner
type document
  relations
    define parent: [folder]
    define editor: [user]
    define public_viewer: [user, user:*]
    define viewer: [team#member] or viewer from parent
    define can_share: [user, user:*] and editor

condition soon(x: int) {
  x < 1
}
`

// asked shows the card of an allowed check on a store holding the tuples, those
// in conditioned with a condition, and answering Expand with trees.
func asked(t *testing.T, w int, q [3]string, trees map[string]*fga.ResNode, tuples []string, conditioned ...string) Model {
	t.Helper()
	g := &fakeGraph{
		model:   dslGraph(t, publicModel),
		tuples:  map[string]bool{},
		allowed: map[string]bool{},
		trees:   trees,
	}
	for _, k := range tuples {
		g.tuples[k] = false
	}
	for _, k := range conditioned {
		g.tuples[k] = true
	}
	// What the asked user holds further down.
	for name := range trees {
		obj, rel, _ := strings.Cut(name, "#")
		g.allowed[q[0]+" "+rel+" "+obj] = true
	}
	p := findPath(g.client(), q[0], q[1], q[2], pathRequestCap)
	m := pathModel(t, &pathStub{}, w, 45)
	msg := checkResult(m, true)
	msg.vals = q
	m, _ = send(t, m, msg)
	m, _ = send(t, m, answer(m, p))
	return m
}

// wantBoxes wants the boxes in the card, left to right on one line.
func wantBoxes(t *testing.T, m Model, boxes ...string) {
	t.Helper()
	for _, line := range strings.Split(card(m), "\n") {
		at, ok := 0, true
		for _, b := range boxes {
			i := strings.Index(line[at:], "│ "+b+" │")
			if i < 0 {
				ok = false
				break
			}
			at += i
		}
		if ok {
			return
		}
	}
	t.Errorf("no drawing of %q:\n%s", boxes, card(m))
}

func TestAccessThroughAPublicTupleSaysEveryoneHasIt(t *testing.T) {
	m := asked(t, 150, [3]string{"user:anne", "public_viewer", "document:1"},
		map[string]*fga.ResNode{"document:1#public_viewer": users("user:*")},
		[]string{"user:* public_viewer document:1"})
	wantSaid(t, m, "Everyone has this: user:* public_viewer document:1.", "exact tuple")
	wantBoxes(t, m, "user:*", "document:1")
	if strings.Contains(card(m), "│ user:anne │") {
		t.Errorf("the drawing starts at the asked user:\n%s", card(m))
	}
}

func TestAPublicTupleOnAParentSaysEveryoneHasIt(t *testing.T) {
	m := asked(t, 150, [3]string{"user:anne", "viewer", "document:1"}, map[string]*fga.ResNode{
		"document:1#viewer": union(users(), fromParent("viewer", "folder:f")),
		"folder:f#viewer":   {Computed: "folder:f#owner"},
		"folder:f#owner":    users("user:*"),
	}, []string{"user:* owner folder:f", "folder:f parent document:1"})
	wantSaid(t, m, "Everyone has this: user:* owner folder:f.")
	wantSaid(t, m, "folder:f is the parent of document:1, and anne is an owner of folder:f.")
	wantBoxes(t, m, "user:*", "folder:f", "document:1")
}

func TestAPublicTupleInAGroupSaysEveryoneHasIt(t *testing.T) {
	m := asked(t, 150, [3]string{"user:anne", "viewer", "document:1"}, map[string]*fga.ResNode{
		"document:1#viewer": users("team:eng#member"),
		"team:eng#member":   users("user:*"),
	}, []string{"user:* member team:eng", "team:eng#member viewer document:1"})
	wantSaid(t, m, "Everyone has this: user:* member team:eng.")
	wantBoxes(t, m, "user:*", "team:eng", "document:1")
}

// Under an "and" the public tuple is one side only, so not everyone has it.
func TestAPublicTupleUnderAnAndDoesNotSayEveryoneHasIt(t *testing.T) {
	m := asked(t, 150, [3]string{"user:anne", "can_share", "document:1"}, map[string]*fga.ResNode{
		"document:1#can_share": both(users("user:*"), computed("editor")),
		"document:1#editor":    users("user:anne"),
	}, []string{"user:* can_share document:1", "user:anne editor document:1"})
	wantSaid(t, m, "can_share needs both a direct grant and editor.", "Everyone has this")
	wantSaid(t, m, "user:* can_share document:1 counts for every user.")
	// Each side starts where its own tuple does.
	wantBoxes(t, m, "user:*", "document:1")
	wantBoxes(t, m, "user:anne", "document:1")
}

func TestAPublicTupleWithAConditionDoesNotSayEveryoneHasIt(t *testing.T) {
	m := asked(t, 150, [3]string{"user:anne", "public_viewer", "document:1"},
		map[string]*fga.ResNode{"document:1#public_viewer": users("user:*")},
		nil, "user:* public_viewer document:1")
	wantSaid(t, m, "user:* public_viewer document:1 counts for every user, but a condition on the way has to hold.",
		"Everyone has this")
	wantBoxes(t, m, "user:*", "document:1")
}

func parentTrees() map[string]*fga.ResNode {
	return map[string]*fga.ResNode{
		"document:1#viewer": union(users(), fromParent("viewer", "folder:f")),
		"folder:f#viewer":   {Computed: "folder:f#owner"},
		"folder:f#owner":    users("user:zed"),
	}
}

var parentTuples = []string{"user:zed owner folder:f", "folder:f parent document:1"}

func TestAPathThroughAParentNamesTheLink(t *testing.T) {
	m := asked(t, 150, [3]string{"user:zed", "viewer", "document:1"}, parentTrees(), parentTuples)
	wantSaid(t, m, "folder:f is the parent of document:1, and zed is an owner of folder:f.")
	// Over the arrow into the document stands the relation that links the two.
	lines := strings.Split(card(m), "\n")
	for i, l := range lines {
		if strings.Contains(l, "│ folder:f │") {
			over := lines[i-1]
			before, after := ansi.StringWidth(l[:strings.Index(l, "folder:f")]), ansi.StringWidth(l[:strings.Index(l, "document:1")])
			if got := ansi.Cut(over, before, after); !strings.Contains(got, "parent") || strings.Contains(got, "viewer") {
				t.Errorf("the arrow to the document is not labelled parent:\n%s", card(m))
			}
			return
		}
	}
	t.Errorf("no drawing:\n%s", card(m))
}

func TestAPathDownwardsNamesTheParentLink(t *testing.T) {
	m := asked(t, 40, [3]string{"user:zed", "viewer", "document:1"}, parentTrees(), parentTuples)
	if !strings.Contains(card(m), "┃ parent\n") {
		t.Errorf("the rail to the document does not name the link:\n%s", card(m))
	}
}

// The tree under "why" takes its steps from the path, also when the path starts
// at the public tuple and not at the asked user.
func TestAPublicPathStillGivesTheTreeItsSteps(t *testing.T) {
	m := whyModel(t)
	m.result.finding = true
	tm, _ := m.Update(key("ctrl+w"))
	tm, _ = tm.Update(key("esc"))
	m = tm.(Model)
	root := &fga.ResNode{Name: "document:roadmap#viewer", Users: []string{"team:outer#member"}}
	fga.MarkGranted(root, "user:anne", fga.GrantResolver{CheckDirectLeaves: true, Check: func(_, _, _ string) bool { return true }})
	tm, _ = m.Update(resolutionMsg{storeID: m.storeID, modelID: m.modelID, gen: m.resGen, root: root})
	m = tm.(Model)
	tm, _ = m.Update(answer(m, accessPath{nodes: []pathNode{
		{ref: "user:*"},
		{ref: "team:inner", rels: []string{"member"}},
		{ref: "team:outer", rels: []string{"member"}},
		{ref: "document:roadmap", rels: []string{"viewer"}},
	}}))
	m = tm.(Model)
	if tree := ansi.Strip(m.resVP.GetContent()); !strings.Contains(tree, "team:inner") {
		t.Errorf("the tree misses the group between:\n%s", tree)
	}
}
