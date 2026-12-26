package mapping

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/appearance"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/command/mapping/tui"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/version"
)

// runWorkspace is bare `ofga mappings [file]`: the full-screen workspace, opened
// on file or on the start screen.
func (c *Command) runWorkspace(cmd *cobra.Command, args []string) error {
	// Checked first: a typo'd subcommand should hear "unknown command", not
	// "needs a terminal".
	if len(args) == 1 && c.looksLikeTypo(args[0]) {
		return c.cli.GroupRunE(cmd, args)
	}
	if c.cli.Agent.Enabled {
		return c.cli.Agent.Refuse("the mappings workspace")
	}
	if !interactive(cmd, c.cli) {
		return clierr.WithCode(clierr.CodeUsage, errors.New(
			"ofga mappings opens an interactive workspace and needs a terminal; "+
				"in scripts use 'ofga mappings validate', 'test' or 'apply'"))
	}

	appearance.Detect(c.cli)
	icons.Apply(icons.Parse(c.cli.Config.IconsMode()))

	// Before the options: the Apply pane's client is built with them.
	defer c.cli.HoldWarnings()()
	defer style.ShowHidden()()
	opts := c.workspaceOptions(cmd, args)
	app, err := tui.NewApp(cmd.Context(), opts)
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(app, tea.WithContext(cmd.Context()), tea.WithFilter(hit.Filter)).Run()
	return err
}

// looksLikeTypo reports whether arg is no existing path and is close to a
// subcommand's name. A file named like a subcommand still opens: the path wins.
func (c *Command) looksLikeTypo(arg string) bool {
	if _, err := os.Stat(arg); err == nil {
		return false
	}
	return len(c.cmd.SuggestionsFor(arg)) > 0
}

// workspaceOptions gathers what the tui needs from the CLI's configuration.
func (c *Command) workspaceOptions(cmd *cobra.Command, args []string) tui.Options {
	opts := tui.Options{Dir: ".", Version: c.cli.Version, Server: version.Server(),
		Sidebar: c.cli.Config.SidebarMode(), SaveSidebar: c.saveSidebar}
	if len(args) == 1 {
		opts.Path = args[0]
	}
	if cwd, err := os.Getwd(); err == nil {
		opts.Dir = cwd
	}
	if p := config.DefaultPath(); p != "" {
		opts.RecentFile = filepath.Join(filepath.Dir(p), "mappings-recent.json")
	}
	// Apply offers the stores whatever is configured, and needs one only to
	// write.
	opts.Stores = c.listStores
	// A config that does not resolve gives no store option and the workspace
	// itself needs none; the Apply pane says why instead.
	r, err := c.cli.Resolve()
	switch {
	case err != nil:
		opts.ApplyErr = clierr.Friendly(err)
	case r.StoreID != "":
		opts.Store = fmt.Sprintf("profile %s, store %s", r.Profile, r.StoreID)
		opts.LoadStoreModel = c.storeModel
		opts.ModelByFlag = cmd.Flags().Changed("model-id")
		opts.Apply, opts.ApplyErr = c.applyTarget(cmd, c.cli, r.Profile)
	}
	opts.UseStore = func(id string) (*tui.ApplyTarget, string) {
		// A copy, so the choice stays in this session's Apply and never
		// reaches the config or anything else the command does.
		picked := *c.cli
		picked.Overrides.StoreID = id
		return c.applyTarget(cmd, &picked, r.Profile)
	}
	return opts
}

// interactive reports whether a full-screen UI can run: structured output and
// --no-input rule it out, and both ends of the pipe must be a terminal.
// Mirrors configcmd's gate so the commands behave alike.
func interactive(cmd *cobra.Command, c *cli.CLI) bool {
	if c.NoInput || c.JSON || c.YAML {
		return false
	}
	in, ok := cmd.InOrStdin().(*os.File)
	if !ok || !term.IsTerminal(in.Fd()) {
		return false
	}
	return term.IsTerminal(os.Stdout.Fd())
}

// applyTarget is the Apply pane's store, or why the store that is set cannot
// be used, such as a malformed ID. Building the client does no network I/O;
// the store's name, tuples and writes are only fetched when the pane asks.
func (c *Command) applyTarget(cmd *cobra.Command, from *cli.CLI, profile string) (*tui.ApplyTarget, string) {
	cl, r, err := from.ClientWithStore()
	if err != nil {
		return nil, clierr.Friendly(err)
	}
	flags := resumeFlags(cmd)
	// A store chosen in the editor is in no configuration, so the command to
	// resume with has to name it.
	if from != c.cli {
		flags = withStoreFlag(flags, r.StoreID)
	}
	sc := storeClient{cl}
	return &tui.ApplyTarget{
		StoreID: r.StoreID,
		Profile: profile,
		Name: func(ctx context.Context) string {
			s, err := cl.Stores.Get(ctx, r.StoreID)
			if err != nil {
				return ""
			}
			return s.Name
		},
		Reader: sc,
		Writer: sc,
		Hints:  applyHints,
		Resume: func(path, eventsPath string, from int) string {
			return resumeLine(path, eventsPath, from, flags)
		},
	}, ""
}

// maxStores caps the list Apply offers; a store past it is typed by its ID.
const maxStores = 500

// listStores is the stores the profile can read, by the order the server gives
// them.
func (c *Command) listStores(ctx context.Context) ([]tui.Store, error) {
	cl, err := c.cli.Client()
	if err != nil {
		return nil, errors.New(clierr.Friendly(err))
	}
	var out []tui.Store
	for st, err := range cl.Stores.All(ctx, nil) {
		if err != nil {
			return nil, errors.New(clierr.Friendly(err))
		}
		if out = append(out, tui.Store{ID: st.ID, Name: st.Name}); len(out) == maxStores {
			break
		}
	}
	return out, nil
}

// saveSidebar keeps the sidebar setting in the config file, when there is one.
func (c *Command) saveSidebar(mode string) error {
	c.cli.Config.Sidebar = mode
	if c.cli.Config.Path() == "" {
		return nil
	}
	return c.cli.SaveConfig()
}
