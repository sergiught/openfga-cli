package configcmd

import (
	"errors"
	"fmt"
	"net"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/appearance"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/cmdmeta"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/output"
	"github.com/sergiught/openfga-cli/internal/prompt"
	"github.com/sergiught/openfga-cli/internal/readlimit"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

// NewInit builds the top-level `ofga init` onboarding command. On a terminal it
// runs a guided tour that tests the connection and lets you pick a store and
// model; non-interactively it uses flags and defaults, so it is safe in CI.
func NewInit(c *cli.CLI) *cobra.Command {
	var (
		apiURL, storeID, modelID, token string
		tokenStdin, force               bool
	)
	cmd := &cobra.Command{
		Use:   "init [profile]",
		Short: "Set up a connection profile (guided)",
		Long: "Create or update a connection profile and make it active. On a terminal " +
			"it runs a guided tour: it collects the API URL and authentication, tests " +
			"the connection, and lets you pick a store and model from the server. An " +
			"existing profile opens on a summary, where you change only the rows you want. " +
			"Non-interactively it uses the flags and defaults, so it is safe in CI. " +
			"Running it on an existing profile keeps what you do not change: headers, " +
			"store, model and, in the tour, the sign-in. None of them is kept for a " +
			"different API URL. Without a terminal the sign-in comes from --token-stdin, " +
			"and a store or model that is kept can be replaced but not cleared.",
		Example: `  ofga init
  ofga init prod --api-url https://fga.example.com --token-stdin < token.txt
  ofga init prod --api-url https://fga.example.com --store-id 01STORE --model-id 01MODEL`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := "default"
			if len(args) == 1 {
				name = args[0]
			}
			// A flagless init is the guided tour (or a chain of defaulted
			// prompts under --no-input), which an agent cannot drive. With
			// --api-url it stays the headless path, safe for agents.
			if c.Agent.Enabled && apiURL == "" {
				return c.Agent.Refuse("the init wizard")
			}
			// Refuse a token passed literally on argv: it leaks to `ps` and
			// shell history. Consistent with `profiles set token`.
			if token != "" {
				return fmt.Errorf("refusing to read the token from --token (it would leak to `ps` and shell history); use --token-stdin")
			}
			previous, previousExists := c.Config.Get(name)
			existing := hasExisting(c, name)
			// Only guard against overwrite when the profile came from a real
			// on-disk config, not the default synthesized on first run. The
			// guided tour folds this warning into its own screens; the headless
			// path below uses a plain confirm (which fails safe without a TTY).
			// An unreadable file is guarded too, though nothing in it can be kept.
			needsOverwriteConfirm := (existing || previousExists && c.Config.LoadErr() != nil) && !force

			if token == "" && tokenStdin {
				b, err := readlimit.All(cmd.InOrStdin(), readlimit.Secret, "token from stdin")
				if err != nil {
					return fmt.Errorf("read token from stdin: %w", err)
				}
				token = strings.TrimSpace(string(b))
			}
			var final wizardValues
			var wizard *wizardModel
			// init replaces a file that could not be read; say so once it has.
			unreadable := c.Config.LoadErr() != nil
			if eligible(cmd, c, tokenStdin) {
				// Interactive terminal: run the guided tour. It collects the API
				// URL, full auth, and an optional store/model, testing the
				// connection live. Cancelling leaves the config untouched.
				seed := seedFor(c, name, apiURL, storeID, modelID)
				seed.overwrite = needsOverwriteConfirm
				var err error
				wizard, err = tour(cmd, c, seed, func(v wizardValues) error {
					return saveInit(cmd, c, name, v)
				})
				if err != nil {
					return err
				}
				if wizard == nil {
					output.Infof(cmd.ErrOrStderr(), "setup cancelled; no changes made")
					return nil
				}
			} else {
				// Non-interactive (CI, pipes, --no-input): fall back to flags and
				// defaults, prompting only where a TTY still allows it.
				if needsOverwriteConfirm {
					question := fmt.Sprintf("profile %q already exists — overwrite it?", name)
					if existing {
						question = fmt.Sprintf("profile %q already exists — update it? Headers, store and model stay "+
							"on the same API URL; the sign-in is set again", name)
					}
					if err := prompt.Confirm(cmd, question, false); err != nil {
						return err
					}
				}
				var askErr error
				if apiURL == "" {
					def := config.DefaultAPIURL
					if existing && previous.APIURL != "" {
						def = previous.APIURL
					}
					apiURL, askErr = prompt.Ask(cmd, "OpenFGA API URL", def)
					if askErr != nil {
						return askErr
					}
				}
				if token == "" && !tokenStdin {
					token, askErr = prompt.AskSecret(cmd, "API token (leave blank for none)")
					if askErr != nil {
						return askErr
					}
				}
				same := existing && sameServer(apiURL, previous.APIURL)
				if storeID == "" {
					def := ""
					if same {
						def = previous.StoreID
					}
					storeID, askErr = prompt.Ask(cmd, "Store ID (optional)", def)
					if askErr != nil {
						return askErr
					}
				}
				if modelID == "" {
					def := ""
					if same && storeID == previous.StoreID {
						def = previous.ModelID
					}
					modelID, askErr = prompt.Ask(cmd, "Authorization Model ID (optional)", def)
					if askErr != nil {
						return askErr
					}
				}
				final = wizardValues{apiURL: apiURL, storeID: storeID, modelID: modelID}
				if token != "" {
					final.auth = config.Auth{Method: config.AuthAPIToken, Token: token}
				}
			}

			// The wizard saves while it is open.
			if wizard == nil {
				if err := saveInit(cmd, c, name, final); err != nil {
					return err
				}
			}
			if unreadable {
				output.Infof(cmd.ErrOrStderr(), "replaced unreadable config")
			}
			if wizard != nil && wizard.after != nil {
				// Leaving a secret out was chosen where there may be no keyring
				// to tidy, so that alone does not fail init.
				if wizard.values.withheld == "" {
					return wizard.after
				}
				output.Infof(cmd.ErrOrStderr(), "%s", wizard.after)
			}

			// A save that merged another program's changes may leave its profile active.
			active := c.Config.Active == name
			if c.JSON || c.YAML {
				return output.Emit(cmd.OutOrStdout(), c.YAML, map[string]any{"profile": name, "active": active})
			}
			if output.Plain {
				// The pairs on stdout can't say that a secret is still missing.
				if wizard != nil && wizard.values.withheld != "" {
					// Infof says nothing with --plain.
					_, _ = fmt.Fprintln(cmd.ErrOrStderr(), lastWords(wizard))
				}
				return output.KeyValues(cmd.OutOrStdout(), [][2]string{{"profile", name}, {"active", strconv.FormatBool(active)}})
			}
			if active {
				done := "configured profile %s (now active)"
				if wizard != nil && wizard.values.withheld == "" && wizard.connErr != nil {
					done = "Saved profile %s."
				}
				output.Successf(cmd.ErrOrStderr(), done, style.Bold.Render(name))
				for line := range strings.SplitSeq(lastWords(wizard), "\n") {
					output.Infof(cmd.ErrOrStderr(), "%s", line)
				}
				return nil
			}
			output.Successf(cmd.ErrOrStderr(), "configured profile %s (%s stays active)",
				style.Bold.Render(name), style.SanitizeTerminal(c.Config.Active))
			// The other last words are about the active profile.
			if wizard != nil && wizard.values.withheld != "" {
				output.Infof(cmd.ErrOrStderr(), "%s", lastWords(wizard))
			}
			output.Infof(cmd.ErrOrStderr(), "switch to it with `ofga profiles use %s`", cli.ShellWord(name))
			return nil
		},
	}
	f := cmd.Flags()
	// Profile-scoped names matching the global override names and `profiles add`.
	f.StringVar(&apiURL, "api-url", "", "API URL to save in the profile (default "+config.DefaultAPIURL+")")
	f.StringVar(&storeID, "store-id", "", "store ID to save in the profile")
	f.StringVar(&modelID, "model-id", "", "authorization model ID to save in the profile")
	f.StringVar(&token, "token", "", "rejected: use --token-stdin")
	f.BoolVar(&tokenStdin, "token-stdin", false, "read the API token from stdin")
	f.BoolVarP(&force, "force", "f", false, "update an existing profile without prompting")
	_ = f.MarkHidden("token")
	return cmdmeta.Set(cmd, cmdmeta.Meta{Mutates: true})
}

