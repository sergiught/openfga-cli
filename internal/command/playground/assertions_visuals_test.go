package playground

import (
	"context"
	"errors"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// tallyLine is the row over the assertions list, without the detail beside it.
func tallyLine(m Model) string {
	line, _, _ := strings.Cut(stripANSIView(m.assertionsBody()), "\n")
	w, _ := m.contentSize()
	return strings.TrimRight(ansi.Truncate(line, w, ""), " ")
}

func TestAssertionsMeterCountsOnlyTheOnesThatRan(t *testing.T) {
	configtest.Isolate(t)

	ran := func(pass bool) assertResult { return assertResult{ran: true, pass: pass} }
	for name, tc := range map[string]struct {
		results []assertResult
		tally   string
		notRun  string
	}{
		"all ran":   {[]assertResult{ran(true), ran(true)}, "2/2 passed", ""},
		"some ran":  {[]assertResult{ran(true), {}}, "1/1 passed", " · 1 not run"},
		"one fails": {[]assertResult{ran(false), ran(true)}, "1/2 passed", ""},
	} {
		t.Run(name, func(t *testing.T) {
			m := sizedModel(t, 120, 30)
			m.section, m.storeID = secAssertions, "s"
			m.assertions = make([]openfga.Assertion, len(tc.results))
			m.assertResults = tc.results

			line := tallyLine(m)
			if !strings.HasPrefix(line, "━") || !strings.HasSuffix(line, tc.tally+tc.notRun) {
				t.Errorf("tally line = %q, want a meter and %q", line, tc.tally+tc.notRun)
			}
			w, _ := m.contentSize()
			for _, pane := range []string{line, m.assertionsBody()} {
				if got := lipgloss.Width(pane); got > w {
					t.Errorf("%d columns wide, pane is %d", got, w)
				}
			}
		})
	}
}

func TestAssertionsEmptyStateExplains(t *testing.T) {
	configtest.Isolate(t)

	for _, size := range [][2]int{{80, 24}, {120, 30}} {
		m := sizedModel(t, size[0], size[1])
		m.section, m.storeID, m.assertions, m.loading = secAssertions, "s", nil, false

		got := stripANSIView(m.assertionsBody())
		for _, want := range []string{"None on this model version", "An assertion is a check with an expected answer.", "a  add an assertion"} {
			if !strings.Contains(got, want) {
				t.Errorf("%v: missing %q:\n%s", size, want, got)
			}
		}
		if strings.Contains(got, "…") {
			t.Errorf("%v: a line is cut:\n%s", size, got)
		}
		if w, _ := m.contentSize(); lipgloss.Width(got) > w {
			t.Errorf("%v: %d columns wide, pane is %d", size, lipgloss.Width(got), w)
		}
	}
}

// twoPassed is the Assertions screen after a run where both assertions passed.
func twoPassed(t *testing.T) Model {
	t.Helper()
	m := sizedModel(t, 120, 30)
	m.section, m.storeID, m.modelID, m.assertModelID, m.loading = secAssertions, "s", "m", "m", false
	m.assertions = []openfga.Assertion{
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:anne", Relation: "viewer", Object: "doc:a"}, Expectation: true},
		{TupleKey: openfga.CheckRequestTupleKey{User: "user:bob", Relation: "viewer", Object: "doc:b"}, Expectation: true},
	}
	m.populateAssertions()
	ok := assertResult{ran: true, expected: true, got: true, pass: true}
	next, _ := m.Update(assertTestMsg{storeID: "s", modelID: "m", results: []assertResult{ok, ok}, passed: 2, total: 2})
	m = next.(Model)
	if got := stripANSIView(m.assertionsBody()); !strings.Contains(got, "2/2 passed") || strings.Count(got, "✓ passed") != 2 {
		t.Fatalf("setup: want two passes:\n%s", got)
	}
	return m
}

func TestAssertionSingleRunErrorDropsItsVerdict(t *testing.T) {
	configtest.Isolate(t)

	m := twoPassed(t)
	height := lipgloss.Height(m.View().Content)
	next, _ := m.Update(assertOneMsg{storeID: "s", modelID: "m", idx: 0, err: errors.New("boom")})
	m = next.(Model)

	line := tallyLine(m)
	if !strings.HasSuffix(line, "1/1 passed · 1 could not run") {
		t.Errorf("tally line = %q, want the errored one as an error", line)
	}
	rows := stripANSIView(m.assertionsList.View())
	if strings.Count(rows, "✓ passed") != 1 || strings.Count(rows, "! error") != 1 || strings.Count(rows, "allowed") != 2 {
		t.Errorf("want one verdict, one error and two expectations:\n%s", rows)
	}
	if _, card := m.assertionPreview(); !strings.Contains(stripANSIView(card), "! error") || strings.Contains(card, "passed") {
		t.Errorf("want the errored assertion's preview to say error:\n%s", card)
	}
	if got := lipgloss.Height(m.View().Content); got != height {
		t.Errorf("frame is %d rows, was %d", got, height)
	}
}

func TestAssertionRunAllErrorDropsEveryVerdict(t *testing.T) {
	configtest.Isolate(t)

	m := twoPassed(t)
	height, listHeight := lipgloss.Height(m.View().Content), m.assertionsList.Model.Height()
	boom := errors.New("boom")
	next, _ := m.Update(assertTestMsg{storeID: "s", modelID: "m", err: boom,
		results: []assertResult{{errored: true, err: boom}, {}}})
	m = next.(Model)

	if got := tallyLine(m); got == "" || !strings.HasSuffix(got, "1 could not run · 1 not run") || strings.Contains(got, "passed") {
		t.Errorf("tally line = %q, want the errors alone", got)
	}
	rows := stripANSIView(m.assertionsList.View())
	if strings.Contains(rows, "passed") || strings.Count(rows, "! error") != 1 || strings.Count(rows, "not run") != 1 || strings.Count(rows, "allowed") != 2 {
		t.Errorf("want errors and expectations only:\n%s", rows)
	}
	if m.assertSummary != "" {
		t.Errorf("assertSummary = %q, want it cleared", m.assertSummary)
	}
	if got := m.assertionsList.Model.Height(); got != listHeight {
		t.Errorf("list is %d rows, want the tally row kept (%d)", got, listHeight)
	}
	if got := lipgloss.Height(m.View().Content); got != height {
		t.Errorf("frame is %d rows, was %d", got, height)
	}
}

func TestAssertionStaleErrorKeepsVerdicts(t *testing.T) {
	configtest.Isolate(t)

	for name, msg := range map[string]any{
		"one, cancelled": assertOneMsg{storeID: "s", modelID: "m", err: context.Canceled},
		"one, stale":     assertOneMsg{storeID: "s", modelID: "m", gen: -1, err: errors.New("boom")},
		"all, cancelled": assertTestMsg{storeID: "s", modelID: "m", err: context.Canceled},
		"all, stale":     assertTestMsg{storeID: "s", modelID: "m", gen: -1, err: errors.New("boom")},
	} {
		t.Run(name, func(t *testing.T) {
			next, _ := twoPassed(t).Update(msg)
			m := next.(Model)
			if got := stripANSIView(m.assertionsBody()); !strings.Contains(got, "2/2 passed") || strings.Count(got, "✓ passed") != 2 {
				t.Errorf("verdicts changed:\n%s", got)
			}
		})
	}
}

// threeAssertions is the Assertions screen at w by h, with nothing run yet.
func threeAssertions(t *testing.T, w, h int) Model {
	t.Helper()
	m := sizedModel(t, w, h)
	m.section, m.focus, m.storeID, m.modelID, m.assertModelID, m.loading = secAssertions, shell.FocusPanel, "s", "m", "m", false
	m.assertions, m.assertionsLoaded = nil, true
	for _, u := range []string{"user:anne", "user:bob", "user:cy"} {
		m.assertions = append(m.assertions, openfga.Assertion{TupleKey: openfga.CheckRequestTupleKey{User: u, Relation: "viewer", Object: "doc:roadmap"}, Expectation: true})
	}
	m.populateAssertions()
	m.resize()
	return m
}

func TestAssertionRowsFitTheirWidth(t *testing.T) {
	configtest.Isolate(t)
	m := threeAssertions(t, 150, 42)
	for _, size := range [][2]int{{150, 42}, {100, 30}, {80, 24}, {60, 16}} {
		m = sized(t, m, size[0], size[1])
		got := seen(m)
		for _, want := range []string{"user:anne", "viewer", "doc:roadmap", "not run"} {
			if !strings.Contains(got, want) {
				t.Errorf("%v: no %q:\n%s", size, want, got)
			}
		}
		regionAt(t, m, "key:a")
		regionAt(t, m, "key:t")
		if table := m.assertionsList.Model.Width() >= tableMinWidth; table != strings.Contains(got, "Verdict") {
			t.Errorf("%v: table = %v:\n%s", size, table, got)
		}
	}
}

func TestEveryVerdictReadsApartWithoutColourOrGlyphs(t *testing.T) {
	configtest.Isolate(t)
	defer icons.Apply(icons.Current())
	for _, mode := range []icons.Mode{icons.Current(), icons.ModeOff} {
		icons.Apply(mode)
		signs, words := map[string]bool{}, map[string]bool{}
		for _, v := range []verdict{verdictNotRun, verdictRunning, verdictPassed, verdictFailed, verdictError} {
			sign, word, _ := v.look()
			if lipgloss.Width(sign) != 1 {
				t.Errorf("sign %q is not one cell", sign)
			}
			signs[sign], words[word] = true, true
		}
		if len(signs) != 5 || len(words) != 5 {
			t.Errorf("mode %v: %v %v", mode, signs, words)
		}
	}
}

func TestRunningAnAssertionKeepsTheSelectionAndSaysSo(t *testing.T) {
	configtest.Isolate(t)
	m := threeAssertions(t, 150, 42)
	m.assertionsList.SelectIndex(1)
	for k, want := range map[string]int{"enter": 1, "t": 3} {
		ran := feed(t, m, key(k))
		if got := strings.Count(stripANSIView(ran.assertionsList.View()), "running"); got != want {
			t.Errorf("%s: %d rows are running, want %d", k, got, want)
		}
		if ran.assertionsList.Model.Index() != 1 {
			t.Errorf("%s moved the selection", k)
		}
		done := feed(t, ran, assertOneMsg{storeID: "s", modelID: "m", gen: ran.assertGen, idx: 1, result: assertResult{ran: true, expected: true, pass: false}})
		rows := stripANSIView(done.assertionsList.View())
		if strings.Contains(rows, "running") || !strings.Contains(rows, "failed") || done.assertionsList.Model.Index() != 1 {
			t.Errorf("%s: after the answer:\n%s", k, rows)
		}
	}
}

func TestAssertionButtonsActAndDeleteAsks(t *testing.T) {
	configtest.Isolate(t)
	m := threeAssertions(t, 150, 42)
	for _, id := range []string{"key:a", "key:t", "do:action:Run the assertion", "key:w", "key:e", "key:d"} {
		regionAt(t, m, id)
	}
	m = clickID(t, m, "key:d")
	if m.confirm == nil || len(m.assertions) != 3 {
		t.Fatalf("delete must ask first: %v", m.confirm)
	}
}

func TestAssertionCardAndTallyWordEveryVerdict(t *testing.T) {
	configtest.Isolate(t)
	m := threeAssertions(t, 150, 42)
	card := func() string {
		_, c := m.assertionPreview()
		return stripANSIView(c)
	}
	for word, r := range map[string]assertResult{
		"not run": {},
		"passed":  {ran: true, pass: true},
		"failed":  {ran: true, expected: true},
		"error":   {errored: true},
	} {
		m.assertResults = []assertResult{r}
		if got := card(); !strings.Contains(got, word) || strings.Contains(got, "PASS") || strings.Contains(got, "FAIL") {
			t.Errorf("want %q:\n%s", word, got)
		}
	}
	m.beginAssertRun(0)
	if got := card(); !strings.Contains(got, "running") {
		t.Errorf("want running:\n%s", got)
	}
	m.assertRunGen = 0
	m.assertResults = []assertResult{{ran: true, pass: true}, {errored: true}, {}}
	if got := stripANSIView(m.assertTally(80)); !strings.HasSuffix(got, "1/1 passed · 1 could not run · 1 not run") {
		t.Errorf("tally = %q", got)
	}
}
