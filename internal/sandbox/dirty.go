package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"github.com/openfga/openfga/pkg/storage"
)

// dirtyDatastore records whether anything was written through it. It embeds the
// datastore interface so every read passes straight through, and overrides
// each mutating method of storage.OpenFGADatastore (v1.22.1): Write,
// WriteAuthorizationModel, CreateStore, DeleteStore, WriteAssertions. The flag
// is set only after the inner call succeeded, so a rejected write is not a
// change.
type dirtyDatastore struct {
	storage.OpenFGADatastore
	dirty atomic.Bool
	// marker is made by the first change, before that write returns, so a later
	// run knows that a killed session's database holds work. Empty while seeding.
	marker string
	// saved is the session's save path, written into the marker.
	saved string
	// mu is held while the marker is written, so no write returns ahead of it.
	mu     sync.Mutex
	marked bool
}

func (d *dirtyDatastore) changed() {
	d.dirty.Store(true)
	if d.marker != "" {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.marked {
			return
		}
		// Now, so that a directory found missing later really was removed.
		_ = os.MkdirAll(filepath.Dir(d.saved), 0o700)
		// A failed write is tried again at the next change.
		d.marked = os.WriteFile(d.marker, []byte(d.saved+"\n"), 0o600) == nil
	}
}

func (d *dirtyDatastore) Write(ctx context.Context, store string, deletes storage.Deletes, writes storage.Writes, opts ...storage.TupleWriteOption) error {
	err := d.OpenFGADatastore.Write(ctx, store, deletes, writes, opts...)
	if err == nil {
		d.changed()
	}
	return err
}

func (d *dirtyDatastore) WriteAuthorizationModel(ctx context.Context, store string, model *openfgav1.AuthorizationModel) error {
	err := d.OpenFGADatastore.WriteAuthorizationModel(ctx, store, model)
	if err == nil {
		d.changed()
	}
	return err
}

func (d *dirtyDatastore) CreateStore(ctx context.Context, s *openfgav1.Store) (*openfgav1.Store, error) {
	created, err := d.OpenFGADatastore.CreateStore(ctx, s)
	if err == nil {
		d.changed()
	}
	return created, err
}

func (d *dirtyDatastore) DeleteStore(ctx context.Context, id string) error {
	err := d.OpenFGADatastore.DeleteStore(ctx, id)
	if err == nil {
		d.changed()
	}
	return err
}

func (d *dirtyDatastore) WriteAssertions(ctx context.Context, store, modelID string, assertions []*openfgav1.Assertion) error {
	err := d.OpenFGADatastore.WriteAssertions(ctx, store, modelID, assertions)
	if err == nil {
		d.changed()
	}
	return err
}
