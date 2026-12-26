package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveIntoReadOnlyDirNamesThePathOnce(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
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
