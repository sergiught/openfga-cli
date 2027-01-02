package playground

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/sergiught/go-openfga/openfga"
)

// changesRequestCap bounds what opening a store costs against its rate limit,
// however long its history is.
const (
	changesRequestCap = 30
	changesPageSize   = 100
)

// feedKind says how a changeFeed's rows relate to the whole history.
type feedKind int

const (
	feedExact  feedKind = iota // the whole feed
	feedLatest                 // the newest changes, with nothing newer left out
	feedRecent                 // close to the newest, but newer ones may exist
	feedOldest                 // the first changes: the search for newer ones found none
)

type changeFeed struct {
	changes []openfga.TupleChange // newest first, at most keep
	kind    feedKind
}

// changesReader is one ReadChanges request.
type changesReader func(ctx context.Context, opts *openfga.ReadChangesOptions) (*openfga.ReadChangesResponse, error)

func storeChangesReader(cl *openfga.Client, storeID string) changesReader {
	return func(ctx context.Context, opts *openfga.ReadChangesOptions) (*openfga.ReadChangesResponse, error) {
		return cl.Tuples.ReadChanges(ctx, opts, openfga.WithStore(storeID))
	}
}

// readLatestChanges finds up to keep of the newest changes in at most budget
// requests. The feed only reads forwards, so beyond a small history it looks
// for a time window ending now that holds between keep/2 and keep changes.
func readLatestChanges(ctx context.Context, read changesReader, now time.Time, keep, budget int) (changeFeed, error) {
	requests := 0
	// walk reads from start until the feed is drained, the budget is spent, or
	// enough says so after a full page. A short page is followed up, since only
	// an empty one proves the end.
	walk := func(start time.Time, enough func([]openfga.TupleChange) bool) (rows []openfga.TupleChange, drained bool, err error) {
		opts := openfga.ReadChangesOptions{PageSize: changesPageSize}
		if !start.IsZero() {
			opts.StartTime = start.UTC().Format(time.RFC3339Nano)
		}
		for requests < budget {
			requests++
			page, err := read(ctx, &opts)
			if err != nil {
				return rows, false, err
			}
			rows = append(rows, page.Changes...)
			if len(page.Changes) == 0 || page.ContinuationToken == "" || page.ContinuationToken == opts.ContinuationToken {
				return rows, true, nil
			}
			if len(page.Changes) >= changesPageSize && enough(rows) {
				break
			}
			opts.ContinuationToken = page.ContinuationToken
		}
		return rows, false, nil
	}

	first, drained, err := walk(time.Time{}, func(rows []openfga.TupleChange) bool { return len(rows) > keep })
	if err != nil {
		return changeFeed{}, err
	}
	if drained {
		kind := feedExact
		if len(first) > keep {
			kind = feedLatest
		}
		return changeFeed{changes: newestFirst(first, keep), kind: kind}, nil
	}
	oldest := changeFeed{changes: newestFirst(first[:min(keep, len(first))], keep), kind: feedOldest}
	if len(first) <= keep {
		return oldest, nil // the budget ran out before there was anything to narrow
	}

	// At least keep changes follow lo, and nothing is known to follow hi.
	lo, hi := first[len(first)-1-keep].Timestamp, now
	windows := []time.Duration{time.Hour, 24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour, 365 * 24 * time.Hour}
	var best, recent []openfga.TupleChange
	few := false    // the last window held too few
	failed := false // a read went wrong, so no more are sent
	// span is how long a page of changes takes from lo on.
	span := first[len(first)-1].Timestamp.Sub(lo)
	// The rest of the budget is kept for reading on from lo, see below.
	for hi.Sub(lo) >= time.Millisecond && requests < budget*2/3 {
		ahead := hi.Sub(lo) / 2
		if few {
			// A bulk load puts thousands of changes within moments of lo, and
			// halving days would take too long to get there. The pace at lo
			// says how long such a moment is.
			pace := float64(max(span, time.Millisecond))
			ahead = min(ahead, time.Duration(math.Sqrt(pace*float64(hi.Sub(lo)))))
		}
		t := lo.Add(ahead)
		for len(windows) > 0 {
			w := now.Add(-windows[0])
			windows = windows[1:]
			if w.After(lo) && w.Before(hi) {
				t = w
				break
			}
		}
		// A window with more than a page is only worth finishing while the
		// pages so far have covered at least half of the way to hi, past which
		// too little is known to follow to matter.
		half := hi.Sub(t) / 2
		rows, drained, err := walk(t, func(rows []openfga.TupleChange) bool {
			return len(rows) > keep || rows[len(rows)-1].Timestamp.Sub(t) < half
		})
		if err != nil && ctx.Err() != nil {
			return changeFeed{}, err
		}
		if len(rows) > 0 && rows[0].Timestamp.Before(t.Add(-time.Second)) {
			return oldest, nil // the server ignores the start time
		}
		// A start time ahead of the server's clock is refused: nothing is there.
		var invalid *openfga.ValidationError
		if len(rows) == 0 && errors.As(err, &invalid) {
			drained, err = true, nil
		}
		switch {
		case drained:
			hi, few = t, true
			if len(rows) > 0 {
				best = newestFirst(rows, keep)
			}
		case len(rows) > 0:
			// Too many changes follow it, and the first of them may be much later.
			lo, few = rows[0].Timestamp, false
			if lo.Before(t) {
				lo = t
			}
			span = rows[min(len(rows), changesPageSize)-1].Timestamp.Sub(lo)
			recent = newestFirst(rows, min(keep, changesPageSize))
		}
		failed = err != nil
		if failed || (drained && len(rows) >= keep/2) {
			break
		}
	}
	// The changes that follow lo may be too close together to part, as after a
	// bulk load. Reading all of them finds the newest, if they are not too many.
	if !failed && len(best) < keep/2 {
		rows, drained, err := walk(lo, func([]openfga.TupleChange) bool { return false })
		if err != nil && ctx.Err() != nil {
			return changeFeed{}, err
		}
		if drained {
			best = newestFirst(rows, keep)
		}
	}
	switch {
	case len(best) > 0:
		return changeFeed{changes: best, kind: feedLatest}, nil
	case len(recent) > 0:
		return changeFeed{changes: recent, kind: feedRecent}, nil
	}
	return oldest, nil
}

// newestFirst copies the last n of rows, which are oldest first, and reverses them.
func newestFirst(rows []openfga.TupleChange, n int) []openfga.TupleChange {
	out := slices.Clone(rows[max(0, len(rows)-n):])
	slices.Reverse(out)
	return out
}
