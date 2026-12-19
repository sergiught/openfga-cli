// Package base provides the root `ofga` command: persistent flags, the help
// banner, and registration of every top-level sub-command.
package base

import (
	"fmt"
	"math"
	"os"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/sergiught/openfga-cli/internal/agentmode"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/cmdmeta"
	"github.com/sergiught/openfga-cli/internal/command/agent"
	"github.com/sergiught/openfga-cli/internal/command/api"
	"github.com/sergiught/openfga-cli/internal/command/assertions"
	"github.com/sergiught/openfga-cli/internal/command/configcmd"
	"github.com/sergiught/openfga-cli/internal/command/docs"
	"github.com/sergiught/openfga-cli/internal/command/mapping"
	"github.com/sergiught/openfga-cli/internal/command/model"
	"github.com/sergiught/openfga-cli/internal/command/profiles"
	"github.com/sergiught/openfga-cli/internal/command/query"
	"github.com/sergiught/openfga-cli/internal/command/store"
	"github.com/sergiught/openfga-cli/internal/command/tuple"
	"github.com/sergiught/openfga-cli/internal/output"
	"github.com/sergiught/openfga-cli/internal/readlimit"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/version"
)

// Command is the root command.
type Command struct {
	cli  *cli.CLI
	cmd  *cobra.Command
	outW *colorprofile.Writer
	errW *colorprofile.Writer
	// ranCommand records whether execution got past flag/arg validation into
	// PersistentPreRunE. When it is false after an error, the failure was a bad
	// invocation (unknown flag/command, wrong arg count) rather than a runtime
	// error, so main can exit with CodeUsage.
	ranCommand bool
	// outputResolved records that resolveOutput accepted the output flags, so
	// c.cli.JSON/YAML are authoritative; main falls back to scanning argv
	// otherwise.
	outputResolved bool
}

// outputFormats are the values -o/--output accepts; the completion list and
// the catalog enum share this one slice.
var outputFormats = []string{"json", "jsonl", "yaml", "plain", "table"}

