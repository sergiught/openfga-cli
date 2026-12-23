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
)

// tallyLine is the row over the assertions list, without the detail beside it.
func tallyLine(m Model) string {
	line, _, _ := strings.Cut(stripANSIView(m.assertionsBody()), "\n")
	w, _ := m.contentSize()
	return strings.TrimRight(ansi.Truncate(line, m.listWidth(w), ""), " ")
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
		for _, want := range []string{"No assertions yet", "An assertion is a check with an expected answer.", "a  add an assertion"} {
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
	if got := stripANSIView(m.assertionsBody()); !strings.Contains(got, "2/2 passed") || strings.Count(got, "PASS ·") != 2 {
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
	if !strings.HasSuffix(line, "1/1 passed · 1 not run") {
		t.Errorf("tally line = %q, want the errored one as not run", line)
	}
	rows := stripANSIView(m.assertionsList.View())
	if strings.Count(rows, "PASS ·") != 1 || strings.Count(rows, "expect allowed") != 2 {
		t.Errorf("want one verdict and two expectations:\n%s", rows)
	}
	if _, card := m.assertionPreview(); strings.Contains(card, "Result") {
		t.Errorf("the errored assertion's preview still has a result:\n%s", card)
	}
	if got := lipgloss.Height(m.View().Content); got != height {
		t.Errorf("frame is %d rows, was %d", got, height)
	}
}

func TestAssertionRunAllErrorDropsEveryVerdict(t *testing.T) {
	configtest.Isolate(t)

	m := twoPassed(t)
	height, listHeight := lipgloss.Height(m.View().Content), m.assertionsList.Model.Height()
	next, _ := m.Update(assertTestMsg{storeID: "s", modelID: "m", err: errors.New("boom")})
	m = next.(Model)

	if got := stripANSIView(m.assertionsBody()); strings.Contains(got, "passed") || strings.Contains(got, "not run") {
		t.Errorf("a tally is still drawn:\n%s", got)
	}
	rows := stripANSIView(m.assertionsList.View())
	if strings.Contains(rows, "PASS") || strings.Count(rows, "expect allowed") != 2 {
		t.Errorf("want expectations only:\n%s", rows)
	}
	if m.assertSummary != "" {
		t.Errorf("assertSummary = %q, want it cleared", m.assertSummary)
	}
	if got := m.assertionsList.Model.Height(); got != listHeight+1 {
		t.Errorf("list is %d rows, want the tally row back (%d)", got, listHeight+1)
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
			if got := stripANSIView(m.assertionsBody()); !strings.Contains(got, "2/2 passed") || strings.Count(got, "PASS ·") != 2 {
				t.Errorf("verdicts changed:\n%s", got)
			}
		})
	}
}
