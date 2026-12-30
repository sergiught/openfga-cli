package playground

import (
	"context"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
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
	cl := offlineClient()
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

// colourSGR is a whole sequence that sets a colour: a region marker is an
// escape sequence too, and its numbers can spell the start of one.
var colourSGR = regexp.MustCompile(`\x1b\[(?:[0-9]+;)*[34]8;[0-9;]*m`)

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
	if colourSGR.MatchString(after) {
		t.Fatalf("list still carries colour after switching to mono: %q", after)
	}
	if motion.Enabled() {
		t.Fatal("mono must disable motion")
	}
	if sp := got.spinner.View(); colourSGR.MatchString(sp) {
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
	got, _ := pickPalette(t, openPaletteOn(t, m), "Icons: next style")
	if got.cli.Config.Icons != "off" {
		t.Fatalf("Icons = %q, want off (unicode advanced one rung)", got.cli.Config.Icons)
	}
}

func openPaletteOn(t *testing.T, m Model) Model {
	t.Helper()
	nm, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	return nm.(Model)
}

func TestPaletteEnterByID(t *testing.T) {
	m := newTestModel().(Model)
	m.width, m.height = 140, 50
	m.resize()
	m.storeID = ""
	nm, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	tm := nm
	for _, r := range "Help" {
		tm, _ = tm.Update(key(string(r)))
	}
	// Store-gated rows appear after the list was built, shifting indexes.
	mm := tm.(Model)
	mm.storeID = "store-1"
	nm, _ = mm.Update(key("enter"))
	got := nm.(Model)
	if !got.helpOpen {
		t.Fatal("enter on Help ran some other command")
	}
}

func TestPaletteQuitHint(t *testing.T) {
	m := openPalette(t)
	for _, c := range m.paletteCommands() {
		if c.title == "Quit" && c.keyHint != "ctrl+c" {
			t.Fatalf("Quit hint = %q, want ctrl+c", c.keyHint)
		}
	}
}

func TestPaletteCoverage(t *testing.T) {
	m := openPalette(t)
	m.cli.Config.Set("alpha", config.Profile{APIURL: "http://a"})
	m.cli.Config.Set("beta", config.Profile{APIURL: "http://b"})
	have := map[string]string{}
	for _, c := range m.paletteCommands() {
		if _, dup := have[c.title]; dup {
			t.Errorf("duplicate title %q", c.title)
		}
		have[c.title] = c.keyHint
	}
	for _, w := range []string{"Add profile", "Create store",
		"Server filter", "Cost view", "Recent queries", "Optimize model", "Benchmark model"} {
		if h, ok := have[w]; !ok || h == "" {
			t.Errorf("row %q missing or hintless (hint %q)", w, h)
		}
	}
	for _, w := range []string{"Profile: alpha", "Profile: beta"} {
		if _, ok := have[w]; !ok {
			t.Errorf("row %q missing", w)
		}
	}
}

func TestPaletteCurrentThemeMarked(t *testing.T) {
	m, path := themedModel(t)
	cur := style.Active.Name
	prev := icons.Current()
	t.Cleanup(func() { icons.Apply(prev) })
	for mode, suffix := range map[icons.Mode]string{icons.ModeUnicode: " ✓ current", icons.ModeOff: " (current)"} {
		icons.Apply(mode)
		want := "Theme: " + cur + suffix
		ok := false
		for _, c := range m.paletteCommands() {
			ok = ok || c.title == want
		}
		if !ok {
			t.Errorf("mode %v: no %q row", mode, want)
		}
	}
	icons.Apply(icons.ModeOff)
	title := "Theme: " + cur + " (current)"
	before := m.cli.Config.Theme
	m = openPaletteOn(t, m)
	found := false
	for _, c := range m.paletteCommands() {
		if c.title == title {
			found = true
		}
	}
	if !found {
		t.Fatalf("no %q row", title)
	}
	got, _ := pickPalette(t, m, "Theme: "+cur)
	if style.Active.Name != cur {
		t.Fatalf("theme changed to %q", style.Active.Name)
	}
	if got.cli.Config.Theme != before || reloadConfig(t, path).Theme != before {
		t.Fatal("choosing the current theme changed the config")
	}
}

func TestPaletteThemePreviewRestores(t *testing.T) {
	m, path := themedModel(t)
	orig := style.Active.Name
	m = openPaletteOn(t, m)
	var tm tea.Model = m
	for _, r := range "Theme: dracula" {
		tm, _ = tm.Update(key(string(r)))
	}
	if style.Active.Name != "dracula" {
		t.Fatalf("preview did not apply: %q", style.Active.Name)
	}
	if reloadConfig(t, path).Theme == "dracula" {
		t.Fatal("preview was saved")
	}
	nm, _ := tm.Update(key("esc"))
	m = nm.(Model)
	if style.Active.Name != orig {
		t.Fatalf("esc left %q, want %q", style.Active.Name, orig)
	}
	if reloadConfig(t, path).Theme == "dracula" {
		t.Fatal("esc saved the theme")
	}

	// Choosing keeps and saves it.
	pickPalette(t, openPaletteOn(t, m), "Theme: dracula")
	if style.Active.Name != "dracula" || reloadConfig(t, path).Theme != "dracula" {
		t.Fatalf("choose: active %q saved %q", style.Active.Name, reloadConfig(t, path).Theme)
	}
}

// previewThenClose opens the palette on a Theme: dracula preview, applies
// close, and checks the original theme is back with nothing saved.
func previewThenClose(t *testing.T, name string, closeFn func(tm tea.Model) tea.Model) {
	t.Helper()
	m, path := themedModel(t)
	orig := style.Active.Name
	var tm tea.Model = openPaletteOn(t, m)
	for _, r := range "Theme: dracula" {
		tm, _ = tm.Update(key(string(r)))
	}
	if style.Active.Name != "dracula" {
		t.Fatalf("%s: preview did not apply", name)
	}
	tm = closeFn(tm)
	if style.Active.Name != orig {
		t.Fatalf("%s: theme = %q, want %q", name, style.Active.Name, orig)
	}
	if p := tm.(Model).pal; p != nil && p.themeOrig != "" {
		t.Fatalf("%s: preview state left over: %q", name, p.themeOrig)
	}
	if reloadConfig(t, path).Theme == "dracula" {
		t.Fatalf("%s: preview was saved", name)
	}
}

func TestPaletteThemePreviewRestoresOnOtherCloses(t *testing.T) {
	previewThenClose(t, "outside click", func(tm tea.Model) tea.Model {
		tm.View()
		nm, _ := tm.Update(tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
		if nm.(Model).pal != nil {
			t.Fatal("outside click left the palette open")
		}
		return nm
	})
	previewThenClose(t, "ctrl+k", func(tm tea.Model) tea.Model {
		nm, _ := tm.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
		return nm
	})
	previewThenClose(t, "a question", func(tm tea.Model) tea.Model {
		m := tm.(Model)
		m.modelApplying = true
		nm, _ := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		if m = nm.(Model); m.confirm == nil || m.pal != nil {
			t.Fatal("ctrl+c did not ask in the palette's place")
		}
		nm, _ = m.Update(key("esc"))
		if nm.(Model).confirm != nil {
			t.Fatal("esc left the question open")
		}
		return nm
	})
	previewThenClose(t, "non-theme row", func(tm tea.Model) tea.Model {
		for range "Theme: dracula" {
			tm, _ = tm.Update(key("backspace"))
		}
		for _, r := range "Help" {
			tm, _ = tm.Update(key(string(r)))
		}
		nm, _ := tm.Update(key("enter"))
		if !nm.(Model).helpOpen {
			t.Fatal("Help did not run")
		}
		return nm
	})
	previewThenClose(t, "cursor off theme row", func(tm tea.Model) tea.Model {
		for range "Theme: dracula" {
			tm, _ = tm.Update(key("backspace"))
		}
		for _, r := range "Help" {
			tm, _ = tm.Update(key(string(r)))
		}
		nm, _ := tm.Update(key("esc"))
		return nm
	})
}

func TestPaletteMovingOffThemeRowRestores(t *testing.T) {
	m, path := themedModel(t)
	orig := style.Active.Name
	var tm tea.Model = openPaletteOn(t, m)
	for _, r := range "Theme: dracula" {
		tm, _ = tm.Update(key(string(r)))
	}
	if style.Active.Name != "dracula" {
		t.Fatal("preview did not apply")
	}
	for range "Theme: dracula" {
		tm, _ = tm.Update(key("backspace"))
	}
	for _, r := range "Help" {
		tm, _ = tm.Update(key(string(r)))
	}
	if tm.(Model).pal == nil || style.Active.Name != orig {
		t.Fatalf("moving to a non-theme row: open=%v theme=%q want %q", tm.(Model).pal != nil, style.Active.Name, orig)
	}
	if reloadConfig(t, path).Theme == "dracula" {
		t.Fatal("preview was saved")
	}
}

func TestPaletteNewRowsRunTheirKeys(t *testing.T) {
	cases := []struct {
		row   string
		check func(Model) bool
	}{
		{"Server filter", func(m Model) bool { return m.formKind == formTupleFilter }},
		{"Cost view", func(m Model) bool { return m.section == secModel && m.graphView == 1 }},
		{"Recent queries", func(m Model) bool { return m.section == secQuery && m.historyPicking }},
		{"Optimize model", func(m Model) bool { return m.section == secModel && m.opt.view == optReview }},
		{"Benchmark model", func(m Model) bool { return m.section == secModel && m.opt.view == optBench }},
	}
	for _, c := range cases {
		t.Run(c.row, func(t *testing.T) {
			m, _ := themedModel(t)
			nm, _ := m.Update(modelLoadedMsg{modelID: "model-1", graph: sampleGraph(), dsl: "model\n  schema 1.1\n\ntype user\n"})
			m = nm.(Model)
			m.history = []histEntry{{}}
			got, _ := pickPalette(t, openPaletteOn(t, m), c.row)
			if !c.check(got) {
				t.Fatalf("%s did not do what its key does (section %v)", c.row, got.section)
			}
		})
	}
}

// hasBackgroundSGR reports whether s sets a background colour: 48;..., 40-47,
// or 100-107.
func hasBackgroundSGR(s string) bool {
	re := regexp.MustCompile(`\x1b\[([0-9;]*)m`)
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		for _, p := range strings.Split(m[1], ";") {
			n, err := strconv.Atoi(p)
			if err == nil && (n >= 40 && n <= 47 || n >= 100 && n <= 107) {
				return true
			}
		}
		if strings.HasPrefix(m[1], "48;") || strings.Contains(m[1], ";48;") {
			return true
		}
	}
	return false
}

func TestMonoPaintsNoBackground(t *testing.T) {
	m, _ := themedModel(t)
	style.Apply(theme.Mono())
	v := m.View()
	if v.BackgroundColor != nil {
		t.Errorf("mono View.BackgroundColor = %v, want nil", v.BackgroundColor)
	}
	if hasBackgroundSGR(v.Content) {
		t.Errorf("mono frame contains a background SGR:\n%q", v.Content)
	}
}
