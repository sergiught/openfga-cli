package modeltest

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"github.com/openfga/openfga/pkg/storage"
)

// slowDatastore takes longer over a list's first read than OpenFGA's default
// time limit for a list, which is 3 seconds.
type slowDatastore struct{ storage.OpenFGADatastore }

func (d slowDatastore) ReadStartingWithUser(ctx context.Context, store string, filter storage.ReadStartingWithUserFilter, opts storage.ReadStartingWithUserOptions) (storage.TupleIterator, error) {
	time.Sleep(5 * time.Second)
	return d.OpenFGADatastore.ReadStartingWithUser(ctx, store, filter, opts)
}

func (d slowDatastore) Read(ctx context.Context, store string, filter storage.ReadFilter, opts storage.ReadOptions) (storage.TupleIterator, error) {
	time.Sleep(5 * time.Second)
	return d.OpenFGADatastore.Read(ctx, store, filter, opts)
}

// The server answers a list that ran out of time with what it found so far and
// no error, which a test would report as a wrong answer.
func TestASlowListIsNeverCutShort(t *testing.T) {
	lm, err := LoadModel(filepath.Join("testdata", "docs", "model.fga"))
	if err != nil {
		t.Fatal(err)
	}
	lists := map[string]func(context.Context, Engine, Scope) ([]string, error){
		"objects": func(ctx context.Context, eng Engine, s Scope) ([]string, error) {
			return eng.ListObjects(ctx, s, ListObjectsReq{User: "user:anne", Relation: "viewer", Type: "document"})
		},
		"users": func(ctx context.Context, eng Engine, s Scope) ([]string, error) {
			return eng.ListUsers(ctx, s, ListUsersReq{Object: "document:1", Relation: "viewer", Filters: []ListUsersFilter{{Type: "user"}}})
		},
	}
	for name, list := range lists {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				eng, err := newEmbeddedEngine(nil, func(ds storage.OpenFGADatastore) storage.OpenFGADatastore { return slowDatastore{ds} })
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = eng.Close() }()
				scope, err := setupScope(t, eng, lm.Proto, []*openfgav1.TupleKey{{User: "user:anne", Relation: "owner", Object: "document:1"}})
				if err != nil {
					t.Fatal(err)
				}

				got, err := list(context.Background(), eng, scope)
				if err != nil || len(got) != 1 {
					t.Errorf("no time limit: got %v, %v, want one result", got, err)
				}

				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				if got, err := list(ctx, eng, scope); !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("out of time: got %v, %v, want a deadline error", got, err)
				}
			})
		})
	}
}
