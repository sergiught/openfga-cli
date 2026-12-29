package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNameFileRefusesAnExistingFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "mapping.yaml"), miniMapping)
	h := newHarness(t, nil, nil, func(s *Session) component { return newNameFile(s, dir) })

	h.press("enter")
	if h.closed {
		t.Fatal("an existing file was accepted")
	}
	if v := plain(h.view(60, 10)); !strings.Contains(v, "already exists") {
		t.Fatalf("no inline refusal:\n%s", v)
	}

	// Correcting the name works: the form is still live after a refusal.
	h.press("ctrl+a", "ctrl+k")
	h.typeText("fresh.yaml")
	h.press("enter")
	if !h.closed || h.result != filepath.Join(dir, "fresh.yaml") {
		t.Fatalf("closed = %v, result = %#v", h.closed, h.result)
	}
}

func TestNameFileDefaultsAndEsc(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, nil, nil, func(s *Session) component { return newNameFile(s, dir) })
	h.press("enter")
	if !h.closed || h.result != filepath.Join(dir, "mapping.yaml") {
		t.Fatalf("closed = %v, result = %#v", h.closed, h.result)
	}
	h = newHarness(t, nil, nil, func(s *Session) component { return newNameFile(s, dir) })
	h.press("esc")
	if !h.closed || h.result != nil {
		t.Fatalf("closed = %v, result = %#v", h.closed, h.result)
	}
}

func TestNameFileCursorAtEnd(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, nil, nil, func(s *Session) component { return newNameFile(s, dir) })
	h.typeText(".yml")
	h.press("enter")
	if !h.closed || h.result != filepath.Join(dir, "mapping.yaml.yml") {
		t.Fatalf("closed = %v, result = %#v; want typing to extend the default name", h.closed, h.result)
	}
	keys := strings.Join(newNameFile(h.s, dir).Keys(), "|")
	if !strings.Contains(keys, "↵ create") || !strings.Contains(keys, "esc back") {
		t.Fatalf("keys = %q, want the confirm and back keys", keys)
	}
}

// In a deep directory the refusal still names the file the user typed, in full.
func TestNameFileRefusalNamesTheTypedFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), strings.Repeat("deeply-nested-", 6), "dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "existing-mapping.yaml"), miniMapping)
	h := newHarness(t, nil, nil, func(s *Session) component { return newNameFile(s, dir) })

	h.press("ctrl+a", "ctrl+k")
	h.typeText("existing-mapping.yaml")
	h.press("enter")
	if h.closed {
		t.Fatal("an existing file was accepted")
	}
	if v := plain(h.view(60, 10)); !strings.Contains(v, "already exists: existing-mapping.yaml") {
		t.Fatalf("the refusal lost the typed name:\n%s", v)
	}
}

// An empty name stands for the default file, and the refusal says which.
func TestNameExistsMessageNamesTheFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "mapping.yaml"), miniMapping)
	h := newHarness(t, nil, nil, func(s *Session) component { return newNameFile(s, dir) })

	h.press("ctrl+a", "ctrl+k", "enter")
	if h.closed {
		t.Fatal("an existing file was accepted")
	}
	if v := plain(h.view(60, 10)); !strings.Contains(v, "already exists: mapping.yaml") {
		t.Fatalf("the refusal does not name the file:\n%s", v)
	}
}
