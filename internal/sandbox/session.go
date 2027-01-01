package sandbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"

	"github.com/sergiught/openfga-cli/internal/atomicfile"
	"github.com/sergiught/openfga-cli/internal/filelock"
	"github.com/sergiught/openfga-cli/internal/modeltest"
)

// Options configures Start.
type Options struct {
	// SavedPath is the persisted playground database. It is only ever read
	// (copied) by Start and replaced atomically by Save.
	SavedPath string
	// Reset starts from the sample stores without reading SavedPath, so it also
	// works when that file is damaged.
	Reset bool
}

// Session is a playground running on a scratch copy of the database. Nothing
// reaches SavedPath unless Save is called.
type Session struct {
	savedPath  string
	reset      bool
	scratch    string
	scratchDB  string
	ds         *dirtyDatastore
	eng        modeltest.Engine
	stopHTTP   func()
	endpoint   string
	workspaces map[string]*modeltest.Workspace
	// savedState tells the files at SavedPath at Start from later ones (nil if
	// absent): their loadSaved digest, or their fileStamp after a reset. Save
	// refuses to replace what another session saved in the meantime.
	savedState []byte

	mu     sync.Mutex
	closed bool
	// saveFailed makes Close keep the scratch database after a failed Save.
	saveFailed bool
	// release gives up the locks on scratch folders.
	release func()
}

// Start launches the embedded server on a scratch database: a copy of
// o.SavedPath if it exists (and !o.Reset), else a fresh database seeded with
// the sample stores. On any failure everything started is stopped and the
// scratch directory removed.
func Start(ctx context.Context, o Options) (_ *Session, err error) {
	scratch, err := os.MkdirTemp("", "ofga-playground-*")
	if err != nil {
		return nil, fmt.Errorf("create scratch dir: %w", err)
	}
	s := &Session{
		savedPath: o.SavedPath,
		reset:     o.Reset,
		scratch:   scratch,
		scratchDB: filepath.Join(scratch, "playground.db"),
		release:   holdScratch(scratch),
	}
	defer func() {
		if err != nil {
			_ = s.Close()
		}
	}()
	opened, err := holdOpened(ctx, o.SavedPath)
	if err != nil {
		return nil, err
	}
	own := s.release
	s.release = func() { own(); opened() }

	roots, err := ExtractSamples(filepath.Join(scratch, "samples"))
	if err != nil {
		return nil, fmt.Errorf("extract sample stores: %w", err)
	}
	s.workspaces = make(map[string]*modeltest.Workspace, len(roots))
	for name, root := range roots {
		ws, err := modeltest.LoadWorkspace(root)
		if err != nil {
			return nil, fmt.Errorf("load sample %s: %w", name, err)
		}
		s.workspaces[name] = ws
	}

	restore := false
	if o.Reset {
		s.savedState = fileStamp(o.SavedPath)
	} else if o.SavedPath != "" {
		if s.savedState, restore, err = loadSaved(o.SavedPath, s.scratchDB); err != nil {
			return nil, fmt.Errorf("read saved playground %s: %w", o.SavedPath, err)
		}
	}

	inner, err := OpenDatastore(s.scratchDB)
	if err != nil {
		if restore && damaged(err) {
			file := o.SavedPath
			if hasLog(realFile(file)) {
				// SQLite does not say which of the two it is.
				file += ", or the " + filepath.Base(file) + "-wal beside it,"
			}
			return nil, fmt.Errorf("can't open the saved playground: %s is damaged or not a database\n"+
				"`ofga playground --reset` starts over from the samples; the file stays as it is until you keep your changes", file)
		}
		if restore {
			return nil, fmt.Errorf("open saved playground %s: %w (run `ofga playground --reset` to start over)", o.SavedPath, err)
		}
		return nil, fmt.Errorf("open playground database: %w", err)
	}
	s.ds = &dirtyDatastore{OpenFGADatastore: inner}
	// The engine owns the datastore from here on; Close closes both.
	s.eng, err = modeltest.NewEmbeddedEngineOn(s.ds, nil)
	if err != nil {
		inner.Close()
		return nil, fmt.Errorf("start embedded server: %w", err)
	}

	if !restore {
		if err := s.seed(ctx); err != nil {
			return nil, err
		}
		// Seeding is not a user change.
		s.ds.dirty.Store(false)
	}
	// Without a save path there is nowhere to keep a killed session's work.
	if o.SavedPath != "" {
		saved, err := filepath.Abs(o.SavedPath)
		if err != nil {
			return nil, fmt.Errorf("resolve playground path: %w", err)
		}
		s.ds.saved, s.ds.marker = saved, filepath.Join(scratch, dirtyFile)
	}

	s.endpoint, s.stopHTTP, err = modeltest.ServeHTTP(ctx, s.eng)
	if err != nil {
		return nil, fmt.Errorf("serve playground: %w", err)
	}
	return s, nil
}

