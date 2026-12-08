package mapping

import (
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
		{"no args", "backfill", nil, []string{"force"}, nil,
			"ofga mappings backfill --force"},
		{"explicit false is kept", "backfill", []string{"--agent=false"}, []string{"resume"}, nil,
			"ofga mappings backfill --agent=false --resume"},
		{"explicit false gives way to the added flag", "backfill", []string{"--force=false"}, []string{"force"}, nil,
			"ofga mappings backfill --force"},
		{"file named like a flag", "backfill", []string{"--state", "w.db", "--", "-m.yaml"}, []string{"resume"}, nil,
			"ofga mappings backfill ./-m.yaml --state w.db --resume"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := nextCommand(parsed(t, tt.cmd, tt.args...), tt.add, tt.drop); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}
