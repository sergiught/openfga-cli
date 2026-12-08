package mapping

import (
	"context"
	"sync"

	"github.com/openfga/mapper/language"
	"golang.org/x/sync/errgroup"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot/workfile"
)

// confirmLimit is the most differences the confirm step re-reads.
const confirmLimit = 1000

// confirmation is the outcome of the confirm step.
type confirmation struct {
	Ran     bool // false when there were more than confirmLimit differences, or none
	Checked int  // differences re-read
	Dropped int  // differences the second comparison no longer holds
}

// confirmDiff re-reads every missing, changed and stale tuple by its full key
// (user, relation, object), storeWorkers at a time, corrects the store copy
// with what the store answers (nothing: remove the tuple; a tuple: replace
// it, condition included) and compares again. It returns the second counts.
func confirmDiff(ctx context.Context, cl storeClient, wf *workfile.File, owned []mapping.Shape,
	contested []snapshot.Contested, first workfile.Counts) (workfile.Counts, confirmation, error) {
	total := first.Missing + first.Changed + first.Stale
	if total == 0 || total > confirmLimit {
		return first, confirmation{}, nil
	}
	var keys []language.Tuple
	for _, kind := range []workfile.DiffKind{workfile.Missing, workfile.Changed, workfile.Stale} {
		err := wf.DiffRows(ctx, kind, func(t, _ language.Tuple) error {
			keys = append(keys, t)
			return nil
		})
		if err != nil {
			return first, confirmation{}, workErr(wf.Path(), err)
		}
	}
	var (
		mu     sync.Mutex
		put    []language.Tuple
		remove []string
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(storeWorkers)
	for _, k := range keys {
		g.Go(func() error {
			got, err := cl.ReadTuples(gctx, language.TupleFilter{User: k.User, Relation: k.Relation, Object: k.Object})
			if err != nil {
				return err
			}
			mu.Lock()
			defer mu.Unlock()
			if len(got) == 0 {
				remove = append(remove, snapshot.Identity(k))
			} else {
				put = append(put, got[0])
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return first, confirmation{}, err
	}
	if err := wf.CorrectStore(ctx, put, remove); err != nil {
		return first, confirmation{}, workErr(wf.Path(), err)
	}
	second, err := wf.Compare(ctx, owned, contested)
	if err != nil {
		return first, confirmation{}, workErr(wf.Path(), err)
	}
	dropped := total - (second.Missing + second.Changed + second.Stale)
	return second, confirmation{Ran: true, Checked: len(keys), Dropped: max(0, dropped)}, nil
}
