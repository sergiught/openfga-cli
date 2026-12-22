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
