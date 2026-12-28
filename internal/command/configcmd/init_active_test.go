package configcmd

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"charm.land/log/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/output"
)

// The merge keeps a profile another program made active while init ran.
func TestInitSaysActiveOnlyWhenItIs(t *testing.T) {
	for _, tc := range []struct {
		flag, want string
	}{
		{"", "configured profile default (prod stays active)"},
		{"", "ofga profiles use default"},
		{"json", `"active": false`},
		{"plain", "false"},
	} {
		t.Run(tc.flag+" "+tc.want, func(t *testing.T) {
			path := configtest.Isolate(t)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			c := cli.New(log.New(io.Discard), cfg, "test")
			c.JSON = tc.flag == "json"
			output.Plain = tc.flag == "plain"
			was, wasTour := eligible, tour
			t.Cleanup(func() { eligible, tour, output.Plain = was, wasTour, false })
			eligible = func(*cobra.Command, *cli.CLI, bool) bool { return true }
			tour = func(_ *cobra.Command, _ *cli.CLI, _ wizardSeed, save func(wizardValues) error) (*wizardModel, error) {
				theirs := "active_profile = \"prod\"\n\n[profiles.default]\napi_url = \"" + config.DefaultAPIURL + "\"\n\n[profiles.prod]\napi_url = \"https://prod.example\"\n"
				if err := os.WriteFile(path, []byte(theirs), 0o600); err != nil {
					t.Fatal(err)
				}
				return &wizardModel{}, save(wizardValues{apiURL: "https://new.example"})
			}
			cmd := NewInit(c)
			var said bytes.Buffer
			cmd.SetOut(&said)
			cmd.SetErr(&said)
			cmd.SetArgs(nil)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			got := ansi.Strip(said.String())
			if !strings.Contains(got, tc.want) || strings.Contains(got, "now active") {
				t.Errorf("no %q in %q", tc.want, got)
			}
		})
	}
}
