package playground

import (
	"strings"
	"testing"
)

// The review says what was found in words that name the relations; the rule's
// code stays behind them.
func TestOptimizer_FindingsAreSentences(t *testing.T) {
	t.Parallel()
	const dsl = "model\n  schema 1.1\n\ntype user\n\ntype doc\n  relations\n" +
		"    define editor: [user]\n    define viewer: editor or editor\n" +
		"    define parent: [doc]\n    define nested: [user] or nested from parent\n"
	m := review(t, dsl)
	flat := func() string { return strings.Join(strings.Fields(view(m)), " ") }
	out := flat()
	for _, want := range []string{"[ ] doc#viewer: `viewer` lists", "`editor` twice. S3", "doc#nested: `nested` is"} {
		if !strings.Contains(out, want) {
			t.Errorf("review missing %q:\n%s", want, view(m))
		}
	}
	for _, not := range []string{"duplicate union operand", "recursive relation"} {
		if strings.Contains(out, not) {
			t.Errorf("review still says %q:\n%s", not, view(m))
		}
	}
	if !strings.Contains(out, "doc#viewer · S3") {
		t.Errorf("card does not name the row:\n%s", view(m))
	}
}
