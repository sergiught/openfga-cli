package playground

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/optimize"
	"github.com/sergiught/openfga-cli/internal/optimize/bench"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
	"github.com/sergiught/openfga-cli/internal/ui/viz"
)

var regionMarks = regexp.MustCompile("\x1b\\[[0-9;]*z")

const noGraphDSL = "model\n  schema 1.1\n\ntype user\n\ntype kt\n  relations\n" +
	"    define parent: [kt]\n    define member: [user] or both from parent\n" +
	"    define wide: [user] or member\n    define both: member and wide\n"

// optModel is a test model on the Model tab with the given DSL loaded.
func optModel(t *testing.T, dsl string) tea.Model {
	t.Helper()
	m := newTestModel()
	mm := m.(Model)
	mm.modelDSL = dsl
	m = mm
	m, _ = m.Update(key("3"))
	m, _ = m.Update(key("enter"))
	return m
}

func referenceDSL(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../optimize/testdata/reference.fga")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// benchMsgs runs cmd (flattening batches) and returns the optBenchMsgs it
// produced, ignoring every other message (spinner ticks and the like).
func benchMsgs(cmd tea.Cmd) []optBenchMsg {
	if cmd == nil || isTimer(cmd) {
		return nil
	}
	switch msg := cmd().(type) {
	case optBenchMsg:
		return []optBenchMsg{msg}
	case tea.BatchMsg:
		var out []optBenchMsg
		for _, c := range msg {
			out = append(out, benchMsgs(c)...)
		}
		return out
	}
	return nil
}

// shiftB presses B and delivers the resulting benchmark message when deliver.
func shiftB(t *testing.T, m tea.Model, deliver bool) (tea.Model, []optBenchMsg) {
	t.Helper()
	m, cmd := m.Update(key("B"))
	// Run the batch before anything else touches the model; the bench cmd is
	// self-contained.
	msgs := benchMsgs(cmd)
	if deliver {
		for _, msg := range msgs {
			m, _ = m.Update(msg)
		}
	}
	return m, msgs
}

func view(m tea.Model) string { return ansi.Strip(m.(Model).viewString()) }

func TestOptimizer_ShiftBShowsProfile(t *testing.T) {
	m := optModel(t, referenceDSL(t))
	m, msgs := shiftB(t, m, true)
	if len(msgs) != 1 {
		t.Fatalf("want one optBenchMsg, got %d", len(msgs))
	}
	out := view(m)
	for _, want := range []string{
		"Model ▸ Benchmark", "made-up data · ", "Denied checks", "Most expensive denied checks",
		"safe rewrites available, o reviews them", "in-process, indicative only",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("view missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "document") && strings.Contains(out, "weighted graph") {
		t.Errorf("graph content still visible:\n%s", out)
	}
	if mm := m.(Model); mm.opt.running || mm.opt.profile == nil || mm.pendingLoads != 0 || mm.loading {
		t.Errorf("state after result: %+v pending=%d", mm.opt, mm.pendingLoads)
	}
}

func TestOptimizer_LowercaseBStillPagesUp(t *testing.T) {
	m := optModel(t, referenceDSL(t))
	m, cmd := m.Update(key("b"))
	if cmd != nil && len(benchMsgs(cmd)) > 0 {
		t.Fatal("b started a benchmark")
	}
	if m.(Model).opt.view != optNone {
		t.Fatal("b entered the benchmark view")
	}
}

func TestOptimizer_EscReturnsToGraph(t *testing.T) {
	m := optModel(t, referenceDSL(t))
	m, _ = m.Update(key("B")) // still running
	if !m.(Model).opt.running {
		t.Fatal("expected a running benchmark")
	}
	called := false
	mm := m.(Model)
	inner := mm.opt.cancel
	mm.opt.cancel = func() { called = true; inner() }
	m = mm
	m, _ = m.Update(key("esc"))
	o := m.(Model).opt
	if !called || o.running || o.view != optNone {
		t.Errorf("esc: cancelled=%v running=%v view=%v", called, o.running, o.view)
	}
	if strings.Contains(view(m), "Most expensive denied checks") {
		t.Error("benchmark view still showing after esc")
	}
}

func TestOptimizer_StaleBenchDropped(t *testing.T) {
	m := optModel(t, referenceDSL(t))
	m, msgs := shiftB(t, m, false)
	if len(msgs) != 1 {
		t.Fatalf("want one optBenchMsg, got %d", len(msgs))
	}
	before := m.(Model).pendingLoads
	// Model switch, as modelLoadedMsg does it.
	m, _ = m.Update(modelLoadedMsg{modelID: "model-2", graph: sampleGraph()})
	m, _ = m.Update(msgs[0])
	o := m.(Model)
	if o.opt.profile != nil || o.opt.running {
		t.Errorf("stale result landed: %+v", o.opt)
	}
	if o.pendingLoads >= before+1 || o.pendingLoads < 0 {
		t.Errorf("pending loads unbalanced: before=%d after=%d", before, o.pendingLoads)
	}
	if o.loading {
		t.Error("spinner still on")
	}
}

func TestOptimizer_NoWeightedGraphInline(t *testing.T) {
	m := optModel(t, noGraphDSL)
	m, _ = shiftB(t, m, true)
	out := view(m)
	want := "couldn't benchmark this model (tuple cycle"
	if !strings.Contains(out, want) {
		t.Errorf("missing %q:\n%s", want, out)
	}
}

func TestOptimizer_NoWeightedGraphShowsBuilderMessage(t *testing.T) {
	dsl, err := os.ReadFile("../../optimize/testdata/ttu_multi_parent_vacuous.fga")
	if err != nil {
		t.Fatal(err)
	}
	m := optModel(t, string(dsl))
	m, _ = shiftB(t, m, true)
	out := view(m)
	if !strings.Contains(out, "couldn't benchmark this model (") || strings.Contains(out, "AND or BUT NOT") {
		t.Errorf("want the builder's message, not the hard-coded cause:\n%s", out)
	}
}

func TestOptimizer_LeavingSectionCancels(t *testing.T) {
	m := optModel(t, referenceDSL(t))
	m, _ = m.Update(key("B")) // still running
	m, _ = m.Update(key("1"))
	o := m.(Model).opt
	if o.running || o.view != optNone || o.cancel != nil {
		t.Errorf("section switch left optimizer active: %+v", o)
	}
}

func TestOptimizer_HelpListsKeys(t *testing.T) {
	m := optModel(t, referenceDSL(t))
	m, _ = m.Update(key("?"))
	out := view(m)
	for _, want := range []string{"benchmark the model", "review optimizations"} {
		if !strings.Contains(out, want) {
			t.Errorf("help missing %q", want)
		}
	}
}

func TestOptimizer_ReconnectStopsBench(t *testing.T) {
	configtest.Isolate(t)
	m := optModel(t, referenceDSL(t))
	m, msgs := shiftB(t, m, false)
	if len(msgs) != 1 {
		t.Fatalf("want one optBenchMsg, got %d", len(msgs))
	}
	mm := m.(Model)
	other, _ := openfga.NewClient("http://localhost:9090")
	mm.activateResolved(config.Resolved{StoreID: "store-1", APIURL: "http://localhost:9090"}, other, "switched")
	m = mm
	// The reconnect's own reloads stay pending; only the bench slot must free.
	pending := mm.pendingLoads
	m, _ = m.Update(msgs[0])
	o := m.(Model)
	if o.opt.view != optNone || o.opt.running {
		t.Errorf("reconnect left optimizer active: %+v", o.opt)
	}
	if o.pendingLoads != pending-1 {
		t.Errorf("pending loads unbalanced: before=%d after=%d", pending, o.pendingLoads)
	}
}

const dependentDSL = "model\n  schema 1.1\n\ntype user\n\ntype t\n  relations\n" +
	"    define a: [user]\n    define b: [user] or a\n    define c: [user] or b\n    define d: a or c or b\n"

// dupDSL has two duplicates of the same operand. Their S3 keys differ only by
// ordinal (N=1 for the second), so the second can only apply after the first:
// accepting it alone is genuinely dependent on a rejected rewrite.
const dupDSL = "model\n  schema 1.1\n\ntype user\n\ntype t\n  relations\n" +
	"    define a: [user]\n    define d: a or a or a\n"

const blockedDSL = "model\n  schema 1.1\n\ntype user\n\ntype folder\n  relations\n" +
	"    define parent: [folder]\n    define owner: [user]\n" +
	"    define viewer: [user] or viewer from parent\n    define allowed: owner but not viewer\n"

// review presses o on the Model tab.
func review(t *testing.T, dsl string) tea.Model {
	t.Helper()
	m, _ := optModel(t, dsl).Update(key("o"))
	return m
}

func TestOptimizer_ReviewListsRewrites(t *testing.T) {
	m := review(t, referenceDSL(t))
	out := view(m)
	for _, want := range []string{
		"Safe rewrites · 0 of 4 accepted", "[ ] organization#can_view:",
		"Worth a look · ", "why it's safe",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("view missing %q:\n%s", want, out)
		}
	}
	o := m.(Model).opt
	f := o.rows[0]
	for _, want := range []string{"- " + f.Before, "+ " + f.After} {
		if !strings.Contains(out, want) {
			t.Errorf("card missing %q:\n%s", want, out)
		}
	}
	if o.view != optReview || len(o.accepted) != 0 {
		t.Errorf("state: %+v", o)
	}
}

func TestOptimizer_SpaceAndA(t *testing.T) {
	m := review(t, referenceDSL(t))
	m, _ = m.Update(key(" "))
	out := view(m)
	if !strings.Contains(out, "1 of 4 accepted") || !strings.Contains(out, "[✓] organization#can_view") {
		t.Errorf("space did not accept row 0:\n%s", out)
	}
	m, _ = m.Update(key("a"))
	if !strings.Contains(view(m), "4 of 4 accepted") {
		t.Error("a did not accept all")
	}
	m, _ = m.Update(key("a"))
	if !strings.Contains(view(m), "0 of 4 accepted") {
		t.Error("second a did not clear all")
	}
}

// Ticking only the later of two independent rewrites on one relation applies
// it: a rejected candidate must not hide it.
func TestOptimizer_IndependentLaterRowApplies(t *testing.T) {
	m := review(t, dependentDSL)
	if len(m.(Model).opt.rows) != 2 {
		t.Fatalf("want 2 rewrites, got %d", len(m.(Model).opt.rows))
	}
	m, _ = m.Update(key("down"))
	m, _ = m.Update(key(" ")) // accept only b ⊆ c
	out := view(m)
	if strings.Contains(out, "depends on a rejected rewrite") {
		t.Errorf("independent row flagged as dependent:\n%s", out)
	}
	if !strings.Contains(out, "1 of 2 accepted") || strings.Contains(out, "apply)") {
		t.Errorf("header should show 1 of 2 accepted with no apply mismatch:\n%s", out)
	}
	if n := len(m.(Model).opt.subset.Applied); n != 1 {
		t.Errorf("applied = %d, want 1", n)
	}
}

func TestOptimizer_DependentRowDimmed(t *testing.T) {
	m := review(t, dupDSL)
	o := m.(Model).opt
	if len(o.rows) != 2 {
		t.Fatalf("want 2 rewrites, got %d", len(o.rows))
	}
	m, _ = m.Update(key("down"))
	m, _ = m.Update(key(" ")) // accept only the dependent row
	out := view(m)
	if !strings.Contains(out, "depends on a rejected rewrite") {
		t.Errorf("dependent row not flagged:\n%s", out)
	}
	if !strings.Contains(out, "1 of 2 accepted (0 apply)") {
		t.Errorf("header missing apply count:\n%s", out)
	}
}

// Two different duplicated operands in one union are independent rewrites:
// ticking only the second must apply it without blaming a rejected rewrite.
func TestOptimizer_IndependentDuplicateRowApplies(t *testing.T) {
	m := review(t, "model\n  schema 1.1\n\ntype user\n\ntype t\n  relations\n"+
		"    define a: [user]\n    define b: [user]\n    define r: [user] or a or a or b or b\n")
	if n := len(m.(Model).opt.rows); n != 2 {
		t.Fatalf("want 2 rewrites, got %d", n)
	}
	m, _ = m.Update(key("down"))
	m, _ = m.Update(key(" ")) // accept only the b duplicate
	out := view(m)
	if strings.Contains(out, "depends on a rejected rewrite") {
		t.Errorf("independent duplicate flagged as dependent:\n%s", out)
	}
	if n := len(m.(Model).opt.subset.Applied); n != 1 {
		t.Errorf("applied = %d, want 1", n)
	}
}

func TestOptimizer_BlockedModel(t *testing.T) {
	m := review(t, blockedDSL)
	out := view(m)
	if !strings.Contains(out, "subtracts a recursive") {
		t.Errorf("blocked reason missing:\n%s", out)
	}
	if strings.Contains(out, "Safe rewrites") {
		t.Errorf("checklist shown for blocked model:\n%s", out)
	}
	m, _ = m.Update(key("w"))
	mm := m.(Model)
	if mm.opt.view != optReview || mm.opt.running {
		t.Error("w changed state on a blocked model")
	}
	if mm.status != "rewrites are blocked for this model" {
		t.Errorf("status = %q", mm.status)
	}
}

func TestOptimizer_NothingToOptimize(t *testing.T) {
	m := review(t, "model\n  schema 1.1\n\ntype user\n")
	if out := view(m); !strings.Contains(out, "Nothing to optimize") {
		t.Errorf("missing message:\n%s", out)
	}
	m, _ = m.Update(key("w"))
	if got := m.(Model).status; got != "no safe rewrites to apply" {
		t.Errorf("status = %q", got)
	}
}

func TestOptimizer_CursorMoveClearsError(t *testing.T) {
	m := review(t, referenceDSL(t))
	mm := m.(Model)
	mm.opt.err = "boom"
	m = mm
	if out := view(m); !strings.Contains(out, "boom") {
		t.Fatalf("error card not shown:\n%s", out)
	}
	m, _ = m.Update(key("j"))
	if out := view(m); strings.Contains(out, "boom") {
		t.Errorf("stale error still shown after moving the cursor:\n%s", out)
	}
}

func TestOptimizer_ProfileWindowCentresAndLabels(t *testing.T) {
	var checks []bench.CheckResult
	for i := 0; i < 12; i++ {
		var c bench.CheckResult
		c.Name = fmt.Sprintf("deny r%02d", i)
		c.Before.Reads = int64(100 - i)
		checks = append(checks, c)
	}
	mm := newTestModel().(Model)
	mm.opt.profile = &bench.Result{Checks: checks}
	mm.opt.cursor = 7
	for h := 8; h < 40; h++ {
		lines := drawnOpt(mm, 80, h)
		var rows []string
		for _, l := range lines {
			if f := strings.Fields(strings.TrimPrefix(ansi.Strip(l), icons.Bar())); len(f) > 0 && len(f[0]) == 3 && f[0][0] == 'r' {
				rows = append(rows, f[0])
			}
		}
		if len(rows) != 5 {
			continue
		}
		if rows[0] != "r05" || rows[4] != "r09" {
			t.Fatalf("window = %v, want r05..r09", rows)
		}
		out := ansi.Strip(strings.Join(lines, "\n"))
		if !strings.Contains(out, "┃") {
			t.Errorf("no scrollbar over a cut table:\n%s", out)
		}
		return
	}
	t.Fatal("no height showed exactly 5 rows")
}

func TestOptimizer_FooterWording(t *testing.T) {
	m := review(t, referenceDSL(t))
	out := view(m)
	if !strings.Contains(out, "esc back to the model") || strings.Contains(out, "esc cancel") {
		t.Errorf("review footer:\n%s", out)
	}
	m, _ = shiftB(t, optModel(t, referenceDSL(t)), true)
	out = view(m)
	if !strings.Contains(out, "esc back to the model") || strings.Contains(out, "esc cancel") {
		t.Errorf("bench footer:\n%s", out)
	}
}

func TestOptimizer_GatedRowShown(t *testing.T) {
	b, err := os.ReadFile("../../optimize/testdata/ttu_multi_parent_vacuous.fga")
	if err != nil {
		t.Fatal(err)
	}
	m := review(t, string(b))
	// Wide enough that the card text stays on one row: the settled frame has
	// the sidebar beside it, which would otherwise interleave with wrapped rows.
	m, _ = m.Update(tea.WindowSizeMsg{Width: 220, Height: 40})
	out := view(m) + panelText(m.(Model))
	// The card hard-wraps, so compare without whitespace.
	flat := strings.Join(strings.Fields(out), "")
	for _, want := range []string{"doc#viewer:", "(not applied)", "changes whether OpenFGA can build the weighted graph"} {
		if !strings.Contains(flat, strings.Join(strings.Fields(want), "")) {
			t.Errorf("view missing %q:\n%s", want, out)
		}
	}
	for _, k := range []string{"space", "a", "w", "B"} {
		m, _ = m.Update(key(k))
	}
	mm := m.(Model)
	if len(mm.opt.accepted) != 0 || mm.opt.dialog || mm.opt.running {
		t.Errorf("gated row was selectable: %+v", mm.opt.accepted)
	}
}

func TestOptimizer_ReviewBNeedsSelection(t *testing.T) {
	m := review(t, referenceDSL(t))
	m, msgs := shiftB(t, m, false)
	if len(msgs) != 0 || m.(Model).opt.running || m.(Model).status != "accept a rewrite first" {
		t.Errorf("running=%v status=%q msgs=%d", m.(Model).opt.running, m.(Model).status, len(msgs))
	}
}

func TestOptimizer_ReviewBShowsSummary(t *testing.T) {
	t.Parallel()
	m := review(t, referenceDSL(t))
	m, _ = m.Update(key("a"))
	m, msgs := shiftB(t, m, true)
	if len(msgs) != 1 || msgs[0].kind != optKindSelection {
		t.Fatalf("want one selection msg, got %+v", msgs)
	}
	out := view(m)
	for _, want := range []string{"Benchmark ·", "Denied checks"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Deny checks whose cost changed") {
		t.Errorf("card still renders the full table:\n%s", out)
	}
	m, _ = m.Update(key("down"))
	if m.(Model).opt.selBench != nil {
		t.Error("cursor move kept the summary")
	}
}

func TestOptimizer_EscFromReview(t *testing.T) {
	m := review(t, referenceDSL(t))
	m, _ = m.Update(key("a"))
	m, _ = m.Update(key("esc"))
	m, _ = m.Update(key("y")) // the accepted rewrites are asked about
	if m.(Model).opt.view != optNone {
		t.Fatal("esc stayed in review")
	}
	m, _ = m.Update(key("o"))
	if o := m.(Model).opt; o.view != optReview || len(o.accepted) != 0 {
		t.Errorf("reopened with accepted=%v", o.accepted)
	}
}

func TestOptimizer_NarrowTerminal(t *testing.T) {
	t.Parallel()
	check := func(name string, m tea.Model) {
		t.Helper()
		for i, l := range strings.Split(m.(Model).viewString(), "\n") {
			if w := ansi.StringWidth(l); w > 40 {
				t.Errorf("%s: line %d is %d cells: %q", name, i, w, ansi.Strip(l))
			}
		}
	}
	m := optModel(t, referenceDSL(t))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	b, _ := shiftB(t, m, true)
	check("bench", b)
	r, _ := b.Update(key("o"))
	check("review", r)
	r, _ = r.Update(key("a"))
	r, _ = shiftB(t, r, true)
	check("review+selection", r)
}

func TestOptimizer_ReviewBDependentOnly(t *testing.T) {
	m := review(t, dupDSL)
	m, _ = m.Update(key("down"))
	m, _ = m.Update(key(" "))
	m, msgs := shiftB(t, m, false)
	if len(msgs) != 0 || m.(Model).status != "accepted rewrites depend on rejected ones" {
		t.Errorf("status=%q msgs=%d", m.(Model).status, len(msgs))
	}
}

func TestOptimizer_LateSelectionBenchDropped(t *testing.T) {
	t.Parallel()
	m := review(t, referenceDSL(t))
	m, _ = m.Update(key("a"))
	m, msgs := shiftB(t, m, false)
	if len(msgs) != 1 {
		t.Fatalf("want one msg, got %d", len(msgs))
	}
	before := m.(Model).pendingLoads
	m, _ = m.Update(key(" "))
	m, _ = m.Update(msgs[0])
	o := m.(Model)
	if o.opt.selBench != nil || o.opt.running {
		t.Errorf("late result landed: %+v", o.opt)
	}
	if o.pendingLoads != before-1 || o.loading {
		t.Errorf("pending loads unbalanced: before=%d after=%d loading=%v", before, o.pendingLoads, o.loading)
	}
}

// pressW presses w in the review and returns the write-bench messages it
// started; with deliver they are applied to the model first.
func pressW(t *testing.T, m tea.Model, deliver bool) (tea.Model, []optBenchMsg) {
	t.Helper()
	m, cmd := m.Update(key("w"))
	msgs := benchMsgs(cmd)
	if deliver {
		for _, msg := range msgs {
			m, _ = m.Update(msg)
		}
	}
	return m, msgs
}

// writeDialog accepts every rewrite of dsl and opens the write dialog.
func writeDialog(t *testing.T, dsl string, deliver bool) (tea.Model, []optBenchMsg) {
	t.Helper()
	m := review(t, dsl)
	m, _ = m.Update(key("a"))
	m, msgs := pressW(t, m, deliver)
	if len(msgs) != 1 || msgs[0].kind != optKindWrite {
		t.Fatalf("want one write msg, got %+v", msgs)
	}
	return m, msgs
}

func TestOptimizer_WDisabledWhenNoneApplied(t *testing.T) {
	m := review(t, referenceDSL(t))
	m, msgs := pressW(t, m, false)
	o := m.(Model)
	if o.opt.dialog || len(msgs) != 0 || o.status != "accept a rewrite first" {
		t.Errorf("dialog=%v msgs=%d status=%q", o.opt.dialog, len(msgs), o.status)
	}
}

func TestOptimizer_DialogGatesOnBenchmark(t *testing.T) {
	t.Parallel()
	m, msgs := writeDialog(t, referenceDSL(t), false)
	out := view(m)
	for _, want := range []string{"Write optimized model?", "4 rewrites · new model version on demo", "checking answers"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if _, cmd := m.Update(key("y")); cmd != nil {
		t.Error("y wrote before the check finished")
	}
	m, _ = m.Update(msgs[0])
	out = view(m)
	if !strings.Contains(out, "Answers     all ") || !strings.Contains(out, " unchanged") {
		t.Errorf("totals missing:\n%s", out)
	}
	if !strings.Contains(out, "│  - ") || !strings.Contains(out, "│  + ") {
		t.Errorf("diff missing:\n%s", out)
	}
	// The unified diff sits below the rewrite list, so most of it is one page down.
	if paged, _ := m.Update(key("pgdown")); !strings.Contains(out+view(paged), "+++ model (optimized)") {
		t.Errorf("unified diff missing after paging:\n%s", view(paged))
	}
	if !strings.Contains(out, "  Write  ") || !strings.Contains(out, "Cancel") {
		t.Errorf("footer missing:\n%s", out)
	}
	if _, cmd := m.Update(key("y")); cmd == nil {
		t.Error("y did not write")
	}
}

func TestOptimizer_MismatchBlocksWrite(t *testing.T) {
	t.Parallel()
	m, msgs := writeDialog(t, referenceDSL(t), false)
	msgs[0].result.Mismatches = []bench.Mismatch{{Check: bench.Check{Name: "chk-one", User: "user:a", Relation: "viewer", Object: "doc:1"}}}
	m, _ = m.Update(msgs[0])
	out := view(m)
	for _, want := range []string{"1 answer changed, not writing", "chk-one", "please report this as a bug"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if _, cmd := m.Update(key("y")); cmd != nil {
		t.Error("y wrote despite a changed answer")
	}
}

func TestOptimizer_UnstableDoesNotBlock(t *testing.T) {
	t.Parallel()
	m, msgs := writeDialog(t, referenceDSL(t), false)
	msgs[0].result.Unstable = []bench.Mismatch{{Check: bench.Check{Name: "flaky"}}}
	m, _ = m.Update(msgs[0])
	if out := view(m); !strings.Contains(out, "Some answers differ from run to run.") {
		t.Errorf("unstable note missing:\n%s", out)
	}
	if _, cmd := m.Update(key("y")); cmd == nil {
		t.Error("unstable answers blocked the write")
	}
}

func TestOptimizer_NoGraphWarnsAndAllowsWrite(t *testing.T) {
	t.Parallel()
	m, msgs := writeDialog(t, referenceDSL(t), false)
	m, _ = m.Update(optBenchMsg{origin: msgs[0].origin, kind: optKindWrite, noGraph: "tupleset type lacks the relation"})
	out := strings.Join(strings.Fields(view(m)), " ")
	// The dialog box borders break the wrapped lines; compare word by word.
	for _, w := range strings.Fields("These changes are safe by the rules. Answers were not compared.") {
		if !strings.Contains(out, w) {
			t.Fatalf("warning word %q missing:\n%s", w, view(m))
		}
	}
	if _, cmd := m.Update(key("y")); cmd == nil {
		t.Error("no-graph model could not be written")
	}
}

// twoDependentDSL is dupDSL plus an independent copy of its type, so
// ticking the copy's rewrite and the dependent one alone gives K=2, M=1.
const twoDependentDSL = dupDSL + "\ntype t2\n  relations\n" +
	"    define a: [user]\n    define d: a or a or a\n"

func TestOptimizer_WriteCountsApplied(t *testing.T) {
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"authorization_model_id":"01NEW"}`))
	}))
	defer srv.Close()
	m := review(t, twoDependentDSL)
	mm := m.(Model)
	cl, err := openfga.NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mm.client = cl
	m = mm
	// Tick the independent t2 rewrite (row 1) and the dependent t rewrite
	// (row 2) but not its prerequisite: K=2 ticked, M=1 applied.
	m, _ = m.Update(key("down"))
	m, _ = m.Update(key(" "))
	m, _ = m.Update(key("down"))
	m, _ = m.Update(key(" "))
	if o := m.(Model).opt; len(o.accepted) != 2 || len(o.subset.Applied) != 1 {
		t.Fatalf("fixture: K=%d M=%d, want 2 and 1", len(o.accepted), len(o.subset.Applied))
	}
	m, msgs := pressW(t, m, true)
	if len(msgs) != 1 {
		t.Fatalf("want one write msg, got %d", len(msgs))
	}
	sub := m.(Model).opt.subset
	if out := view(m); !strings.Contains(out, "1 rewrite · new model version on demo") {
		t.Errorf("dialog does not count applied rewrites:\n%s", out)
	}
	_, cmd := m.Update(key("y"))
	if cmd == nil {
		t.Fatal("y did not write")
	}
	applied, ok := cmd().(modelAppliedMsg)
	if !ok || applied.err != nil || applied.optimized != len(sub.Applied) {
		t.Fatalf("msg=%+v", applied)
	}
	wantDSL, err := sub.After.DSL()
	if err != nil {
		t.Fatal(err)
	}
	wantJSON, err := transformer.TransformDSLToJSON(wantDSL)
	if err != nil {
		t.Fatal(err)
	}
	var got, want map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("body %q: %v", body, err)
	}
	if err := json.Unmarshal([]byte(wantJSON), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got["type_definitions"], want["type_definitions"]) {
		t.Errorf("written model differs:\n got %v\nwant %v", got["type_definitions"], want["type_definitions"])
	}
}

func TestOptimizer_WriteSuccess(t *testing.T) {
	configtest.Isolate(t)
	m, msgs := writeDialog(t, referenceDSL(t), true)
	_ = msgs
	m, cmd := m.Update(key("y"))
	if cmd == nil {
		t.Fatal("y did not write")
	}
	mm := m.(Model)
	m, cmd = m.Update(modelAppliedMsg{origin: mm.mutationOrigin(mm.storeID, mm.modelID, mm.modelApplyGen), modelID: "01NEWMODELIDLONGERTHANFOURTEEN", optimized: 3})
	o := m.(Model)
	if want := "wrote model " + short("01NEWMODELIDLONGERTHANFOURTEEN") + " · 3 rewrites"; o.status != want {
		t.Errorf("status=%q want %q", o.status, want)
	}
	if o.opt.view != optNone || o.opt.dialog || cmd == nil || o.modelApplying {
		t.Errorf("view=%v dialog=%v cmd=%v applying=%v", o.opt.view, o.opt.dialog, cmd != nil, o.modelApplying)
	}
}

func TestOptimizer_WriteErrorKeepsDialog(t *testing.T) {
	t.Parallel()
	m, _ := writeDialog(t, referenceDSL(t), true)
	m, _ = m.Update(key("y"))
	mm := m.(Model)
	mm.editorErr = "untouched"
	m, _ = mm.Update(modelAppliedMsg{origin: mm.mutationOrigin(mm.storeID, mm.modelID, mm.modelApplyGen), err: errors.New("boom"), optimized: 5})
	if out := view(m); !strings.Contains(out, "boom") || !m.(Model).opt.dialog {
		t.Errorf("error not shown in dialog:\n%s", out)
	}
	if m.(Model).editorErr != "untouched" {
		t.Errorf("editorErr changed: %q", m.(Model).editorErr)
	}
	m, _ = m.Update(key("esc"))
	o := m.(Model)
	if o.opt.dialog || o.opt.view != optReview || len(o.opt.accepted) != 4 {
		t.Errorf("dialog=%v view=%v accepted=%d", o.opt.dialog, o.opt.view, len(o.opt.accepted))
	}
}

func TestOptimizer_WriteWhileApplying(t *testing.T) {
	t.Parallel()
	m, _ := writeDialog(t, referenceDSL(t), true)
	mm := m.(Model)
	mm.modelApplying = true
	m, _ = mm.Update(key("y"))
	if m.(Model).status != "The model is still being applied. Wait for it to finish." || m.(Model).modelApplyGen != mm.modelApplyGen {
		t.Errorf("applyGen=%d status=%q", m.(Model).modelApplyGen, m.(Model).status)
	}
}

func TestOptimizer_DialogEscCancelsBench(t *testing.T) {
	t.Parallel()
	m, msgs := writeDialog(t, referenceDSL(t), false)
	if !m.(Model).opt.running {
		t.Fatal("bench not running")
	}
	m, _ = m.Update(key("esc"))
	o := m.(Model)
	if o.opt.running || o.opt.dialog {
		t.Errorf("running=%v dialog=%v", o.opt.running, o.opt.dialog)
	}
	m, _ = m.Update(msgs[0])
	if m.(Model).opt.writeBench != nil || m.(Model).opt.writeNoGraph != "" {
		t.Error("late write result landed")
	}
}

func TestOptimizer_DialogScrolls(t *testing.T) {
	t.Parallel()
	m, _ := writeDialog(t, referenceDSL(t), true)
	m, _ = m.Update(key("down"))
	if m.(Model).opt.dialogScroll != 1 {
		t.Errorf("scroll=%d", m.(Model).opt.dialogScroll)
	}
	m, _ = m.Update(key("k"))
	if m.(Model).opt.dialogScroll != 0 {
		t.Errorf("scroll=%d", m.(Model).opt.dialogScroll)
	}
}

func TestOptimizer_ReopenDropsOldWriteBench(t *testing.T) {
	t.Parallel()
	m, first := writeDialog(t, referenceDSL(t), false)
	m, _ = m.Update(key("esc"))
	m, second := pressW(t, m, false)
	if len(second) != 1 {
		t.Fatalf("want one write msg, got %d", len(second))
	}
	before := m.(Model).pendingLoads
	m, _ = m.Update(first[0])
	o := m.(Model)
	if o.opt.writeBench != nil || !o.opt.running {
		t.Errorf("old result landed: bench=%v running=%v", o.opt.writeBench != nil, o.opt.running)
	}
	if _, cmd := m.Update(key("y")); cmd != nil {
		t.Error("y wrote on a stale result")
	}
	m, _ = m.Update(second[0])
	if out := view(m); !strings.Contains(out, "Answers     all ") {
		t.Errorf("totals missing:\n%s", out)
	}
	if got := m.(Model).pendingLoads; got != before-2 {
		t.Errorf("pending loads unbalanced: before=%d after=%d", before, got)
	}
	if m.(Model).loading {
		t.Error("spinner still on")
	}
}

// closeDialogDuringWrite closes the write dialog while the write is in flight
// by a route other than esc (which is ignored then), as a section switch would.
func closeDialogDuringWrite(m tea.Model) tea.Model {
	mm := m.(Model)
	mm.closeWriteDialog()
	return mm
}

func TestOptimizer_WriteSuccessKeepsEditor(t *testing.T) {
	configtest.Isolate(t)
	m, _ := writeDialog(t, referenceDSL(t), true)
	m, _ = m.Update(key("y"))
	m = closeDialogDuringWrite(m)
	m, _ = m.Update(key("esc")) // the review covers the graph and swallows e
	m, _ = m.Update(key("e"))
	if !m.(Model).editorOpen {
		t.Fatal("editor did not open")
	}
	m, _ = m.Update(key("Z"))
	mm := m.(Model)
	m, _ = m.Update(modelAppliedMsg{origin: mm.mutationOrigin(mm.storeID, mm.modelID, mm.modelApplyGen), modelID: "01NEWMODELIDLONGERTHANFOURTEEN", optimized: 3})
	o := m.(Model)
	if !o.editorOpen || !strings.Contains(o.editor.Value(), "Z") {
		t.Errorf("editor lost: open=%v", o.editorOpen)
	}
	if want := "wrote model " + short("01NEWMODELIDLONGERTHANFOURTEEN") + " · 3 rewrites"; o.status != want {
		t.Errorf("status=%q want %q", o.status, want)
	}
}

func TestOptimizer_WriteErrorAfterCloseToasts(t *testing.T) {
	t.Parallel()
	m, _ := writeDialog(t, referenceDSL(t), true)
	m, _ = m.Update(key("y"))
	m = closeDialogDuringWrite(m)
	mm := m.(Model)
	m, cmd := m.Update(modelAppliedMsg{origin: mm.mutationOrigin(mm.storeID, mm.modelID, mm.modelApplyGen), err: errors.New("boom"), optimized: 5})
	o := m.(Model)
	if o.opt.dialog || cmd == nil || o.opt.writeErr != "boom" {
		t.Errorf("dialog=%v cmd=%v writeErr=%q", o.opt.dialog, cmd != nil, o.opt.writeErr)
	}
}

const adviceOnlyDSL = "model\n  schema 1.1\n\ntype user\n\ntype doc\n  relations\n" +
	"    define owner: [user]\n    define banned: [user]\n    define allowed: owner but not banned\n"

func TestOptimizer_AdviceOnly(t *testing.T) {
	m := review(t, adviceOnlyDSL)
	out := view(m)
	flat := strings.Join(strings.Fields(out), " ")
	for _, want := range []string{"No safe rewrites, nothing to change", "Worth a look · 1"} {
		if !strings.Contains(flat, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Nothing to optimize") {
		t.Errorf("unexpected Nothing to optimize:\n%s", out)
	}
	m, _ = m.Update(key("down"))
	// At the width the product really renders the inset card title is cut
	// ("doc#allowed · exclu…"), so assert the part that always survives.
	out = view(m)
	flat = strings.Join(strings.Fields(out), " ")
	for _, want := range []string{"doc#allowed", "cost per user type"} {
		if !strings.Contains(flat, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

func TestOptimizer_DialogFooterOnShortTerminal(t *testing.T) {
	t.Parallel()
	m, msgs := writeDialog(t, referenceDSL(t), false)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 10})
	var ms []bench.Mismatch
	for i := range 5 {
		ms = append(ms, bench.Mismatch{Check: bench.Check{Name: fmt.Sprintf("chk-%d", i), User: "user:a", Relation: "viewer", Object: "doc:1"}})
	}
	msgs[0].result.Mismatches = ms
	m, _ = m.Update(msgs[0])
	lines := strings.Split(ansi.Strip(m.(Model).writeDialogBody()), "\n")
	if last := lines[len(lines)-1]; !strings.Contains(last, "pgup/pgdn scroll") {
		t.Errorf("footer clipped:\n%s", strings.Join(lines, "\n"))
	}
}

func TestOptimizer_WheelScrollsDialog(t *testing.T) {
	t.Parallel()
	m, msgs := writeDialog(t, referenceDSL(t), false)
	mm := m.(Model)
	mm.opt.dialogDiff = make([]string, 500)
	got, _ := mm.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if s := got.(Model).opt.dialogScroll; s != wheelRows {
		t.Errorf("dialogScroll = %d, want %d", s, wheelRows)
	}
	_ = msgs
}

func TestOptimizer_PagingKeysStayInOptimizer(t *testing.T) {
	m := review(t, referenceDSL(t))
	vp := m.(Model).graphVP
	off := vp.YOffset()
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	if c := m.(Model).opt.cursor; c == 0 {
		t.Error("pgdown did not move the cursor")
	}
	m, _ = m.Update(key("end"))
	o := m.(Model).opt
	if want := len(o.rows) + len(o.gated) + len(o.advice) - 1; o.cursor != want {
		t.Errorf("end cursor = %d, want %d", o.cursor, want)
	}
	m, _ = m.Update(key("home"))
	m, _ = m.Update(key("G"))
	if o := m.(Model).opt; o.cursor != len(o.rows)+len(o.gated)+len(o.advice)-1 {
		t.Errorf("G cursor = %d", o.cursor)
	}
	vp = m.(Model).graphVP
	if got := vp.YOffset(); got != off {
		t.Errorf("graph offset moved %d -> %d", off, got)
	}
}

func TestOptimizer_DialogShowsWritingProgress(t *testing.T) {
	t.Parallel()
	m, _ := writeDialog(t, referenceDSL(t), true)
	m, _ = m.Update(key("y"))
	out := view(m)
	if !strings.Contains(out, "writing optimized model…") || strings.Contains(out, "y write") {
		t.Errorf("progress missing:\n%s", out)
	}
}

// The write dialog is wide and wraps: at 80 and 120 columns every applied
// rewrite's Before and After survive whole, exactly, once the wrapped
// continuation lines of the list entry are rejoined.
func TestOptimizer_DialogDiffReadableAt80And120(t *testing.T) {
	t.Parallel()
	for _, width := range []int{80, 120} {
		m, _ := writeDialog(t, referenceDSL(t), false)
		m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		mm := m.(Model)
		iw, _ := mm.sh.WideDialogSize()
		rows := mm.opt.subset.Applied
		var lines []string
		for range 400 {
			for _, l := range strings.Split(ansi.Strip(mm.writeDialogBody()), "\n") {
				if ansi.StringWidth(l) > iw {
					t.Errorf("width %d: line wider than interior %d: %q", width, iw, l)
				}
			}
			before := mm.opt.dialogScroll
			mm.scrollDialog(1)
			if mm.opt.dialogScroll == before {
				break
			}
		}
		mm.opt.carry = nil // the assertion lines above the list have their own test
		// the whole wrapped body, unstyled, in order
		for _, l := range mm.wrappedDialogBody() {
			lines = append(lines, ansi.Strip(l))
		}
		// the final scroll position shows the last wrapped line
		mm.scrollDialog(1 << 20)
		if last := lines[len(lines)-1]; !strings.Contains(ansi.Strip(mm.writeDialogBody()), strings.TrimRight(last, " ")) {
			t.Errorf("width %d: last body line %q unreachable", width, last)
		}
		end := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "--- ") })
		if end < 0 {
			t.Fatalf("width %d: no diff header", width)
		}
		list := lines[:end]
		i := 0
		for _, f := range rows {
			if i >= len(list) || list[i] != f.Type+"#"+f.Relation {
				t.Fatalf("width %d: list entry %d: want %q at line %d of %q", width, i, f.Type+"#"+f.Relation, i, list)
			}
			i++
			var got [2]string
			for k, pre := range []string{"- ", "+ "} {
				if i >= len(list) || !strings.HasPrefix(list[i], pre) {
					t.Fatalf("width %d: want %q line at %d of %q", width, pre, i, list)
				}
				got[k] = list[i][2:]
				i++
				for i < len(list) && strings.HasPrefix(list[i], "  ") {
					got[k] += list[i][2:]
					i++
				}
			}
			if got[0] != f.Before || got[1] != f.After {
				t.Errorf("width %d: %s#%s\n got  - %q\n      + %q\n want - %q\n      + %q", width, f.Type, f.Relation, got[0], got[1], f.Before, f.After)
			}
			if got[0] == got[1] {
				t.Errorf("width %d: %s#%s before equals after", width, f.Type, f.Relation)
			}
		}
	}
}

func condTuplesetDSL(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../optimize/testdata/cond_tupleset.fga")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestOptimizer_UnexercisedWarningInCardAndDialog(t *testing.T) {
	t.Parallel()
	m := review(t, condTuplesetDSL(t))
	m, _ = m.Update(key("a"))
	m, msgs := shiftB(t, m, true)
	if len(msgs) != 1 || msgs[0].result == nil {
		t.Fatalf("want one selection result, got %+v", msgs)
	}
	if !strings.Contains(view(m), "exercised") || !strings.Contains(strings.Join(msgs[0].result.Unexercised, ","), "doc#viewer") {
		t.Errorf("card lacks the unexercised warning (unexercised=%v):\n%s", msgs[0].result.Unexercised, view(m))
	}

	m, msgs = writeDialog(t, condTuplesetDSL(t), true)
	_ = msgs
	if !strings.Contains(view(m), "only partly exercised") {
		t.Errorf("dialog lacks the unexercised warning:\n%s", view(m))
	}
}

// TestOptimizer_DialogPagesToLastHunk pages a diff longer than one screen at
// 80x24 and checks the last wrapped diff line is the final visible body line.
func TestOptimizer_DialogPagesToLastHunk(t *testing.T) {
	t.Parallel()
	m, _ := writeDialog(t, referenceDSL(t), true)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	mm := m.(Model)
	if _, _, diffH := mm.writeDialogLayout(); len(mm.wrappedDialogBody()) <= diffH {
		t.Fatalf("diff fits one page (%d lines in %d rows); the test needs a longer one", len(mm.wrappedDialogBody()), diffH)
	}
	prev := ""
	for range 100 {
		m, _ = m.Update(key("pgdown"))
		body := m.(Model).writeDialogBody()
		if body == prev {
			break
		}
		prev = body
	}
	mm = m.(Model)
	want := strings.TrimRight(ansi.Strip(mm.wrappedDialogBody()[len(mm.wrappedDialogBody())-1]), " ")
	lines := strings.Split(ansi.Strip(mm.writeDialogBody()), "\n")
	if got := strings.TrimRight(lines[len(lines)-2], " "); got != want {
		t.Errorf("final visible line = %q, want the last diff line %q", got, want)
	}
}

func TestOptimizer_EscIgnoredWhileWriting(t *testing.T) {
	t.Parallel()
	m, _ := writeDialog(t, referenceDSL(t), true)
	m, _ = m.Update(key("y"))
	if !m.(Model).modelApplying {
		t.Fatal("y did not start the write")
	}
	if out := view(m); !strings.Contains(out, "esc disabled") {
		t.Errorf("footer does not say esc is disabled:\n%s", out)
	}
	m, _ = m.Update(key("esc"))
	if !m.(Model).opt.dialog {
		t.Error("esc closed the dialog while the write was running")
	}
}

func TestOptimizer_WriteDialogWarnsWhenNotLatest(t *testing.T) {
	t.Parallel()
	m, _ := writeDialog(t, referenceDSL(t), false)
	mm := m.(Model)
	mm.modelIsLatest = true
	if out := ansi.Strip(view(mm)); strings.Contains(out, "older model version") {
		t.Errorf("latest model got the warning:\n%s", out)
	}
	mm.modelIsLatest = false
	mm.modelID = "m2"
	mm.models = []openfga.AuthorizationModel{{ID: "m4"}, {ID: "m3"}, {ID: "m2"}, {ID: "m1"}}
	out := strings.Join(strings.Fields(ansi.Strip(view(mm))), " ")
	for _, w := range strings.Fields("older model version") {
		if !strings.Contains(out, w) {
			t.Fatalf("warning missing %q:\n%s", w, out)
		}
	}
	if !strings.Contains(out, "2 newer versions") {
		t.Errorf("count missing:\n%s", out)
	}
}

// The optimizer marks its cursor row with the shared accent bar, not a
// reverse-video (painted) row, in the benchmark table and the review list.
func TestOptimizer_CursorRowIsAnAccentBar(t *testing.T) {
	var checks []bench.CheckResult
	for i := 0; i < 3; i++ {
		var c bench.CheckResult
		c.Name = fmt.Sprintf("deny r%02d", i)
		c.Before.Reads = int64(100 - i)
		checks = append(checks, c)
	}
	mm := newTestModel().(Model)
	mm.opt.profile = &bench.Result{Checks: checks}
	mm.opt.cursor = 1
	bars := 0
	for _, l := range drawnOpt(mm, 100, 30) {
		if strings.Contains(l, "\x1b[7m") {
			t.Errorf("reverse-video row: %q", l)
		}
		if strings.Contains(ansi.Strip(l), icons.Bar()) {
			bars++
			if !strings.Contains(ansi.Strip(l), icons.Bar()+" r01") {
				t.Errorf("the bar is on the wrong row: %q", ansi.Strip(l))
			}
			if !strings.Contains(l, "▆") {
				t.Errorf("cursor row lost its reads bar: %q", l)
			}
		}
	}
	if bars != 1 {
		t.Fatalf("want exactly one bar row, got %d", bars)
	}
	row := func(selected, dim bool) string {
		var d optDoc
		d.addFinding(0, "", optimize.Finding{Type: "doc", Relation: "v", Reason: "x."}, "S3", selected, dim, 40)
		return d.body[0]
	}
	if got := row(true, false); strings.Contains(got, "\x1b[7m") || !strings.Contains(ansi.Strip(got), icons.Bar()) {
		t.Errorf("review row selected = %q", got)
	}
	if got := ansi.Strip(row(false, true)); strings.Contains(got, icons.Bar()) {
		t.Errorf("review row unselected = %q", got)
	}
}

// The detail card's text is wrapped once, to the card's inner width: a line is
// only short when the next word would not fit, never because it was wrapped
// first at a wider width and then again by the card.
func TestOptimizer_CardTextIsWrappedOnce(t *testing.T) {
	m := review(t, adviceOnlyDSL)
	m, _ = m.Update(key("down"))
	out := ansi.Strip(view(m))
	var body []string
	col := -1
	for _, l := range strings.Split(out, "\n") {
		if col < 0 {
			// The card starts where its title does, on the heading row.
			if i := strings.Index(l, "doc#allowed"); i >= 0 {
				col = ansi.StringWidth(l[:i])
			}
			continue
		}
		if ansi.StringWidth(l) <= col {
			continue
		}
		body = append(body, strings.TrimSpace(ansi.Cut(l, col, ansi.StringWidth(l))))
	}
	inner := 0
	for _, l := range body {
		inner = max(inner, ansi.StringWidth(l))
	}
	checked := 0
	for i := 0; i+1 < len(body); i++ {
		a, b := body[i], body[i+1]
		if a == "" || b == "" || a == "why it costs" { // a heading ends where it ends
			continue
		}
		first, _, _ := strings.Cut(b, " ")
		if strings.HasSuffix(first, ":") {
			continue // a "key: value" row starts a new line on purpose
		}
		if ansi.StringWidth(a)+1+ansi.StringWidth(first) <= inner {
			t.Errorf("line %q was cut short though %q fits (inner %d):\n%s", a, first, inner, out)
		}
		checked++
	}
	if checked == 0 {
		t.Fatalf("no wrapped card text found:\n%s", out)
	}
}

// Glyphs off folds the write dialog's benchmark totals (chrome, with the
// arrow between before and after) but not the store name beside them, which
// is data.
func TestOptimizer_WriteDialogFoldsTotalsNotData(t *testing.T) {
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	icons.Apply(icons.ModeOff)
	m, msgs := writeDialog(t, referenceDSL(t), false)
	mm := m.(Model)
	mm.storeName = "a→b"
	m = mm
	var cr bench.CheckResult
	cr.After = &bench.Metrics{}
	msgs[0].result = &bench.Result{Checks: []bench.CheckResult{cr}, Totals: bench.Totals{DenyReadsBefore: 2, DenyReadsAfter: 1}}
	m, _ = m.Update(msgs[0])
	out := view(m)
	if !strings.Contains(out, "Reads ") || !strings.Contains(out, " right ") {
		t.Errorf("totals not folded to ASCII:\n%s", out)
	}
	if !strings.Contains(out, "new model version on a→b") {
		t.Errorf("store name was rewritten:\n%s", out)
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "Reads ") && strings.Contains(l, "→") {
			t.Errorf("totals keep the arrow glyph: %q", l)
		}
	}
}

// The bench and review views cover the graph, so the keys that scroll or pan
// it must not move what is hidden.
func TestBenchAndReviewSwallowHiddenGraphKeys(t *testing.T) {
	t.Parallel()
	keys := []string{"b", "f", "space", "shift+left", "shift+right", "shift+up", "shift+down"}
	open := map[string]func() tea.Model{
		"bench":  func() tea.Model { m, _ := shiftB(t, optModel(t, referenceDSL(t)), true); return m },
		"review": func() tea.Model { return review(t, referenceDSL(t)) },
	}
	for name, mk := range open {
		for _, k := range keys {
			if name == "review" && k == "space" {
				continue // space keeps its accept meaning in review
			}
			mm := mk().(Model)
			mm.graphVP.SetContent(strings.Repeat(strings.Repeat("x", 400)+"\n", 200))
			mm.graphVP.SetXOffset(10)
			mm.graphVP.SetYOffset(10)
			mm.graphTarget = 10
			nm, _ := mm.Update(key(k))
			got := nm.(Model)
			if got.graphVP.XOffset() != 10 || got.graphVP.YOffset() != 10 || got.graphTarget != 10 {
				t.Errorf("%s view: %q moved the hidden graph: x=%d y=%d target=%v", name, k, got.graphVP.XOffset(), got.graphVP.YOffset(), got.graphTarget)
			}
		}
	}
}

func TestReviewFooterListsMove(t *testing.T) {
	m := review(t, referenceDSL(t)).(Model)
	if keys := strings.Join(m.statusKeys(), " · "); !strings.Contains(keys, "↑↓ move") {
		t.Errorf("review footer = %q", keys)
	}
}

func TestWriteDialogHintListsPaging(t *testing.T) {
	t.Parallel()
	m, _ := writeDialog(t, referenceDSL(t), true)
	if out := view(m); !strings.Contains(out, "↑↓ pgup/pgdn scroll") || !strings.Contains(out, "Cancel") {
		t.Errorf("write dialog hint:\n%s", out)
	}
}

// The selected row is filled across its pane, like a row of any other list.
func TestOptimizer_SelectedRowIsTinted(t *testing.T) {
	reviewed := review(t, referenceDSL(t))
	m := optModel(t, referenceDSL(t))
	profiled, _ := shiftB(t, m, true)
	for name, m := range map[string]Model{"review": reviewed.(Model), "benchmark": profiled.(Model)} {
		fill, _, _ := strings.Cut(lipgloss.NewStyle().Background(style.SelectionTint(true)).Render("x"), "x")
		rows := 0
		m.focus = shell.FocusPanel
		for _, l := range strings.Split(m.optimizerBody(120, 30), "\n") {
			if strings.Contains(l, icons.Bar()) {
				l = regionMarks.ReplaceAllString(l, "") // gone before the terminal sees them
				rows++
				if !strings.HasPrefix(l, fill) {
					t.Errorf("%s: the selected row has no fill: %q", name, l)
				}
			}
		}
		if rows != 1 {
			t.Errorf("%s: %d rows marked as selected, want 1", name, rows)
		}
	}
}

func TestModelTitleNamesTheOpenView(t *testing.T) {
	m, _ := optModel(t, referenceDSL(t)).Update(key("B")) // still running
	if got := m.(Model).mainTitle(); got != "Model ▸ Benchmark" {
		t.Errorf("benchmark title = %q", got)
	}
	if got := review(t, referenceDSL(t)).(Model).mainTitle(); got != "Model ▸ Optimize" {
		t.Errorf("review title = %q", got)
	}
}

func TestBenchmarkBarsUseTheBrandGradient(t *testing.T) {
	var checks []bench.CheckResult
	for i, reads := range []int64{10, 5, 0} {
		var c bench.CheckResult
		c.Name = fmt.Sprintf("deny r%02d", i)
		c.Before.Reads = reads
		c.Before.Dispatches = 1 // a row that reads nothing is still listed
		checks = append(checks, c)
	}
	mm := newTestModel().(Model)
	mm.opt.profile = &bench.Result{Checks: checks}
	row := func(lines []string, name string) string {
		for _, l := range lines {
			if strings.Contains(ansi.Strip(l), name) {
				return l
			}
		}
		t.Fatalf("no row %s", name)
		return ""
	}
	for _, w := range []int{40, 60, 100, 160} {
		mm.opt.cursor = 2 // the measured rows carry no tint
		lines := drawnOpt(mm, w, 30)
		top := row(lines, "r00")
		barW := strings.Count(top, "▆")
		if barW == 0 || lipgloss.Width(top) != w || !strings.Contains(top, viz.Bar(1, barW)) {
			t.Errorf("w=%d: the top row should end in a full gradient bar: %q", w, top)
		}
		if half := strings.Count(row(lines, "r01"), "▆"); half < barW/2 || half > (barW+1)/2 {
			t.Errorf("w=%d: half the reads drew %d of %d cells", w, half, barW)
		}
		if zero := row(lines, "r02"); strings.Contains(zero, "▆") {
			t.Errorf("w=%d: zero reads drew a bar: %q", w, zero)
		}
		for _, l := range lines {
			if strings.Contains(l, "█") {
				t.Errorf("w=%d: solid block left: %q", w, l)
			}
		}
		for _, name := range []string{"r00", "r01", "r02"} {
			if got := lipgloss.Width(row(lines, name)); got > w {
				t.Errorf("w=%d: row %s is %d wide", w, name, got)
			}
		}

		// The selected row's tint keeps each cell's own colour.
		mm.opt.cursor = 0
		sel := row(drawnOpt(mm, w, 30), "r00")
		for _, at := range []float64{0, 1} {
			if cell := viz.Fg(viz.GradAt(at), "▆"); !strings.Contains(sel, cell) {
				t.Errorf("w=%d: selected row lost the gradient at %v: %q", w, at, sel)
			}
		}
	}
}

func TestPaneHeadingsShareOneStyle(t *testing.T) {
	mm := newTestModel().(Model)
	drawn := func(where, body string, headings ...string) {
		t.Helper()
		for _, h := range headings {
			if !strings.Contains(body, paneHeading(h)) {
				t.Errorf("%s: %q is not drawn as a pane heading:\n%q", where, h, body)
			}
		}
	}

	ov := &storeOverview{byType: []typeCount{{"document", 1}}}
	drawn("overview", strings.Join(overviewBarRows(ov, 1, 60), "\n"), "Tuples by object type")
	drawn("changes", strings.Join(mm.overviewChangeRows(ov, 60), "\n"), "Recent changes")
	// Beside a tuple the heading is faint: it is context for the drawing.
	tuple := strings.Join(mm.otherTupleRows(openfga.TupleKey{Object: "document:1"}, 60), "\n")
	if !strings.Contains(tuple, viz.Fg(style.Faintc, objectHeading+" ")) {
		t.Errorf("tuple: the heading is not faint:\n%q", tuple)
	}
	drawn("coverage", renderWorkbenchCoverage(&modeltest.Coverage{}, 60), coverageHeading)

	mm.opt.profile = &bench.Result{Source: "synthesis", TupleCount: 2}
	drawn("benchmark", strings.Join(drawnOpt(mm, 100, 30), "\n"),
		"made-up data · 2 tuples · 0 checks", "Most expensive denied checks")
	mm.opt.profile.Source = ""
	drawn("benchmark without a source", drawnOpt(mm, 100, 30)[0], "2 tuples · 0 checks")

	mm.opt.view = optReview
	mm.opt.report = &optimize.Report{}
	mm.opt.rows = []optimize.Finding{{ID: "S1", Proof: "proof"}}
	mm.opt.keys = optimize.Keys(mm.opt.rows)
	mm.opt.gated = []optimize.GatedFinding{{}}
	mm.opt.advice = []optimize.Finding{{ID: "T1", Weights: map[string]int{"user": 1}}}
	drawn("review", strings.Join(drawnOpt(mm, 160, 30), "\n")+reviewPanel(mm, 60, 30).Body,
		"Safe rewrites · 0 of 1 accepted", "Derived, not applied · 1", "Worth a look · 1", "why it's safe")
	mm.opt.cursor = 2
	drawn("advice card", reviewPanel(mm, 60, 30).Body, "cost per user type (∞ = grows with your data)")
	mm.opt.selBench = &bench.Result{Source: "synthesis"}
	drawn("selection benchmark", reviewPanel(mm, 60, 30).Body, "Benchmark · made-up data · 0 tuples · 0 checks")
}

// A heading or note too long for its row keeps its look on the next one.
func TestWrappedOptimizerTextKeepsItsStyle(t *testing.T) {
	check := func(where, st string, rows []string) {
		t.Helper()
		if len(rows) < 2 {
			t.Fatalf("%s: did not wrap: %q", where, rows)
		}
		for i, r := range rows {
			if ansi.Strip(r) != "" && !strings.Contains(r, st) {
				t.Errorf("%s: row %d lost its style: %q", where, i, r)
			}
		}
	}
	sgr := func(s string) string { open, _, _ := strings.Cut(s, "x"); return open }

	mm := newTestModel().(Model)
	mm.opt.view = optReview
	mm.opt.report = &optimize.Report{}
	mm.opt.advice = []optimize.Finding{{ID: "T1", Weights: map[string]int{"user": -1}}}
	rows := strings.Split(reviewPanel(mm, 36, 30).Body, "\n")
	at := func(s string) int {
		return slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(ansi.Strip(r), s) })
	}
	check("advice heading", sgr(paneHeading("x")), rows[at("cost per"):at("user: ")])
	check("note", sgr(style.Faint.Render("x")), wrapLines(style.Faint.Render("nothing to change automatically"), 12))
}

// drawnOpt is the rows of the optimizer's pane as they are drawn, less the press
// regions and the padding.
func drawnOpt(m Model, w, h int) []string {
	rows := strings.Split(hit.Strip(m.optimizerBody(w, h)), "\n")
	for i := range rows {
		rows[i] = strings.TrimRight(rows[i], " ")
	}
	return rows
}