// hasExisting reports whether name is a profile read from a config file, which
// has things worth keeping. The one made up on a first run, or in place of an
// unreadable file, does not.
func hasExisting(c *cli.CLI, name string) bool {
	p, ok := c.Config.Get(name)
	return ok && c.Config.Existed() && c.Config.LoadErr() == nil && !madeUp(name, p)
}

// madeUp reports whether p is the default profile as ofga makes it up, which
// any command that saves writes into the file. init never saves one like it.
func madeUp(name string, p config.Profile) bool {
	return name == "default" && reflect.DeepEqual(p, config.New().Profiles[name])
}

// seedFor is what the guided tour starts from: the flags, and for an existing
// profile everything it holds.
func seedFor(c *cli.CLI, name, apiURL, storeID, modelID string) wizardSeed {
	seed := wizardSeed{
		profile: name, apiURL: apiURL, storeID: storeID, modelID: modelID,
		extraHeaders: c.Overrides.Headers, env: envSignIn(c),
	}
	if !hasExisting(c, name) {
		return seed
	}
	p, _ := c.Config.Get(name)
	seed.existing = true
	seed.keptURL, seed.keptStore, seed.keptModel = p.APIURL, p.StoreID, p.ModelID
	seed.headers, seed.auth = p.Headers, p.ResolvedAuth()
	// Read the secrets as any command would, keyring and environment included.
	o := config.Overrides{
		Profile: name, ClientSecret: c.Overrides.ClientSecret, PrivateKey: c.Overrides.PrivateKey,
	}
	if seed.auth.Method == config.AuthAPIToken {
		o.APIToken = c.Overrides.APIToken // it would replace any other sign-in whole
	}
	seed.resolve = func() (config.Auth, config.Overrides, error) {
		r, err := c.Config.Resolve(o)
		if err != nil {
			return r.Auth, config.Overrides{}, err
		}
		return r.Auth, o, nil
	}
	seed.live, seed.passed, seed.liveErr = seed.resolve()
	return seed
}

