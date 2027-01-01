package sandbox

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	scratchPrefix = "ofga-playground-"
	// ownerFile is locked for as long as its session runs. A scratch folder
	// without it is never removed.
	ownerFile = "owner.lock"
	// dirtyFile is made by the first change to the scratch database. It holds
	// the session's save path and a newline.
	dirtyFile = "dirty"
	// oldFile is a save's copy of the database it replaces.
	oldFile = "old.db"
)

// RemoveDead removes the scratch folders under root that killed playgrounds left
// behind. It removes a folder only when it is this user's, holds nothing but what
// a session writes, and nobody holds its lock. Anything it cannot prove stays.
// A changed database is first kept beside its own session's save, for that
// save's TakeKept to report. It returns the changes it could not keep, which
// stay where they are. The folder of opening, the database this start is about
// to read, waits for a later one.
func RemoveDead(root, opening string) []Stuck { return removeDead(root, opening) }

// Stuck is where the changes of a dead session are when they could not be kept.
type Stuck struct {
	// Path is the database, complete by itself; or the whole scratch folder
	// when its write-ahead log could not be folded in.
	Path   string
	Folder bool
}

func removeDead(root, opening string) (stuck []Stuck) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		if !e.IsDir() || !strings.HasPrefix(e.Name(), scratchPrefix) || !ownedByMe(dir) {
			continue
		}
		if sameFile(filepath.Join(dir, "playground.db"), opening) {
			continue
		}
		release, dead := claimScratch(dir)
		if !dead {
			continue
		}
		if left := keepChanges(dir); left != nil {
			stuck = append(stuck, *left)
		} else if onlyOurs(dir) {
			removeScratch(dir)
		}
		release()
	}
	return stuck
}

// removeScratch removes dir, its lock file last: a start that opens something
// still in dir finds the lock, and so does one that comes after a failure here.
func removeScratch(dir string) {
	entries, err := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != ownerFile {
			err = errors.Join(err, os.RemoveAll(filepath.Join(dir, e.Name())))
		}
	}
	if err == nil {
		_ = os.RemoveAll(dir)
	}
}

// holdOpened marks the scratch folder that holds the database at savedPath, if
// one does, as in use until release is called: a dead session's database can be
// opened by its path, and another start must not tidy it away meanwhile.
func holdOpened(ctx context.Context, savedPath string) (release func(), err error) {
	path, err := filepath.Abs(savedPath)
	dir := filepath.Dir(realFile(path))
	if err != nil || !strings.HasPrefix(filepath.Base(dir), scratchPrefix) {
		return func() {}, nil
	}
	return shareScratch(ctx, dir)
}

func sameFile(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

// keepChanges keeps a changed database of the dead session in dir. It returns
// nil when nothing in dir would be lost by removing it.
func keepChanges(dir string) *Stuck {
	marker := filepath.Join(dir, dirtyFile)
	b, err := os.ReadFile(marker)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	// First, so that the database is complete wherever it ends up being read.
	db := filepath.Join(dir, "playground.db")
	if checkpointWAL(db) != nil {
		return &Stuck{Path: dir, Folder: true}
	}
	left := &Stuck{Path: db}
	// A path cut short by a kill has no newline. A save directory that is gone
	// is not made again: it may have been on a drive that is not there now.
	savedPath, whole := strings.CutSuffix(string(b), "\n")
	if err != nil || !whole || !filepath.IsAbs(savedPath) {
		return left
	}
	if fi, err := os.Stat(filepath.Dir(savedPath)); err != nil || !fi.IsDir() { //nolint:gosec // the path is from our own marker, in our own folder
		return left
	}
	if _, err := keepDatabase(db, savedPath); err != nil {
		return left
	}
	// Kept once: a folder that stays for another reason is not copied again.
	if os.Remove(marker) != nil {
		return left
	}
	return nil
}

// onlyOurs reports whether dir holds only what a session writes: its lock, the
// database, and the sample files exactly as this program ships them, so an
// edited test file or an editor's swap file keeps the folder.
func onlyOurs(dir string) bool {
	ok := true
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case rel == ".":
		case rel == samplesDir || strings.HasPrefix(rel, samplesDir+"/"):
			ok = ok && isSample(p, path.Clean(rel), d)
		case d.Type().IsRegular() && (rel == ownerFile || rel == dirtyFile || rel == "playground.db" ||
			rel == "playground.db-wal" || rel == "playground.db-shm" || rel == "playground.db-journal" ||
			rel == oldFile || rel == oldFile+"-wal" || rel == oldFile+"-shm"):
		default:
			ok = false
		}
		if !ok {
			return fs.SkipAll
		}
		return nil
	})
	return err == nil && ok
}

func isSample(file, rel string, d fs.DirEntry) bool {
	want, err := fs.Stat(samplesFS, rel)
	if err != nil || want.IsDir() != d.IsDir() {
		return false
	}
	if d.IsDir() {
		return true
	}
	if !d.Type().IsRegular() {
		return false
	}
	a, err := samplesFS.ReadFile(rel)
	if err != nil {
		return false
	}
	b, err := os.ReadFile(file)
	return err == nil && bytes.Equal(a, b)
}
