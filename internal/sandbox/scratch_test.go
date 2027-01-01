//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package sandbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// deadScratch is a scratch folder as a killed process leaves it: the lock file
// is there and nobody holds it.
func deadScratch(t *testing.T, root, name string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := ExtractSamples(filepath.Join(dir, "samples")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{ownerFile, "playground.db", "playground.db-wal", "playground.db-shm", "old.db", "old.db-wal", "old.db-shm"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestRemoveDeadTakesOnlyWhatIsProvablyDead(t *testing.T) {
	root := t.TempDir()
	dead := deadScratch(t, root, "ofga-playground-1")

	live := deadScratch(t, root, "ofga-playground-2")
	release := holdScratch(live)
	defer release()

	keep := map[string]string{"live": live}
	add := func(why, name, file string) {
		dir := deadScratch(t, root, name)
		if err := os.WriteFile(filepath.Join(dir, file), []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
		keep[why] = dir
	}
	add("a foreign file", "ofga-playground-3", "notes.txt")
	add("an edited sample", "ofga-playground-4", "samples/github/model.fga")
	add("an editor's file", "ofga-playground-5", "samples/github/.swp")
	add("another name", "other-playground-6", "playground.db")

	noLock := deadScratch(t, root, "ofga-playground-7")
	if err := os.Remove(filepath.Join(noLock, ownerFile)); err != nil {
		t.Fatal(err)
	}
	keep["no lock file"] = noLock

	linked := deadScratch(t, t.TempDir(), "elsewhere")
	if err := os.Symlink(linked, filepath.Join(root, "ofga-playground-8")); err != nil {
		t.Fatal(err)
	}
	keep["behind a link"] = linked

	removeDead(root, "")

	if _, err := os.Stat(dead); !os.IsNotExist(err) {
		t.Errorf("the dead folder is still there: %v", err)
	}
	for why, dir := range keep {
		if _, err := os.Stat(filepath.Join(dir, "playground.db")); err != nil {
			t.Errorf("%s: removed: %v", why, err)
		}
	}
}

func TestARunningSessionIsNeverRemoved(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", root)
	s := startSession(t, Options{})
	if filepath.Dir(s.scratch) != root {
		t.Fatalf("scratch %s is not under %s", s.scratch, root)
	}
	removeDead(root, "")
	if _, err := os.Stat(s.scratchDB); err != nil {
		t.Fatalf("removed under a running session: %v", err)
	}
}

// killed is s's scratch folder as `kill -9` would leave it now: the files as
// they are on disk, the write-ahead log included, and the lock unheld.
func killed(t *testing.T, s *Session, root string) string {
	t.Helper()
	dir := filepath.Join(root, scratchPrefix+"killed")
	if err := os.CopyFS(dir, os.DirFS(s.scratch)); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestAKilledSessionsChangesBecomeAKeptCopy(t *testing.T) {
	saved := filepath.Join(t.TempDir(), "playground.db")
	s := startSession(t, Options{SavedPath: saved})
	c := storeClient(t, s, "github")
	writeTuple(t, c, "user:newbie", "reader", "repo:openfga/openfga")
	writeTuple(t, c, "user:last", "reader", "repo:openfga/openfga")
	want := tupleCount(t, c)
	root := t.TempDir()
	dir := killed(t, s, root)
	if fi, err := os.Stat(filepath.Join(dir, "playground.db-wal")); err != nil || fi.Size() == 0 {
		t.Fatalf("the writes are not in the write-ahead log, so this proves nothing: %v", err)
	}

	RemoveDead(root, "")

	got := TakeKept(saved)
	if len(got) != 1 || filepath.Dir(got[0]) != filepath.Dir(saved) {
		t.Fatalf("TakeKept = %q", got)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	s2 := startSession(t, Options{SavedPath: got[0]})
	if n := tupleCount(t, storeClient(t, s2, "github")); n != want {
		t.Fatalf("the copy has %d tuples, want %d", n, want)
	}
}

func TestAKilledSessionWithNoChangeIsRemoved(t *testing.T) {
	saved := filepath.Join(t.TempDir(), "playground.db")
	s := startSession(t, Options{SavedPath: saved})
	storeIDs(t, s)
	root := t.TempDir()
	dir := killed(t, s, root)

	RemoveDead(root, "")

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	if got := TakeKept(saved); len(got) != 0 {
		t.Fatalf("TakeKept = %q", got)
	}
}

func TestAKilledSessionThatCannotBeMovedStays(t *testing.T) {
	// The note's name fits in the directory; a kept copy's longer one does not.
	saved := filepath.Join(t.TempDir(), strings.Repeat("p", 245)+".db")
	s := startSession(t, Options{})
	createStore(t, s, "mine")
	root := t.TempDir()
	dir := killed(t, s, root)
	mark := func(path string) {
		if err := os.WriteFile(filepath.Join(dir, dirtyFile), []byte(path+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mark(saved)

	RemoveDead(root, "")

	if _, err := os.Stat(filepath.Join(dir, "playground.db")); err != nil {
		t.Skipf("this file system takes longer names: %v", err)
	}
	saved = filepath.Join(t.TempDir(), "playground.db")
	mark(saved)
	RemoveDead(root, "")
	if got := TakeKept(saved); len(got) != 1 {
		t.Fatalf("the next start did not try again: %q", got)
	}
}

func TestAKilledSessionsCopyStaysWithItsOwnSave(t *testing.T) {
	// The data directory does not exist yet, as on a first run.
	a := filepath.Join(t.TempDir(), "data", "a.db")
	b := filepath.Join(t.TempDir(), "b.db")
	s := startSession(t, Options{SavedPath: a})
	createStore(t, s, "mine")
	root := t.TempDir()
	dir := killed(t, s, root)

	RemoveDead(root, "")

	if got := TakeKept(b); len(got) != 0 {
		t.Fatalf("the other playground is told %q", got)
	}
	got := TakeKept(a)
	if len(got) != 1 || filepath.Dir(got[0]) != filepath.Dir(a) {
		t.Fatalf("TakeKept(a) = %q", got)
	}
	if again := TakeKept(a); len(again) != 0 {
		t.Fatalf("told twice: %q", again)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
}

func TestAKilledSessionWhoseSaveDirectoryIsGoneStays(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	s := startSession(t, Options{SavedPath: filepath.Join(data, "a.db")})
	createStore(t, s, "mine")
	root := t.TempDir()
	dir := killed(t, s, root)
	if err := os.RemoveAll(data); err != nil {
		t.Fatal(err)
	}

	RemoveDead(root, "")

	if _, err := os.Stat(filepath.Join(dir, "playground.db")); err != nil {
		t.Fatalf("removed: %v", err)
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Fatalf("the directory was made again: %v", err)
	}
}

func TestAMarkerThatCouldNotBeWrittenIsTriedAgain(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "scratch")
	d := &dirtyDatastore{marker: filepath.Join(dir, dirtyFile), saved: filepath.Join(t.TempDir(), "p.db")}
	d.changed()
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d.changed()
	if _, err := os.Stat(d.marker); err != nil {
		t.Fatalf("no marker after the second change: %v", err)
	}
}

// aloneHas opens a copy of db's file alone, without what lies beside it.
func aloneHas(t *testing.T, db, store string) bool {
	t.Helper()
	b, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	alone := filepath.Join(t.TempDir(), "alone.db")
	if err := os.WriteFile(alone, b, 0o600); err != nil {
		t.Fatal(err)
	}
	_, ok := storeIDs(t, startSession(t, Options{SavedPath: alone}))[store]
	return ok
}

func TestTheNamedDatabaseOfAStuckFolderHoldsTheChanges(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	s := startSession(t, Options{SavedPath: filepath.Join(data, "a.db")})
	createStore(t, s, "mine")
	root := t.TempDir()
	db := filepath.Join(killed(t, s, root), "playground.db")
	if err := os.RemoveAll(data); err != nil {
		t.Fatal(err)
	}

	stuck := RemoveDead(root, "")

	if len(stuck) != 1 {
		t.Fatalf("stuck = %v", stuck)
	}
	if !aloneHas(t, db, "mine") {
		t.Fatal("the named file has no store: the change is only in its -wal")
	}
}

func TestOpeningADatabaseTakesItsWriteAheadLog(t *testing.T) {
	s := startSession(t, Options{})
	createStore(t, s, "mine")
	db := filepath.Join(killed(t, s, t.TempDir()), "playground.db")

	s2 := startSession(t, Options{SavedPath: db})

	if _, ok := storeIDs(t, s2)["mine"]; !ok {
		t.Fatal("the store in the -wal is gone")
	}
}

// A copy and the note about it both need the save's folder. Where it takes
// neither, the next start is the one that can still tell.
func TestAKeepInAFolderThatTakesNothingIsTriedAgain(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	saved := filepath.Join(dir, "playground.db")
	for _, marked := range []bool{true, false} {
		s := startSession(t, Options{SavedPath: saved})
		createStore(t, s, "mine")
		if !marked { // the temporary folder was full
			if err := os.Remove(filepath.Join(s.scratch, dirtyFile)); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Keep(); err == nil {
			t.Fatal("kept in a folder that is a file")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		root := filepath.Dir(s.scratch)
		stuck := removeDead(root, "")
		if _, err := os.Stat(s.scratchDB); err != nil {
			t.Fatalf("marked %v: the changes are gone: %v", marked, err)
		}
		if marked && (len(stuck) != 1 || stuck[0].Path != s.scratchDB) {
			t.Fatalf("the next start says %v, want %s", stuck, s.scratchDB)
		}
		if err := os.Remove(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		removeDead(root, "")
		if got := TakeKept(saved); marked && len(got) != 1 {
			t.Fatalf("kept %q once the folder was back", got)
		}
	}
}

// The message of an interrupted run names this database, so it is opened by that
// path, and must not be tidied away by the very start that opens it.
func TestADeadSessionsDatabaseStaysForTheStartThatOpensIt(t *testing.T) {
	saved := filepath.Join(t.TempDir(), "playground.db")
	s := startSession(t, Options{SavedPath: saved})
	createStore(t, s, "mine")
	root := t.TempDir()
	db := filepath.Join(killed(t, s, root), "playground.db")

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(root, db)
	if err != nil {
		t.Fatal(err)
	}
	for _, opening := range []string{db, filepath.Join(link, rel)} {
		RemoveDead(root, opening)
		s := startSession(t, Options{SavedPath: opening})
		if _, ok := storeIDs(t, s)["mine"]; !ok {
			t.Fatalf("opening %s does not show the changes", opening)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if got := TakeKept(saved); len(got) != 0 {
		t.Fatalf("kept %q while it was being opened", got)
	}
	RemoveDead(root, saved)
	if got := TakeKept(saved); len(got) != 1 {
		t.Fatalf("a later start kept %q, want one copy", got)
	}
}

// Another playground can start while a dead session's database is open by its
// path. Its tidying must leave that folder alone, or the save is refused.
func TestAnotherStartLeavesADatabaseOpenByItsPathAlone(t *testing.T) {
	saved := filepath.Join(t.TempDir(), "playground.db")
	s := startSession(t, Options{SavedPath: saved})
	createStore(t, s, "mine")
	root := t.TempDir()
	db := filepath.Join(killed(t, s, root), "playground.db")
	// A link to the folder, under a name that does not look like one.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Dir(db), link); err != nil {
		t.Fatal(err)
	}
	// The first opens it while the session that made it still runs.
	kill := holdScratch(filepath.Dir(db))
	first := startSession(t, Options{SavedPath: filepath.Join(link, "playground.db")})
	kill()
	left := func(when string) {
		t.Helper()
		RemoveDead(root, "")
		if got := TakeKept(saved); len(got) != 0 {
			t.Errorf("%s: another start kept %q", when, got)
		}
		if fi, err := os.Stat(db + "-wal"); err != nil || fi.Size() == 0 {
			t.Errorf("%s: another start folded the log: %v", when, err)
		}
	}

	left("the first open")
	second := startSession(t, Options{SavedPath: db})
	createStore(t, second, "more")
	left("both open")
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	left("one still open")
	if err := second.Save(); err != nil {
		t.Fatal(err)
	}

	// With nobody in it, a later start keeps the dead session's changes.
	RemoveDead(root, "")
	got := TakeKept(saved)
	if len(got) != 1 {
		t.Fatalf("a later start kept %q, want one copy", got)
	}
	for _, path := range []string{got[0], db} {
		ids := storeIDs(t, startSession(t, Options{SavedPath: path}))
		if _, ok := ids["mine"]; !ok {
			t.Errorf("%s lost the dead session's store", path)
		}
		if _, ok := ids["more"]; !ok {
			t.Errorf("%s lost the saved store", path)
		}
	}
}

// The lock file goes last: without it a start could open what is still there
// unprotected, and no later start would finish the tidying.
func TestTidyingThatFailsCanBeFinishedLater(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can remove anything")
	}
	root := t.TempDir()
	dir := deadScratch(t, root, scratchPrefix+"killed")
	stuck := filepath.Join(dir, "samples", "github")
	if err := os.Chmod(stuck, 0o500); err != nil { //nolint:gosec // a folder needs its x bit
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o700) }) //nolint:gosec // a folder needs its x bit
	RemoveDead(root, "")
	if _, err := os.Stat(filepath.Join(dir, ownerFile)); err != nil {
		t.Fatalf("the lock file went before the rest: %v", err)
	}
	if err := os.Chmod(stuck, 0o700); err != nil { //nolint:gosec // a folder needs its x bit
		t.Fatal(err)
	}
	RemoveDead(root, "")
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a later start left the folder: %v", err)
	}
}

// A database must not be read while another start is tidying its folder away.
func TestOpeningADeadSessionsDatabaseWaitsForItsTidying(t *testing.T) {
	dir := filepath.Join(t.TempDir(), scratchPrefix+"killed")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	holdScratch(dir)()
	tidied, dead := claimScratch(dir)
	if !dead {
		t.Fatal("the folder is still in use")
	}
	db := filepath.Join(dir, "playground.db")
	opened := make(chan func())
	go func() {
		release, err := holdOpened(t.Context(), db)
		if err != nil {
			t.Error(err)
		}
		opened <- release
	}()
	select {
	case <-opened:
		t.Fatal("it did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Start(ctx, Options{SavedPath: db}); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled start returned %v", err)
	}
	tidied()
	release := <-opened
	if _, dead := claimScratch(dir); dead {
		t.Fatal("the open database's folder was claimed")
	}
	release()
}
