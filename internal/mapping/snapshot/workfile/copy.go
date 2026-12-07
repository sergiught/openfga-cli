package workfile

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"time"

	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
)

// Keys in kv that hold the store copy's bookkeeping. Every key that starts
// with kvStorePrefix survives Adopt; the run-specific mark MarkStoreRead saves
// does not start with it.
const (
	kvStorePrefix   = "store."
	kvStoreComplete = "store.complete"
	kvStoreBegan    = "store.began"
	kvPositionKey   = "store.position."
)

// Change is one change-log entry for the store copy.
type Change struct {
	Tuple  language.Tuple
	Delete bool
}

// ErrNoCopy reports a file that holds no reusable store copy.
var ErrNoCopy = errors.New("no reusable store copy")

// ErrIncomplete and ErrOtherStore say why Adopt found no reusable copy in a work
// file it could read: the copy was never completed, or is of another store.
var (
	ErrIncomplete = errors.New("holds no complete store copy")
	ErrOtherStore = errors.New("another store")
)

// ApplyChanges applies page to the store copy in order (a write replaces the
// tuple, a delete removes it) and saves token as objectType's position, all in
// one transaction. An empty token leaves the saved position as it is.
func (f *File) ApplyChanges(ctx context.Context, objectType string, page []Change, token string) error {
	err := f.inTx(ctx, func(q dbtx) error {
		for _, c := range page {
			id := snapshot.Identity(c.Tuple)
			if c.Delete {
				if _, err := q.ExecContext(ctx, `DELETE FROM store WHERE id = ?`, id); err != nil {
					return err
				}
				continue
			}
			blob, err := json.Marshal(c.Tuple)
			if err != nil {
				return err
			}
			if _, err := q.ExecContext(ctx, `INSERT OR REPLACE INTO store(id, tuple) VALUES(?, ?)`, id, blob); err != nil {
				return err
			}
		}
		if token == "" {
			return nil
		}
		return upsertKV(ctx, q, kvPositionKey+objectType, token)
	})
	if err != nil {
		return fmt.Errorf("apply store changes: %w", err)
	}
	return nil
}

