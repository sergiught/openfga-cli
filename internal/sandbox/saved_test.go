//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// withLog is a database whose store "mine" is only in the -wal beside it, as a
// killed program leaves it.
func withLog(t *testing.T) string {
	t.Helper()
	s := startSession(t, Options{})
	createStore(t, s, "mine")
	db := filepath.Join(killed(t, s, t.TempDir()), "playground.db")
	if fi, err := os.Stat(db + "-wal"); err != nil || fi.Size() == 0 {
		t.Fatalf("no write-ahead log, so this proves nothing: %v", err)
	}
	return db
}

// folder is the name and content of every file beside db.
func folder(t *testing.T, db string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(db))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(filepath.Dir(db), e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = string(b)
	}
	return files
}

func sameFiles(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for name, content := range a {
		if got, ok := b[name]; !ok || got != content {
			return false
		}
	}
	return true
}

func chmod(t *testing.T, mode os.FileMode, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStartLeavesTheSavedFilesAsTheyAre(t *testing.T) {
	db := withLog(t)
	want := folder(t, db)
	dir := filepath.Dir(db)
	chmod(t, 0o400, db, db+"-wal")
	chmod(t, 0o500, dir)
	t.Cleanup(func() { chmod(t, 0o700, dir) })

	for _, reset := range []bool{false, true} {
		s, err := Start(context.Background(), Options{SavedPath: db, Reset: reset})
		if err != nil {
			t.Fatalf("reset=%v: %v", reset, err)
		}
		_, ok := storeIDs(t, s)["mine"]
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if ok == reset {
			t.Errorf("reset=%v: the store in the -wal is there: %v", reset, ok)
		}
		if !sameFiles(folder(t, db), want) {
			t.Errorf("reset=%v: the files beside the database changed", reset)
		}
	}
}

func TestResetDoesNotReadTheSavedFiles(t *testing.T) {
	db := withLog(t)
	chmod(t, 0, db, db+"-wal")
	s := startSession(t, Options{SavedPath: db, Reset: true})
	if got := len(storeIDs(t, s)); got != 7 {
		t.Fatalf("%d stores, want the 7 samples", got)
	}
}

// A session refuses to save over what came after it started, whether it read
// the files or not.
func TestASaveRefusesFilesThatChangedSinceTheStart(t *testing.T) {
	change := map[string]func(db string) error{
		"database": func(db string) error { return os.WriteFile(db, []byte("another session's"), 0o600) },
		"log":      func(db string) error { return os.WriteFile(db+"-wal", []byte("another program's"), 0o600) },
	}
	for name, write := range change {
		for _, reset := range []bool{false, true} {
			db := withLog(t)
			s := startSession(t, Options{SavedPath: db, Reset: reset})
			createStore(t, s, "new")
			if err := write(db); err != nil {
				t.Fatal(err)
			}
			want := folder(t, db)
			err := s.Save()
			t.Cleanup(func() { _ = os.RemoveAll(s.scratch) })
			if err == nil {
				t.Errorf("%s, reset=%v: saved over it", name, reset)
				continue
			}
			got := folder(t, db)
			delete(got, "playground.db.lock")
			if !sameFiles(got, want) {
				t.Errorf("%s, reset=%v: the files changed", name, reset)
			}
		}
	}
}
