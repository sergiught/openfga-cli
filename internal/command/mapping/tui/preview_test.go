package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/mapping/auth0"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// heading is what the last View asks the host to draw over the section: its
// name, then the switch under it.
func heading(p *Preview) string {
	head, sw := p.Heading()
	return head + " " + plain(hit.Strip(sw))
}

func previewOn(doc *mapping.Document, at Focus) *Preview {
	c := NewPreview(NewSession(context.Background(), doc, nil), "mapping.yaml")
	c.Refresh(at)
	return c
}

// A7: mapper stops before appending the overrunning rule's tuples, so the
// count read 0 and the line stayed faint exactly when the budget was blown.
func TestAnOverBudgetSampleReadsRed(t *testing.T) {
	ids := make([]any, mapping.MaxTuples+1)
	for i := range ids {
		ids[i] = map[string]any{"id": fmt.Sprintf("u%d", i)}
	}
	doc := &mapping.Document{Rules: []mapping.Rule{{
		Name: "b", When: "true",
		Sample: &mapping.Sample{Label: "b", Event: map[string]any{"type": "b", "ids": ids}},
		Iterator: &mapping.Iterator{Source: "input.ids", As: "it", Tuples: []mapping.Tuple{
			{User: "user:{{ it.id }}", Relation: "member", Object: "organization:1"},
		}},
	}}}
	view := previewOn(doc, Focus{}).View(80, 40)
	if strings.Contains(plain(view), "0 of 40") {
		t.Fatalf("the budget line reads 0 of 40 when it is blown:\n%s", plain(view))
	}
	red := lipgloss.NewStyle().Foreground(style.Red).Render("More than 40 tuples. The whole event fails.")
	if !strings.Contains(view, red) {
		t.Fatalf("no red over-budget line:\n%s", plain(view))
	}
}

// A4: a tuple whose object has no type evaluated cleanly and was shown with a
// tick, so nothing on screen said FGA would refuse it.
func TestAMalformedTupleIsShownAsAFault(t *testing.T) {
	doc := &mapping.Document{Rules: []mapping.Rule{{
		Name: "a", When: "true",
		Sample: &mapping.Sample{Label: "a", Event: map[string]any{"type": "a"}},
		Tuples: []mapping.Tuple{{User: "user:1", Relation: "member", Object: "acme"}},
	}}}
	view := plain(previewOn(doc, Focus{}).View(80, 40))
	if !strings.Contains(view, `object "acme" is not type:id`) {
		t.Fatalf("the malformed tuple is not flagged:\n%s", view)
	}
}

// A13: the payload inside an iterator is the item mapper's own evaluation of
// the source yields, so a json_path source shows its item.
func TestAJSONPathIteratorShowsItsItem(t *testing.T) {
	doc := &mapping.Document{Rules: []mapping.Rule{{
		Name: "u", When: "true",
		Sample:   &mapping.Sample{Label: "user.created", Event: userCreatedEvent()},
		Iterator: &mapping.Iterator{Source: `json_path(input, "data.object.identities")`, As: "identity"},
	}}}
	c := previewOn(doc, Focus{Rule: 0, InIter: true})
	label, ok := c.Switch()
	if !ok || label != "identity payload" {
		t.Fatalf("switch = %q, %v; want the item's payload on offer", label, ok)
	}
	c.Update(key("ctrl+t"))
	view := plain(c.View(80, 40))
	if !strings.Contains(view, `"connection"`) || strings.Contains(view, "auth0|507f") {
		t.Fatalf("the payload is not the iterator's item:\n%s", view)
	}
}

