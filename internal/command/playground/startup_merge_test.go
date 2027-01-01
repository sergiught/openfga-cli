package playground

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/ui/toast"
)

const (
	modelA = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	storeA = "01BX5ZZKBKACTAV9WEVGEMMVRZ"
	storeB = "01BX5ZZKBKACTAV9WEVGEMMVR0"
)

func loadConfig(t *testing.T, path string) *config.Config {
	t.Helper()
	cfg, err := config.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func saveFile(t *testing.T, cfg *config.Config) {
	t.Helper()
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
}

// playgroundOn is a playground whose saved profile is p, and its config file.
func playgroundOn(t *testing.T, p config.Profile) (Model, string) {
	t.Helper()
	t.Setenv("OPENFGA_PROFILE", "")
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := loadConfig(t, path)
	cfg.Set("default", p)
	saveFile(t, cfg)
	cl, err := openfga.NewClient(p.APIURL)
	if err != nil {
		t.Fatal(err)
	}
	return newModel(context.Background(), cli.New(log.New(io.Discard), cfg, "test"), cl, p.StoreID, p.ModelID), path
}

// The first launch writes the config file, and another program may have just
// done so: what we connect to is what the file then says.
func TestTheFirstSaveDecidesWhatWeConnectTo(t *testing.T) {
	t.Setenv("OPENFGA_PROFILE", "")
	path := filepath.Join(t.TempDir(), "config.toml")
	ours, theirs := loadConfig(t, path), loadConfig(t, path)
	theirs.Set("default", config.Profile{APIURL: "https://new.example", StoreID: storeB})
	saveFile(t, theirs)

	r, _, err := startupConnection(cli.New(log.New(io.Discard), ours, "test"))
	if err != nil {
		t.Fatal(err)
	}
	if r.APIURL != "https://new.example" || r.StoreID != storeB {
		t.Fatalf("connecting to %s, store %q", r.APIURL, r.StoreID)
	}
}

// Dropping a bad model id takes in a switch to a profile with a good one.
func TestDroppingABadModelKeepsTheGoodOneOfAnotherProfile(t *testing.T) {
	t.Setenv("OPENFGA_PROFILE", "")
	path := filepath.Join(t.TempDir(), "config.toml")
	first := loadConfig(t, path)
	first.Set("default", config.Profile{APIURL: "https://a.example", StoreID: storeA, ModelID: "bad"})
	first.Set("other", config.Profile{APIURL: "https://b.example", StoreID: storeB, ModelID: modelA})
	saveFile(t, first)
	ours, theirs := loadConfig(t, path), loadConfig(t, path)
	theirs.Active = "other"
	saveFile(t, theirs)

	r, notice, err := startupConnection(cli.New(log.New(io.Discard), ours, "test"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Profile != "other" || r.ModelID != modelA || notice == "" {
		t.Fatalf("profile %q, model %q, notice %q", r.Profile, r.ModelID, notice)
	}
	if p, _ := loadConfig(t, path).Get("default"); p.ModelID != "" {
		t.Fatalf("the bad model id is still there: %q", p.ModelID)
	}
}

func TestABadModelFromTheEnvironmentIsDropped(t *testing.T) {
	t.Setenv("OPENFGA_MODEL_ID", "bad")
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := loadConfig(t, path)
	r, notice, err := startupConnection(cli.New(log.New(io.Discard), cfg, "test"))
	if err != nil || r.ModelID != "" || notice == "" {
		t.Fatalf("model %q, notice %q, %v", r.ModelID, notice, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the first launch should leave a config file: %v", err)
	}
}

// A model id is saved only beside the store it belongs to.
func TestAModelIsNotSavedBesideAnotherStore(t *testing.T) {
	m, path := playgroundOn(t, config.Profile{APIURL: "https://a.example", StoreID: storeA})
	theirs := loadConfig(t, path)
	theirs.Set("default", config.Profile{APIURL: "https://a.example", StoreID: storeB})
	saveFile(t, theirs)
	m.cli.Config.Icons = "off"
	saveFile(t, m.cli.Config)

	m.modelID = modelA
	if err := m.persistModel(); err != nil {
		t.Fatal(err)
	}
	if p, _ := loadConfig(t, path).Get("default"); p.StoreID != storeB || p.ModelID != "" {
		t.Fatalf("saved store %q with model %q", p.StoreID, p.ModelID)
	}
}

// Switching connects to the address another program just gave the profile.
func TestSwitchingConnectsToWhatTheSaveBroughtIn(t *testing.T) {
	m, path := playgroundOn(t, config.Profile{APIURL: "https://a.example"})
	m.cli.Config.Set("other", config.Profile{APIURL: "https://old.example"})
	saveFile(t, m.cli.Config)
	theirs := loadConfig(t, path)
	theirs.Set("other", config.Profile{APIURL: "https://new.example"})
	saveFile(t, theirs)

	m.switchProfile("other")
	if m.profile != "other" || m.activeAPIURL() != "https://new.example" {
		t.Fatalf("on %s at %s (%s)", m.profile, m.activeAPIURL(), m.status)
	}
}

// Editing the active profile connects with the header another program just
// gave it.
func TestEditingConnectsToWhatTheSaveBroughtIn(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("X-Gate")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"stores":[],"continuation_token":""}`)
	}))
	defer srv.Close()
	m, path := playgroundOn(t, config.Profile{APIURL: srv.URL})
	theirs := loadConfig(t, path)
	theirs.Set("default", config.Profile{APIURL: srv.URL, Headers: []string{"X-Gate: open"}})
	saveFile(t, theirs)

	m = submitEdit(t, m, srv.URL)
	if m.storeID != storeA {
		t.Fatalf("the edit was not saved: %q %q", m.formErr, m.status)
	}
	for _, err := range m.client.Stores.All(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got != "open" {
		t.Fatalf("sent X-Gate %q", got)
	}
}

// submitEdit saves the form that edits the default profile with store A.
func submitEdit(t *testing.T, m Model, url string) Model {
	t.Helper()
	m.recorder = apilog.NewRecorder(apiLogHistory)
	m.profileEditName, m.profileAuthMethod = "default", config.AuthNone
	form, _ := m.enterForm(formEditProfile)
	m = form.(Model)
	m.form.SetValues(profileFormValues(false, url, storeA, "", config.Auth{Method: config.AuthNone}))
	var after tea.Model = m
	for range 4 {
		after, _ = after.Update(key("enter"))
	}
	return after.(Model)
}

// Editing the profile on screen stays on it, also when another program made
// another profile the active one.
func TestEditingStaysOnTheProfileOnScreen(t *testing.T) {
	m, path := playgroundOn(t, config.Profile{APIURL: "https://a.example"})
	theirs := loadConfig(t, path)
	theirs.Set("other", config.Profile{APIURL: "https://b.example", StoreID: storeB})
	theirs.Active = "other"
	saveFile(t, theirs)
	m.cli.Config.Icons = "off"
	saveFile(t, m.cli.Config)

	m = submitEdit(t, m, "https://a.example")
	if m.profile != "default" || m.activeAPIURL() != "https://a.example" || m.storeID != storeA {
		t.Fatalf("on %s at %s, store %q (%s)", m.profile, m.activeAPIURL(), m.storeID, m.status)
	}
}

// A connection that can't be made from the saved config is said, and the one
// on screen stays.
func TestSettingsThatCannotConnectAreSaid(t *testing.T) {
	broken := []string{"no colon"}
	t.Run("switch", func(t *testing.T) {
		m, path := playgroundOn(t, config.Profile{APIURL: "https://a.example"})
		m.cli.Config.Set("other", config.Profile{APIURL: "https://b.example"})
		saveFile(t, m.cli.Config)
		theirs := loadConfig(t, path)
		theirs.Set("other", config.Profile{APIURL: "https://b.example", Headers: broken})
		saveFile(t, theirs)
		live := m.client

		m.switchProfile("other")
		levels := m.toasts.Levels()
		if m.profile != "default" || m.client != live || len(levels) == 0 || levels[len(levels)-1] != toast.Error {
			t.Fatalf("on %s: %v", m.profile, levels)
		}
		if got := loadConfig(t, path).Active; got != "default" {
			t.Fatalf("saved %s as the active profile", got)
		}
	})
	t.Run("edit", func(t *testing.T) {
		m, path := playgroundOn(t, config.Profile{APIURL: "https://a.example"})
		theirs := loadConfig(t, path)
		theirs.Set("default", config.Profile{APIURL: "https://a.example", Headers: broken})
		saveFile(t, theirs)
		live := m.client

		m = submitEdit(t, m, "https://a.example")
		if m.client != live || !strings.Contains(m.status, "can't connect") {
			t.Fatalf("status %q", m.status)
		}
		if p, _ := loadConfig(t, path).Get("default"); p.StoreID != storeA {
			t.Fatalf("the edit was not saved: store %q", p.StoreID)
		}
	})
}
