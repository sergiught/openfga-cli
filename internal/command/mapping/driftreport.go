package mapping

import (
	"fmt"
	"io"
	"time"
	"unicode/utf8"

	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
	"github.com/sergiught/openfga-cli/internal/output"
)

// renderDrift prints the human report: when the store was read, the snapshot
// header, each kind of drift with its tuples, and what was not checked.
// how says how the stored side was read ("" for a read that is not described)
// and conf what the confirm step did (nil when nothing differed).
func renderDrift(w io.Writer, run *snapshotRun, storeLabel string, how string, storeReadAt time.Time, stored, objects int, afterProvider bool, desired snapshot.Tuples, diff snapshot.DiffLists, notChecked []snapshot.NotChecked, conf *confirmOut) error {
	if !output.Plain {
		return renderDriftReport(w, run, storeLabel, how, storeReadAt, stored, objects, afterProvider, desired, diff, notChecked, conf)
	}
	label := output.SanitizeField(run.Provider.Label())
	// The store line follows the provider header when the store was read after
	// the provider, and is left out when it was not read at all.
	if !afterProvider {
		storeReadLine(w, run, storeLabel, how, storeReadAt, stored, 0)
	}
	snapshotHeader(w, run.Provider.Label(), run.Result, run.Since)
	if afterProvider && !storeReadAt.IsZero() {
		storeReadLine(w, run, storeLabel, how, storeReadAt, stored, objects)
	}

	// A stale tuple is shown as the delete it would become.
	stale := deleting{diff.Stale}
	if err := renderSections(w, []tupleSection{
		{"missing", "in " + label + ", not in the store", diff.Missing, nil},
		{"changed", "condition differs", diff.Changed, diff.Was},
		{"stale", "in the store, not in " + label, stale, nil},
	}); err != nil {
		return err
	}

	if err := renderNotChecked(w, notChecked); err != nil {
		return err
	}
	for i, n := range driftNotes(how, conf) {
		if i == 0 {
			_, _ = fmt.Fprintln(w)
		}
		if _, err := fmt.Fprintln(w, n); err != nil {
			return err
		}
	}
	return nil
}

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

// driftNotes are the lines under the report about how the stored side was read
// and what the confirm step did.
func driftNotes(how string, conf *confirmOut) []string {
	var notes []string
	if how == "changes" || how == "copy" {
		line := "The change log can be about 2 minutes behind the store."
		if conf != nil && conf.Ran {
			line += " Each difference below was read again just now."
		}
		notes = append(notes, line)
	}
	if conf != nil && conf.Ran && conf.Dropped > 0 {
		was, is := "were", "are"
		if conf.Dropped == 1 {
			was, is = "was", "is"
		}
		notes = append(notes, fmt.Sprintf("%s %s gone when read again and %s not listed.", mapping.Plural(conf.Dropped, "difference"), was, is))
	}
	if conf != nil && !conf.Ran {
		notes = append(notes, "More than "+thousands(confirmLimit)+" differences: they were not read again, so some may already be fixed in the store.")
	}
	return notes
}

// deleting reads a list of tuples as the deletes they would become.
type deleting struct{ snapshot.Tuples }

func (d deleting) Each(fn func(language.Tuple) error) error {
	return d.Tuples.Each(func(t language.Tuple) error {
		t.Action = language.ActionDelete
		return fn(t)
	})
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