// New constructs the root command and wires persistent flags + sub-commands.
func New(cli *cli.CLI) *Command {
	c := &Command{cli: cli}

	c.cmd = &cobra.Command{
		Use:   "ofga",
		Short: "A modern CLI & TUI for OpenFGA",
		Long:  banner(cli.Version),
		Example: `# Launch the interactive TUI
ofga

# List stores
ofga stores list

# Run a check against the active store
ofga query check user:anne viewer document:roadmap

# Explore the latest model as a graph
ofga model graph

# Send a raw API request using the active profile's auth
ofga api GET /stores

# Enable shell completion for this Bash session
source <(ofga completion bash)`,
		// Silence cobra's own usage dump and error line: it resolves usage to
		// stdout (SetOut below), leaking a 50-line help block into scripts that
		// capture stdout on failure. main prints the error to stderr instead, and
		// adds a concise "run --help" hint on bad invocations (clig.dev:
		// diagnostics on stderr).
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       cli.Version,
		// No Args validator: cobra's default lets a bare `ofga` launch the TUI
		// while still rejecting an unknown first token with a "Did you mean…?"
		// suggestion (cobra.NoArgs would suppress that suggestion).
		// Bare `ofga` launches the TUI (clig.dev: lead with the primary value).
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				// Unreachable once cobra's arg validation runs, but guards against
				// a future Args override silently routing typos into the TUI.
				return fmt.Errorf("unknown command %q for %q", args[0], cmd.CommandPath())
			}
			return c.runPlayground(cmd, args)
		},
		// Resolve color + theme + output mode before any command renders.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if cli.RequestTimeout < 0 {
				return fmt.Errorf("--timeout must be non-negative")
			}
			// Agent mode first: it supplies resolveOutput's default format.
			c.resolveAgent(cmd)
			// Validate -o/--output before marking the command as run, so a bad
			// value is treated as a usage error (exit 2), like other bad flags.
			if err := c.resolveOutput(); err != nil {
				return err
			}
			c.outputResolved = true
			// Same for --header. It is otherwise only parsed while building a
			// client, which reports a malformed value as a runtime error and
			// never looks at it at all for commands that build no client.
			if _, err := client.ParseHeaders(cli.Overrides.Headers); err != nil {
				return clierr.WithCode(clierr.CodeUsage, err)
			}
			// Reaching here means flag/arg validation passed, so any later error
			// is a runtime failure rather than a bad invocation.
			c.ranCommand = true
			if err := c.applySecretFiles(); err != nil {
				return err
			}
			if err := c.applyEnvironment(); err != nil {
				return err
			}
			c.warnConfigLoadErr(cmd)
			return nil
		},
	}

	// lipgloss v2 always emits full-fidelity truecolor ANSI; downsampling for
	// non-TTY output (pipes) or NO_COLOR now happens here, at the writer layer,
	// rather than at Render time as lipgloss v1 did. This covers all cobra
	// output — help, usage, and the banner baked into Long above.
	noColorAtConstruction := cli.NoColor || cli.Plain || cli.ThemeName == "mono" || cli.Config.Theme == "mono" ||
		((os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb") && !ForceColor()) ||
		ForceMono()
	if noColorAtConstruction {
		c.outW = &colorprofile.Writer{Forward: os.Stdout, Profile: colorprofile.NoTTY}
		c.errW = &colorprofile.Writer{Forward: os.Stderr, Profile: colorprofile.NoTTY}
	} else {
		c.outW = colorprofile.NewWriter(os.Stdout, os.Environ())
		c.errW = colorprofile.NewWriter(os.Stderr, os.Environ())
	}
	c.cmd.SetOut(c.outW)
	c.cmd.SetErr(c.errW)
	// Styled help across the whole command tree (cobra reuses the root's func).
	c.cmd.SetHelpFunc(c.helpFunc)
	// Both `--version` and `ofga version` render the same full build line.
	c.cmd.SetVersionTemplate("ofga " + version.String() + "\n")
	// cobra's `--help` flag short-circuits before PersistentPreRunE runs, so
	// retain the construction-time decision on the writers themselves. Explicit
	// --no-color/--plain/mono always wins over a force-color environment.
	if noColorAtConstruction {
		c.outW.Profile = colorprofile.NoTTY
		c.errW.Profile = colorprofile.NoTTY
	} else if ForceColor() {
		// FORCE_COLOR (documented in the banner) must force color even through a
		// pipe, matching CLICOLOR_FORCE. colorprofile's writers only honor
		// CLICOLOR_FORCE, so upgrade the profile here so `--help` (which
		// short-circuits before PersistentPreRunE) is colored too.
		c.outW.Profile = colorprofile.TrueColor
		c.errW.Profile = colorprofile.TrueColor
	}

	pf := c.cmd.PersistentFlags()
	pf.StringVarP(&cli.Overrides.Profile, "profile", "p", "", "configuration profile to use")
	pf.StringVar(&cli.Overrides.APIURL, "api-url", "", "OpenFGA API URL (overrides profile/env)")
	pf.StringVar(&cli.Overrides.StoreID, "store-id", "", "store ID (overrides profile/env)")
	pf.StringVar(&cli.Overrides.ModelID, "model-id", "", "authorization model ID (overrides profile/env)")
	pf.String("config", "", "path to the config file (overrides OPENFGA_CONFIG)")
	pf.StringArrayVar(&cli.Overrides.Headers, "header", nil, "extra request header as 'Name: value' (repeatable; adds to the profile's headers)")
	pf.StringVar(&output.JQ, "jq", "", "filter machine-readable output through this jq expression (implies -o json)")
	pf.StringVar(&cli.APITokenFile, "auth-token-file", "", "read the process-scoped API token from a file")
	pf.StringVar(&cli.ClientSecretFile, "auth-client-secret-file", "", "read the process-scoped OAuth client secret from a file")
	pf.StringVar(&cli.PrivateKeyFile, "auth-private-key-file", "", "read the process-scoped private-key JWT signing key from a file")
	pf.StringVarP(&cli.Output, "output", "o", "", "output format: json, jsonl, yaml, plain or table (takes precedence over --json/--yaml/--plain)")
	pf.BoolVar(&cli.JSON, "json", false, "output machine-readable JSON (alias for --output json)")
	pf.BoolVar(&cli.YAML, "yaml", false, "output machine-readable YAML (alias for --output yaml)")
	pf.BoolVar(&cli.Plain, "plain", cli.Plain, "output unstyled, tab-separated rows (alias for --output plain)")
	pf.BoolVarP(&cli.Quiet, "quiet", "q", false, "suppress incidental output")
	pf.BoolVar(&cli.NoInput, "no-input", false, "never prompt or launch the interactive TUI")
	pf.Bool("agent", false, "agent mode: compact JSON, no prompts, no color, no success chatter (also OPENFGA_AGENT_MODE=1)")
	pf.BoolVar(&cli.NoColor, "no-color", cli.NoColor, "disable colored output")
	pf.StringVar(&cli.AppearanceName, "appearance", cli.AppearanceName, "light or dark colors: auto, dark, light (default auto)")
	pf.StringVar(&cli.ThemeName, "theme", cli.ThemeName, "color theme ("+themeList()+")")
	pf.DurationVar(&cli.RequestTimeout, "timeout", cli.RequestTimeout, "per-request timeout (0 disables)")
	// Registered so debug flags are known and appear in help; their values are
	// value is read from os.Args in main.logLevel, which must set the log level
	// before cobra parses (to cover errors during early config loading).
	pf.BoolP("debug", "d", false, "enable debug logging")
	pf.BoolP("verbose", "v", false, "alias for --debug")

	_ = c.cmd.RegisterFlagCompletionFunc("profile", c.completeProfiles)
	_ = c.cmd.RegisterFlagCompletionFunc("store-id", c.completeStores)
	_ = c.cmd.RegisterFlagCompletionFunc("model-id", c.completeModels)
	_ = c.cmd.RegisterFlagCompletionFunc("output", cobra.FixedCompletions(outputFormats, cobra.ShellCompDirectiveNoFileComp))
	_ = c.cmd.RegisterFlagCompletionFunc("theme",
		cobra.FixedCompletions(theme.Names(), cobra.ShellCompDirectiveNoFileComp))
	cmdmeta.SetEnum(c.cmd, "output", outputFormats...)
	cmdmeta.SetEnum(c.cmd, "theme", theme.Names()...)

	cmdmeta.Set(c.cmd, playgroundMeta)
	c.RegisterSubCommands()
	return c
}

// applyEnvironment resolves the color profile, theme, and output toggles from
// flags, environment (NO_COLOR, FORCE_COLOR, TERM=dumb) and config.
// FirstUnknownFlag returns the first token in args that looks like a flag but is
// not defined on cmd's flag set (long name or shorthand), or "" if none. Used
// only on the error path to disambiguate pflag swallowing an unknown flag's
// following token as its value (a mistyped global flag before a subcommand path
// otherwise surfaces as a misleading "unknown command").
//
// Scanning stops at the first positional (non-flag) token: that positional is
// the intended command path, so any flag after it belongs to the (possibly
// mistyped) subcommand, not the root, and must not override cobra's own
// "unknown command" diagnosis. Known flags that take a separate value token
// consume that token so it isn't mistaken for the command positional.
func FirstUnknownFlag(cmd *cobra.Command, args []string) string {
	// Consult persistent flags explicitly: cobra only merges them into Flags()
	// once ParseFlags has run, so a pre-Execute caller (e.g. a unit test) would
	// otherwise miss every global flag.
	fs, pf := cmd.Flags(), cmd.PersistentFlags()
	lookup := func(name string) *pflag.Flag {
		if f := fs.Lookup(name); f != nil {
			return f
		}
		return pf.Lookup(name)
	}
	shorthand := func(name string) *pflag.Flag {
		if f := fs.ShorthandLookup(name); f != nil {
			return f
		}
		return pf.ShorthandLookup(name)
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return "" // everything after -- is positional
		case strings.HasPrefix(a, "--"):
			name, _, hasValue := strings.Cut(strings.TrimPrefix(a, "--"), "=")
			if name == "" {
				return ""
			}
			flag := lookup(name)
			if flag == nil {
				return "--" + name
			}
			if !hasValue && flag.NoOptDefVal == "" {
				i++ // this flag's value is the next token, not a positional
			}
		case strings.HasPrefix(a, "-") && a != "-":
			name, _, hasValue := strings.Cut(strings.TrimPrefix(a, "-"), "=")
			if name == "" {
				return ""
			}
			flag := shorthand(name[:1])
			if flag == nil {
				return a
			}
			if !hasValue && len(name) == 1 && flag.NoOptDefVal == "" {
				i++ // shorthand takes its value from the next token
			}
		default:
			// First positional token is the intended command path.
			return ""
		}
	}
	return ""
}

