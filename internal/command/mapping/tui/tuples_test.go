package tui

import (
	"image/color"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

func openTuples(s *Session) component { return newTupleList(s, Focus{}) }

func abcTuples() *mapping.Document {
	return tuplesDoc(
		mapping.Tuple{User: "user:alpha", Relation: "member", Object: "organization:a"},
		mapping.Tuple{User: "user:bravo", Relation: "member", Object: "organization:b"},
		mapping.Tuple{User: "user:charlie", Relation: "member", Object: "organization:c"},
	)
}

func users(d *mapping.Document) string {
	var out []string
	for _, t := range d.Rules[0].Tuples {
		out = append(out, t.User)
	}
	return strings.Join(out, ",")
}

func TestTuplesListEmptyStateAndAdd(t *testing.T) {
	h := newHarness(t, tuplesDoc(), nil, openTuples)
	if !strings.Contains(plain(h.view(60, 12)), "No tuples yet.") {
		t.Fatalf("the empty state is missing:\n%s", plain(h.view(60, 12)))
	}
	h.press("a")
	topAs[*tupleForm](t, h)
	if n := len(h.s.Doc.Rules[0].Tuples); n != 1 || h.changes == 0 {
		t.Fatalf("tuples = %d, changes = %d", n, h.changes)
	}
}

func TestDeleteTuple(t *testing.T) {
	h := newHarness(t, abcTuples(), nil, openTuples)
	h.press("d")
	topAs[*confirmDelete](t, h)
	if v := plain(h.view(60, 12)); !strings.Contains(v, "user:alpha") || !strings.Contains(v, "member  organization:a") {
		t.Fatalf("the question does not name the tuple:\n%s", v)
	}
	h.press("enter")
	if got := users(h.s.Doc); got != "user:alpha,user:bravo,user:charlie" {
		t.Fatalf("tuples = %s, want enter to keep them all", got)
	}
	h.press("d", "y")
	if got := users(h.s.Doc); got != "user:bravo,user:charlie" {
		t.Fatalf("tuples = %s", got)
	}
}

// A2: the filter's matches were never recomputed, so the selection stayed on
// the first row and d deleted a tuple the user could not see.
func TestAFilteredDeleteRemovesTheRowShown(t *testing.T) {
	h := newHarness(t, abcTuples(), nil, openTuples)
	h.press("/")
	h.typeText("charlie")
	h.press("enter", "d", "y")
	if got := users(h.s.Doc); got != "user:alpha,user:bravo" {
		t.Fatalf("tuples = %s, want charlie deleted", got)
	}
}

// Review focus: after an edit the list re-applies its filter to the new rows.
// The edited row no longer matches, so nothing is selected and d deletes
// nothing — not whatever row happens to be first.
func TestDeleteAfterTheFilteredRowStopsMatchingDeletesNothing(t *testing.T) {
	h := newHarness(t, abcTuples(), nil, openTuples)
	h.press("/")
	h.typeText("charlie")
	h.press("enter", "enter")
	f := topAs[*tupleForm](t, h)
	f.form.SetValues(tupleValues(map[tupleField]string{
		fieldObject: "organization:c", fieldRelation: "member", fieldUser: "user:delta",
	}))
	h.press("esc", "d")
	if got := users(h.s.Doc); got != "user:alpha,user:bravo,user:delta" {
		t.Fatalf("tuples = %s, want all three kept", got)
	}
}

// ? is a character while the filter takes input, not a request for help.
func TestQuestionMarkIsTextInTheTupleFilter(t *testing.T) {
	h := newHarness(t, abcTuples(), nil, openTuples)
	h.press("/", "?")
	c := topAs[*tupleList](t, h)
	if !c.filtering() || !strings.Contains(c.list.Model.FilterValue(), "?") {
		t.Fatalf("filtering = %v, filter = %q", c.filtering(), c.list.Model.FilterValue())
	}
}

func TestEscClosesTheList(t *testing.T) {
	h := newHarness(t, abcTuples(), nil, openTuples)
	h.press("esc")
	if !h.closed {
		t.Fatal("esc did not close the list")
	}
}

// Two different lists render here — the rule's own tuples and the iterator's —
// and the heading is all that tells them apart.
func TestTheIteratorsTupleListSaysSo(t *testing.T) {
	d := tuplesDoc()
	d.Rules[0].Iterator = &mapping.Iterator{Source: "input.data.object.identities", As: "identity"}
	c := newTupleList(NewSession(t.Context(), d, nil), Focus{InIter: true})
	title, sub := c.heading()
	if title != "Iterator tuples" || !strings.Contains(sub, "input.data.object.identities") {
		t.Fatalf("heading = %q, %q", title, sub)
	}
}

// A tuple with no action of its own takes the rule's, in the rule's list and
// the iterator's alike, as mapper applies it.
func TestATupleWithoutAnActionShowsTheRules(t *testing.T) {
	d := tuplesDoc(mapping.Tuple{User: "user:a", Relation: "member", Object: "organization:a"},
		mapping.Tuple{User: "user:b", Relation: "member", Object: "organization:b", Action: "write"})
	d.Rules[0].Action = "delete"
	d.Rules[0].Iterator = &mapping.Iterator{Source: "input.data.object.identities", As: "identity",
		Tuples: []mapping.Tuple{{User: "user:c", Relation: "member", Object: "organization:c"}}}
	s := NewSession(t.Context(), d, nil)
	for _, at := range []Focus{{}, {InIter: true}} {
		var got []string
		for _, it := range newTupleList(s, at).list.Model.Items() {
			_, action, _ := strings.Cut(it.(uilist.Item).DescText, "\n")
			got = append(got, action)
		}
		want := "delete"
		if !at.InIter {
			want = "delete,write"
		}
		if strings.Join(got, ",") != want {
			t.Fatalf("in iterator %v: actions = %v, want %s", at.InIter, got, want)
		}
	}
}

// The list re-reads the document when the form over it closes, so the row
// shows the tuple as the form left it.
func TestTheListShowsTheTupleTheFormWrote(t *testing.T) {
	h := newHarness(t, tuplesDoc(mapping.Tuple{}), nil, openTuples)
	h.press("enter")
	f := topAs[*tupleForm](t, h)
	f.form.SetValues(tupleValues(map[tupleField]string{
		fieldObject: "organization:x", fieldRelation: "member", fieldUser: "user:1",
	}))
	h.press("esc")
	topAs[*tupleList](t, h)
	if v := plain(h.view(60, 12)); !regexp.MustCompile(`user:1 +member +organization:x`).MatchString(v) {
		t.Fatalf("the list does not show the edited tuple:\n%s", v)
	}
}

// The iterator's tuple list adds to the iterator's tuples and the rule's own
// list to the rule's, whichever was open before.
func TestEachTupleListAddsToItsOwnList(t *testing.T) {
	s := NewSession(t.Context(), identitiesDoc(), nil)
	for _, at := range []Focus{{InIter: true}, {}, {InIter: true}} {
		r := s.Doc.Rules[0]
		own, iter := len(r.Tuples), len(r.Iterator.Tuples)
		h := &harness{t: t, s: s, st: newStack(s, newTupleList(s, at))}
		h.st.Init()
		h.press("a", "tab", "tab")
		h.typeText("organization:acme")
		h.press("esc")
		r = s.Doc.Rules[0]
		wantOwn, wantIter := own, iter
		if at.InIter {
			wantIter++
		} else {
			wantOwn++
		}
		if len(r.Tuples) != wantOwn || len(r.Iterator.Tuples) != wantIter {
			t.Fatalf("at %+v: the rule has %d tuples and its iterator %d, want %d and %d",
				at, len(r.Tuples), len(r.Iterator.Tuples), wantOwn, wantIter)
		}
		list := r.Tuples
		if at.InIter {
			list = r.Iterator.Tuples
		}
		if got := list[len(list)-1].Object; got != "organization:acme" {
			t.Fatalf("at %+v: the new tuple's object is %q", at, got)
		}
	}
}

// Two tuples about the same user differ in their relation and object, which a
// long user template must not push off the row.
func TestTuplesOfOneUserCanBeToldApart(t *testing.T) {
	user := "user:{{ fga_escape(input.data.object.user.user_id) }}"
	doc := &mapping.Document{Rules: []mapping.Rule{{Name: "r", Tuples: []mapping.Tuple{
		{User: user, Relation: "member", Object: "organization:{{ input.data.object.organization.id }}"},
		{User: user, Relation: "holder", Object: "membership:{{ input.data.object.organization.id }}"},
	}}}}
	view := plain(newTupleList(NewSession(t.Context(), doc, nil), Focus{}).View(50, 20))
	for _, want := range []string{"member → organization:", "holder → membership:"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q in the list:\n%s", want, view)
		}
	}
}

