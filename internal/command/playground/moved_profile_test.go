package playground

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/log/v2"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
)

// Another program gives the profile a new server address, and a save of
// something else brings it in. The ids on screen are still the old server's.
func TestIDsAreNotSavedOnAProfileThatMovedToAnotherServer(t *testing.T) {
	t.Setenv("OPENFGA_PROFILE", "")
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg, err := config.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Set("default", config.Profile{APIURL: "https://old.example"})
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	cl, _ := openfga.NewClient("https://old.example")
	m := newModel(context.Background(), cli.New(log.New(io.Discard), cfg, "test"), cl, "", "")

	other, _ := config.LoadFrom(path)
	other.Set("default", config.Profile{APIURL: "https://new.example"})
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	cfg.Icons = "off"
	if err := m.saveConfig(); err != nil {
		t.Fatal(err)
	}

	m.storeID, m.modelID = "store-old", "model-old"
	for name, persist := range map[string]func() error{"store": m.persistStore, "model": m.persistModel} {
		if err := persist(); err == nil || !strings.Contains(err.Error(), "another server") {
			t.Errorf("%s: want the reason it was not saved, got %v", name, err)
		}
	}
	saved, _ := config.LoadFrom(path)
	if p, _ := saved.Get("default"); p.StoreID != "" || p.ModelID != "" || p.APIURL != "https://new.example" {
		t.Fatalf("the old server's ids were saved: %+v", p)
	}

	// Selecting the profile again connects to its new address, and ids are saved.
	m.switchProfile("default")
	if m.activeAPIURL() != "https://new.example" {
		t.Fatalf("still connected to %s (%s)", m.activeAPIURL(), m.status)
	}
	m.storeID = "store-new"
	if err := m.persistStore(); err != nil {
		t.Fatal(err)
	}
}

func TestEditingAProfileKeepsItsSecretRevision(t *testing.T) {
	next := config.Auth{Method: config.AuthAPIToken}
	preserveProfileSecrets(&next, config.Auth{Method: config.AuthAPIToken, Token: "keyring:managed", SecretRevision: "r1"})
	if next.SecretRevision != "r1" {
		t.Fatalf("revision = %q", next.SecretRevision)
	}
}
