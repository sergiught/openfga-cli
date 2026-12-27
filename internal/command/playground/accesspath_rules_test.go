package playground

import (
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/fga"
)

const rulesModel = `type team
  relations
    define member: [user]
type folder
  relations
    define viewer: [user]
    define admin: [user]
    define blocked: [user]
    define banned: [user]
type document
  relations
    define parent: [folder]
    define writer: [user]
    define editor: [user]
    define approved: [user]
    define paid: [user]
    define banned: [user]
    define publish: writer and approved
    define release: publish
    define can_share: [user] and editor
    define viewer: writer but not banned
    define comment: [user] but not banned
    define reader: (writer or editor) but not banned from parent
    define view: (writer and approved) or editor
    define ship: writer and approved and paid
    define export: (editor or viewer from parent) and paid
    define shared: [user, team#member] and editor
    define seen: ([user, team#member] or editor) but not banned
    define pick: editor but not (viewer from parent or blocked from parent)
    define manage: (admin from parent or editor) but not banned from parent
    define open: ([user] and editor) or paid
    define reviewer: [user]
    define cleared: reviewer but not banned
    define launch: writer and cleared
    define checked: reviewer
    define deploy: writer and checked
`

// ruled asks for a check anne passes and returns the model showing it: trees are
// what Expand answers for "relation", held the relations she has a tuple for.
func ruled(t *testing.T, w, h int, rel string, trees map[string]*fga.ResNode, held ...string) Model {
	t.Helper()
	g := &fakeGraph{
		model:   dslGraph(t, rulesModel),
		tuples:  map[string]bool{},
		allowed: map[string]bool{},
		trees:   map[string]*fga.ResNode{},
	}
	for name, tree := range trees {
		g.trees["document:1#"+name] = tree
		g.allowed["user:anne "+name+" document:1"] = true
	}
	for _, r := range held {
		g.tuples["user:anne "+r+" document:1"] = false
		g.allowed["user:anne "+r+" document:1"] = true
		if g.trees["document:1#"+r] == nil {
			g.trees["document:1#"+r] = users("user:anne")
		}
	}
	return shownPath(t, w, h, rel, find(g, rel, "document:1"))
}

func shownPath(t *testing.T, w, h int, rel string, p accessPath) Model {
	t.Helper()
	m := pathModel(t, &pathStub{}, w, h)
	msg := checkResult(m, true)
	msg.vals = [3]string{"user:anne", rel, "document:1"}
	m, _ = send(t, m, msg)
	m, _ = send(t, m, answer(m, p))
	return m
}

// said is the card as one line, so a wrapped sentence reads whole.
func cardLine(m Model) string { return strings.Join(strings.Fields(card(m)), " ") }

func wantSaid(t *testing.T, m Model, want string, not ...string) {
	t.Helper()
	got := cardLine(m)
	if !strings.Contains(got, want) {
		t.Errorf("card misses %q:\n%s", want, card(m))
	}
	for _, n := range not {
		if strings.Contains(got, n) {
			t.Errorf("card should not say %q:\n%s", n, card(m))
		}
	}
}

func publishTrees() map[string]*fga.ResNode {
	return map[string]*fga.ResNode{"publish": both(computed("writer"), computed("approved"))}
}

func TestAnAndNamesBothSidesAndDrawsThem(t *testing.T) {
	m := ruled(t, 150, 45, "publish", publishTrees(), "writer", "approved")
	wantSaid(t, m, "publish needs both writer and approved.", "also gives the user publish")
	if got := strings.Count(card(m), "│ user:anne │"); got != 2 {
		t.Errorf("%d routes drawn, want both sides:\n%s", got, card(m))
	}
}

// Without the rows for every side the first is drawn and the sentence still
// names the rest.
func TestAnAndOnAShortPaneStillNamesEverySide(t *testing.T) {
	m := ruled(t, 80, 16, "publish", publishTrees(), "writer", "approved")
	wantSaid(t, m, "publish needs both writer and approved.")
	if got := strings.Count(card(m), "user:anne"); got != 1 {
		t.Errorf("%d routes drawn, want the first only:\n%s", got, card(m))
	}
}

