package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/client"
)

func TestAppDrawsHeldWarningsAsToasts(t *testing.T) {
	for _, screen := range []string{"start", "workspace"} {
		t.Cleanup(client.HoldWarnings())
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "a.yaml"), miniMapping)
		a, _ := NewApp(context.Background(), Options{Dir: dir})
		a.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		if screen == "workspace" {
			a.Update(wsKey("enter"))
		}
		client.Warn("warning: signing key is readable by others")
		a.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		view := ansi.Strip(a.View().Content)
		if !strings.Contains(view, "Signing key is readable") {
			t.Fatalf("%s: no toast:\n%s", screen, view)
		}
	}
}

func TestAStartScreenToastOutlivesOpeningTheWorkspace(t *testing.T) {
	t.Cleanup(client.HoldWarnings())
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.yaml"), miniMapping)
	a, _ := NewApp(context.Background(), Options{Dir: dir})
	a.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	client.Warn("warning: signing key is readable by others")
	a.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	a.Update(wsKey("enter"))
	if a.ws == nil {
		t.Fatal("the workspace did not open")
	}
	if view := ansi.Strip(a.View().Content); !strings.Contains(view, "Signing key is readable") {
		t.Fatalf("toast lost:\n%s", view)
	}
}
