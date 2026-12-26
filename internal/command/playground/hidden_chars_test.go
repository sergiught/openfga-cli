package playground

import (
	"strings"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"

	"github.com/charmbracelet/x/ansi"
)

// Two users that differ only by a hidden character must not look the same, and
// what is copied stays the true text.
func TestHiddenCharactersAreShownAndCopiedAsTheyAre(t *testing.T) {
	const zoe = "user:zoe\u200b"
	m := sizedModel(t, 150, 42)
	tm, _ := m.Update(tuplesLoadedMsg{gen: m.tuplesGen, tuples: []openfga.Tuple{
		{Key: openfga.TupleKey{User: zoe, Relation: "owner", Object: "document:a\u202eb"}},
	}})
	m = tm.(Model)
	m.section, m.focus = secTuples, shell.FocusPanel

	view := ansi.Strip(m.View().Content)
	if n := strings.Count(view, "user:zoe<U+200B>"); n < 2 {
		t.Errorf("the mark is drawn %d times, want it in the row and the panel:\n%s", n, view)
	}
	if strings.ContainsAny(view, "\u200b\u202e") {
		t.Errorf("a hidden character reached the screen:\n%s", view)
	}
	for _, ln := range strings.Split(m.View().Content, "\n") {
		if w := ansi.StringWidth(ln); w > 150 {
			t.Errorf("line is %d cells wide", w)
		}
	}
	wantCopied(t, m, zoe+" owner document:a\u202eb", "Copied the tuple")

	m = press(t, m, "d")
	if view := ansi.Strip(m.View().Content); m.confirm == nil || !strings.Contains(view, "user:zoe<U+200B>") {
		t.Errorf("delete dialog does not show the mark:\n%s", view)
	}
}
