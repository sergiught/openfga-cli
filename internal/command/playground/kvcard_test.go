package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

// Long values wrap inside the value column: the label never sits alone with
// its value on the next line, and continuation lines are indented under the
// value, not the label.
func TestKeyValueCardWrapsToTheValueColumn(t *testing.T) {
	rows := [][2]string{
		{"User", "organization:openfga-organization-name"},
		{"Relation", "owner"},
		{"Object", "repo:openfga/openfga-with-a-long-name"},
	}
	const width = 30
	lines := strings.Split(ansi.Strip(keyValueCard(rows, width)), "\n")
	const valueCol = len("Relation") + 2
	for _, l := range lines {
		if ansi.StringWidth(l) > width {
			t.Errorf("line %q is wider than %d", l, width)
		}
	}
	if !strings.HasPrefix(lines[0], "User      organization") {
		t.Errorf("the first value must start beside its label, got %q", lines[0])
	}
	for _, l := range lines {
		for _, label := range []string{"User", "Relation", "Object"} {
			if strings.HasPrefix(l, label) {
				if len(strings.TrimSpace(l[len(label):])) == 0 {
					t.Errorf("label %q is alone on its line", label)
				}
				if !strings.HasPrefix(l[len(label):], strings.Repeat(" ", valueCol-len(label))) {
					t.Errorf("label %q does not share the value column: %q", label, l)
				}
			}
		}
		if !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "User") && !strings.HasPrefix(l, "Relation") && !strings.HasPrefix(l, "Object") {
			t.Errorf("continuation %q is not indented to the value column", l)
		}
	}
	// Unwrapped when no width is known.
	if got := strings.Count(keyValueCard(rows, 0), "\n"); got != 2 {
		t.Errorf("width 0 must not wrap, got %d breaks", got)
	}
}

func TestTupleDetailCardWrapsAtNarrowWidths(t *testing.T) {
	configtest.Isolate(t)
	for _, w := range []int{70, 80, 100} {
		m := newTestModel()
		m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		mm := m.(Model)
		mm.tuples = []openfga.Tuple{{Key: openfga.TupleKey{User: "organization:openfga", Relation: "owner", Object: "repo:openfga/openfga"}}}
		mm.populateTuples()
		_, card := mm.tuplePreview()
		card = ansi.Strip(card)
		for _, want := range []string{"organization", "openfga", "owner", "repo", "openfga/openfga"} {
			if !strings.Contains(card, want) {
				t.Errorf("width %d: %q is not whole:\n%s", w, want, card)
			}
		}
		for _, l := range strings.Split(card, "\n") {
			if got := ansi.StringWidth(l); got > mm.kvWidth() {
				t.Errorf("width %d: line %d wide in %d: %q", w, got, mm.kvWidth(), l)
			}
		}
	}
}