// Review focus: a sample value is the user's own payload. Control bytes in it
// never reach the terminal, and a unicode key shows as itself. encoding/json
// escapes the C0 controls on its own, so the needles that matter are the ones
// it lets through: C1 controls (8-bit CSI, an OSC that sets the window title),
// DEL and a bidi override. The iterator item is a second way onto the pane.
func TestThePayloadCannotDriveTheTerminal(t *testing.T) {
	const hostile = "\x1b[2J\x1b]0;pwned\a \u009b2J \u009d0;pwned\u009c a\x7fb \u202eevil"
	doc := &mapping.Document{Rules: []mapping.Rule{{
		Name: "a", When: "true",
		Sample: &mapping.Sample{Label: "a", Event: map[string]any{
			"日本語":   hostile,
			"items": []any{map[string]any{"v": hostile}},
		}},
		Iterator: &mapping.Iterator{Source: "input.items", As: "it", Tuples: []mapping.Tuple{
			{User: "user:1", Relation: "member", Object: "organization:1"},
		}},
	}}}
	for at, title := range map[Focus]string{{}: "input payload", {InIter: true}: "it payload"} {
		c := previewOn(doc, at)
		c.Update(key("ctrl+t"))
		view := c.View(80, 40)
		if head, _ := c.Heading(); head != title || !strings.Contains(plain(view), "pwned") {
			t.Fatalf("the %s is not on the pane:\n%s", title, plain(view))
		}
		if hasTerminalControls(view) {
			t.Fatalf("the %s carries a terminal control to the pane: %q", title, view)
		}
	}
	c := previewOn(doc, Focus{})
	c.Update(key("ctrl+t"))
	if view := c.View(80, 40); !strings.Contains(view, "日本語") {
		t.Fatalf("the unicode key is missing:\n%s", plain(view))
	}
}

// Review focus: a rule with no sample has nothing to evaluate and says so.
func TestARuleWithNoSampleSaysSo(t *testing.T) {
	doc := &mapping.Document{Rules: []mapping.Rule{{
		Name: "a", When: "true",
		Tuples: []mapping.Tuple{{User: "user:1", Relation: "member", Object: "organization:1"}},
	}}}
	c := previewOn(doc, Focus{})
	if _, ok := c.Switch(); ok {
		t.Fatal("ctrl+t is offered with no payload to switch to")
	}
	if view := plain(c.View(80, 40)); !strings.Contains(view, "no sample event yet") {
		t.Fatalf("the pane does not say there is no sample:\n%s", view)
	}
}

func TestInsideAnIteratorThePayloadIsTheItem(t *testing.T) {
	c := previewOn(recipeDoc(t, "user.updated"), Focus{Rule: 0, InIter: true})
	label, payload := c.label, c.payload
	if label != "identity payload" {
		t.Fatalf("the payload is headed %q, want the iterator's alias", label)
	}
	if !strings.Contains(payload, `"connection"`) {
		t.Fatalf("the item's own fields are missing:\n%s", payload)
	}
	if strings.Contains(payload, "a0tenant") {
		t.Fatalf("the whole event is shown, and its paths do not resolve here:\n%s", payload)
	}
}

// paneFor is a Preview over typ's recipe rule and its catalog sample.
func paneFor(t *testing.T, typ string, at Focus) *Preview {
	t.Helper()
	p := NewPreview(NewSession(t.Context(), recipeDoc(t, typ), nil), "mapping.yaml")
	p.Refresh(at)
	return p
}

