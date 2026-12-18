package playground

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/motion"
)

// themedModel is newTestModel with a config that persists to disk, and the
// global theme/motion state restored when the test ends.
func themedModel(t *testing.T) (Model, string) {
	t.Helper()
	path := configtest.Isolate(t)
	prevTheme := style.Active
	prevMotion := motion.Enable(true)
	t.Cleanup(func() {
		style.Apply(prevTheme)
		motion.Enable(prevMotion)
	})
	style.Apply(theme.Default())
	cfg, err := config.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	cl, _ := openfga.NewClient("http://localhost:8080")
	a := cli.New(log.New(io.Discard), cfg, "test")
	var tm tea.Model = newModel(context.Background(), a, cl, "store-1", "")
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 140, Height: 50})
	tm, _ = tm.Update(tuplesLoadedMsg{tuples: []openfga.Tuple{
		{Key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:roadmap"}},
	}})
	return tm.(Model), path
}

func reloadConfig(t *testing.T, path string) *config.Config {
	t.Helper()
	cfg, err := config.LoadFrom(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestPaletteToggleMotion(t *testing.T) {
	m, path := themedModel(t)
	got, _ := pickPalette(t, openPaletteOn(t, m), "Motion: turn off")
	if motion.Enabled() {
		t.Fatal("motion should be disabled")
	}
	if cfg := reloadConfig(t, path); cfg.Motion != "off" {
		t.Fatalf("persisted motion = %q, want off", cfg.Motion)
	}
	found := false
	for _, c := range got.paletteCommands() {
		if c.title == "Motion: turn on" {
			found = true
		}
		if c.title == "Motion: turn off" {
			t.Fatal("still offering turn off")
		}
	}
	if !found {
		t.Fatal("palette should now offer Motion: turn on")
	}
}

func TestPaletteThemeSwitch(t *testing.T) {
	m, path := themedModel(t)
	before := m.tuplesList.View()
	got, _ := pickPalette(t, openPaletteOn(t, m), "Theme: mono")
	if style.Active.Name != "mono" {
		t.Fatalf("active theme = %q, want mono", style.Active.Name)
	}
	if cfg := reloadConfig(t, path); cfg.Theme != "mono" {
		t.Fatalf("persisted theme = %q, want mono", cfg.Theme)
	}
	after := got.tuplesList.View()
	if after == before {
		t.Fatal("list rows did not restyle after the theme switch")
	}
	// mono carries no colour, so any colour SGR left means the cached
	// row styles were not rebuilt.
	if strings.Contains(after, "38;") || strings.Contains(after, "48;") {
		t.Fatalf("list still carries colour after switching to mono: %q", after)
	}
	if motion.Enabled() {
		t.Fatal("mono must disable motion")
	}
	if sp := got.spinner.View(); strings.Contains(sp, "38;") || strings.Contains(sp, "48;") {
		t.Fatalf("spinner still carries colour after switching to mono: %q", sp)
	}
	for _, c := range got.paletteCommands() {
		if c.title == "Theme: mono" {
			t.Fatal("active theme must not be offered")
		}
	}
}

func TestPaletteGlyphsCycle(t *testing.T) {
	m, _ := themedModel(t)
	prev := icons.Current()
	icons.Apply(icons.ModeUnicode)
	t.Cleanup(func() { icons.Apply(prev) })
	m.cli.Config.Icons = "unicode"
	got, _ := pickPalette(t, openPaletteOn(t, m), "Glyphs: cycle")
	if got.cli.Config.Icons != "off" {
		t.Fatalf("Icons = %q, want off (unicode advanced one rung)", got.cli.Config.Icons)
	}
}

func openPaletteOn(t *testing.T, m Model) Model {
	t.Helper()
	nm, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	return nm.(Model)
}
