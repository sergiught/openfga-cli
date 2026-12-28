//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
			// The log is still there, and would go into a file copied over the old one.
			if strings.Contains(err.Error(), "copy it to") {
				t.Errorf("%s, reset=%v: advises a copy beside the old log: %v", name, reset, err)
			}
			got := folder(t, db)
			delete(got, "playground.db.lock")
			if !sameFiles(got, want) {
				t.Errorf("%s, reset=%v: the files changed", name, reset)
			}
		}
	}
}

// A crash can stop a save after any of its steps. What lies at the saved path
// then must be the old database with its last changes, or the new one, and the
// new one must still be somewhere.
func TestASaveStoppedAtAnyStepLosesNothing(t *testing.T) {
	db := withLog(t)
	s := startSession(t, Options{SavedPath: db, Reset: true})
	createStore(t, s, "new")
	// The check for another program folds the log in; without it the save has to
	// do that itself, as when the files can't be locked.
	check := checkFree
	t.Cleanup(func() { checkFree = check })
	checkFree = func(string) error { return nil }

	var states []string
	sync := syncDir
	t.Cleanup(func() { syncDir = sync })
	syncDir = func(dir string) {
		sync(dir)
		if _, err := os.Stat(s.scratchDB); err != nil {
			t.Errorf("step %d: the scratch copy is gone: %v", len(states)+1, err)
		}
		state := t.TempDir()
		for name, content := range folder(t, db) {
			if err := os.WriteFile(filepath.Join(state, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		states = append(states, filepath.Join(state, "playground.db"))
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}

	var seen []string
	for i, state := range states {
		stores := storeIDs(t, startSession(t, Options{SavedPath: state}))
		_, old := stores["mine"]
		_, now := stores["new"]
		_, err := os.Stat(state + "-wal")
		switch log := err == nil; {
		case old && !now && log:
			seen = append(seen, "old and log")
		case old && !now:
			seen = append(seen, "old")
		case now && !old && !log:
			seen = append(seen, "new")
		default:
			t.Errorf("after step %d: old store %v, new store %v, old log %v", i+1, old, now, log)
		}
	}
	if want := []string{"old and log", "old", "new"}; !slices.Equal(seen, want) {
		t.Errorf("steps = %q, want %q", seen, want)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(db + suffix); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", suffix, err)
		}
	}
}

func TestASaveKeepsTheChangesFromTheLog(t *testing.T) {
	db := withLog(t)
	s := startSession(t, Options{SavedPath: db})
	createStore(t, s, "new")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	stores := storeIDs(t, startSession(t, Options{SavedPath: db}))
	for _, name := range []string{"mine", "new"} {
		if _, ok := stores[name]; !ok {
			t.Errorf("%q is not in the save", name)
		}
	}
	if _, err := os.Stat(db + "-wal"); !os.IsNotExist(err) {
		t.Errorf("the old log is still there: %v", err)
	}
}

// The way out of any bad save: start over, change something, keep it.
func TestAResetCanBeSavedOverBadFiles(t *testing.T) {
	garbage := []byte(strings.Repeat("not a database ", 1000))
	bad := map[string]func(t *testing.T, db string){
		"damaged database": func(t *testing.T, db string) {
			if err := os.WriteFile(db, garbage, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"damaged log": func(t *testing.T, db string) {
			if err := os.WriteFile(db+"-wal", garbage, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"log without a database": func(t *testing.T, db string) {
			if err := os.Remove(db); err != nil {
				t.Fatal(err)
			}
		},
		"read-only files": func(t *testing.T, db string) { chmod(t, 0o400, db, db+"-wal", db+"-shm") },
	}
	for name, spoil := range bad {
		t.Run(name, func(t *testing.T) {
			db := withLog(t)
			spoil(t, db)
			s := startSession(t, Options{SavedPath: db, Reset: true})
			createStore(t, s, "new")
			if err := s.Save(); err != nil {
				t.Fatal(err)
			}
			stores := storeIDs(t, startSession(t, Options{SavedPath: db}))
			if _, ok := stores["new"]; !ok || len(stores) != 8 {
				t.Fatalf("the save has %d stores, new: %v", len(stores), ok)
			}
		})
	}
}

func TestADamagedSaveIsSaidInPlainWords(t *testing.T) {
	// Each is called with the content of a whole database.
	damage := map[string]func(whole []byte) []byte{
		"garbage":      func([]byte) []byte { return []byte(strings.Repeat("not a database ", 1000)) },
		"cut short":    func(whole []byte) []byte { return whole[:len(whole)/2] },
		"beside a log": func(whole []byte) []byte { return whole[:len(whole)/2] },
	}
	for name, spoil := range damage {
		db := filepath.Join(t.TempDir(), "p.db")
		if err := startSession(t, Options{SavedPath: db}).Save(); err != nil {
			t.Fatal(err)
		}
		whole, err := os.ReadFile(db)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(db, spoil(whole), 0o600); err != nil {
			t.Fatal(err)
		}
		file := db
		if name == "beside a log" {
			file += ", or the p.db-wal beside it,"
			if err := os.WriteFile(db+"-wal", []byte("a log"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		want := folder(t, db)

		_, err = Start(context.Background(), Options{SavedPath: db})

		if err == nil {
			t.Errorf("%s: opened", name)
			continue
		}
		if got, want := err.Error(), "can't open the saved playground: "+file+" is damaged or not a database\n"+
			"`ofga playground --reset` starts over from the samples; the file stays as it is until you keep your changes"; got != want {
			t.Errorf("%s: error = %q, want %q", name, got, want)
		}
		if !sameFiles(folder(t, db), want) {
			t.Errorf("%s: the files changed", name)
		}
	}
}
