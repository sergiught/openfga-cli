package mapping

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/openfga/mapper/language"
	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot/workfile"
	"github.com/sergiught/openfga-cli/internal/output"
)

// catchUpMargin is how far before a copy's first read a stream with no saved
// position starts, so a change made while that read ran is not missed.
const catchUpMargin = 5 * time.Minute

// storeReadMode is the value of --store-read.
type storeReadMode string

const (
	storeReadAuto    storeReadMode = "auto"
	storeReadFull    storeReadMode = "full"
	storeReadChanges storeReadMode = "changes"
)

// storeSide says how the stored side of a drift run was read.
type storeSide struct {
	How    string    // "full", "changes" or "copy"
	At     time.Time // when the read (or the catch-up) began
	Read   int       // tuples or changes read from the store
	Kept   int       // of those, how many the mapping's shapes kept
	Stored int       // tuples in the copy afterwards
	Since  time.Time // for "copy": when the kept copy was first complete
}

// changeTypes is the object types to read the change log for: the distinct
// object types of shapes ("user member organization" → "organization"), or
// [""] when shapes holds "*".
func changeTypes(shapes []string) []string {
	var types []string
	seen := map[string]bool{}
	for _, s := range shapes {
		if s == "*" {
			return []string{""}
		}
		f := strings.Fields(s)
		if len(f) == 0 || seen[f[len(f)-1]] {
			continue
		}
		seen[f[len(f)-1]] = true
		types = append(types, f[len(f)-1])
	}
	return types
}

// lacking is the shapes of want that saved does not hold; a saved "*" holds all.
func lacking(want, saved []string) []string {
	if slices.Contains(saved, "*") {
		return nil
	}
	var out []string
	for _, w := range want {
		if !slices.Contains(saved, w) {
			out = append(out, w)
		}
	}
	return out
}

// readStoreSide fills wf's store copy for a drift run and marks it complete.
// A complete copy is caught up from the change log unless the mode or the
// mapping's shapes call for a whole-store read. progress is told the unit being
// counted ("tuples" or "changes") and how many were read.
func readStoreSide(ctx context.Context, cmd *cobra.Command, cl storeClient, wf *workfile.File, doc *mapping.Document,
	mode storeReadMode, progress func(unit string, read int)) (storeSide, error) {
	shapes := writtenShapes(doc)
	if began, ok := wf.StoreComplete(); ok {
		var newShapes []string
		if mode != storeReadFull {
			newShapes = lacking(shapes, strings.Split(wf.Recall(storeWritesKey), "\n"))
		}
		switch {
		case mode == storeReadFull:
		case len(newShapes) > 0 && mode == storeReadAuto:
			output.Notef(cmd.ErrOrStderr(), "the mapping now writes %s, which the kept copy lacks; reading the whole store", shapeName(newShapes[0]))
		default:
			side, err := catchUp(ctx, cl, wf, doc, shapes, newShapes, began, progress)
			if !errors.Is(err, errChangesRefused) {
				return side, err
			}
			if mode == storeReadChanges {
				return side, clierr.WithHint("to read the whole store instead: "+nextCommand(cmd, []string{"store-read full"}, []string{"store-read"}), err)
			}
			output.Notef(cmd.ErrOrStderr(), "the store refused the saved change-log position (%s); reading the whole store",
				strings.TrimPrefix(err.Error(), errChangesRefused.Error()+": "))
		}
		if err := wf.ResetStore(ctx); err != nil {
			return storeSide{}, workErr(wf.Path(), err)
		}
	}
	side := storeSide{At: now()}
	var err error
	switch mode {
	case storeReadChanges:
		side.How = "changes"
		streams := []changeStream{}
		for _, t := range changeTypes(shapes) {
			streams = append(streams, changeStream{Type: t})
		}
		side.Read, side.Kept, err = cl.ReadChanges(ctx, streams, snapshot.Writes(doc), applyTo(ctx, wf),
			func(read, _ int) { progress("changes", read) })
	default: // auto and full: no kept copy to build on
		side.How = "full"
		_, side.Read, err = cl.ReadKept(ctx, snapshot.Writes(doc), func(ts []language.Tuple) error {
			side.Kept += len(ts)
			return workErr(wf.Path(), wf.AddStore(ctx, ts))
		}, func(read, _ int) { progress("tuples", read) })
	}
	if err != nil {
		return side, err
	}
	if side.Stored, err = wf.StoreCount(); err != nil {
		return side, workErr(wf.Path(), err)
	}
	total := side.Read
	if side.How == "changes" {
		total = side.Stored
	}
	return side, finishStoreSide(wf, doc, side.At, side.At, total)
}

func applyTo(ctx context.Context, wf *workfile.File) func(string, []workfile.Change, string) error {
	return func(objectType string, page []workfile.Change, token string) error {
		return workErr(wf.Path(), wf.ApplyChanges(ctx, objectType, page, token))
	}
}

// finishStoreSide saves what the run knows about the copy it just filled and
// marks it complete, with began as the start of the read that first filled it.
func finishStoreSide(wf *workfile.File, doc *mapping.Document, at, began time.Time, total int) error {
	if err := wf.MarkStoreRead(at, total, 0); err != nil {
		return workErr(wf.Path(), err)
	}
	if err := wf.Remember(storeWritesKey, strings.Join(writtenShapes(doc), "\n")); err != nil {
		return workErr(wf.Path(), err)
	}
	if err := wf.Remember(storeBeforeProvider, "1"); err != nil {
		return workErr(wf.Path(), err)
	}
	return workErr(wf.Path(), wf.MarkStoreComplete(began))
}

// catchUp reads the change log from where wf's copy left off: a stream per
// object type, from its saved position, or from five minutes before the copy
// was first read when it has none. The types of newShapes start from the
// beginning of the log, which is correct as the log is ordered.
func catchUp(ctx context.Context, cl storeClient, wf *workfile.File, doc *mapping.Document, shapes, newShapes []string,
	began time.Time, progress func(unit string, read int)) (storeSide, error) {
	side := storeSide{How: "copy", At: now(), Since: began}
	fresh := map[string]bool{}
	for _, t := range changeTypes(newShapes) {
		fresh[t] = true
	}
	var streams []changeStream
	for _, t := range changeTypes(shapes) {
		st := changeStream{Type: t}
		switch pos := wf.Position(t); {
		case fresh[t]:
		case pos != "":
			st.Token = pos
		default:
			st.Start = began.Add(-catchUpMargin)
		}
		streams = append(streams, st)
	}
	var err error
	side.Read, side.Kept, err = cl.ReadChanges(ctx, streams, snapshot.Writes(doc), applyTo(ctx, wf),
		func(read, _ int) { progress("changes", read) })
	if err != nil {
		return side, err
	}
	if side.Stored, err = wf.StoreCount(); err != nil {
		return side, workErr(wf.Path(), err)
	}
	return side, finishStoreSide(wf, doc, side.At, began, side.Stored)
}
