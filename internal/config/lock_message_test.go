package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSaveIntoReadOnlyDirNamesThePathOnce(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions are not enforced here")
	}
	dir := filepath.Join(t.TempDir(), "cfg")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	c, err := LoadFrom(filepath.Join(dir, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	err = c.Save()
	if err == nil || strings.Count(err.Error(), "config.yaml") != 1 {
		t.Fatalf("Save = %v", err)
	}
}

func TestMissingActiveProfileSaysHowToPickOne(t *testing.T) {
	c := New()
	c.Profiles = map[string]Profile{"local": {APIURL: "http://localhost:8080"}}
	c.Active = "gone"
	_, err := c.Resolve(Overrides{})
	if !errors.Is(err, ErrNoProfile) || !strings.Contains(err.Error(), "available: local") ||
		!strings.Contains(err.Error(), "pick one with `ofga profiles use <name>`") {
		t.Fatalf("Resolve = %v", err)
	}
	// A name asked for by flag is not the config's choice to repair.
	if _, err = c.Resolve(Overrides{Profile: "typo"}); strings.Contains(err.Error(), "profiles use") {
		t.Fatalf("Resolve = %v", err)
	}
}