// resolveOutput maps the -o/--output flag onto the JSON/YAML/Plain toggles.
// When set it is authoritative (so `-o table` overrides a stray --json), which
// removes the "what if both?" ambiguity. An unset -o leaves the boolean output
// aliases as parsed.
func (c *Command) resolveOutput() error {
	// --jq operates on the structured document, so it selects machine output the
	// way `gh --jq` does. Without this a filtered command would take the human
	// path, never reach Emit, and silently print a table instead of the filter's
	// result. An explicit -o table with --jq is contradictory, so reject it.
	if output.JQ != "" {
		if err := output.ValidateJQ(); err != nil {
			return clierr.WithCode(clierr.CodeUsage, err)
		}
		// Both spellings of every unstructured mode have to be caught here:
		// -o plain and -o table are read from c.cli.Output, while --plain sets
		// the boolean directly. Missing one makes --jq a silent no-op — the
		// command prints its table and the filter never runs.
		if c.cli.Output == "table" || c.cli.Output == "plain" || c.cli.Plain {
			return clierr.WithCode(clierr.CodeUsage,
				fmt.Errorf("--jq needs structured output; drop --plain/-o plain/-o table (--jq implies -o json)"))
		}
		if c.cli.Output == "" && !c.cli.YAML {
			c.cli.Output = "json"
		}
	}
	// Agent mode defaults to JSON, but only when no format was chosen: any
	// explicit -o, --json, --yaml or --plain (and --jq, handled above) wins.
	if c.cli.Agent.Enabled && c.cli.Output == "" && !c.cli.JSON && !c.cli.YAML && !c.cli.Plain {
		c.cli.Output = "json"
	}
	switch c.cli.Output {
	case "":
		// With no authoritative -o, the boolean aliases stand as parsed.
		// Multiple aliases are contradictory, so reject them rather than
		// silently letting one win.
		selected := 0
		for _, enabled := range []bool{c.cli.JSON, c.cli.YAML, c.cli.Plain} {
			if enabled {
				selected++
			}
		}
		if selected > 1 {
			return fmt.Errorf("cannot combine --json, --yaml, and --plain; pick one (or use -o json|jsonl|yaml|plain|table)")
		}
		return nil
	case "json":
		c.cli.JSON, c.cli.YAML, c.cli.Plain = true, false, false
	case "jsonl":
		c.cli.JSON, c.cli.YAML, c.cli.Plain = true, false, false
	case "yaml":
		c.cli.JSON, c.cli.YAML, c.cli.Plain = false, true, false
	case "plain":
		c.cli.JSON, c.cli.YAML, c.cli.Plain = false, false, true
	case "table":
		c.cli.JSON, c.cli.YAML, c.cli.Plain = false, false, false
	default:
		return fmt.Errorf("invalid --output %q: want json, jsonl, yaml, plain or table", c.cli.Output)
	}
	return nil
}