// envSignIn is how the environment, or a token or secret passed for this run,
// signs in without a profile. The zero value means it brings no sign-in.
func envSignIn(c *cli.CLI) config.Auth {
	auth, _ := commandSignIn(config.Auth{}, c.Overrides)
	return auth
}

// commandSignIn is how a command signs in with a profile that holds auth: what
// the environment brings, and what is passed for the run, win over it.
func commandSignIn(auth config.Auth, passed config.Overrides) (config.Auth, error) {
	passed.Profile = "any"
	cfg := config.Config{Profiles: map[string]config.Profile{passed.Profile: {Auth: auth}}}
	r, err := cfg.Resolve(passed)
	return r.Auth, err
}

// lastWords says what to do next. Only a connection test that passed lets it
// say the profile is ready; wizard is nil when flags alone made the profile.
func lastWords(wizard *wizardModel) string {
	switch {
	case wizard != nil && wizard.values.withheld != "":
		words := secretWords[wizard.values.withheld]
		give := words.flag + " FILE or " + words.env
		said := "Saved without the " + words.name + ". Give it with " + give + ", then run ofga."
		if wizard.values.stored {
			said += " " + oldSecretStays
		}
		return said
	case wizard != nil && wizard.testResult() == testPassed:
		return "Ready. Run ofga to open it, ofga playground to practise, or ofga mappings to turn events into tuples."
	case wizard != nil && wizard.testResult() == testNoAnswer:
		// Starting a server does not help with a name nobody knows.
		var dns *net.DNSError
		if errors.As(wizard.connErr, &dns) && dns.IsNotFound {
			return noSuchHost(dns) + " Run " + initAgain(wizard) + " again."
		}
		url := style.SanitizeTerminal(cli.RedactedURL(wizard.values.apiURL))
		return "The server at " + url + " did not answer. Start it, then run ofga.\n" +
			"No server yet? Run ofga playground."
	case wizard != nil && wizard.probed:
		said := "The connection test failed."
		if result := wizard.testResult(); result == testRefused || result == testNoSignIn {
			said = testSubtitle[result]
		}
		return said + " Run " + initAgain(wizard) + " again."
	}
	return "next: run `ofga stores list` to check the connection"
}

// initAgain is the command that opens the profile wizard was making.
func initAgain(wizard *wizardModel) string {
	if name := wizard.seed.profile; name != "" && name != "default" {
		return "ofga init " + cli.ShellWord(name)
	}
	return "ofga init"
}

// savedError is a failure met after the profile was written.
type savedError struct{ error }

