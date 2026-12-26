package configcmd

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/config"
)

const twoProfiles = "version = 1\nactive_profile = \"default\"\n\n[profiles.default]\napi_url = \"" + serverA +
	"\"\nstore_id = \"01OLD\"\n\n[profiles.other]\napi_url = \"http://other:8080\"\n"

// another is what a second program does to the file after the wizard read it.
func another(t *testing.T, path, was, is string) {
	t.Helper()
	file, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(file), was) {
		t.Fatalf("no %q: %v\n%s", was, err, file)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(file), was, is, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWizardTriesAgainAfterAnotherProgramChangedTheSameSetting(t *testing.T) {
	m, path := typedSecret(t, nil, twoProfiles)
	another(t, path, "01OLD", "01THEIRS")
	m.Update(key("enter"))
	for _, sz := range [][2]int{{44, 16}, {100, 30}} {
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		view := flat(m)
		for _, want := range []string{"Not saved", "another program changed store_id", "saves your answers over it."} {
			if !strings.Contains(view, want) {
				t.Errorf("%dx%d: no %q:\n%s", sz[0], sz[1], want, drawn(m))
			}
		}
	}
	m.Update(key("t"))
	if !m.done {
		t.Fatalf("not saved:\n%s", drawn(m))
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := cfg.Get("default"); p.StoreID != "01S1" {
		t.Errorf("store = %q", p.StoreID)
	}
}

func TestWizardSavesBesideAnotherProgramSChange(t *testing.T) {
	m, path := typedSecret(t, nil, twoProfiles)
	another(t, path, "http://other:8080", "http://moved:8080")
	m.Update(key("enter"))
	if !m.done || m.after != nil {
		t.Fatalf("stopped: %v\n%s", m.after, drawn(m))
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	mine, _ := cfg.Get("default")
	theirs, _ := cfg.Get("other")
	if mine.StoreID != "01S1" || theirs.APIURL != "http://moved:8080" {
		t.Errorf("mine %q, theirs %q", mine.StoreID, theirs.APIURL)
	}
}

// `ofga theme nord` in a second terminal, while init asks its questions on a
// machine that has no config file yet.
func TestWizardSavesIntoAConfigMadeSinceItStarted(t *testing.T) {
	m, _ := typedSecret(t, nil)
	theirs, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	theirs.Theme = "nord"
	if err := theirs.Save(); err != nil {
		t.Fatal(err)
	}
	m.Update(key("enter"))
	if !m.done || m.after != nil {
		t.Fatalf("stopped: %v\n%s", m.after, drawn(m))
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := cfg.Get("default"); cfg.Theme != "nord" || p.StoreID != "01S1" {
		t.Errorf("theme %q, profile %+v", cfg.Theme, p)
	}
}
