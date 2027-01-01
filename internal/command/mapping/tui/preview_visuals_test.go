package tui

import (
	"fmt"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/racetest"
	"github.com/sergiught/openfga-cli/internal/style"
)

// evalOf is the evaluation section of a pane whose sample yields tuples.
func evalOf(w, rows int, tuples ...mapping.Tuple) string {
	doc := sampleDoc(map[string]any{"type": "a"})
	doc.Rules[0].Tuples = tuples
	return plain(previewOn(doc, Focus{}).evaluationLines(w, rows))
}

func memberOf(user, object string) mapping.Tuple {
	return mapping.Tuple{User: user, Relation: "member", Object: object}
}

// drawn and listed tell the three forms apart: only a card has a corner, and
// only a card or a one-line tuple has an arrow.
func drawn(s string) bool  { return strings.Contains(s, "╭") }
func listed(s string) bool { return !drawn(s) && strings.Contains(s, "─▶") }

func TestPreviewDrawsTuplesThatFit(t *testing.T) {
	got := evalOf(80, 40, memberOf("user:anne", "organization:acme"))
	for _, want := range []string{"write", "╭", "anne", "member", "acme", "1 tuple,"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %q in the drawn tuple:\n%s", want, got)
		}
	}
	// An id that carries the cut mark itself is not a cut one.
	if got := evalOf(80, 40, memberOf("user:an…ne", "organization:acme")); !drawn(got) {
		t.Fatalf("an id with its own … is not drawn:\n%s", got)
	}
}

func TestPreviewListsTuplesThatDoNot(t *testing.T) {
	var many []mapping.Tuple
	for i := range 6 {
		many = append(many, memberOf(fmt.Sprintf("user:u%d", i), "organization:acme"))
	}
	got := evalOf(80, 30, many...)
	if !listed(got) {
		t.Fatalf("six tuples in 30 rows are not one line each:\n%s", got)
	}
	for i := range 5 {
		if strings.Index(got, fmt.Sprintf("user:u%d ", i)) > strings.Index(got, fmt.Sprintf("user:u%d ", i+1)) {
			t.Fatalf("the tuples changed order:\n%s", got)
		}
	}

	id := "user:" + strings.Repeat("abcdefghij", 5)
	got = evalOf(40, 40, memberOf("user:anne", "organization:acme"), memberOf(id, "organization:acme"))
	if drawn(got) || listed(got) {
		t.Fatalf("a tuple that does not fit is not in today's text, or the forms are mixed:\n%s", got)
	}
	if !strings.Contains(strings.Join(strings.Fields(got), ""), id) {
		t.Fatalf("the long id is not whole:\n%s", got)
	}
}

func TestPreviewShowsDeletesAndConditions(t *testing.T) {
	tup, gone := memberOf("user:anne", "organization:acme"), memberOf("user:bob", "organization:acme")
	// mapper takes no condition on a delete.
	tup.Condition, gone.Action = "in_region", "delete"
	// Wide enough for cards, then for one line only, then for neither.
	for _, size := range [][2]int{{90, 40}, {90, 12}, {30, 8}} {
		got := evalOf(size[0], size[1], tup, gone)
		for _, want := range []string{"write", "delete", "(in_region)", "bob"} {
			if !strings.Contains(got, want) {
				t.Fatalf("%v: no %q:\n%s", size, want, got)
			}
		}
	}
	if got := evalOf(90, 40, tup); !drawn(got) {
		t.Fatalf("not drawn:\n%s", got)
	}
	if got := evalOf(90, 12, tup, gone); !listed(got) {
		t.Fatalf("not one line:\n%s", got)
	}
}

// The tuple's parts keep their colours, so the line with the action tells a
// delete from a write, in each of the three forms.
func TestPreviewColoursTheAction(t *testing.T) {
	doc := sampleDoc(map[string]any{"type": "a"})
	gone := memberOf("user:anne", "organization:acme")
	gone.Action = "delete"
	doc.Rules[0].Tuples = []mapping.Tuple{gone}
	red, _, _ := strings.Cut(style.Failure.Render("x"), "x")
	for _, size := range [][2]int{{90, 40}, {90, 8}, {30, 8}} {
		got := previewOn(doc, Focus{}).evaluationLines(size[0], size[1])
		if !strings.Contains(got, red+"✓ delete") {
			t.Errorf("%v: the delete is not red:\n%q", size, got)
		}
	}
	doc.Rules[0].Tuples[0].Action = ""
	if got := previewOn(doc, Focus{}).evaluationLines(90, 40); strings.Contains(got, red) {
		t.Errorf("a write is red:\n%q", got)
	}
}

