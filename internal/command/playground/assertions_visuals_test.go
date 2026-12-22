package playground

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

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

			line, _, _ := strings.Cut(stripANSIView(m.assertionsBody()), "\n")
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

	// At 80 columns the pane is narrower than the sentence, which is cut; the key
	// hint under it stays whole.
	for _, tc := range []struct {
		w, h     int
		sentence string
	}{
		{80, 24, "An assertion is a check saved with the answer"},
		{120, 30, "An assertion is a check saved with the answer you expect."},
	} {
		m := sizedModel(t, tc.w, tc.h)
		m.section, m.storeID, m.assertions, m.loading = secAssertions, "s", nil, false

		got := stripANSIView(m.assertionsBody())
		for _, want := range []string{"No assertions yet", tc.sentence, "add an assertion"} {
			if !strings.Contains(got, want) {
				t.Errorf("%dx%d: missing %q:\n%s", tc.w, tc.h, want, got)
			}
		}
		if w, _ := m.contentSize(); lipgloss.Width(got) > w {
			t.Errorf("%dx%d: %d columns wide, pane is %d", tc.w, tc.h, lipgloss.Width(got), w)
		}
	}
}
