package mapping

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/cli"
)

// parsed builds ofga > mappings > name with the root flags the real root
// carries, and parses args into the subcommand without running it.
func parsed(t *testing.T, name string, args ...string) *cobra.Command {
	t.Helper()
	root := &cobra.Command{Use: "ofga"}
	root.PersistentFlags().String("api-url", "", "")
	root.PersistentFlags().StringArray("header", nil, "")
	root.PersistentFlags().Bool("agent", false, "")
	root.AddCommand(New(&cli.CLI{}).Command())
	cmd, rest, err := root.Find(append([]string{"mappings", name}, args...))
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.ParseFlags(rest); err != nil {
		t.Fatal(err)
	}
	return cmd
}

func TestNextCommand(t *testing.T) {
	tests := []struct {
		name      string
		cmd       string
		args      []string
		add, drop []string
		want      string
	}{
		{"flags in order then added", "drift", []string{"m.yaml", "--provider", "fake", "--since", "24h"}, []string{"prune", "force"}, nil,
			"ofga mappings drift m.yaml --provider fake --since 24h --prune --force"},
		{"already set is not repeated", "drift", []string{"m.yaml", "--force"}, []string{"prune", "force"}, nil,
			"ofga mappings drift m.yaml --force --prune"},
		{"drop and quote", "drift", []string{"my map.yaml", "--resume"}, nil, []string{"resume"},
			"ofga mappings drift 'my map.yaml'"},
		{"quote value", "drift", []string{"--state", "/tmp/it's.db"}, []string{"resume"}, nil,
			`ofga mappings drift --state '/tmp/it'\''s.db' --resume`},
		{"no args", "backfill", nil, []string{"force"}, nil,
			"ofga mappings backfill --force"},
		{"explicit false is kept", "backfill", []string{"--agent=false"}, []string{"resume"}, nil,
			"ofga mappings backfill --agent=false --resume"},
		{"explicit false gives way to the added flag", "backfill", []string{"--force=false"}, []string{"force"}, nil,
			"ofga mappings backfill --force"},
		{"file named like a flag", "backfill", []string{"--state", "w.db", "--", "-m.yaml"}, []string{"resume"}, nil,
			"ofga mappings backfill ./-m.yaml --state w.db --resume"},
		{"added flag with a value replaces the dropped one", "drift", []string{"m.yaml", "--store-read", "changes", "--header", "X: y"}, []string{"store-read full"}, []string{"store-read"},
			"ofga mappings drift m.yaml --store-read full (plus the --header/--auth-* flags you used)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := nextCommand(parsed(t, tt.cmd, tt.args...), tt.add, tt.drop); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestNextCommandKeepsSecretsOut(t *testing.T) {
	cmd := parsed(t, "drift", "--header", "Authorization: secret", "--api-url", "https://u:p@fga.example.com")
	got := nextCommand(cmd, []string{"force"}, nil)
	if strings.Contains(got, "secret") || strings.Contains(got, "u:p") || strings.Contains(got, "Authorization") {
		t.Errorf("secret leaked: %q", got)
	}
	if !strings.HasSuffix(got, "(plus the --header/--auth-* flags you used)") || !strings.Contains(got, "--force") {
		t.Errorf("got %q", got)
	}
}