// A new item closed with nothing typed is not kept: the file would hold an
// empty one the user never meant to write.
func TestAnUntouchedNewItemIsNotKept(t *testing.T) {
	doc := func() *mapping.Document {
		d := tuplesDoc(mapping.Tuple{User: "user:a", Relation: "member", Object: "organization:a"})
		d.Rules[0].Variables = []mapping.Variable{{Name: "org", Expr: "input.a"}}
		d.Rules[0].Filters = []mapping.TupleFilter{{Object: "organization:a", Action: "delete"}}
		return d
	}
	for name, tc := range map[string]struct {
		open  func(*Session) component
		count func(mapping.Rule) int
	}{
		"tuple":    {openTuples, func(r mapping.Rule) int { return len(r.Tuples) }},
		"variable": {openVars, func(r mapping.Rule) int { return len(r.Variables) }},
		"filter":   {openFilters, func(r mapping.Rule) int { return len(r.Filters) }},
	} {
		h := newHarness(t, doc(), nil, tc.open)
		h.press("a", "esc")
		if n := tc.count(h.s.Doc.Rules[0]); n != 1 {
			t.Errorf("%s: %d after an untouched add, want 1", name, n)
		}
		h.press("a")
		h.typeText("x")
		h.press("esc")
		if n := tc.count(h.s.Doc.Rules[0]); n != 2 {
			t.Errorf("%s: %d after typing in a new one, want 2", name, n)
		}
	}
}

