package playground

import (
	"os"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/config"
)

// A save that clashed says how to go on, and doing that works.
func TestSelectingTheProfileAgainLoadsWhatTheSaveClashedWith(t *testing.T) {
	m, path := playgroundOn(t, config.Profile{APIURL: "https://old.example"})
	theirs := loadConfig(t, path)
	theirs.Set("default", config.Profile{APIURL: "https://new.example"})
	saveFile(t, theirs)

	m.storeID = storeA
	err := m.persistStore()
	if err == nil {
		t.Fatal("the store of the old server was saved on the new one")
	}
	m.configSaveErrCmd(err)
	if !strings.Contains(m.status, "select your profile in Profiles") {
		t.Fatalf("status %q", m.status)
	}

	m.switchProfile("default")
	if m.activeAPIURL() != "https://new.example" {
		t.Fatalf("still at %s: %s", m.activeAPIURL(), m.status)
	}
	m.storeID = storeB
	if err := m.persistStore(); err != nil {
		t.Fatal(err)
	}
	if p, _ := loadConfig(t, path).Get("default"); p.APIURL != "https://new.example" || p.StoreID != storeB {
		t.Fatalf("saved %s, store %q", p.APIURL, p.StoreID)
	}
}

// Our own pick of a profile is the newer one.
func TestSwitchingAfterAnotherProgramSwitched(t *testing.T) {
	m, path := playgroundOn(t, config.Profile{APIURL: "https://a.example"})
	for _, name := range []string{"b", "c"} {
		m.cli.Config.Set(name, config.Profile{APIURL: "https://" + name + ".example"})
	}
	saveFile(t, m.cli.Config)
	theirs := loadConfig(t, path)
	theirs.Active = "b"
	saveFile(t, theirs)

	m.switchProfile("c")
	if got := loadConfig(t, path).Active; m.profile != "c" || got != "c" {
		t.Fatalf("on %s, saved %s: %s", m.profile, got, m.status)
	}
}

func TestSelectingTheProfileAgainReconnectsOnlyAfterAChange(t *testing.T) {
	m, path := playgroundOn(t, config.Profile{APIURL: "https://a.example"})
	live := m.client
	m.switchProfile("default")
	if m.client != live || m.status != "Already on profile default." {
		t.Fatalf("status %q", m.status)
	}

	theirs := loadConfig(t, path)
	theirs.Set("default", config.Profile{APIURL: "https://a.example", Headers: []string{"X-Gate: open"}})
	saveFile(t, theirs)
	m.switchProfile("default")
	if m.client == live {
		t.Fatalf("the new header is not used: %s", m.status)
	}
	live = m.client
	m.switchProfile("default")
	if m.client != live {
		t.Fatal("reconnected although nothing changed")
	}
}

func TestSwitchingWithAnUnreadableConfigKeepsTheConnection(t *testing.T) {
	m, path := playgroundOn(t, config.Profile{APIURL: "https://a.example"})
	m.cli.Config.Set("other", config.Profile{APIURL: "https://b.example"})
	saveFile(t, m.cli.Config)
	if err := os.WriteFile(path, []byte("= broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	live := m.client
	if cmd := m.switchProfile("other"); cmd == nil || m.client != live || m.profile != "default" {
		t.Fatalf("on %s: %q", m.profile, m.status)
	}
	if _, ok := m.cli.Config.Get("other"); !ok {
		t.Fatal("the config we hold is gone")
	}
}
