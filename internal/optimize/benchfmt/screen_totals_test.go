package benchfmt

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/optimize/bench"
)

// The playground's card never names two totals without saying why they differ.
func TestScreenSummaryExplainsItsTotals(t *testing.T) {
	compared := func(checks, probes, unstable int) *bench.Result {
		r := &bench.Result{Probes: probes, Unstable: make([]bench.Mismatch, unstable)}
		for range checks {
			r.Checks = append(r.Checks, bench.CheckResult{After: &bench.Metrics{}})
		}
		return r
	}
	for _, c := range []struct {
		name          string
		r             *bench.Result
		width         int
		head, answers string
	}{
		{"room", compared(117, 360, 0), 51, "· 117 checks", "all 117 checks and 360 more unchanged"},
		{"narrow", compared(117, 360, 0), 40, "· 117 timed checks", "all 477 answers unchanged"},
		{"unstable", compared(117, 360, 2), 60, "· 117 timed checks", "475 unchanged"},
		{"no more than the checks", compared(117, 0, 0), 60, "· 117 checks", "all 117 answers unchanged"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := ansi.Strip(strings.Join(ScreenSummary(c.r, c.width), "\n"))
			head, _, _ := strings.Cut(out, "\n")
			if !strings.Contains(head, c.head) || !strings.Contains(out, "Answers     "+c.answers+"\n") && !strings.HasSuffix(out, "Answers     "+c.answers) {
				t.Errorf("want %q and %q in:\n%s", c.head, c.answers, out)
			}
		})
	}
}