func (s *Session) seed(ctx context.Context) error {
	for _, name := range SampleNames() {
		ws := s.workspaces[name]
		lm, err := modeltest.LoadModel(filepath.Join(ws.Root, ws.Manifest.Model))
		if err != nil {
			return fmt.Errorf("sample %s: %w", name, err)
		}
		fixtureNames := make([]string, 0, len(ws.Fixtures))
		for n := range ws.Fixtures {
			fixtureNames = append(fixtureNames, n)
		}
		sort.Strings(fixtureNames)
		var tuples []*openfgav1.TupleKey
		for _, n := range fixtureNames {
			t, err := modeltest.LoadFixtureTuples(ws.Fixtures[n])
			if err != nil {
				return fmt.Errorf("sample %s: %w", name, err)
			}
			tuples = append(tuples, t...)
		}
		if _, _, err := modeltest.SetupStore(ctx, s.eng, name, lm.Proto, tuples); err != nil {
			return fmt.Errorf("seed sample %s: %w", name, err)
		}
	}
	return nil
}

// Endpoint is the loopback URL of the playground's OpenFGA HTTP API.
func (s *Session) Endpoint() string { return s.endpoint }

// Workspaces maps each sample store name to its extracted workspace.
func (s *Session) Workspaces() map[string]*modeltest.Workspace { return s.workspaces }

// Dirty reports whether anything was successfully written since Start.
func (s *Session) Dirty() bool { return s.ds != nil && s.ds.dirty.Load() }

// Stop stops the HTTP server, waiting for in-flight requests, and closes the
// engine, so Dirty reflects every write that will ever land. Save and Close
// still work afterwards; Stop is idempotent.
func (s *Session) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shutdown()
}

// Save stops the server, then atomically replaces SavedPath with the scratch
// database and removes the scratch dir. On failure SavedPath still holds the old
// database.
func (s *Session) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("playground session already closed")
	}
	if err := s.save(); err != nil {
		// The user chose to keep these changes: Close must not delete them.
		s.keepScratch()
		advice := "copy it to " + s.savedPath + ", or set OPENFGA_PLAYGROUND_DB to it next time"
		if errors.Is(err, errFolder) {
			advice = "set OPENFGA_PLAYGROUND_DB to it next time"
		} else if errors.Is(err, errInUse) || hasLog(realFile(s.savedPath)) {
			// The old log would go into a file copied beside it, and a copy
			// over an open database would pull it from under its program.
			advice = "set OPENFGA_PLAYGROUND_DB to it next time"
		}
		return fmt.Errorf("%w\nyour changes are kept in %s: %s", err, s.scratchDB, advice)
	}
	s.closed = true
	// Removed before unlocked: a start in between would keep the work again.
	_ = os.RemoveAll(s.scratch)
	s.release()
	return nil
}

// keepScratch keeps the scratch folder for good: without its lock file no later
// run takes it for a dead one.
func (s *Session) keepScratch() {
	s.saveFailed = true
	_ = os.Remove(filepath.Join(s.scratch, ownerFile))
}

func (s *Session) save() error {
	if err := s.shutdown(); err != nil {
		return err
	}
	if err := checkpointWAL(s.scratchDB); err != nil {
		return err
	}
	target := realFile(s.savedPath)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return fmt.Errorf("create playground data dir: %w", err)
	}
	if !takesFiles(filepath.Dir(target)) {
		return fmt.Errorf("%s was not saved: %w", s.savedPath, &folderError{filepath.Dir(target)})
	}
	// Another playground may have saved since this one started; overwriting
	// would silently drop its changes. The lock makes check-and-replace atomic
	// across processes, so two saves at once cannot both pass the check.
	unlock, err := filelock.Lock(target + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	cur := fileStamp(s.savedPath)
	if !s.reset {
		if cur, _, err = loadSaved(s.savedPath, ""); err != nil {
			return fmt.Errorf("read saved playground: %w", err)
		}
	}
	if !bytes.Equal(cur, s.savedState) {
		return fmt.Errorf("%s was saved by another playground session since this one started; not overwriting it", s.savedPath)
	}
	if err := checkFree(target); errors.Is(err, errInUse) {
		return fmt.Errorf("%s %w", s.savedPath, err)
	} else if err != nil {
		return fmt.Errorf("%s: %w", s.savedPath, err)
	}
	return s.replaceSaved(target)
}

