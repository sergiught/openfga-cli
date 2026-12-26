package playground

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/optimize/bench"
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

// A probe row asks about everyone who holds one relation, not about one user;
// the benchmark says so instead of naming it "probe".
func TestOptimizer_BenchmarkSaysWhatAProbeRowIs(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{150, 42}, {100, 32}, {60, 16}} {
		m := benched(t, size[0], size[1], 1)
		var c bench.CheckResult
		c.Name = "probe document#can_view (document#viewer)"
		r := benchChecks(1)
		r.Checks = append(r.Checks, c)
		m.handleOptBench(optBenchMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.opt.gen), kind: optKindProfile, result: r})
		var seenAll []string
		for range 4 {
			for _, l := range strings.Split(seen(m), "\n") {
				if size[0] < 80 {
					l = ansi.Cut(l, 3, size[0]) // the narrow sidebar's icons
				}
				seenAll = append(seenAll, strings.Fields(l)...)
			}
			m = feed(t, m, key("pgdown"))
		}
		// The scrollbar's cells are not words.
		out := strings.Join(strings.Fields(strings.NewReplacer("│", "", "┃", "").Replace(strings.Join(seenAll, " "))), " ")
		for _, want := range []string{"document#can_view for everyone with", "all holders of one relation", "0 reads"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v: missing %q:\n%s", size, want, seen(m))
			}
		}
		if strings.Contains(out, "probe document") {
			t.Errorf("%v: still says probe:\n%s", size, seen(m))
		}
	}
	if out := seen(benched(t, 150, 42, 2)); strings.Contains(out, "everyone with") {
		t.Errorf("legend without such a row:\n%s", out)
	}
}
