//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package sandbox

import (
	"bufio"
	"database/sql"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// holdDatabase opens path as another program would and runs stmts on the one
// connection it keeps.
func holdDatabase(path string, stmts ...string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("%s: %w", stmt, err)
		}
	}
	return db, nil
}

// savedWithNew is a saved playground and a session on it with a change to keep.
func savedWithNew(t *testing.T, db string) *Session {
	t.Helper()
	s := startSession(t, Options{SavedPath: db})
	createStore(t, s, "new")
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(s.scratchDB)) })
	return s
}

func saveOne(t *testing.T) string {
	t.Helper()
	db := filepath.Join(t.TempDir(), "p.db")
	s := startSession(t, Options{SavedPath: db})
	createStore(t, s, "mine")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	return db
}

// refused checks that a save left db alone and said where the changes are.
func refused(t *testing.T, s *Session, db string) {
	t.Helper()
	before := folder(t, db)
	err := s.Save()
	if err == nil {
		t.Fatal("saved over a database another program has open")
	}
	want := db + " is open in another program, so it was not replaced\n" +
		"your changes are kept in " + s.scratchDB + ": set OPENFGA_PLAYGROUND_DB to it next time"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
	after := folder(t, db)
	delete(before, "p.db.lock")
	delete(after, "p.db.lock")
	delete(before, "p.db-shm") // the locks live in it
	delete(after, "p.db-shm")
	if !sameFiles(before, after) {
		t.Error("the saved files changed")
	}
	if _, err := os.Stat(s.scratchDB); err != nil {
		t.Errorf("the changes are gone: %v", err)
	}
}

func TestASaveLeavesADatabaseAnotherConnectionHasOpen(t *testing.T) {
	for name, stmts := range map[string][]string{
		"idle with a log": {"PRAGMA journal_mode=WAL", "CREATE TABLE theirs(x)"},
		"idle reader":     {"PRAGMA journal_mode=WAL", "SELECT count(*) FROM store"},
		"writing":         {"PRAGMA journal_mode=DELETE", "BEGIN IMMEDIATE", "CREATE TABLE theirs(x)"},
		"reading":         {"PRAGMA journal_mode=DELETE", "BEGIN", "SELECT count(*) FROM store"},
	} {
		t.Run(name, func(t *testing.T) {
			db := saveOne(t)
			// Another journal mode is set before the session reads the file.
			first, err := holdDatabase(db, stmts[0])
			if err != nil {
				t.Fatal(err)
			}
			if err := first.Close(); err != nil {
				t.Fatal(err)
			}
			s := savedWithNew(t, db)
			other, err := holdDatabase(db, stmts[1:]...)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = other.Close() }()
			if name == "idle with a log" {
				// Its write is what the session has not seen: say the same.
				s.savedState, _, err = loadSaved(db, "")
				if err != nil {
					t.Fatal(err)
				}
			}
			refused(t, s, db)
		})
	}
}

// Locks between processes are the system's, not SQLite's own bookkeeping.
func TestASaveLeavesADatabaseAnotherProgramHasOpen(t *testing.T) {
	if path := os.Getenv("OFGA_TEST_HOLD"); path != "" {
		db, err := holdDatabase(path, "PRAGMA journal_mode=WAL", "SELECT count(*) FROM store")
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println("held")
		_, _ = io.Copy(io.Discard, os.Stdin)
		_ = db.Close()
		return
	}
	db := saveOne(t)
	s := savedWithNew(t, db)
	cmd := exec.Command(os.Args[0], "-test.run=^TestASaveLeavesADatabaseAnotherProgramHasOpen$") //nolint:gosec // this test binary
	cmd.Env = append(os.Environ(), "OFGA_TEST_HOLD="+db)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close(); _ = cmd.Wait() }()
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || strings.TrimSpace(line) != "held" {
		t.Fatalf("the other program did not open it: %q %v", line, err)
	}
	refused(t, s, db)
}

// linked is a symbolic link to a database whose store "mine" is only in the
// -wal beside the database itself, where SQLite puts it.
func linked(t *testing.T) (link, db string) {
	t.Helper()
	db = withLog(t)
	link = filepath.Join(t.TempDir(), "link.db")
	if err := os.Symlink(db, link); err != nil {
		t.Fatal(err)
	}
	return link, db
}

func wantStores(t *testing.T, db string, names ...string) {
	t.Helper()
	stores := storeIDs(t, startSession(t, Options{SavedPath: db}))
	for _, name := range names {
		if _, ok := stores[name]; !ok {
			t.Errorf("%q is not in %s", name, db)
		}
	}
}

func TestASaveThroughALinkWritesTheFileItPointsAt(t *testing.T) {
	link, db := linked(t)
	s := savedWithNew(t, link)
	if _, ok := storeIDs(t, s)["mine"]; !ok {
		t.Fatal("the log beside the file was not read")
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if to, err := os.Readlink(link); err != nil || to != db {
		t.Fatalf("the link is gone: %q %v", to, err)
	}
	if _, err := os.Stat(db + "-wal"); !os.IsNotExist(err) {
		t.Errorf("the old log is still there: %v", err)
	}
	wantStores(t, db, "mine", "new")
}

func TestASaveThroughALinkWithNoTargetKeepsTheLink(t *testing.T) {
	db := filepath.Join(t.TempDir(), "p.db")
	link := filepath.Join(t.TempDir(), "link.db")
	if err := os.Symlink(db, link); err != nil {
		t.Fatal(err)
	}
	if err := savedWithNew(t, link).Save(); err != nil {
		t.Fatal(err)
	}
	if to, err := os.Readlink(link); err != nil || to != db {
		t.Fatalf("the link is gone: %q %v", to, err)
	}
	wantStores(t, db, "new")
}

// The folder stops taking files after the old log is gone: the old database
// still holds everything it did, and the new one is kept.
func TestASaveThroughALinkThatFailsHalfwayLosesNothing(t *testing.T) {
	link, db := linked(t)
	s := savedWithNew(t, link)
	check := checkFree
	t.Cleanup(func() { checkFree = check })
	checkFree = func(path string) error {
		err := check(path)
		chmod(t, 0o500, filepath.Dir(db))
		return err
	}
	t.Cleanup(func() { chmod(t, 0o700, filepath.Dir(db)) })
	err := s.Save()
	if err == nil || !strings.Contains(err.Error(), s.scratchDB) {
		t.Fatalf("err = %v", err)
	}
	chmod(t, 0o700, filepath.Dir(db))
	checkFree = check
	wantStores(t, db, "mine")
	wantStores(t, s.scratchDB, "mine", "new")
}

// The lock file is there from an earlier save, so only the folder is in the way,
// and nothing can be copied into it.
func TestASaveIntoAReadOnlyFolderSaysSo(t *testing.T) {
	db := saveOne(t)
	if _, err := os.Stat(db + ".lock"); err != nil {
		t.Fatalf("no lock file, so this proves nothing: %v", err)
	}
	link := filepath.Join(t.TempDir(), "link.db")
	if err := os.Symlink(db, link); err != nil {
		t.Fatal(err)
	}
	s := savedWithNew(t, link)
	dir := filepath.Dir(db)
	chmod(t, 0o500, dir)
	t.Cleanup(func() { chmod(t, 0o700, dir) })
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}

	err = s.Save()

	want := link + " was not saved: the folder " + real + " can't be written to\n" +
		"your changes are kept in " + s.scratchDB + ": set OPENFGA_PLAYGROUND_DB to it next time"
	if err == nil || err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}