// replaceSaved puts the scratch database in the place of the one at saved. SQLite would put
// the pages of an old write-ahead log into the new file, so the log goes first.
// In this order a crash at any point leaves the whole old database at savedPath,
// or the whole new one:
//
//  1. A copy of the old database with its log folded in replaces it. The log
//     still beside it changes nothing: the file has its pages already.
//  2. The log is removed.
//  3. The new database replaces the old one.
//
// Until all are done the new one is in the scratch folder too, where a later run
// finds it.
func (s *Session) replaceSaved(saved string) error {
	dir := filepath.Dir(saved)
	if hasLog(saved) {
		old := filepath.Join(s.scratch, oldFile)
		_, found, err := loadSaved(saved, old)
		if err != nil {
			return fmt.Errorf("read saved playground: %w", err)
		}
		if found {
			err = checkpointWAL(old)
			if err == nil {
				err = copyAtomic(old, saved)
			}
			// Nothing can open a damaged one, with its log or without.
			if err != nil && !damaged(err) {
				return err
			}
			syncDir(dir)
		}
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(saved + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove the old write-ahead log: %w", err)
		}
	}
	syncDir(dir)
	if err := copyAtomic(s.scratchDB, saved); err != nil {
		return err
	}
	syncDir(dir)
	return nil
}

// syncDir puts the renames and removals so far in dir on disk, where the system
// can, so that a power cut does not keep a later one without them. A variable so
// that a test can look at the folder after each step of a save.
var syncDir = func(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// loadSaved hashes the saved playground at path with its write-ahead log and,
// when dst is non-empty, copies both there, where opening dst puts them
// together: a killed run leaves its last changes in the log only. Hash and copy
// come from one open, so the digest Save later compares against is exactly the
// content this session loaded (a concurrent save renaming a new file into place
// cannot slip between hash and copy).
// It reports a nil digest and restored=false when path does not exist.
func loadSaved(path, dst string) (digest []byte, restored bool, err error) {
	path = realFile(path)
	db, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = db.Close() }()
	// Opened second: Save removes an old log before it puts the new database in
	// place, so this is never an old log for a new database.
	log, err := os.Open(path + "-wal")
	if err == nil {
		defer func() { _ = log.Close() }()
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	h := sha256.New()
	if err := copyNew(io.TeeReader(db, h), dst); err != nil {
		return nil, false, err
	}
	if log != nil {
		if dst != "" {
			dst += "-wal"
		}
		if err := copyNew(io.TeeReader(log, h), dst); err != nil {
			return nil, false, err
		}
	}
	return h.Sum(nil), dst != "", nil
}

// copyNew writes in to a new file at dst, or only reads it when dst is empty.
func copyNew(in io.Reader, dst string) error {
	if dst == "" {
		_, err := io.Copy(io.Discard, in)
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// fileStamp tells the database at path and its write-ahead log from later ones
// by size and time, without reading them.
func fileStamp(path string) []byte {
	var b []byte
	path = realFile(path)
	for _, p := range []string{path, path + "-wal"} {
		if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
			b = fmt.Appendf(b, "%s %d %d\n", p, fi.Size(), fi.ModTime().UnixNano())
		}
	}
	return b
}

// Close stops everything and removes the scratch dir without saving. It is
// idempotent and safe after Save.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	err := s.shutdown()
	defer s.release()
	if s.saveFailed {
		// Keep the scratch database: it holds the changes Save could not write.
		return err
	}
	if rmErr := os.RemoveAll(s.scratch); err == nil {
		err = rmErr
	}
	return err
}

// shutdown stops HTTP and closes the engine (and with it the database).
func (s *Session) shutdown() error {
	if s.stopHTTP != nil {
		s.stopHTTP()
		s.stopHTTP = nil
	}
	if s.eng != nil {
		eng := s.eng
		s.eng = nil
		if err := eng.Close(); err != nil {
			return fmt.Errorf("close playground server: %w", err)
		}
	}
	return nil
}

// checkpointWAL guarantees no committed page lives only in a -wal file. Closing
// the last SQLite connection normally folds and deletes it; if one is left
// behind, fold it explicitly, and fail rather than save an incomplete file.
func checkpointWAL(dbPath string) error {
	if !hasLog(dbPath) {
		return nil
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Errorf("checkpoint playground database: %w", err)
	}
	_, err = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("checkpoint playground database: %w", err)
	}
	if hasLog(dbPath) {
		return errors.New("checkpoint playground database: write-ahead log still has content")
	}
	return nil
}

// hasLog reports whether a write-ahead log with content lies beside dbPath.
func hasLog(dbPath string) bool {
	fi, err := os.Stat(dbPath + "-wal")
	return err == nil && fi.Size() > 0
}

// copyAtomic stages src next to dst and renames it into place (0o600), so dst
// is either the old file or the complete new one.
func copyAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("read playground database: %w", err)
	}
	defer func() { _ = in.Close() }()
	f, err := atomicfile.Create(dst, 0o600)
	if err != nil {
		return err
	}
	defer f.Abort()
	if _, err := io.Copy(f, in); err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return f.Commit()
}