// The rows an applied filter keeps have their titles' colour, under the
// underline on the matched letters.
func TestAFilteredTupleListKeepsItsColouredTitles(t *testing.T) {
	h := newHarness(t, abcTuples(), nil, openTuples)
	h.press("/")
	h.typeText("user")
	h.press("enter")
	// Narrow rows colour the user in their title, a table the object's column.
	for _, tc := range []struct {
		width int
		part  color.Color
	}{{50, style.TupleUser}, {60, style.TupleObject}} {
		// The second row: the selected one has the accent besides.
		colour := strings.TrimSuffix(strings.TrimPrefix(viz.Fg(tc.part, "x"), "\x1b["), "mx\x1b[m")
		view := h.view(tc.width, 20)
		lines := strings.Split(view, "\n")
		i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(plain(l), "user:bravo") })
		if i < 0 {
			t.Fatalf("no whole title in the filtered rows at %d:\n%q", tc.width, view)
		}
		if !strings.Contains(lines[i], colour) {
			t.Errorf("at %d the row lost its colour: %q", tc.width, lines[i])
		}
	}
}

// A YAML block scalar ends in a newline, which must not shift the question.
func TestDeleteQuestionWithTemplatesThatHoldNewlines(t *testing.T) {
	h := newHarness(t, tuplesDoc(mapping.Tuple{User: "user:a\n", Relation: "member", Object: "doc:1\n"}), nil, openTuples)
	h.press("d")
	var got []string
	for _, l := range strings.Split(plain(topAs[*confirmDelete](t, h).View(60, 12)), "\n") {
		got = append(got, strings.TrimRight(l, " "))
	}
	want := []string{"user:a  member  doc:1", "", "The file itself changes when you save."}
	if !slices.Equal(got, want) {
		t.Fatalf("the question = %q, want %q", got, want)
	}
	if head, _ := topAs[*confirmDelete](t, h).heading(); head != "Delete this tuple?" {
		t.Fatalf("heading = %q", head)
	}
}
