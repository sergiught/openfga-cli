package configcmd

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/log/v2"

	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// typedSecret is a new profile's Review after a client secret was typed, saving
// as init does.
func typedSecret(t *testing.T, keyringErr error, file ...string) (*wizardModel, string) {
	t.Helper()
	keyring.MockInitWithError(keyringErr)
	t.Cleanup(keyring.MockInit)
	path := configtest.Isolate(t)
	if len(file) > 0 {
		if err := os.WriteFile(path, []byte(file[0]), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	c := cli.New(log.New(io.Discard), cfg, "test")
	m := newTestWizard(&fakeProber{})
	m.save = func(v wizardValues) error { return saveInit(&cobra.Command{}, c, "default", v) }
	m.values = wizardValues{apiURL: serverA, storeID: "01S1", auth: config.Auth{
		Method: config.AuthClientCredentials, ClientID: "cid", ClientSecret: "s3cret-typed",
		TokenURL: "https://issuer.example/token",
	}}
	m.step, m.row = stepReview, rowSave
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m, path
}

func TestWizardStaysOpenWithoutAKeyring(t *testing.T) {
	m, path := typedSecret(t, io.ErrClosedPipe)
	_, cmd := m.Update(key("enter"))
	if m.done || cmd != nil {
		t.Fatal("the wizard closed although nothing was saved")
	}
	view := strings.Join(strings.Fields(strings.ReplaceAll(drawn(m), "│", "")), " ")
	for _, want := range []string{
		"Not saved", "There is no OS keyring here to keep the client secret",
		"--auth-client-secret-file FILE", "OPENFGA_CLIENT_SECRET",
		"Save all but the secret", "Try again",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q:\n%s", want, drawn(m))
		}
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a config file was written")
	}

	// Without a keyring enter rests on what can work.
	if view := drawn(m); !strings.Contains(view, "❯ Save all but the secret") ||
		!strings.Contains(view, "s save all but the secret") {
		t.Fatalf("focus or footer:\n%s", view)
	}
	// Trying again fails the same way.
	m.Update(key("t"))
	if m.done || !strings.Contains(drawn(m), "Save all but the secret") {
		t.Fatalf("after trying again:\n%s", drawn(m))
	}

	// esc goes back to Review with every answer.
	m.Update(key("esc"))
	if view := drawn(m); !strings.Contains(view, serverA) || !strings.Contains(view, "01S1") {
		t.Fatalf("answers lost:\n%s", view)
	}
}

func TestWizardSavesAllButTheSecret(t *testing.T) {
	m, path := typedSecret(t, io.ErrClosedPipe)
	m.Update(key("enter"))
	press(t, m, "key:s")
	if !m.done {
		t.Fatalf("not saved:\n%s", drawn(m))
	}
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{serverA, "01S1", "cid", "https://issuer.example/token"} {
		if !strings.Contains(string(file), want) {
			t.Errorf("no %q in the file:\n%s", want, file)
		}
	}
	if strings.Contains(string(file), "s3cret") {
		t.Fatalf("the secret is in the file:\n%s", file)
	}
	if m.values.withheld != "client_secret" {
		t.Fatalf("withheld = %q", m.values.withheld)
	}
}

func TestWizardSaveFailureFitsTheSmallestTerminal(t *testing.T) {
	m, _ := typedSecret(t, io.ErrClosedPipe)
	m.Update(tea.WindowSizeMsg{Width: 44, Height: 16})
	m.Update(key("enter"))
	view := drawn(m)
	if n := len(strings.Split(view, "\n")); n != 16 {
		t.Fatalf("%d rows:\n%s", n, view)
	}
	for _, want := range []string{"--auth-client-secret-file", "OPENFGA_CLIENT_SECRET", "all but the secret", "Try again"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q:\n%s", want, view)
		}
	}
}