// Scrolling is the whole answer to a payload that does not fit, so the claim
// to check is that moving the section reaches every row.
func TestPagingReachesEveryRowOfThePayload(t *testing.T) {
	const w, rows = 60, 50
	p := paneFor(t, "user.updated", Focus{})
	p.Update(key("ctrl+t"))
	all := jsonRows(p.payload, w-2) // beside its scrollbar

	first := plain(p.View(w, rows))
	if p.maxOff == 0 {
		t.Fatalf("this payload fits in %d rows, so paging it proves nothing", len(all))
	}
	if !strings.Contains(first, "┃") {
		t.Fatalf("no scrollbar says there is more to page to:\n%s", first)
	}
	// A page overlaps the one before it by a row, so nothing can fall between
	// two jumps.
	seen := map[string]bool{}
	for {
		for _, row := range strings.Split(plain(hit.Strip(p.View(w, rows))), "\n") {
			seen[strings.TrimRight(row, " ▐│┃")] = true
		}
		if p.payloadOff >= p.maxOff {
			break
		}
		before, tail := p.payloadOff, p.payloadOff+p.page-1
		p.Update(key("pgdown"))
		if p.payloadOff == before {
			t.Fatalf("pgdn stopped moving at %d of %d", before, p.maxOff)
		}
		if p.payloadOff > tail {
			t.Fatalf("paging jumped from row %d to row %d, past the %d on screen", before+1, p.payloadOff+1, p.page)
		}
	}
	for i, row := range all {
		if want := strings.TrimRight(plain(row), " "); !seen[want] {
			t.Fatalf("row %d of %d is unreachable at every scroll position: %q", i+1, len(all), want)
		}
	}
	for range len(all) + 10 {
		p.Update(key("pgup"))
	}
	if p.payloadOff != 0 {
		t.Fatalf("paging back left the offset at %d", p.payloadOff)
	}
}

// The offset belongs to the payload it was taken on: carried across, it would
// open the next one somewhere in its middle.
func TestPagingOnePayloadDoesNotMoveTheNext(t *testing.T) {
	const w, rows = 60, 17
	p := paneFor(t, "user.updated", Focus{})
	p.Update(key("ctrl+t"))
	p.View(w, rows)
	for range 4 {
		p.Update(key("pgdown"))
	}
	if p.payloadOff < 20 {
		t.Fatalf("the event only scrolled to %d, too little to carry", p.payloadOff)
	}

	// The iterator's item is a different payload on the same rule.
	p.Refresh(Focus{InIter: true})
	pane := plain(p.View(w, rows))
	if p.maxOff == 0 {
		t.Fatal("the item fits, so clamping would hide a carried offset")
	}
	if p.payloadOff != 0 {
		t.Fatalf("the item opened at row %d, where the event had been left", p.payloadOff)
	}
	if first := jsonRows(p.payload, w)[0]; !strings.Contains(pane, plain(first)) {
		t.Fatalf("the item does not start at its first row %q:\n%s", plain(first), pane)
	}
}

// The two sections keep their places separately: a look at the payload and
// back does not cost the user their place in the file.
func TestSwitchingKeepsEachSectionsPlace(t *testing.T) {
	const w, rows = 60, 15
	p := paneFor(t, "user.updated", Focus{})
	p.View(w, rows)
	p.Update(key("pgdown"))
	doc := p.docOff
	if doc == 0 {
		t.Fatal("the file fits, so there is no place to keep")
	}
	p.Update(key("ctrl+t"))
	p.View(w, rows)
	p.Update(key("pgdown"))
	if p.docOff != doc {
		t.Fatalf("paging the payload moved the file from %d to %d", doc, p.docOff)
	}
	p.Update(key("ctrl+t"))
	p.View(w, rows)
	if p.docOff != doc {
		t.Fatalf("the file came back at row %d, not the %d it left at", p.docOff, doc)
	}
}

// A rule with no sample offers no switch, and pressing ctrl+t anyway leaves
// the file where it is rather than heading an empty section.
func TestSwitchingDoesNothingWithNoPayload(t *testing.T) {
	d := recipeDoc(t, "user.updated")
	d.Rules[0].Sample = nil
	p := NewPreview(NewSession(t.Context(), d, nil), "mapping.yaml")
	p.Refresh(Focus{})
	p.View(60, 33)
	if h := heading(p); strings.Contains(h, "ctrl+t") {
		t.Fatalf("the heading offers a switch to nothing: %q", h)
	}
	p.Update(key("ctrl+t"))
	if p.mode != previewDoc {
		t.Fatal("ctrl+t switched the pane to a payload that does not exist")
	}
	p.View(60, 33)
	if head, _ := p.Heading(); head != "mapping.yaml" {
		t.Fatalf("the file left the pane: %q", head)
	}
}

