package sandbox

import (
	"bytes"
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
)

// RemoveDead removes the scratch folders under root that killed playgrounds left
// behind. It removes a folder only when it is this user's, holds nothing but what
// a session writes, and nobody holds its lock. Anything it cannot prove stays.
// A changed database is first kept beside its own session's save, for that
// save's TakeKept to report. It returns the changed databases it could not
// keep, which stay where they are.
func RemoveDead(root string) (stuck []string) { return removeDead(root) }

func removeDead(root string) (stuck []string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		if !e.IsDir() || !strings.HasPrefix(e.Name(), scratchPrefix) || !ownedByMe(dir) {
			continue
		}
		release, dead := claimScratch(dir)
		if !dead {
			continue
		}
		switch {
		case !keepChanges(dir):
			stuck = append(stuck, filepath.Join(dir, "playground.db"))
		case onlyOurs(dir):
			_ = os.RemoveAll(dir)
		}
		release()
	}
	return stuck
}

// keepChanges keeps a changed database of the dead session in dir. It reports
// whether nothing in dir would be lost by removing it.
func keepChanges(dir string) bool {
	marker := filepath.Join(dir, dirtyFile)
	b, err := os.ReadFile(marker)
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	// A path cut short by a kill has no newline. A save directory that is gone
	// is not made again: it may have been on a drive that is not there now.
	savedPath, whole := strings.CutSuffix(string(b), "\n")
	if !whole || !filepath.IsAbs(savedPath) {
		return false
	}
	if fi, err := os.Stat(filepath.Dir(savedPath)); err != nil || !fi.IsDir() { //nolint:gosec // the path is from our own marker, in our own folder
		return false
	}
	if _, err := keepDatabase(filepath.Join(dir, "playground.db"), savedPath); err != nil {
		return false
	}
	// Kept once: a folder that stays for another reason is not copied again.
	return os.Remove(marker) == nil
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
			rel == "playground.db-wal" || rel == "playground.db-shm" || rel == "playground.db-journal"):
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