// resolveAgent decides agent mode from --agent, the environment and detector
// variables, and applies the effects that need the command's flag set: it
// implies --no-input (also set on the flag so prompt.interactive sees it) and
// --no-color. The default format is applied by resolveOutput, the output
// toggles by applyEnvironment.
func (c *Command) resolveAgent(cmd *cobra.Command) {
	var flag *bool
	if cmd.Flags().Changed("agent") {
		v, _ := cmd.Flags().GetBool("agent")
		flag = &v
	}
	c.cli.Agent = agentmode.Resolve(flag, os.Getenv)
	if !c.cli.Agent.Enabled {
		return
	}
	c.cli.NoInput = true
	_ = cmd.Flags().Set("no-input", "true")
	c.cli.NoColor = true
}

func (c *Command) applyEnvironment() error {
	a := c.cli
	output.Compact = a.Agent.Enabled
	output.Terse = a.Agent.Enabled
	output.Quiet = a.Quiet
	output.Plain = a.Plain
	output.JSONL = a.Output == "jsonl"
	output.Interactive = term.IsTerminal(os.Stdout.Fd())

	// --plain is an explicit machine-output mode: always unstyled and
	// tab-separated regardless of FORCE_COLOR or a TTY, so scripts get a
	// deterministic, escape-free stream.
	if a.Plain {
		style.Apply(theme.Mono())
		c.outW.Profile = colorprofile.NoTTY
		c.errW.Profile = colorprofile.NoTTY
		return nil
	}

	noColor := os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" || ForceMono()
	force := ForceColor()

	if a.NoColor || (noColor && !force) {
		style.Apply(theme.Mono())
		// colorprofile's own NO_COLOR handling only strips color params,
		// leaving attribute codes (bold, etc.) intact on a TTY. Force the
		// fully-stripping profile so NO_COLOR output has zero escape bytes,
		// matching the pre-v2 behavior.
		c.outW.Profile = colorprofile.NoTTY
		c.errW.Profile = colorprofile.NoTTY
		return nil
	}
	if force {
		// Force full-color output even when writing to a pipe (colorprofile
		// would otherwise downgrade a non-TTY to NoTTY).
		c.outW.Profile = colorprofile.TrueColor
		c.errW.Profile = colorprofile.TrueColor
	}

	// Resolve light/dark once, before any theme is chosen, so every later
	// SetTheme (flag, config, palette preview) picks the same variant.
	light, err := resolveAppearance(a)
	if err != nil {
		// The appearance is unresolved and the command is failing, so dark is fine.
		style.Apply(theme.Default())
		return err
	}
	style.SetLight(light)

	// An explicit --theme with an unknown value is a bad invocation, just like
	// any other invalid flag value, so it fails the same way the `theme`
	// subcommand does. A theme coming only from the config file keeps the
	// silent fallback below, so a stale config never blocks the CLI.
	if a.ThemeName != "" {
		if !style.SetTheme(a.ThemeName) {
			style.SetTheme(theme.Default().Name)
			return clierr.WithCode(clierr.CodeUsage,
				fmt.Errorf("unknown theme %q (available: %s)", a.ThemeName, themeList()))
		}
		return nil
	}
	name := a.Config.Theme
	if name == "" || !style.SetTheme(name) {
		style.SetTheme(theme.Default().Name)
	}
	return nil
}