// hasTerminalControls reports whether s carries anything that drives a
// terminal rather than printing: an escape other than the SGR colouring the
// pane does itself, any other C0 control but a newline, DEL, a C1 control or a
// bidi override.
func hasTerminalControls(s string) bool {
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			if i+1 < len(s) && s[i+1] == '[' {
				j := i + 2
				for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == ';' || s[j] == ':') {
					j++
				}
				if j < len(s) && s[j] == 'm' {
					i = j + 1
					continue
				}
			}
			return true
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r == '\n':
		case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
			return true
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f:
			return true
		}
	}
	return false
}

// TestSanitizingADiagnosticKeepsItsLayout guards the seam between stripping
// escapes and preserving shape: mapper points a caret at the offending column
// on its own line, and style.SanitizeTerminal deletes newlines along with the
// escapes, so sanitizing a diagnostic whole collapses the caret into nonsense.
func TestSanitizingADiagnosticKeepsItsLayout(t *testing.T) {
	const msg = "unexpected token EOF (1:13)\n | input.type ==\x1b[31m\n | ............^"

	got := sanitizeKeepingLines(msg)
	if hasTerminalControls(got) {
		t.Fatalf("escapes survived: %q", got)
	}
	if lines := strings.Count(got, "\n"); lines != 2 {
		t.Fatalf("the caret art lost its lines: %q", got)
	}
	if !strings.HasSuffix(got, "| ............^") {
		t.Fatalf("the caret should still end the message: %q", got)
	}
}

// A sample mapper fails for any reason other than the budget produces no tuples
// at all, so a count beside the error would read as a measurement of tuples
// that never reach the store: mapper hands back what the earlier rules
// produced before the failure.
func TestAFailedSampleShowsNoTupleCount(t *testing.T) {
	tup := func(obj string) mapping.Tuple { return mapping.Tuple{User: "user:1", Relation: "member", Object: obj} }
	sample := &mapping.Sample{Label: "x", Event: map[string]any{"type": "x"}}
	doc := &mapping.Document{Rules: []mapping.Rule{
		{Name: "a", Sample: sample, Tuples: []mapping.Tuple{tup("group:1"), tup("group:2")}},
		{Name: "b", Tuples: []mapping.Tuple{tup("group:{{ input.missing.x }}")}},
	}}
	if view := plain(previewOn(doc, Focus{}).View(80, 40)); strings.Contains(view, "of at most 40") {
		t.Fatalf("a failed sample shows a tuple count:\n%s", view)
	}
}

// The heading offers the payload while the file shows and the file while the
// payload shows, and the pane holds one of the two at a time.
func TestTheHeaderOffersTheSwitchBothWays(t *testing.T) {
	p := paneFor(t, "organization.member.added", Focus{})
	file := plain(p.View(80, 60))
	both := plain(widget.Tab("file", true)+widget.Tab("event", false)) + "  ctrl+t"
	if !strings.Contains(heading(p), both) || !strings.Contains(file, `version: "1"`) {
		t.Fatalf("the file's heading %q does not offer the payload:\n%s", heading(p), file)
	}
	p.Update(key("ctrl+t"))
	payload := plain(p.View(80, 60))
	if h := heading(p); !strings.HasPrefix(h, "input payload") || !strings.Contains(h, both) {
		t.Fatalf("the payload's heading does not offer the way back: %q", h)
	}
	if strings.Contains(payload, `version: "1"`) || !strings.Contains(payload, "Preview") {
		t.Fatalf("the pane shows the file and the payload at once, or lost the evaluation:\n%s", payload)
	}
}

// The workspace knows the file by its absolute path, which the heading has no
// room for: what names it is the file's name.
func TestALongPathKeepsTheFileName(t *testing.T) {
	p := NewPreview(NewSession(t.Context(), recipeDoc(t, "organization.member.added"), nil),
		"/home/someone/work/projects/identity/sync/configuration/auth0/mapping.yaml")
	p.Refresh(Focus{})
	p.View(80, 60)
	if head, _ := p.Heading(); head != "mapping.yaml" {
		t.Fatalf("the heading names %q", head)
	}
}

