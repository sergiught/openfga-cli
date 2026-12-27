package benchfmt

import (
	"cmp"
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

// answersHead starts the line of the playground's totals about the answers.
const answersHead = "  Answers     "

// ScreenSummary is Summary for the playground, for lines of width columns.
func ScreenSummary(r *bench.Result, width int) []string {
	head := header(r)
	head[1] = SourceLabel(r.Source)
	// More answers than checks were compared: where the Answers line does not
	// say so, the heading says what its own count is of.
	if r.Probes > 0 && checksAndMore(r, width) == "" {
		head[3] = Plural(len(r.Checks), "timed check")
	}
	lines := []string{style.Heading.Render(strings.Join(head, " · "))}
	lines = append(lines, ScreenTotals(r, width)...)
	if len(r.Unstable) > 0 {
		lines = append(lines, style.Faint.Render(UnstableNote))
	}
	return append(lines, Unexercised(r)...)
}

// ScreenTotals is Totals for the playground. A comparison folds the figures
// that are zero before and after into one line.
func ScreenTotals(r *bench.Result, width int) []string {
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
	return append(lines, answersHead+screenAnswers(r, width))
}

// screenAnswers is answersLabel without its words for the engine's parts;
// unstable answers get a sentence of their own, UnstableNote.
func screenAnswers(r *bench.Result, width int) string {
	all := "all " + Plural(len(r.Checks)+r.Probes, "answer") + " unchanged"
	return answers(r, cmp.Or(checksAndMore(r, width), all))
}

// checksAndMore says that every answer is unchanged in a way that also names
// the checks counted above it. It is "" when there is nothing more than the
// checks, not every answer is unchanged, or the line has no room for it.
func checksAndMore(r *bench.Result, width int) string {
	if r.Probes == 0 || len(r.Mismatches) > 0 || len(r.Unstable) > 0 {
		return ""
	}
	said := fmt.Sprintf("all %s and %d more unchanged", Plural(len(r.Checks), "check"), r.Probes)
	if len(answersHead)+len(said) > width {
		return ""
	}
	return said
}