func (e savedError) Unwrap() error { return e.error }

// saveInit writes the profile init arrived at and makes it active. Headers are
// never asked about, so an existing profile's stay while its API URL does.
func saveInit(cmd *cobra.Command, c *cli.CLI, name string, v wizardValues) error {
	previous, previousExists := c.Config.Get(name)
	previousActive := c.Config.Active
	p := config.Profile{APIURL: v.apiURL, StoreID: v.storeID, ModelID: v.modelID, Auth: v.auth}
	if hasExisting(c, name) && sameServer(v.apiURL, previous.APIURL) {
		p.Headers = previous.Headers
	}
	// Say "none" in so many words, or the next run would take this profile for
	// the one nobody made.
	if madeUp(name, p) {
		p.Auth.Method = config.AuthNone
	}

	// init is the recovery path: if the existing file was unparseable or
	// an unsupported schema version, replacing it is the whole point, so
	// clear the load error that would otherwise block Save. The root
	// command already warned about the load error itself; just note that
	// init is replacing it.
	if c.Config.LoadErr() != nil {
		c.Config.ClearLoadErr()
	}

	c.Config.Set(name, p)
	_ = c.Config.Use(name)
	var obsoleteSecrets []string
	if previousExists {
		// The withheld secret was not replaced, so its entry is not obsolete.
		obsoleteSecrets = slices.DeleteFunc(previous.Auth.ConfiguredSecretFields(), func(field string) bool {
			return field == v.withheld
		})
	}
	saved, err := c.SaveConfigWithSecretCleanup(name, false, obsoleteSecrets...)
	if err != nil {
		if !saved {
			_ = c.Config.Use(previousActive)
			if previousExists {
				c.Config.Set(name, previous)
			} else {
				c.Config.Active = ""
				_ = c.Config.Remove(name)
			}
			c.Config.Active = previousActive
			// Which profile was refused first is chance, and one that is not
			// being set up leaves nothing here to choose.
			var refused *config.SecretStoreError
			if errors.As(err, &refused) && refused.Unavailable {
				// The line may have been taken out since the file was read.
				// A file that can't be read leaves what is held.
				_ = c.Config.Reload()
				if other := c.Config.SecretElsewhere(name); other != nil {
					return other
				}
			}
			// Trying again writes these answers onto the file as it is now.
			var conflict *config.ConflictError
			if errors.As(err, &conflict) {
				if reload := c.Config.Reload(); reload != nil {
					return reload
				}
			}
			return err
		}
		return savedError{err}
	}
	return nil
}

// The guided tour needs a terminal; these let RunE be tested around it.
var (
	eligible = wizardEligible
	tour     = runInitWizard
)

// wizardEligible reports whether the guided tour can run: both stdin and stdout
// must be a terminal, input must be allowed, and no machine-readable output or
// stdin-consuming flag may be in effect (those keep the headless path).
//
// Stdin is checked via the command stream so tests that redirect it stay
// headless, but stdout is checked on os.Stdout directly: the base command wraps
// cmd's stdout in a colorprofile.Writer, and the bubbletea program renders to
// os.Stdout regardless — matching how the playground gates itself.
func wizardEligible(cmd *cobra.Command, c *cli.CLI, tokenStdin bool) bool {
	if c.NoInput || c.JSON || c.YAML || tokenStdin {
		return false
	}
	in, ok := cmd.InOrStdin().(*os.File)
	if !ok || !term.IsTerminal(in.Fd()) {
		return false
	}
	return term.IsTerminal(os.Stdout.Fd())
}

// runInitWizard launches the tour, which writes the profile with save. It
// returns the finished wizard, or nil if the user cancelled (esc/ctrl+c)
// without reaching the final save.
func runInitWizard(cmd *cobra.Command, c *cli.CLI, seed wizardSeed, save func(wizardValues) error) (*wizardModel, error) {
	appearance.Detect(c)
	defer c.HoldWarnings()()
	defer style.ShowHidden()()
	m := newWizard(cmd.Context(), c.RequestTimeout, seed)
	m.save = save
	final, err := tea.NewProgram(m, tea.WithContext(cmd.Context()), tea.WithFilter(hit.Filter)).Run()
	if err != nil {
		return nil, err
	}
	fm, ok := final.(*wizardModel)
	if !ok || fm.cancelled || !fm.done {
		return nil, nil
	}
	return fm, nil
}
