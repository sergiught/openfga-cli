//go:build !windows

package tui

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestPipesNamedYAMLAreNeverOpened(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe.yaml")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fifo, filepath.Join(dir, "link.yml")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "real.yaml"), miniMapping)

	withTimeout(t, "mappingRules", func() {
		if _, ok := mappingRules(fifo); ok {
			t.Error("a pipe is a mapping")
		}
	})
	withTimeout(t, "findMappings", func() {
		got := findMappings(dir)
		if len(got) != 1 || got[0].path != "real.yaml" {
			t.Errorf("found %v, want only real.yaml", got)
		}
	})
	withTimeout(t, "openPath", func() {
		if _, err := openPath(context.Background(), fifo); err == nil {
			t.Error("a pipe opened")
		}
	})
}

// withTimeout fails the test, rather than hanging the suite, when f blocks.
func withTimeout(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("%s blocked on a named pipe", what)
	}
}
