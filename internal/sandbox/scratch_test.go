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

	removeDead(root)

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
	removeDead(root)
	if _, err := os.Stat(s.scratchDB); err != nil {
		t.Fatalf("removed under a running session: %v", err)
	}
}