// No row of the pane is wider than the pane, whichever section shows, for
// every event in the catalog.
func TestNoPreviewRowOverflowsThePane(t *testing.T) {
	for _, e := range auth0.Catalog() {
		for _, w := range []int{30, 44, 60} {
			for _, payload := range []bool{false, true} {
				p := paneFor(t, e.Type, Focus{})
				if payload {
					p.Update(key("ctrl+t"))
				}
				for i, row := range strings.Split(p.View(w, 30), "\n") {
					if got := lipgloss.Width(row); got > w {
						t.Errorf("%s at %d columns, payload %v: row %d is %d cells: %q", e.Type, w, payload, i, got, plain(row))
					}
				}
			}
		}
	}
}

// An evaluated tuple too long for the pane wraps onto more rows rather than
// losing its end.
func TestTheEvaluatedTupleIsWrappedNotCut(t *testing.T) {
	p := paneFor(t, "organization.member.added", Focus{})
	tuples := p.Result().Tuples
	if len(tuples) == 0 {
		t.Fatal("the sample produced no tuple, so there is nothing to wrap")
	}
	pane := plain(p.View(44, 60))
	for _, want := range []string{tuples[0].User, tuples[0].Object} {
		if !strings.Contains(pane, want) {
			t.Fatalf("the pane lost %q:\n%s", want, pane)
		}
	}
}

// A document with no rules yet is not a fault beside the list inviting the
// first one: the pane says what will appear, not what mapper says is missing.
func TestTheEmptyDocumentsPreviewIsNoFault(t *testing.T) {
	view := plain(previewOn(&mapping.Document{}, Focus{}).View(80, 30))
	if strings.Contains(view, "at least one rule") || !strings.Contains(view, "tuples appear here as you add rules") {
		t.Fatalf("the empty document's preview reads as a fault:\n%s", view)
	}
}

// The budget line counts tuples only when the sample ran: a document that does
// not compile has no count to report, and one that does reports its own.
func TestTheTupleBudgetCountsOnlyWhatActuallyRan(t *testing.T) {
	doc := tuplesDoc(mapping.Tuple{User: "user:alice", Relation: "member", Object: "organization:acme"})
	doc.Rules[0].Name = "" // a nameless rule does not compile
	if view := plain(previewOn(doc, Focus{}).View(80, 40)); strings.Contains(view, "of at most 40") {
		t.Fatalf("a document that never compiled reports a budget:\n%s", view)
	}
	doc.Rules[0].Name = "member_added"
	if view := plain(previewOn(doc, Focus{}).View(80, 40)); !strings.Contains(view, "1 tuple, of at most 40 per event") {
		t.Fatalf("the sample's count against the cap is missing:\n%s", view)
	}
}

func TestPreviewPrintsUserRelationObject(t *testing.T) {
	doc := &mapping.Document{Rules: []mapping.Rule{{
		Name: "a", When: "true",
		Sample: &mapping.Sample{Label: "a", Event: map[string]any{"type": "a"}},
		Tuples: []mapping.Tuple{{User: "user:1", Relation: "member", Object: "organization:1"}},
	}}}
	// A pane too short for cards says the tuple on one line.
	view := plain(previewOn(doc, Focus{}).View(80, 12))
	if !strings.Contains(view, "user:1 ─ member ─▶ organization:1") {
		t.Fatalf("the preview does not read user, relation, object:\n%s", view)
	}
}