// detectLightBackground asks the terminal for its background colour. It is a
// variable so tests can stub it. It never writes the query unless both stdin
// and stdout are terminals, and any failure resolves to dark. lipgloss tries
// stdin and then stdout with a 2s timeout each, so the worst case is about 4s,
// and only when the terminal answers neither OSC 11 nor DA1.
var detectLightBackground = func() bool {
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		return false
	}
	bg, err := lipgloss.BackgroundColor(os.Stdin, os.Stdout)
	if err != nil || bg == nil {
		return false
	}
	r, g, b, _ := bg.RGBA()
	lum := 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
	return lum > 0.5
}

// lin linearizes a 16-bit sRGB channel to 0..1.
func lin(v uint32) float64 {
	c := float64(v) / 65535
	if c <= 0.03928 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// resolveAppearance returns whether to use light theme variants. --appearance
// wins over the config; an unknown flag value is a usage error while an
// unknown config value means auto. The terminal is only probed for auto, and
// never when needsAppearanceProbe says there is nothing styled to choose for.
func resolveAppearance(a *cli.CLI) (bool, error) {
	mode := a.AppearanceName
	if mode != "" && mode != "auto" && mode != "dark" && mode != "light" {
		return false, clierr.WithCode(clierr.CodeUsage,
			fmt.Errorf("unknown appearance %q (available: auto, dark, light)", mode))
	}
	if mode == "" {
		mode = a.Config.Appearance
	}
	switch mode {
	case "light":
		return true, nil
	case "dark":
		return false, nil
	}
	if !needsAppearanceProbe(a) {
		return false, nil
	}
	return detectLightBackground(), nil
}

// needsAppearanceProbe reports whether auto appearance should ask the terminal.
// Structured output (json, yaml, jsonl), agent mode and the mono theme have no
// styled colours to choose, so they skip the terminal round trip. TUI commands
// and styled text output still probe.
func needsAppearanceProbe(a *cli.CLI) bool {
	effective := a.ThemeName
	if effective == "" {
		effective = a.Config.Theme
	}
	if effective == "mono" || a.Agent.Enabled || a.JSON || a.YAML {
		return false
	}
	switch a.Output {
	case "json", "yaml", "jsonl":
		return false
	}
	return true
}

// warnConfigLoadErr surfaces a deferred config parse/version error (recorded
// by config.LoadFrom on cfg.LoadErr) on stderr for every command — not just
// `profiles` and `config init` — so a corrupt config file is never silently
// ignored while the CLI runs on defaults. Warn-only: the command still
// proceeds. Suppressed by --quiet, like other incidental output, and under
// machine output, where the failure envelope carries the note instead so stderr
// stays a single JSON line.
func (c *Command) warnConfigLoadErr(cmd *cobra.Command) {
	if c.cli.Quiet || c.cli.JSON || c.cli.YAML {
		return
	}
	if err := c.cli.Config.LoadErr(); err != nil {
		output.Errorf(cmd.ErrOrStderr(), "warning: %v", err)
	}
}

func (c *Command) applySecretFiles() error {
	read := func(path, label string) (string, error) {
		if path == "" {
			return "", nil
		}
		data, err := readlimit.File(path, readlimit.Secret, label)
		if err != nil {
			return "", err
		}
		if warning := readlimit.SecretPermissionWarning(path, label); warning != "" {
			_, _ = fmt.Fprintln(c.cmd.ErrOrStderr(), warning)
		}
		value := strings.TrimSpace(string(data))
		if value == "" {
			return "", fmt.Errorf("%s is empty", label)
		}
		return value, nil
	}
	var err error
	if c.cli.Overrides.APIToken, err = read(c.cli.APITokenFile, "API token file"); err != nil {
		return err
	}
	if c.cli.Overrides.ClientSecret, err = read(c.cli.ClientSecretFile, "client secret file"); err != nil {
		return err
	}
	if c.cli.Overrides.PrivateKey, err = read(c.cli.PrivateKeyFile, "private key file"); err != nil {
		return err
	}
	return nil
}

// ForceColor and ForceMono interpret the documented FORCE_COLOR variable, which
// colorprofile's writers ignore (they honor only CLICOLOR_FORCE). Following the
// widely-adopted convention (npm/chalk/supports-color), FORCE_COLOR=0/false/no/off
// disables color and any other non-empty value forces it on; unset is no opinion.
// ForceColor reports whether color is explicitly forced on.
func ForceColor() bool { f := colorForce(); return f != nil && *f }

// ForceMono reports whether color is explicitly forced off.
func ForceMono() bool { f := colorForce(); return f != nil && !*f }

// colorForce returns the FORCE_COLOR intent: nil when unset/empty, else a pointer
// to true (force on) or false (force off).
func colorForce() *bool {
	v, ok := os.LookupEnv("FORCE_COLOR")
	if !ok || v == "" {
		return nil
	}
	on := true
	switch strings.ToLower(v) {
	case "0", "false", "no", "off":
		on = false
	}
	return &on
}

// Command returns the root cobra command.
func (c *Command) Command() *cobra.Command { return c.cmd }

// ErrWriter returns the profile-aware writer wrapping stderr, so callers
// outside cobra's own output path (e.g. main's final error print) can reuse
// the same NO_COLOR/pipe-aware downsampling.
func (c *Command) ErrWriter() *colorprofile.Writer { return c.errW }

// RanCommand reports whether execution reached PersistentPreRunE, i.e. flag and
// argument validation passed. When it is false after Execute returns an error,
// the failure was a bad invocation and main exits with CodeUsage.
func (c *Command) RanCommand() bool { return c.ranCommand }

// OutputResolved reports whether the output flags were validated and applied,
// i.e. resolveOutput returned nil. Only then are the JSON and YAML toggles
// trustworthy.
func (c *Command) OutputResolved() bool { return c.outputResolved }

// versionCmd prints the full build info (version, commit, date, and the
// version of the OpenFGA server embedded for `ofga model test`). Under --json
// or --yaml it emits a machine-readable object so scripts can parse the build.
//
// The embedded server version is labelled "embedded" everywhere. It is the
// version of the OpenFGA library this binary links and runs in-process for
// `ofga model test` — not the version of whatever server the active profile
// points at, which this command never contacts.
func (c *Command) versionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "version",
		Short:   "Print version and build information",
		Args:    cobra.NoArgs,
		Example: "  ofga version",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if c.cli.JSON || c.cli.YAML {
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]any{
					"version":                 version.Resolved(),
					"commit":                  version.Commit,
					"built":                   version.Date,
					"embedded_openfga_server": version.Server(),
					"agent_mode":              c.cli.Agent,
				})
			}
			if c.cli.Plain || c.cli.Output == "table" {
				return output.KeyValues(cmd.OutOrStdout(), [][2]string{
					{"version", version.Resolved()},
					{"commit", version.Commit},
					{"built", version.Date},
					{"embedded openfga server", version.Server()},
					{"agent mode", agentModeLabel(c.cli.Agent)},
				})
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "ofga "+version.String())
			return err
		},
	}
	return cmdmeta.Set(cmd, cmdmeta.Meta{})
}