func TestInitLastWords(t *testing.T) {
	const next = "next: run `ofga stores list` to check the connection"
	m := newTestWizard(&fakeProber{})
	if got := lastWords(nil); got != next {
		t.Errorf("flags only: %q", got)
	}
	// Saved without the test having run, or after it failed.
	if got := lastWords(m); got != next {
		t.Errorf("not tested: %q", got)
	}
	m.probed, m.connErr = true, io.ErrUnexpectedEOF
	if got, want := lastWords(m), "The connection test failed. Run ofga init again."; got != want {
		t.Errorf("failed test: %q", got)
	}
	m.connErr = nil
	if got, want := lastWords(m), "Ready. Run ofga to open it, ofga playground to practise, or ofga mappings to turn events into tuples."; got != want {
		t.Errorf("connected: %q", got)
	}
	m.values.withheld = "client_secret"
	if got, want := lastWords(m), "Saved without the client secret. Give it with --auth-client-secret-file FILE "+
		"or OPENFGA_CLIENT_SECRET, then run ofga."; got != want {
		t.Errorf("without the secret: %q", got)
	}
	m.values.withheld = "private_key"
	if got, want := lastWords(m), "Saved without the private key. Give it with --auth-private-key-file FILE "+
		"or OPENFGA_KEY_FILE, then run ofga."; got != want {
		t.Errorf("without the key: %q", got)
	}
}

func TestWizardReviewShowsEachThingOnce(t *testing.T) {
	m, _, _ := existingWizard(t, profileCLI(t, oldProfile(config.Auth{})))
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	view := drawn(m)
	if n := strings.Count(view, "Review"); n != 1 {
		t.Errorf("Review is written %d times:\n%s", n, view)
	}
	// The button alone saves; enter is on it until a row is chosen.
	if strings.Contains(view, "▎ Save") || !strings.Contains(view, "❯ Save") {
		t.Errorf("Save is not only the focused button:\n%s", view)
	}
	m.Update(key("down"))
	if view := drawn(m); !strings.Contains(view, "▎ API URL") || strings.Contains(view, "❯ Save") {
		t.Errorf("on a row:\n%s", view)
	}
}

func TestWizardSaysAServerHasNoStores(t *testing.T) {
	m := newTestWizard(&fakeProber{})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(reply(t, m.enter(stepProbe)))
	m.Update(key("enter"))
	const want = "This server has no stores yet."
	if got := flat(m); m.step != stepStore || !strings.Contains(got, want) || !strings.Contains(got, "Continue without a store") {
		t.Fatalf("no note:\n%s", drawn(m))
	}
	m.Update(tea.WindowSizeMsg{Width: 44, Height: 16})
	if view := drawn(m); !strings.Contains(view, "no stores yet") || !strings.Contains(view, "Continue without a store") ||
		!strings.Contains(view, "ofga stores create") {
		t.Fatalf("at 44x16:\n%s", view)
	}
}

func TestWizardButtonsStayOnOneRow(t *testing.T) {
	for _, sz := range [][2]int{{44, 16}, {60, 20}, {80, 24}, {100, 30}, {160, 50}} {
		rows := map[int][]string{}
		for _, s := range lookSteps() {
			configtest.Isolate(t)
			m := s.open(t, sz[0], sz[1])
			m.viewString()
			y := region(t, m, "key:esc").Y
			rows[y] = append(rows[y], s.name)
		}
		if len(rows) != 1 {
			t.Errorf("%dx%d: the buttons move: %v", sz[0], sz[1], rows)
		}
	}
}

func TestWizardCutsALongFailureWithAnEllipsis(t *testing.T) {
	m, _ := typedSecret(t, nil)
	m.save = func(wizardValues) error {
		return errors.New("save config: write config file: " + strings.Repeat("the disk said no; ", 30))
	}
	m.Update(tea.WindowSizeMsg{Width: 44, Height: 16})
	m.Update(key("enter"))
	view := drawn(m)
	if strings.Contains(view, "save config") || !strings.Contains(view, "…") || !strings.Contains(view, "write config file") {
		t.Fatalf("cut badly:\n%s", view)
	}
}