// Moving to another rule scrolls the file to it, wrapped rows counted, and the
// user can page away from there.
func TestTheFileFollowsTheRule(t *testing.T) {
	doc := &mapping.Document{}
	for i := range 12 {
		doc.Rules = append(doc.Rules, mapping.Rule{
			Name: fmt.Sprintf("rule-%d", i),
			When: "input.type == '" + strings.Repeat("long ", 20) + "'",
			Tuples: []mapping.Tuple{
				{User: "user:1", Relation: "member", Object: "organization:1"},
			},
		})
	}
	const w, rows = 40, 24
	p := previewOn(doc, Focus{})
	if view := plain(p.View(w, rows)); !strings.Contains(strings.Split(view, "\n")[0], "version:") {
		t.Fatalf("the first rule should open the file at its top:\n%s", view)
	}
	for _, rule := range []int{5, 2, 11} {
		p.Refresh(Focus{Rule: rule})
		if view := plain(p.View(w, rows)); !strings.Contains(view, fmt.Sprintf("- name: rule-%d\n", rule)) &&
			!strings.Contains(view, fmt.Sprintf("- name: rule-%d ", rule)) {
			t.Errorf("rule %d is not in the file view:\n%s", rule, view)
		}
	}
	p.Update(key("pgup"))
	paged := p.docOff
	p.Refresh(Focus{Rule: 11, InIter: true})
	p.View(w, rows)
	if p.docOff != paged {
		t.Errorf("the same rule moved the file from %d to %d", paged, p.docOff)
	}
}

func TestTheRulesThatDidNotMatchAreOneLine(t *testing.T) {
	doc := func(names ...string) *mapping.Document {
		d := &mapping.Document{}
		for _, n := range names {
			d.Rules = append(d.Rules, mapping.Rule{Name: n, When: "false",
				Tuples: []mapping.Tuple{{User: "user:a", Relation: "r", Object: "o:1"}}})
		}
		d.Rules[0].Sample = &mapping.Sample{Event: map[string]any{"type": "x"}}
		return d
	}
	five := doc("assign-member", "owner", "viewer", "editor", "billing")
	for _, tc := range []struct {
		doc  *mapping.Document
		w    int
		want string
	}{
		{doc("owner"), 80, "– 1 rule did not match: owner"},
		{five, 80, "– 5 rules did not match: assign-member, owner, viewer, editor, billing"},
		{five, 50, "– 5 rules did not match: assign-member, owner, …"},
		{five, 30, "– 5 rules did not match"},
	} {
		view := plain(previewOn(tc.doc, Focus{}).evaluationLines(tc.w, 40))
		if !slices.Contains(strings.Split(view, "\n"), tc.want) || strings.Contains(view, "skipped") {
			t.Errorf("at %d columns want the row %q:\n%s", tc.w, tc.want, view)
		}
	}
}

func TestAPreviewTupleHasItsPartColours(t *testing.T) {
	tup := language.Tuple{User: "user:anne", Relation: "viewer", Object: "document:roadmap", Action: language.ActionDelete}
	parts := []string{
		viz.Fg(style.TupleUser, tup.User), viz.Fg(style.TupleRelation, tup.Relation), viz.Fg(style.TupleObject, tup.Object),
	}
	for name, got := range map[string]struct {
		form goodForm
		w    int
		want string
	}{
		"listed": {listedTuple, 80, "✓ delete user:anne ─ viewer ─▶ document:roadmap"},
		"text":   {textTuple, 80, "✓ delete user:anne  viewer  document:roadmap"},
	} {
		s, _ := got.form(tup, got.w)
		if plain(s) != got.want {
			t.Errorf("%s reads %q, want %q", name, plain(s), got.want)
		}
		for _, p := range parts {
			if !strings.Contains(s, p) {
				t.Errorf("%s: no %q in %q", name, p, s)
			}
		}
	}
	// A part that goes onto a second row keeps its colour there.
	s, _ := textTuple(tup, 24)
	rows := strings.Split(s, "\n")
	for _, r := range rows {
		if strings.Contains(plain(r), "roadmap") && !strings.Contains(r, viz.Fg(style.TupleObject, strings.TrimSpace(plain(r)))) {
			t.Errorf("the wrapped object lost its colour: %q", s)
		}
	}
	if len(rows) < 2 {
		t.Fatalf("nothing wrapped: %q", s)
	}
}

