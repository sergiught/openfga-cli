package configcmd

import (
	"io"
	"os"
	"strings"
	"testing"

	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// `ofga theme nord` on a new machine writes a file holding the made-up default
// profile, which nobody made.
func TestInitTreatsAProfileNobodyMadeAsNew(t *testing.T) {
	for name, tc := range map[string]struct {
		file, profile string
		existing      bool
	}{
		"written out by another command": {"version = 1\ntheme = \"nord\"\nactive_profile = \"default\"\n\n[profiles.default]\napi_url = \"" + config.DefaultAPIURL + "\"\n", "default", false},
		"no profiles":                    {"theme = \"nord\"\n", "default", false},
		"a default with a store":         {"[profiles.default]\napi_url = \"" + config.DefaultAPIURL + "\"\nstore_id = \"01S\"\n", "default", true},
		"a profile somebody added":       {"[profiles.prod]\napi_url = \"" + config.DefaultAPIURL + "\"\n", "prod", true},
	} {
		t.Run(name, func(t *testing.T) {
			path := configtest.Isolate(t)
			if err := os.WriteFile(path, []byte(tc.file), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			c := cli.New(log.New(io.Discard), cfg, "test")

			was, wasTour := eligible, tour
			t.Cleanup(func() { eligible, tour = was, wasTour })
			eligible = func(*cobra.Command, *cli.CLI, bool) bool { return true }
			var seed wizardSeed
			tour = func(_ *cobra.Command, _ *cli.CLI, s wizardSeed, _ func(wizardValues) error) (*wizardModel, error) {
				seed = s
				return nil, nil
			}
			cmd := NewInit(c)
			cmd.SetArgs([]string{tc.profile})
			cmd.SetIn(strings.NewReader(""))
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if seed.existing != tc.existing || seed.overwrite != tc.existing {
				t.Errorf("existing %v, overwrite %v; want %v", seed.existing, seed.overwrite, tc.existing)
			}
		})
	}
}
