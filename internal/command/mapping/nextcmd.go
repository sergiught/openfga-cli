package mapping

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/sergiught/openfga-cli/internal/cli"
)

// secretFlags are the flags whose values can hold a secret: a command line
// that repeats the user's never carries them.
var secretFlags = []string{"header", "auth-token-file", "auth-client-secret-file", "auth-private-key-file"}

// nextCommand is the command line the user typed, with the flags in add
// appended (when not already set; an entry may carry its value, as in
// "store-read full") and the flags in drop left out. The value of
// api-url is redacted and secretFlags are left out, with a note that they were.
func nextCommand(cmd *cobra.Command, add, drop []string) string {
	parts := []string{cmd.CommandPath()}
	for _, a := range cmd.Flags().Args() {
		if strings.HasPrefix(a, "-") {
			a = "./" + a // a file typed after "--"; as it stands it would read as a flag
		}
		parts = append(parts, cli.ShellWord(a))
	}
	var omitted bool
	set := map[string]bool{}
	cmd.Flags().Visit(func(f *pflag.Flag) {
		switch {
		case slices.Contains(drop, f.Name):
		case slices.Contains(secretFlags, f.Name):
			omitted = true
		case f.Value.Type() == "bool":
			switch {
			case f.Value.String() == "true":
				set[f.Name] = true
				parts = append(parts, "--"+f.Name)
			case !slices.Contains(add, f.Name):
				// An explicit false can overrule the environment, as
				// --agent=false does, so it is repeated.
				parts = append(parts, "--"+f.Name+"=false")
			}
		default:
			set[f.Name] = true
			values := []string{f.Value.String()}
			if sv, ok := f.Value.(pflag.SliceValue); ok {
				values = sv.GetSlice()
			}
			for _, v := range values {
				if f.Name == "api-url" {
					v = cli.RedactedURL(v)
				}
				parts = append(parts, "--"+f.Name, cli.ShellWord(v))
			}
		}
	})
	for _, a := range add {
		name, _, _ := strings.Cut(a, " ")
		if !set[name] {
			parts = append(parts, "--"+a)
		}
	}
	line := strings.Join(parts, " ")
	if omitted {
		line += " (plus the --header/--auth-* flags you used)"
	}
	return line
}