// agentModeLabel renders the agent-mode state for human version output.
func agentModeLabel(s agentmode.State) string {
	if !s.Enabled {
		return "off"
	}
	return "on (" + s.Reason + ")"
}

// playgroundMeta describes the TUI entry points (`ofga playground` and bare
// `ofga`). The playground writes tuples and models, deletes stores and saves
// config, so it mutates.
var playgroundMeta = cmdmeta.Meta{Mutates: true, InteractiveOnly: true}

// RegisterSubCommands adds all top-level commands.
func (c *Command) RegisterSubCommands() {
	c.cmd.AddCommand(
		profiles.New(c.cli).Command(),
		docs.New(c.cli).Command(),
		agent.New(c.cli).Command(),
		store.New(c.cli).Command(),
		model.New(c.cli).Command(),
		tuple.New(c.cli).Command(),
		mapping.New(c.cli).Command(),
		query.New(c.cli).Command(),
		assertions.New(c.cli).Command(),
		api.New(c.cli).Command(),
		configcmd.New(c.cli).Command(),
		configcmd.NewInit(c.cli),
		configcmd.NewTheme(c.cli),
		c.playgroundCmd(),
		c.versionCmd(),
		c.commandsCmd(),
	)
}

func (c *Command) playgroundCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "playground",
		Short: "Explore OpenFGA in a local sandbox with sample stores",
		Example: "  ofga playground\n" +
			"  ofga playground --reset",
		Long: "Launch the interactive terminal UI against a built-in OpenFGA server preloaded with sample stores, " +
			"under a synthetic `playground` profile. It needs no server and never writes the sandbox to your config.\n\n" +
			"When you quit after making changes you are asked whether to keep them. Kept changes are saved to a " +
			"playground database (set OPENFGA_PLAYGROUND_DB to choose the path) and reopened next time; --reset " +
			"discards that save and starts again from the samples.\n\n" +
			"Running `ofga` with no arguments opens the same TUI against your real profile.\n\n" +
			"The playground needs an interactive terminal: with stdin or stdout redirected, or under --no-input, " +
			"it exits with a usage error rather than hanging.",
		Args: cobra.NoArgs,
		RunE: c.runPlayground,
	}
	cmd.Flags().Bool("reset", false, "discard the saved playground and start from the sample stores")
	return cmdmeta.Set(cmd, playgroundMeta)
}