func TestAnAndOnANarrowPaneDrawsEverySideDownwards(t *testing.T) {
	m := ruled(t, 40, 30, "publish", publishTrees(), "writer", "approved")
	wantSaid(t, m, "publish needs both writer and approved.")
	for _, trail := range []string{"writer → publish", "approved → publish"} {
		if !strings.Contains(card(m), trail) {
			t.Errorf("card misses the route %q:\n%s", trail, card(m))
		}
	}
}

func TestWhatFollowsFromAnAndIsStillSaid(t *testing.T) {
	trees := publishTrees()
	trees["release"] = computed("publish")
	m := ruled(t, 150, 45, "release", trees, "writer", "approved")
	wantSaid(t, m, "publish needs both writer and approved · publish of the document also gives the user release.",
		"also gives the user publish")
}

func TestATupleThatIsOneSideOfAnAndIsNotTheWholeGrant(t *testing.T) {
	m := ruled(t, 150, 45, "can_share", map[string]*fga.ResNode{
		"can_share": both(users("user:anne"), computed("editor")),
	}, "can_share", "editor")
	wantSaid(t, m, "This tuple and editor of document:1. can_share needs both.", "Granted by this exact tuple.")
	if !strings.Contains(card(m), "editor") {
		t.Errorf("the other side is not drawn:\n%s", card(m))
	}
}

func TestAButNotNamesWhatIsTakenAway(t *testing.T) {
	m := ruled(t, 150, 45, "viewer", map[string]*fga.ResNode{
		"viewer": butNot(computed("writer"), computed("banned")),
	}, "writer")
	wantSaid(t, m, "viewer needs writer and not banned.", "also gives the user viewer")

	m = ruled(t, 150, 45, "comment", map[string]*fga.ResNode{
		"comment": butNot(users("user:anne"), computed("banned")),
	}, "comment")
	wantSaid(t, m, "comment needs this tuple and not banned.", "Granted by this exact tuple.")

	// The base is named whole, and "x from y" as the model writes it, also when
	// Expand found no parent to name x with.
	m = ruled(t, 150, 45, "reader", map[string]*fga.ResNode{
		"reader": butNot(union(computed("writer"), computed("editor")), fromParent("")),
	}, "editor")
	wantSaid(t, m, "reader needs (writer or editor) and not banned from parent.")
}

func TestAnAndThatIsOneChoiceOfAnOr(t *testing.T) {
	trees := map[string]*fga.ResNode{"view": union(both(computed("writer"), computed("approved")), computed("editor"))}

	m := ruled(t, 150, 45, "view", trees, "editor")
	wantSaid(t, m, "editor of the document also gives the user view", "approved", "together", "needs")

	m = ruled(t, 150, 45, "view", trees, "writer", "approved")
	wantSaid(t, m, "writer and approved together give view.", "also gives the user view", "needs")
}

func TestAnAndOfMoreThanTwoSides(t *testing.T) {
	m := ruled(t, 150, 45, "ship", map[string]*fga.ResNode{
		"ship": both(computed("writer"), computed("approved"), computed("paid")),
	}, "writer", "approved", "paid")
	wantSaid(t, m, "ship needs all of writer, approved and paid.")
}

func TestAnAndWithASideFromAParent(t *testing.T) {
	m := ruled(t, 150, 45, "export", map[string]*fga.ResNode{
		"export": both(union(computed("editor"), fromParent("viewer", "folder:a")), computed("paid")),
	}, "editor", "paid")
	wantSaid(t, m, "export needs both (editor or viewer from parent) and paid.")
}

