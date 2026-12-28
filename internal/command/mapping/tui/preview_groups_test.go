package tui

import (
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

// groupDoc has four rules: two that write, one of them what the other does
// too, and two the sample does not match.
func groupDoc() *mapping.Document {
	sample := &mapping.Sample{Label: "s", Event: map[string]any{"type": "add", "id": "anne"}}
	member := mapping.Tuple{User: "user:{{ input.id }}", Relation: "member", Object: "organization:acme"}
	return &mapping.Document{Rules: []mapping.Rule{
		{Name: "members", When: `input.type == "add"`, Sample: sample, Tuples: []mapping.Tuple{member}},
		{Name: "gone", When: `input.type == "remove"`, Tuples: []mapping.Tuple{member}},
		{Name: "viewers", When: `input.type == "add"`, Tuples: []mapping.Tuple{
			member, {User: "user:{{ input.id }}", Relation: "viewer", Object: "document:plan"},
		}},
		{Name: "other", When: `input.type == "other"`, Tuples: []mapping.Tuple{member}},
	}}
}

func TestThePreviewGroupsTuplesByRule(t *testing.T) {
	view := plain(previewOn(groupDoc(), Focus{}).View(80, 40))
	_, view, _ = strings.Cut(view, "Preview")
	// Each heading stands over its own tuples, and a tuple two rules write is
	// drawn once, under the first, which says who else writes it.
	at := 0
	for _, want := range []string{"members", "member", "also from viewers", "viewers", "viewer", "2 rules did not match", "2 tuples,"} {
		i := strings.Index(view[at:], want)
		if i < 0 {
			t.Fatalf("no %q after byte %d:\n%s", want, at, view)
		}
		at += i + len(want)
	}
	if n := strings.Count(view, "organization:acme") + strings.Count(view, "acme"); n > 2 {
		t.Errorf("the shared tuple is drawn twice:\n%s", view)
	}
}

func TestARuleThatWroteNothingNewHasNoHeading(t *testing.T) {
	d := groupDoc()
	d.Rules[2].Tuples = d.Rules[2].Tuples[:1]
	view := plain(previewOn(d, Focus{}).View(80, 40))
	_, view, _ = strings.Cut(view, "Preview")
	if strings.Count(view, "viewers") != 1 || !strings.Contains(view, "also from viewers") {
		t.Errorf("viewers is named other than beside the tuple:\n%s", view)
	}
}