func (c *Command) runPlayground(cmd *cobra.Command, _ []string) error {
	if c.cli.Agent.Enabled {
		return c.cli.Agent.Refuse("the playground")
	}
	// The TUI needs an interactive terminal; without one (piped, CI, no TTY)
	// bare `ofga` prints concise guidance instead of launching and hanging.
	// The explicit `ofga playground` command fails so automation cannot mistake
	// "the TUI never ran" for success.
	if c.cli.NoInput || !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		if cmd.Name() == "playground" {
			return clierr.WithCode(clierr.CodeUsage,
				fmt.Errorf("playground requires an interactive terminal and cannot be used with --no-input"))
		}
		return c.conciseHelp(cmd)
	}
	return c.launchPlayground(cmd)
}

func (c *Command) conciseHelp(cmd *cobra.Command) error {
	_, err := fmt.Fprintf(cmd.OutOrStdout(), `%s

Usage:
  ofga [command] [flags]

Examples:
  ofga init
  ofga stores list
  ofga query check user:anne viewer document:roadmap

Run "ofga --help" for the full command and environment reference.
`, cmd.Short)
	return err
}

func themeList() string {
	names := theme.Names()
	out := ""
	for i, n := range names {
		if i > 0 {
			out += ", "
		}
		out += n
	}
	return out
}

func banner(version string) string {
	logo := style.Gradient("ofga")
	tag := style.Subtitle.Render("a modern CLI & TUI for OpenFGA")
	ver := style.Faint.Render(fmt.Sprintf("version %s", version))
	return fmt.Sprintf("%s — %s\n%s\n\nManage stores, authorization models, relationship tuples,\nrun checks, and explore everything interactively with `ofga`.", logo, tag, ver)
}
