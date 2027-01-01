package tui

import (
	"strings"
	"testing"

	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
	"github.com/sergiught/openfga-cli/internal/ui/widget"
)

// The playground colours a JSON name one way and its text another; so do the
// preview's event and the open test's.
func TestAnEventIsColouredAsThePlaygroundColoursJSON(t *testing.T) {
	name := viz.Fg(style.Keyword, `"type"`)
	text := viz.Fg(style.Secondary, `"user.created"`)
	preview := strings.Join(jsonRows("{\n  \"type\": \"user.created\"\n}", 60), "\n")
	d := testsDoc()
	d.Tests = []mapping.TestCase{{Name: "a", Input: map[string]any{"type": "user.created"}}}
	test := newHarness(t, d, nil, openTestEditor)
	for where, got := range map[string]string{"the preview": preview, "an open test": test.view(100, 40)} {
		if !strings.Contains(got, name) || !strings.Contains(got, text) {
			t.Errorf("%s does not colour the event:\n%q", where, got)
		}
	}
}

// The budget is one short line.
func TestTheBudgetReadsInOneBreath(t *testing.T) {
	p := previewOn(sampleDoc(map[string]any{"type": "a"}), Focus{}).Result()
	p.Tuples = []language.Tuple{{User: "user:a", Relation: "member", Object: "org:a"}, {User: "user:b", Relation: "member", Object: "org:a"}}
	if got := plain(budgetLine(p, 80)); got != "2 tuples, of at most 40 per event" {
		t.Errorf("budget line = %q", got)
	}
}

// The preview switches between the file and the event with the filled two-part
// switch the playground has, and pressing the other half goes there.
func TestThePreviewSwitchesFileAndEvent(t *testing.T) {
	h := freshWs(t, recipeDoc(t, "organization.member.added"))
	h.resize(160, 40)
	for _, onEvent := range []bool{false, true} {
		view := h.w.View()
		for _, half := range []string{widget.Tab("file", !onEvent), widget.Tab("event", onEvent)} {
			if !strings.Contains(plain(view), plain(half)) {
				t.Fatalf("no %q in the switch:\n%s", plain(half), plain(view))
			}
		}
		// The half not on show is the one that can be pressed.
		other := hit.Mark("key:ctrl+t", widget.Tab("event", false))
		if onEvent {
			other = hit.Mark("key:ctrl+t", widget.Tab("file", false))
		}
		if _, sw := h.w.preview.Heading(); !strings.Contains(sw, widget.Tab("event", onEvent)) || !strings.Contains(sw, other) {
			t.Errorf("on the event %v: the filled half or the pressable one is wrong: %q", onEvent, sw)
		}
		h.press("ctrl+t")
	}
}

// Beside the preview the list's heading has less room, and Rules still says
// what it lists, as the other sections do.
func TestRulesKeepsASubtitleBesideThePreview(t *testing.T) {
	h := freshWs(t, recipeDoc(t, "organization.member.added"))
	h.resize(141, 38)
	if !h.w.previewShown() {
		t.Fatal("no preview, so nothing is tested")
	}
	if view := plain(h.w.View()); !strings.Contains(view, "Rules  1  events into tuples") {
		t.Errorf("no subtitle beside Rules:\n%s", view)
	}
}

// The path to a finding is written with the mark the breadcrumbs use.
func TestAFindingIsPlacedWithTheBreadcrumbsMark(t *testing.T) {
	if got := fitRow("rule", "when", "is required", 0); got != "rule ▸ when — is required" {
		t.Errorf("row = %q", got)
	}
}

// The start screen's example is coloured, with its arrows stepped back and a
// tuple in the colours a tuple has everywhere.
func TestTheStartExampleIsColoured(t *testing.T) {
	got := startIntro(120, 20)
	for _, want := range []string{
		style.Faint.Render(" → "),
		style.Key.Render("rule"),
		viz.Fg(style.TupleUser, "user:anne"),
		viz.Fg(style.TupleRelation, "member"),
		viz.Fg(style.TupleObject, "org:acme"),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	if !strings.Contains(plain(got), "user joined org → rule → user:anne member org:acme") {
		t.Errorf("the example's words changed: %q", plain(got))
	}
}
