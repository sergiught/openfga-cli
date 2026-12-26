//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package sandbox

import (
	"os"
	"path/filepath"
	"testing"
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
	for _, f := range []string{ownerFile, "playground.db", "playground.db-wal", "playground.db-shm"} {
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

	removeDead(root, filepath.Join(t.TempDir(), "p.db"))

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
	removeDead(root, filepath.Join(t.TempDir(), "p.db"))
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

	RemoveDead(root, saved)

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

	RemoveDead(root, saved)

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	if got := TakeKept(saved); len(got) != 0 {
		t.Fatalf("TakeKept = %q", got)
	}
}

func TestAKilledSessionThatCannotBeMovedStays(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := startSession(t, Options{})
	createStore(t, s, "mine")
	root := t.TempDir()
	dir := killed(t, s, root)

	RemoveDead(root, filepath.Join(blocker, "playground.db"))

	if _, err := os.Stat(filepath.Join(dir, "playground.db")); err != nil {
		t.Fatalf("removed: %v", err)
	}
	saved := filepath.Join(t.TempDir(), "playground.db")
	RemoveDead(root, saved)
	if got := TakeKept(saved); len(got) != 1 {
		t.Fatalf("the next start did not try again: %q", got)
	}
}