func upsertKV(ctx context.Context, q dbtx, key, value string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO kv(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// Position is the saved change-log position for objectType, "" when none.
func (f *File) Position(objectType string) string { return f.Recall(kvPositionKey + objectType) }

// MarkStoreComplete marks the store copy as complete. began is when the read
// that filled it started.
func (f *File) MarkStoreComplete(began time.Time) error {
	err := f.inTx(context.Background(), func(q dbtx) error {
		if err := upsertKV(context.Background(), q, kvStoreBegan, began.UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
		return upsertKV(context.Background(), q, kvStoreComplete, "1")
	})
	if err != nil {
		return fmt.Errorf("mark store complete: %w", err)
	}
	return nil
}

// StoreComplete reports whether the copy is complete and when its read began.
func (f *File) StoreComplete() (began time.Time, ok bool) {
	if f.Recall(kvStoreComplete) != "1" {
		return time.Time{}, false
	}
	began, err := parseTime(f.Recall(kvStoreBegan))
	if err != nil || began.IsZero() {
		return time.Time{}, false
	}
	return began, true
}

// CorrectStore replaces put in the copy and removes the ids in remove, in one transaction.
func (f *File) CorrectStore(ctx context.Context, put []language.Tuple, remove []string) error {
	err := f.inTx(ctx, func(q dbtx) error {
		for _, id := range remove {
			if _, err := q.ExecContext(ctx, `DELETE FROM store WHERE id = ?`, id); err != nil {
				return err
			}
		}
		for _, t := range put {
			blob, err := json.Marshal(t)
			if err != nil {
				return err
			}
			if _, err := q.ExecContext(ctx, `INSERT OR REPLACE INTO store(id, tuple) VALUES(?, ?)`, snapshot.Identity(t), blob); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("correct store: %w", err)
	}
	return nil
}

// Adopt opens the work file at path for a new run that reuses its store copy:
// everything except the copy and its bookkeeping is emptied and m replaces the
// saved meta. It returns ErrNoCopy (wrapped with the reason) when the file is
// missing, is not a work file, has another schema version, holds a copy of another
// store or one made through another API URL, or its copy is not marked complete; ErrLocked passes through.
func Adopt(path string, m Meta) (*File, error) {
	noCopy := func(why error) error { return fmt.Errorf("%w: %w", ErrNoCopy, why) }
	st, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, noCopy(err)
		}
		return nil, fmt.Errorf("open work file: %w", err)
	}
	if st.Size() == 0 {
		return nil, noCopy(fmt.Errorf("%s is empty", path))
	}
	if err := checkIsWorkFile(path); err != nil {
		if errors.Is(err, ErrLocked) {
			return nil, err
		}
		return nil, noCopy(err)
	}
	db, err := openDB(path)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*File, error) {
		_ = db.Close()
		return nil, err
	}
	var version string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&version); err != nil || version != strconv.Itoa(SchemaVersion) {
		return fail(noCopy(fmt.Errorf("%s has schema version %q, not %d", path, version, SchemaVersion)))
	}
	var complete string
	err = db.QueryRow(`SELECT value FROM kv WHERE key = ?`, kvStoreComplete).Scan(&complete)
	switch {
	case errors.Is(err, sql.ErrNoRows) || (err == nil && complete != "1"):
		return fail(noCopy(fmt.Errorf("%s %w", path, ErrIncomplete)))
	case err != nil:
		return fail(fmt.Errorf("read work file %s: %w", path, err))
	}
	// StoreComplete treats a copy with no readable start time as incomplete,
	// so a reader would repeat the whole read over these rows without a reset.
	var began string
	err = db.QueryRow(`SELECT value FROM kv WHERE key = ?`, kvStoreBegan).Scan(&began)
	switch {
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return fail(fmt.Errorf("read work file %s: %w", path, err))
	case err != nil:
		return fail(noCopy(fmt.Errorf("%s %w", path, ErrIncomplete)))
	}
	if at, perr := parseTime(began); perr != nil || at.IsZero() {
		return fail(noCopy(fmt.Errorf("%s %w", path, ErrIncomplete)))
	}
	var savedStore string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = 'store_id'`).Scan(&savedStore); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fail(fmt.Errorf("read work file %s: %w", path, err))
	}
	if savedStore != m.StoreID {
		return fail(noCopy(fmt.Errorf("%s holds a copy of %w (%s, not %s)", path, ErrOtherStore, savedStore, m.StoreID)))
	}
	var savedURL string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = 'api_url'`).Scan(&savedURL); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fail(fmt.Errorf("read work file %s: %w", path, err))
	}
	if savedURL != m.APIURL {
		return fail(noCopy(fmt.Errorf("%s holds a copy made through another API URL (%s, not %s)", path, savedURL, m.APIURL)))
	}
	tx, err := db.Begin()
	if err != nil {
		return fail(fmt.Errorf("adopt %s: %w", path, err))
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit
	for _, stmt := range []string{
		`DELETE FROM units`, `DELETE FROM events`, `DELETE FROM desired`, `DELETE FROM diff`, `DELETE FROM sent`,
	} {
		if _, err := tx.Exec(stmt); err != nil {
			return fail(fmt.Errorf("adopt %s: %w", path, err))
		}
	}
	if _, err := tx.Exec(`DELETE FROM kv WHERE substr(key, 1, ?) <> ?`, len(kvStorePrefix), kvStorePrefix); err != nil {
		return fail(fmt.Errorf("adopt %s: %w", path, err))
	}
	if err := writeMeta(tx, m); err != nil {
		return fail(fmt.Errorf("adopt %s: %w", path, err))
	}
	if err := tx.Commit(); err != nil {
		return fail(fmt.Errorf("adopt %s: %w", path, err))
	}
	kv, err := readMetaMap(db)
	if err != nil {
		return fail(fmt.Errorf("read work file %s: %w", path, err))
	}
	saved, err := metaFromMap(kv)
	if err != nil {
		return fail(fmt.Errorf("read work file %s: %w", path, err))
	}
	return &File{db: db, path: path, meta: saved, items: map[string]int{}}, nil
}

// StoreCount is how many tuples the store copy holds.
func (f *File) StoreCount() (n int, err error) {
	err = f.db.QueryRow(`SELECT COUNT(*) FROM store`).Scan(&n)
	return n, err
}
