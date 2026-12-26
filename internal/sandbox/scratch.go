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
	// dirtyFile is made by the first change to the scratch database.
	dirtyFile = "dirty"
)

// RemoveDead removes the scratch folders under root that killed playgrounds left
// behind. It removes a folder only when it is this user's, holds nothing but what
// a session writes, and nobody holds its lock. Anything it cannot prove stays.
// A changed database is first kept beside savedPath, for TakeKept to report.
func RemoveDead(root, savedPath string) { removeDead(root, savedPath) }

func removeDead(root, savedPath string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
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
		if keepChanges(dir, savedPath) && onlyOurs(dir) {
			_ = os.RemoveAll(dir)
		}
		release()
	}
}

// keepChanges keeps a changed database of the dead session in dir. It reports
// whether nothing in dir would be lost by removing it.
func keepChanges(dir, savedPath string) bool {
	marker := filepath.Join(dir, dirtyFile)
	if _, err := os.Lstat(marker); err != nil {
		return errors.Is(err, os.ErrNotExist)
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
