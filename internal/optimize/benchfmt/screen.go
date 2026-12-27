package benchfmt

import (
	"fmt"
	"strings"

	"github.com/sergiught/openfga-cli/internal/optimize/bench"
	"github.com/sergiught/openfga-cli/internal/style"
)

// The playground says the report in words for someone who does not know the
// engine. The plain commands keep Totals and Summary.

// UnstableNote says that the model itself does not always answer the same.
const UnstableNote = "Some answers differ from run to run."

// SourceLabel says where a benchmark's tuples came from.
func SourceLabel(source string) string {
	if source == "synthesis" {
		return "made-up data"
	}
	return source
}

// ScreenSummary is Summary for the playground.
func ScreenSummary(r *bench.Result) []string {
	head := header(r)
	head[1] = SourceLabel(r.Source)
	lines := []string{style.Heading.Render(strings.Join(head, " · "))}
	lines = append(lines, ScreenTotals(r)...)
	if len(r.Unstable) > 0 {
		lines = append(lines, style.Faint.Render(UnstableNote))
	}
	return append(lines, Unexercised(r)...)
}

// ScreenTotals is Totals for the playground. A comparison folds the figures
// that are zero before and after into one line.
func ScreenTotals(r *bench.Result) []string {
	t := r.Totals
	if len(r.Checks) > 0 && r.Checks[0].After == nil {
		subs := Dispatch(t.DenyDispatchesBefore) + " sub-check"
		if t.DenyDispatchesBefore != 1 {
			subs += "s"
		}
		return []string{"  Denied checks  " + Plural(int(t.DenyReadsBefore), "read") + " · " + subs}
	}
	lines := []string{"  Denied checks"}
	figures := []struct {
		label         string
		before, after float64
	}{
		{"Reads", float64(t.DenyReadsBefore), float64(t.DenyReadsAfter)},
		{"Sub-checks", t.DenyDispatchesBefore, t.DenyDispatchesAfter},
	}
	var wb, wa int
	for _, f := range figures {
		wb, wa = max(wb, len(Dispatch(f.before))), max(wa, len(Dispatch(f.after)))
	}
	same := 0
	for _, f := range figures {
		if f.before == 0 && f.after == 0 {
			same++
			continue
		}
		lines = append(lines, fmt.Sprintf("   %-11s", f.label)+change(Dispatch(f.before), Dispatch(f.after), wb, wa, f.before, f.after))
	}
	if same > 0 {
		lines = append(lines, "   "+Plural(same, "figure")+" without a change")
	}
	return append(lines, "  Answers     "+screenAnswers(r))
}

// screenAnswers is answersLabel without its words for the engine's parts;
// unstable answers get a sentence of their own, UnstableNote.
func screenAnswers(r *bench.Result) string {
	compared := len(r.Checks) + r.Probes
	switch {
	case compared == 0:
		return style.Failure.Render("none compared")
	case len(r.Mismatches) > 0:
		return style.Failure.Render(fmt.Sprintf("%d changed", len(r.Mismatches)))
	case len(r.Unstable) > 0:
		return fmt.Sprintf("%d unchanged", compared-len(r.Unstable))
	}
	return fmt.Sprintf("all %d unchanged", compared)
}
