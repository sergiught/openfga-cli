package configcmd

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"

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