func TestPreviewKeepsRefusedTuples(t *testing.T) {
	good, bad := memberOf("user:anne", "organization:acme"), memberOf("user:bob", "acme")
	for _, rows := range []int{40, 8} {
		got := evalOf(90, rows, bad, good)
		at := strings.Index(got, `object "acme" is not type:id`)
		if at < 0 || !strings.Contains(got, "write  user:bob  member  acme") {
			t.Fatalf("the refused tuple lost its text or reason:\n%s", got)
		}
		if at > strings.Index(got, "anne") {
			t.Fatalf("the tuples changed order:\n%s", got)
		}
	}
}

func TestPreviewTuplesNeverOverflow(t *testing.T) {
	racetest.SkipSweep(t)
	t.Parallel()
	doc := sampleDoc(map[string]any{"type": "a"})
	doc.Rules[0].Tuples = []mapping.Tuple{
		{User: "user:anne", Relation: "member", Object: "organization:acme", Condition: "in_region"},
		{Action: "delete", User: "group:eng#member", Relation: "viewer", Object: "document:roadmap"},
	}
	p := previewOn(doc, Focus{})
	forms := map[bool]int{}
	for w := 20; w <= 120; w++ {
		for rows := 6; rows <= 50; rows++ {
			view := p.View(w, rows)
			if got := lipgloss.Width(view); got > w {
				t.Fatalf("%dx%d: %d cells wide:\n%s", w, rows, got, plain(view))
			}
			eval := p.evaluationLines(w, rows)
			forms[drawn(plain(eval))]++
			if !drawn(plain(eval)) {
				continue
			}
			// The section is the evaluation under its "preview" header.
			if n := lipgloss.Height(eval) + 1; n > rows/2 {
				t.Fatalf("%dx%d: the drawings take %d rows:\n%s", w, rows, n, plain(view))
			}
			if got := lipgloss.Height(view); got > rows {
				t.Fatalf("%dx%d: %d rows tall:\n%s", w, rows, got, plain(view))
			}
		}
	}
	if forms[true] == 0 || forms[false] == 0 {
		t.Fatalf("the sweep did not reach both forms: %v", forms)
	}
}

func TestShortPath(t *testing.T) {
	long := "/w/" + strings.Repeat("deeply/", 8) + "mapping.yaml"
	for _, c := range []struct {
		name, p, wd, home string
		width             int
		want              string
	}{
		{"inside wd", "/home/sam/p/maps/a.yaml", "/home/sam/p", "/home/sam", 80, "maps/a.yaml"},
		{"inside home", "/home/sam/maps/a.yaml", "/srv", "/home/sam", 80, "~/maps/a.yaml"},
		{"outside both", "/etc/x.yaml", "/srv", "/home/sam", 80, "/etc/x.yaml"},
		{"wd is the root", "/etc/x.yaml", "/", "/home/sam", 80, "/etc/x.yaml"},
		{"root wd, inside home", "/home/sam/a.yaml", "/", "/home/sam", 80, "~/a.yaml"},
		{"wd is home", "/home/sam/a.yaml", "/home/sam", "/home/sam", 80, "a.yaml"},
		{"a sibling of home", "/home/samuel/x", "/srv", "/home/sam", 80, "/home/samuel/x"},
		{"no wd or home", "/home/sam/a.yaml", "", "", 80, "/home/sam/a.yaml"},
		{"already relative", "maps/a.yaml", "/home/sam", "/home/sam", 80, "maps/a.yaml"},
		{"longer than 40", long, "/srv", "", 80, "…/deeply/deeply/deeply/mapping.yaml"},
		{"width 8", "/etc/long/x.yaml", "", "", 8, "…/x.yaml"},
	} {
		if got := shortPath(c.p, c.wd, c.home, c.width); got != c.want {
			t.Errorf("%s: shortPath(%q) = %q, want %q", c.name, c.p, got, c.want)
		}
	}
}