// Saving moves every profile's secret into the keyring, so without one a secret
// written in another profile stops it, whatever this setup leaves out.
func TestWizardNamesTheProfileThatStopsTheSave(t *testing.T) {
	const file = "active = \"old\"\n\n[profiles.old]\napi_url = \"http://old:8080\"\n\n" +
		"[profiles.old.auth]\nmethod = \"api_token\"\ntoken = \"plain\"\n"
	for _, sz := range [][2]int{{100, 30}, {44, 16}} {
		m, path := typedSecret(t, io.ErrClosedPipe, file)
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		m.Update(key("enter"))
		view := flat(m)
		wants := []string{"Profile \"old\"", "API token", "Quit", "Back"}
		if sz[0] == 100 {
			wants = append(wants, "Take that line out of the file, then try again", "where there is a keyring", "❯ Try again")
			if !strings.Contains(strings.ReplaceAll(view, " ", ""), "config.toml") {
				t.Errorf("no file:\n%s", drawn(m))
			}
		} else {
			wants = append(wants, "Take it out and try again", "where a keyring is", "❯ Try again")
		}
		for _, want := range wants {
			if !strings.Contains(view, want) {
				t.Errorf("%dx%d: no %q:\n%s", sz[0], sz[1], want, drawn(m))
			}
		}
		if strings.Contains(view, "but the secret") {
			t.Errorf("%dx%d: offers what can't work:\n%s", sz[0], sz[1], drawn(m))
		}
		if _, cmd := m.Update(key("enter")); cmd != nil || m.done {
			t.Error("enter closed the wizard with the line still there")
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != file {
			t.Fatalf("file changed: %v\n%s", err, got)
		}
		press(t, m, "key:ctrl+c")
		if !m.cancelled {
			t.Error("Quit does not quit")
		}
	}
}

// A locked keyring can be unlocked, so trying again stays first.
func TestWizardOffersToTryALockedKeyringAgain(t *testing.T) {
	m, _ := typedSecret(t, nil)
	m.save = func(wizardValues) error {
		return &config.SecretStoreError{Profile: "default", Field: "client_secret", Locked: true}
	}
	for _, sz := range [][2]int{{100, 30}, {44, 16}} {
		m.saveErr = nil
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		m.Update(key("enter"))
		view := drawn(m)
		if !strings.Contains(view, "❯ Try again") {
			t.Errorf("%dx%d: focus:\n%s", sz[0], sz[1], view)
		}
		// The narrow footer says it shorter, and keeps all three keys.
		want := "s save all but the secret"
		if sz[0] == 44 {
			want = "s skip secret"
		}
		for _, hint := range []string{want, "t try again", "esc back"} {
			if !strings.Contains(view, hint) {
				t.Errorf("%dx%d: no %q:\n%s", sz[0], sz[1], hint, view)
			}
		}
	}
}

func TestWizardNamesBothWaysToGiveAPrivateKey(t *testing.T) {
	m, _ := typedSecret(t, io.ErrClosedPipe)
	m.values.auth = config.Auth{
		Method: config.AuthPrivateKeyJWT, ClientID: "cid", PrivateKey: "s3cret-typed",
		TokenURL: "https://issuer.example/token",
	}
	for _, sz := range [][2]int{{100, 30}, {44, 16}} {
		m.saveErr = nil
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		m.Update(key("enter"))
		view := drawn(m)
		for _, want := range []string{"--auth-private-key-file FILE", "or OPENFGA_KEY_FILE", "all but the secret"} {
			if !strings.Contains(view, want) {
				t.Errorf("%dx%d: no %q:\n%s", sz[0], sz[1], want, view)
			}
		}
	}
}

// The line can be taken out while the wizard waits, with no need to start over.
func TestWizardTriesAgainAfterTheFileWasEdited(t *testing.T) {
	const file = "version = 1\nactive_profile = \"old\"\n\n[profiles.old]\napi_url = \"http://old:8080\"\n\n" +
		"[profiles.old.auth]\nmethod = \"api_token\"\ntoken = \"plain\"\n"
	for name, keys := range map[string][]string{"try again": {"t"}, "back and save": {"esc", "enter"}} {
		t.Run(name, func(t *testing.T) {
			m, path := typedSecret(t, io.ErrClosedPipe, file)
			m.Update(key("enter"))
			another(t, path, "token = \"plain\"\n", "")
			for _, k := range keys {
				m.Update(key(k))
			}
			// What is left to refuse is our own secret, with its way out.
			if view := drawn(m); !strings.Contains(view, "❯ Save all but the secret") {
				t.Fatalf("still blocked:\n%s", view)
			}
			m.Update(key("s"))
			if !m.done {
				t.Fatalf("not saved:\n%s", drawn(m))
			}
			got, err := os.ReadFile(path)
			if err != nil || !strings.Contains(string(got), "[profiles.old") ||
				strings.Contains(string(got), "plain") || strings.Contains(string(got), "s3cret") {
				t.Fatalf("%v\n%s", err, got)
			}
		})
	}
}
