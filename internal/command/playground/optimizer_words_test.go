package playground

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/openfga-cli/internal/optimize/bench"
	"github.com/sergiught/openfga-cli/internal/style"
)

// The review says what was found in words that name the relations, each once
// per row, without rule codes or backticks.
func TestOptimizer_FindingsAreSentences(t *testing.T) {
	t.Parallel()
	const dsl = "model\n  schema 1.1\n\ntype user\n\ntype doc\n  relations\n" +
		"    define editor: [user]\n    define viewer: editor or editor\n" +
		"    define parent: [doc]\n    define nested: [user] or nested from parent\n"
	m := review(t, dsl)
	flat := func() string { return strings.Join(strings.Fields(view(m)), " ") }
	out := flat()
	for _, want := range []string{"[ ] doc#viewer lists editor twice.", "doc#nested is nested:"} {
		if !strings.Contains(out, want) {
			t.Errorf("review missing %q:\n%s", want, view(m))
		}
	}
	for _, not := range []string{"duplicate union operand", "recursive relation", "`", " S3", " T1"} {
		if strings.Contains(out, not) {
			t.Errorf("review still says %q:\n%s", not, view(m))
		}
	}
	if strings.Contains(out, "·  S") || strings.Contains(out, "· S3") {
		t.Errorf("card shows the rule's code:\n%s", view(m))
	}
	// The relation names in a sentence are set off by colour instead.
	if raw := m.(Model).viewString(); !strings.Contains(raw, style.Key.Render("editor")) {
		t.Errorf("code word has no colour:\n%q", raw)
	}
}

// Advice about a nested rule names the operator the rule has, and only that one.
func TestOptimizer_AdviceNamesTheOperatorTheRuleHas(t *testing.T) {
	t.Parallel()
	const head = "model\n  schema 1.1\n\ntype user\n\ntype doc\n  relations\n" +
		"    define other: [user]\n    define open: [user, doc#open] "
	for op, not := range map[string]string{"and": "but not", "but not": "and"} {
		m := review(t, head+op+" other\n")
		out := strings.Join(strings.Fields(view(m)), " ")
		if !strings.Contains(out, "doc#open uses "+op+" on nested data.") {
			t.Errorf("%s: advice does not name it:\n%s", op, view(m))
		}
		if strings.Contains(out, "'and' or a 'but not'") || strings.Contains(out, "uses "+not+" on") {
			t.Errorf("%s: advice names the other operator:\n%s", op, view(m))
		}
	}
}

// Every row's explanation can be read to its end beside the list.
func TestOptimizer_ExplanationsAreNotCut(t *testing.T) {
	t.Parallel()
	m := review(t, referenceDSL(t)).(Model)
	for i := range len(m.opt.rows) + len(m.opt.gated) + len(m.opt.advice) {
		m.opt.cursor = i
		// A line wider than the panel is cut off by it.
		for w := 24; w <= 60; w++ {
			for _, l := range strings.Split(reviewPanel(m, w, 30).Body, "\n") {
				if ansi.StringWidth(l) > w {
					t.Errorf("row %d at %d: %q", i, w, ansi.Strip(l))
				}
			}
		}
	}
}

// With nothing to do, the side panel says so instead of standing empty.
func TestOptimizer_NothingToOptimizeFillsThePanel(t *testing.T) {
	t.Parallel()
	m := sized(t, review(t, "model\n  schema 1.1\n\ntype user\n").(Model), 141, 38)
	if !strings.Contains(seen(m), "Nothing to optimize") {
		t.Errorf("missing the heading:\n%s", seen(m))
	}
	panel := strings.Join(strings.Fields(panelText(m)), " ")
	if want := "Optimize The rules found nothing to change in this model."; !strings.Contains(panel, want) {
		t.Errorf("panel lacks %q: %q", want, panel)
	}
}

// The review and the benchmark offer one way back, and do not offer to switch
// the view hidden under them.
func TestOptimizer_OneWayBack(t *testing.T) {
	t.Parallel()
	for name, m := range map[string]Model{
		"review":    review(t, referenceDSL(t)).(Model),
		"benchmark": benched(t, 141, 38, 2),
	} {
		m = sized(t, m, 141, 38)
		out := seen(m)
		if !strings.Contains(out, "esc back to the model") {
			t.Errorf("%s: no way back:\n%s", name, out)
		}
		if strings.Contains(out, "graph view") || strings.Contains(out, "back to graph") {
			t.Errorf("%s: a second way out:\n%s", name, out)
		}
	}
}

// The benchmark uses plain words and counts the checks that read nothing in one
// line instead of listing them.
func TestOptimizer_BenchmarkInPlainWords(t *testing.T) {
	t.Parallel()
	m := benched(t, 141, 38, 1)
	r := benchChecks(2)
	r.Source = "synthesis"
	r.Checks = append(r.Checks, make([]bench.CheckResult, 3)...)
	for i := 2; i < 5; i++ {
		r.Checks[i].Name = "deny document#idle"
	}
	r.Totals.DenyReadsBefore, r.Totals.DenyDispatchesBefore = 1999, 6
	m.handleOptBench(optBenchMsg{origin: m.mutationOrigin(m.storeID, m.modelID, m.opt.gen), kind: optKindProfile, result: r})
	out := strings.Join(strings.Fields(seen(m)), " ")
	for _, want := range []string{"made-up data ·", "Denied checks 1999 reads · 6 sub-checks", "SUB-CHECKS", "3 more checks read nothing"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, seen(m))
		}
	}
	for _, not := range []string{"synthesis", "synthesized", "ispatch", "Deny ", "document#idle"} {
		if strings.Contains(out, not) {
			t.Errorf("still says %q:\n%s", not, seen(m))
		}
	}
	// Without a row that needs explaining, no blank line stands in its place.
	lines := strings.Split(seen(m), "\n")
	i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "Most expensive") })
	if i < 2 || !strings.Contains(lines[i-2], "sub-checks") {
		t.Errorf("a stray blank line:\n%s", seen(m))
	}
	// The selection cannot land on a row that is not listed.
	m = press(t, press(t, press(t, m, "down"), "down"), "down")
	if m.opt.cursor != 1 {
		t.Errorf("cursor = %d", m.opt.cursor)
	}
}

// A comparison folds the figures that are zero before and after into one line.
func TestOptimizer_ComparisonFoldsZeroFigures(t *testing.T) {
	t.Parallel()
	m := review(t, referenceDSL(t)).(Model)
	var c bench.CheckResult
	c.After = &bench.Metrics{}
	m.opt.selBench = &bench.Result{Source: "synthesis", Checks: []bench.CheckResult{c}, Probes: 2}
	m.opt.selBench.Unstable = []bench.Mismatch{{}}
	_, card := m.reviewCard(0, 40)
	out := strings.Join(strings.Fields(ansi.Strip(card)), " ")
	for _, want := range []string{"made-up data", "2 figures without a change", "Answers 2 unchanged", "Some answers differ from run to run."} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"synthesis", "unstable", "probe", "0 →"} {
		if strings.Contains(out, not) {
			t.Errorf("still says %q:\n%s", not, out)
		}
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
		c.Before.Reads = 1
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
		for _, want := range []string{"document#can_view for everyone with", "all holders of one relation"} {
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