// Every other place a tuple is listed draws its parts in the same colours, and
// reads as it did without them.
func TestListedTuplesHaveTheirPartColours(t *testing.T) {
	tup := language.Tuple{User: "user:zed", Relation: "viewer", Object: "doc:1", Action: language.ActionDelete}
	d := &mapping.Document{
		Rules: []mapping.Rule{{Name: "r", When: "true", Tuples: []mapping.Tuple{
			{User: "user:{{ input.id }}", Relation: "owner", Object: "doc:0"},
			{User: "user:{{ input.id }}", Relation: "member", Object: "team:{{ input.id }}"},
		}}},
		Tests: []mapping.TestCase{{Name: "t", Input: map[string]any{"id": "1"}, ExpectTuples: []language.Tuple{tup}}},
	}
	want := []string{viz.Fg(style.TupleUser, tup.User), viz.Fg(style.TupleRelation, tup.Relation), viz.Fg(style.TupleObject, tup.Object)}
	has := func(where, view, text string, parts []string) {
		t.Helper()
		if !strings.Contains(plain(view), text) {
			t.Errorf("%s: no %q in\n%s", where, text, plain(view))
		}
		for _, p := range parts {
			if !strings.Contains(view, p) {
				t.Errorf("%s: no %q in\n%q", where, p, view)
			}
		}
	}
	s := NewSession(t.Context(), d, nil)

	// The second row, since the first is selected. Narrow, the parts are two
	// lines; wide, a table that keeps the relation quiet and the object coloured.
	row := []string{
		viz.Fg(style.TupleUser, "user:{{ input.id }}"),
		viz.Fg(style.TupleRelation, "member"), viz.Fg(style.TupleObject, "team:{{ input.id }}"),
	}
	has("narrow tuple list", newTupleList(s, Focus{}).View(50, 20), "member → team:{{ input.id }}", row)
	has("tuple table", newTupleList(s, Focus{}).View(80, 20), "Relation", []string{
		viz.Fg(style.Fg, "user:{{ input.id }}"),
		viz.Fg(style.Muted, "member"), viz.Fg(style.TupleObject, "team:{{ input.id }}"),
	})
	has("test list", newTestList(s, Focus{}).View(120, 20), "missing: user:zed viewer doc:1 (delete)", want)
	has("test editor", newTestEditor(s, Focus{}, 0).View(80, 30), "user:zed viewer doc:1 (delete)", want)
	has("verdict", runTests(t.Context(), d, d.Tests).verdict("t"), "missing: user:zed viewer doc:1 (delete)", want)

	apply := newApplyView(s, t.TempDir())
	apply.setPlan(&applyPlan{plan: &mapping.Plan{Events: []mapping.EventPlan{{Index: 1, Changes: []language.Tuple{tup}}}, Deletes: 1}})
	has("plan", strings.Join(apply.below(80), "\n"), "  - user:zed viewer doc:1", want)

	del := newTupleList(s, Focus{})
	del.key(key("d"))
	msgs := s.posted
	dialog := msgs[len(msgs)-1].(openMsg).c.View(60, 20)
	has("delete question", dialog, "user:{{ input.id }}  owner  doc:0", []string{
		viz.Bold(style.TupleUser, "user:{{ input.id }}"),
		viz.Bold(style.TupleRelation, "owner"), viz.Bold(style.TupleObject, "doc:0"),
	})
}

// With no row left for the file, its name would head the evaluation.
func TestAPreviewWithNoRoomForTheFileNamesNoFile(t *testing.T) {
	p := previewOn(testsDoc(), Focus{})
	p.View(60, 30)
	if head, _ := p.Heading(); head != "mapping.yaml" {
		t.Fatalf("heading = %q", head)
	}
	p.View(60, 2)
	if head, sw := p.Heading(); head != "" || sw != "" {
		t.Fatalf("heading = %q %q, want none", head, sw)
	}
}
