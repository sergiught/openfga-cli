package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sergiught/go-openfga/openfga"
)

func createStore(t *testing.T, s *Session, name string) {
	t.Helper()
	c, err := openfga.NewClient(s.Endpoint())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Stores.Create(context.Background(), &openfga.CreateStoreRequest{Name: name}); err != nil {
		t.Fatal(err)
	}
}

func TestKeepWritesACopyBesideTheSaveAndTellsOnce(t *testing.T) {
	dir := t.TempDir()
	saved := filepath.Join(dir, "playground.db")
	s := startSession(t, Options{SavedPath: saved})
	createStore(t, s, "mine-first")
	first, err := s.Keep()
	if err != nil {
		t.Fatal(err)
	}
	s2 := startSession(t, Options{SavedPath: saved})
	createStore(t, s2, "mine-second")
	second, err := s2.Keep()
	if err != nil {
		t.Fatal(err)
	}
	if first == second || filepath.Dir(first) != dir || !strings.HasSuffix(second, ".db") {
		t.Fatalf("kept %q and %q", first, second)
	}
	if _, err := os.Stat(saved); !os.IsNotExist(err) {
		t.Fatalf("the save was written: %v", err)
	}
	if _, err := os.Stat(s.scratch); !os.IsNotExist(err) {
		t.Fatalf("scratch left behind: %v", err)
	}
	if got := TakeKept(saved); len(got) != 2 || got[0] != first || got[1] != second {
		t.Fatalf("TakeKept = %q", got)
	}
	if got := TakeKept(saved); len(got) != 0 {
		t.Fatalf("told twice: %q", got)
	}
	s3 := startSession(t, Options{SavedPath: second})
	if _, ok := storeIDs(t, s3)["mine-second"]; !ok {
		t.Fatal("the kept copy lost the store")
	}
}

func TestAKeepThatFailsLeavesTheScratchCopy(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := startSession(t, Options{})
	s.savedPath = filepath.Join(blocker, "playground.db")
	if _, err := s.Keep(); err == nil || !strings.Contains(err.Error(), s.scratchDB) {
		t.Fatalf("err = %v, want the scratch path", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.scratchDB); err != nil {
		t.Fatalf("scratch removed: %v", err)
	}
	removeDead(filepath.Dir(s.scratch), "")
	if _, err := os.Stat(s.scratchDB); err != nil {
		t.Fatalf("the cleaning removed a kept copy: %v", err)
	}
}

func TestLastStore(t *testing.T) {
	saved := filepath.Join(t.TempDir(), "d", "playground.db")
	if id, name := LastStore(saved); id != "" || name != "" {
		t.Fatalf("got %q %q before anything was written", id, name)
	}
	if err := SetLastStore(saved, "01ABC", "my shop"); err != nil {
		t.Fatal(err)
	}
	if id, name := LastStore(saved); id != "01ABC" || name != "my shop" {
		t.Fatalf("got %q %q", id, name)
	}
}

func TestAKeepThatFailsIsSaidAtTheNextStart(t *testing.T) {
	s := startSession(t, Options{})
	createStore(t, s, "mine")
	// The note's name fits in the directory; a kept copy's longer one does not.
	saved := filepath.Join(t.TempDir(), strings.Repeat("p", 245)+".db")
	s.savedPath = saved
	if _, err := s.Keep(); err == nil {
		t.Skip("this file system takes longer names")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	removeDead(filepath.Dir(s.scratch), "")
	if got := TakeKept(saved); len(got) != 1 || got[0] != s.scratchDB {
		t.Fatalf("TakeKept = %q, want %q", got, s.scratchDB)
	}
	if _, err := os.Stat(s.scratchDB); err != nil {
		t.Fatalf("the cleaning removed it: %v", err)
	}
}

func TestTheLockIsHeldUntilTheFolderIsGone(t *testing.T) {
	for name, end := range map[string]func(*Session) error{
		"save":  (*Session).Save,
		"keep":  func(s *Session) error { _, err := s.Keep(); return err },
		"close": (*Session).Close,
	} {
		s := startSession(t, Options{SavedPath: filepath.Join(t.TempDir(), "p.db")})
		createStore(t, s, "mine")
		release := s.release
		s.release = func() {
			if _, err := os.Stat(filepath.Join(s.scratch, dirtyFile)); err == nil {
				t.Errorf("%s: unlocked while the changed database is still there", name)
			}
			release()
		}
		if err := end(s); err != nil {
			t.Fatal(err)
		}
	}
}