// The other sides cost requests of their own. Running out on them leaves the
// route already found.
func TestAnAndKeepsItsFirstRouteWhenTheOtherCostsTooMuch(t *testing.T) {
	var groups []string
	for i := range 500 {
		groups = append(groups, "team:"+itoa(i)+"#member")
	}
	g := &fakeGraph{
		tuples:  map[string]bool{"user:anne writer document:1": false},
		allowed: map[string]bool{"user:anne writer document:1": true},
		trees: map[string]*fga.ResNode{
			"document:1#publish":  both(computed("writer"), computed("approved")),
			"document:1#writer":   users("user:anne"),
			"document:1#approved": users(groups...),
		},
	}
	p := find(g, "publish", "document:1")
	wantPath(t, p, nodes(at("user:anne"), at("document:1", "writer", "publish")))
	wantSaid(t, shownPath(t, 150, 45, "publish", p), "publish needs both writer and approved.", "Not found")
}

// "this tuple" is a tuple of the asked user's that the route goes through; a
// direct side held another way has none to point at.
func TestADirectSideHeldWithoutATupleIsNotCalledThisTuple(t *testing.T) {
	m := ruled(t, 150, 45, "seen", map[string]*fga.ResNode{
		"seen": butNot(union(users("team:eng#member"), computed("editor")), computed("banned")),
	}, "editor")
	wantSaid(t, m, "seen needs (a direct grant or editor) and not banned.", "this tuple")

	g := &fakeGraph{
		model:  dslGraph(t, rulesModel),
		tuples: map[string]bool{"user:anne editor document:1": false},
		allowed: map[string]bool{
			"user:anne shared document:1": true,
			"user:anne editor document:1": true,
			"user:anne member team:eng":   true,
		},
		trees: map[string]*fga.ResNode{
			"document:1#shared": both(users("team:eng#member"), computed("editor")),
			"document:1#editor": users("user:anne"),
			"team:eng#member":   users("user:anne"),
		},
	}
	m = shownPath(t, 150, 45, "shared", find(g, "shared", "document:1"))
	wantSaid(t, m, "shared needs both a direct grant and editor.", "this tuple")

	m = ruled(t, 150, 45, "open", map[string]*fga.ResNode{
		"open": union(both(users("user:*"), computed("editor")), computed("paid")),
	}, "editor")
	wantSaid(t, m, "A direct grant and editor together give open.", "his tuple")
}

// Each "x from y" is named from its own place in the rule.
func TestEveryFromAParentIsNamedFromItsOwnPlace(t *testing.T) {
	m := ruled(t, 150, 45, "pick", map[string]*fga.ResNode{
		"pick": butNot(computed("editor"), union(fromParent(""), fromParent(""))),
	}, "editor")
	wantSaid(t, m, "pick needs editor and not (viewer from parent or blocked from parent).")

	m = ruled(t, 150, 45, "manage", map[string]*fga.ResNode{
		"manage": butNot(union(fromParent(""), computed("editor")), fromParent("")),
	}, "editor")
	wantSaid(t, m, "manage needs (admin from parent or editor) and not banned from parent.")
}

// Without the model there is no name for what a parent would give.
func TestAFromAParentWithNoModelNamesNoRelation(t *testing.T) {
	g := &fakeGraph{
		tuples:  map[string]bool{},
		allowed: map[string]bool{"user:anne manage document:1": true, "user:anne editor document:1": true},
		trees: map[string]*fga.ResNode{
			"document:1#manage": butNot(computed("editor"), fromParent("")),
			"document:1#editor": users("user:anne"),
		},
	}
	m := shownPath(t, 150, 45, "manage", find(g, "manage", "document:1"))
	wantSaid(t, m, "manage needs editor and not a grant from parent.")
}

// The route through another side of an "and" gets its words too.
func TestTheOtherSideOfAnAndIsExplained(t *testing.T) {
	m := ruled(t, 150, 45, "launch", map[string]*fga.ResNode{
		"launch":  both(computed("writer"), computed("cleared")),
		"cleared": butNot(computed("reviewer"), computed("banned")),
	}, "writer", "reviewer")
	wantSaid(t, m, "launch needs both writer and cleared · cleared needs reviewer and not banned.")

	m = ruled(t, 150, 45, "deploy", map[string]*fga.ResNode{
		"deploy":  both(computed("writer"), computed("checked")),
		"checked": computed("reviewer"),
	}, "writer", "reviewer")
	wantSaid(t, m, "deploy needs both writer and checked · reviewer of the document also gives the user checked.")
}
