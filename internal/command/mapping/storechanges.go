package mapping

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/openfga/mapper/language"
	"github.com/sergiught/go-openfga/openfga"
	"golang.org/x/sync/errgroup"

	"github.com/sergiught/openfga-cli/internal/mapping/snapshot/workfile"
)

// changeStream is where one object type's change log is read from. A Token
// wins over Start; with neither the stream starts at the beginning. Type ""
// reads every object type.
type changeStream struct {
	Type  string
	Token string
	Start time.Time
}

// errChangesRefused reports a server that refused a stream's first request
// (a saved token or a start time it does not accept).
var errChangesRefused = errors.New("the store refused the change-log position")

// ReadChanges reads every stream to its end, all streams at once (at most
// storeWorkers at a time). Each page's changes that keep accepts go to apply
// with the stream's type and the token the server returned; apply is called
// for every page, also when nothing is kept, and never concurrently. It
// returns how many changes it read and how many it kept.
//
// A stream ends as Tuples.ChangesAll does: a page with no changes, an empty
// token, or the token that was sent.
func (s storeClient) ReadChanges(ctx context.Context, streams []changeStream, keep func(language.Tuple) bool,
	apply func(objectType string, page []workfile.Change, token string) error,
	progress func(read, kept int)) (read, kept int, err error) {
	var (
		mu     sync.Mutex // also orders apply and progress, and the counters
		failed bool
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(storeWorkers)
	for _, st := range streams {
		if gctx.Err() != nil {
			break
		}
		g.Go(func() error {
			opts := &openfga.ReadChangesOptions{Type: st.Type, PageSize: readPageSize, ContinuationToken: st.Token}
			if st.Token == "" && !st.Start.IsZero() {
				opts.StartTime = st.Start.UTC().Format(time.RFC3339Nano)
			}
			for first := true; ; first = false {
				resp, err := s.cl.Tuples.ReadChanges(gctx, opts)
				if err != nil {
					var verr *openfga.ValidationError
					if first && errors.As(err, &verr) {
						return fmt.Errorf("%w: %s", errChangesRefused, verr.Message)
					}
					return err
				}
				page := make([]workfile.Change, 0, len(resp.Changes))
				for _, c := range resp.Changes {
					if t := toTuple(openfga.Tuple{Key: c.TupleKey}); keep(t) {
						page = append(page, workfile.Change{Tuple: t, Delete: c.Operation == "TUPLE_OPERATION_DELETE"})
					}
				}
				mu.Lock()
				if failed {
					mu.Unlock()
					return gctx.Err()
				}
				read += len(resp.Changes)
				kept += len(page)
				err = apply(st.Type, page, resp.ContinuationToken)
				if err != nil {
					failed = true
				} else if progress != nil {
					progress(read, kept)
				}
				mu.Unlock()
				if err != nil {
					return err
				}
				if len(resp.Changes) == 0 || resp.ContinuationToken == "" || resp.ContinuationToken == opts.ContinuationToken {
					return nil
				}
				opts.ContinuationToken, opts.StartTime = resp.ContinuationToken, ""
			}
		})
	}
	err = g.Wait()
	// A canceled context ends the reads either without any failing or with one
	// failing on the connection the cancel closed; either way the run was
	// canceled, and what was read so far is only part of the changes.
	if cerr := ctx.Err(); cerr != nil {
		return 0, 0, cerr
	}
	if err != nil {
		return 0, 0, err
	}
	return read, kept, nil
}
