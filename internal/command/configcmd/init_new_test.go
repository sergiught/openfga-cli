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
		"a default somebody made":        {"[profiles.default]\napi_url = \"" + config.DefaultAPIURL + "\"\n[profiles.default.auth]\nmethod = \"none\"\n", "default", true},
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

// A profile saved with every default looks like the one nobody made, and still
// counts as made, with or without the tour.
func TestInitKnowsAProfileItMadeOfDefaults(t *testing.T) {
	for name, first := range map[string]func(t *testing.T, c *cli.CLI){
		"flags": func(t *testing.T, c *cli.CLI) {
			cmd := NewInit(c)
			cmd.SetArgs([]string{"--api-url", config.DefaultAPIURL})
			cmd.SetIn(strings.NewReader(""))
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
		},
		"tour": func(t *testing.T, c *cli.CLI) {
			if err := saveInit(NewInit(c), c, "default", wizardValues{apiURL: config.DefaultAPIURL}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			configtest.Isolate(t)
			load := func() *cli.CLI {
				cfg, err := config.Load()
				if err != nil {
					t.Fatal(err)
				}
				return cli.New(log.New(io.Discard), cfg, "test")
			}
			first(t, load())
			c := load()
			if !hasExisting(c, "default") {
				t.Fatal("taken for the profile nobody made")
			}
			// Without --force and a terminal, updating it is refused.
			cmd := NewInit(c)
			cmd.SetArgs([]string{"--api-url", config.DefaultAPIURL})
			cmd.SetIn(strings.NewReader(""))
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			if err := cmd.Execute(); err == nil {
				t.Fatal("updated without asking")
			}
		})
	}
}
