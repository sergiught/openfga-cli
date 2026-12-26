package configcmd

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
)

// initThroughTheTour runs init for prod with drive at the keys in place of a
// terminal, and returns what it printed.
func initThroughTheTour(t *testing.T, c *cli.CLI, drive func(*wizardModel)) (string, error) {
	t.Helper()
	was, run := eligible, tour
	t.Cleanup(func() { eligible, tour = was, run })
	eligible = func(*cobra.Command, *cli.CLI, bool) bool { return true }
	tour = func(cmd *cobra.Command, _ *cli.CLI, seed wizardSeed, save func(wizardValues) error) (*wizardModel, error) {
		m := newWizard(cmd.Context(), time.Second, seed)
		m.save = save
		m.newProber = func(string, config.Auth, []string, time.Duration) prober { return &fakeProber{} }
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		drive(m)
		return m, nil
	}
	var said bytes.Buffer
	cmd := NewInit(c)
	cmd.SetArgs([]string{"prod"})
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(io.Discard)
	cmd.SetErr(&said)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	err := cmd.Execute()
	return strings.Join(strings.Fields(ansi.Strip(said.String())), " "), err
}

func TestInitPrintsTheTourSLastWords(t *testing.T) {
	c := profileCLI(t, oldProfile(config.Auth{}))
	said, err := initThroughTheTour(t, c, func(m *wizardModel) {
		m.probed = true
		m.Update(key("enter"))
	})
	if err != nil || !strings.Contains(said, "Ready. Run ofga to open it") {
		t.Fatalf("err=%v said=%q", err, said)
	}
}

// An SSH session: the profile's secret is in a keyring that cannot be reached.
func TestInitSavesWithoutANewSecretOverAStoredOne(t *testing.T) {
	const give = "Give it with --auth-client-secret-file FILE or OPENFGA_CLIENT_SECRET, then run ofga."
	for name, tc := range map[string]struct {
		clientID string
		stored   bool // the profile goes on pointing at the old secret
	}{
		"same client":    {"cid", true},
		"another client": {"cid-2", false},
	} {
		t.Run(name, func(t *testing.T) {
			c := profileCLI(t, oldProfile(signIns()["client credentials"]))
			keyring.MockInitWithError(io.ErrClosedPipe)
			t.Cleanup(keyring.MockInit)
			said, err := initThroughTheTour(t, c, func(m *wizardModel) {
				m.values.auth.ClientID, m.values.auth.ClientSecret = tc.clientID, "new-secret"
				m.Update(key("enter"))
				m.Update(key("s"))
				if !m.done {
					t.Fatalf("not saved:\n%s", drawn(m))
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(said, give) {
				t.Errorf("no last words: %q", said)
			}
			const old = "Without it, ofga uses the one already in the keyring, where that can be reached."
			if strings.Contains(said, old) != tc.stored {
				t.Errorf("old secret: %q", said)
			}
			p := saved(t)
			want := ""
			if tc.stored {
				want = "keyring:managed"
			}
			if p.Auth.ClientSecret != want || p.Auth.ClientID != tc.clientID {
				t.Errorf("saved %q for %q", p.Auth.ClientSecret, p.Auth.ClientID)
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			if n := len(cfg.PendingCredentialCleanups); n != 0 {
				t.Errorf("%d cleanups queued", n)
			}
			file, err := os.ReadFile(cfg.Path())
			if err != nil || strings.Contains(string(file), "new-secret") {
				t.Fatalf("err=%v file:\n%s", err, file)
			}
		})
	}
}
