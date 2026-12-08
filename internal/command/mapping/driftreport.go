package mapping

import (
	"fmt"
	"io"
	"time"
	"unicode/utf8"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
	"github.com/sergiught/openfga-cli/internal/output"
)

// storeHowText is what ends the store line for a store read from the change log.
func storeHowText(how string) string {
	switch how {
	case "changes":
		return "from the change log"
	case "copy":
		return "kept copy, caught up from the change log"
	}
	return ""
}

// renderNotChecked prints the plain NOT CHECKED block, nothing when empty.
func renderNotChecked(w io.Writer, notChecked []snapshot.NotChecked) error {
	if len(notChecked) == 0 {
		return nil
	}
	width := 0
	for _, n := range notChecked {
		width = max(width, utf8.RuneCountInString(n.Rule))
	}
	_, _ = fmt.Fprintf(w, "\nnot checked\n")
	for _, n := range notChecked {
		if _, err := fmt.Fprintf(w, "  %-*s  %s\n", width, output.SanitizeField(n.Rule), output.SanitizeField(n.Reason)); err != nil {
			return err
		}
	}
	return nil
}

// storeReadLine prints when the store was read and how many tuples it held.
// A nonzero objects means only those objects were read, so the count is of the
// tuples they held.
func storeReadLine(w io.Writer, run *snapshotRun, storeLabel, how string, storeReadAt time.Time, stored, objects int) {
	layout := snapshotLayout(run.Result)
	if storeReadAt.UTC().Format(time.DateOnly) != run.Result.FinishedAt.UTC().Format(time.DateOnly) {
		layout = dateClockLayout // the store was read on another day than the provider finished
	}
	count := mapping.Plural(stored, "tuple")
	if objects > 0 {
		count += " on " + mapping.Plural(objects, "object")
	}
	line := fmt.Sprintf("store read  %s UTC  %s  %s", storeReadAt.UTC().Format(layout), count, output.SanitizeField(storeLabel))
	if t := storeHowText(how); t != "" {
		line += " · " + t
	}
	_, _ = fmt.Fprintln(w, line)
}

// tupleSection is one named list of tuples in a report.
type tupleSection struct {
	name, what string
	tuples     snapshot.Tuples
	// was, when set, is the stored version of each tuple, parallel to tuples.
	was snapshot.Tuples
}

// renderSections prints each non-empty section after a blank line.
func renderSections(w io.Writer, sections []tupleSection) error {
	for _, s := range sections {
		if count(s.tuples) == 0 {
			continue
		}
		if _, err := fmt.Fprintf(w, "\n%-7s  %s\n", s.name, s.what); err != nil {
			return err
		}
		if err := renderTuples(w, s.tuples, s.was); err != nil {
			return err
		}
	}
	return nil
}
