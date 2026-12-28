// Package profiles implements `ofga profiles`: manage named connection
// profiles — list, switch, inspect, create, edit and remove them.
package profiles

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/client"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/cmdmeta"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/output"
	"github.com/sergiught/openfga-cli/internal/prompt"
	"github.com/sergiught/openfga-cli/internal/readlimit"
	"github.com/sergiught/openfga-cli/internal/style"
)

// Command is the `context` command group.
type Command struct {
	cli *cli.CLI
	cmd *cobra.Command
}

// New builds the context command group.
func New(cli *cli.CLI) *Command {
	c := &Command{cli: cli}
	c.cmd = &cobra.Command{
		Use:     "profiles",
		Aliases: []string{"profile"},
		RunE:    cli.GroupRunE,
		Short:   "Manage connection profiles",
		Long:    "Manage named connection profiles. Each profile stores an API URL, optional store and authorization-model IDs, and optional authentication settings.",
	}
	c.RegisterSubCommands()
	return c
}

// Command returns the cobra command.
func (c *Command) Command() *cobra.Command { return c.cmd }

// activeProfile returns the effective active profile the same way
// config.Resolve does: a --profile flag beats OPENFGA_PROFILE/FGA_PROFILE, which
// beats the file's active_profile.
func (c *Command) activeProfile() string {
	name := c.cli.Config.Active
	if v := os.Getenv("OPENFGA_PROFILE"); v != "" {
		name = v
	} else if v := os.Getenv("FGA_PROFILE"); v != "" {
		name = v
	}
	if c.cli.Overrides.Profile != "" {
		name = c.cli.Overrides.Profile
	}
	return name
}

// completeNames suggests configured profile names for the first positional arg.
func (c *Command) completeNames(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return c.cli.Config.ProfileNames(), cobra.ShellCompDirectiveNoFileComp
}

// RegisterSubCommands wires the context sub-commands.
func (c *Command) RegisterSubCommands() {
	c.cmd.AddCommand(
		cmdmeta.Set(c.listCmd(), cmdmeta.Meta{}),
		cmdmeta.Set(c.currentCmd(), cmdmeta.Meta{}),
		cmdmeta.Set(c.showCmd(), cmdmeta.Meta{}),
		cmdmeta.Set(c.useCmd(), cmdmeta.Meta{Mutates: true}),
		cmdmeta.Set(c.setCmd(), cmdmeta.Meta{Mutates: true}),
		cmdmeta.Set(c.unsetCmd(), cmdmeta.Meta{Mutates: true}),
		cmdmeta.Set(c.addCmd(), cmdmeta.Meta{Mutates: true}),
		cmdmeta.Set(c.removeCmd(), cmdmeta.Meta{Mutates: true}),
		cmdmeta.Set(c.cleanupCredentialsCmd(), cmdmeta.Meta{Mutates: true}),
	)
}

func (c *Command) listCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List all profiles",
		Example: "  ofga profiles list",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg := c.cli.Config
			if c.cli.JSON || c.cli.YAML {
				masked := make(map[string]config.Profile, len(cfg.Profiles))
				for name, p := range cfg.Profiles {
					masked[name] = maskProfile(p)
				}
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]any{
					"active":   c.activeProfile(),
					"profiles": masked,
				})
			}
			rows := [][]string{}
			for _, name := range cfg.ProfileNames() {
				p, _ := cfg.Get(name)
				active := ""
				if name == c.activeProfile() {
					active = style.Success.Render("●")
				}
				rows = append(rows, []string{
					active,
					output.SanitizeField(name),
					output.SanitizeField(cli.RedactedURL(p.APIURL)),
					output.SanitizeField(orDash(p.StoreID)),
					output.SanitizeField(orDash(p.ModelID)),
					output.SanitizeField(authMethod(p)),
				})
			}
			return output.Table(cmd.OutOrStdout(),
				[]string{"", "PROFILE", "API URL", "STORE", "MODEL", "AUTH"}, rows)
		},
	}
}

func (c *Command) currentCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "current",
		Short:   "Show the active profile name",
		Example: "  ofga profiles current",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			active := c.activeProfile()
			if _, ok := c.cli.Config.Get(active); !ok {
				return fmt.Errorf("active profile %q does not exist (set via --profile or OPENFGA_PROFILE?)", active)
			}
			if c.cli.JSON || c.cli.YAML {
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]string{"active": active})
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), output.SanitizeField(active))
			return err
		},
	}
}

func (c *Command) showCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "show [profile]",
		Aliases:           []string{"get"},
		ValidArgsFunction: c.completeNames,
		Short:             "Show a profile's resolved values (token masked)",
		Example: `  ofga profiles show
  ofga profiles show prod`,
		Long: "Show the values of a profile. With no argument, shows the fully resolved active configuration after applying env and flag overrides.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				p, ok := c.cli.Config.Get(args[0])
				if !ok {
					return clierr.WithCode(clierr.CodeUsage, fmt.Errorf("%w: %q", config.ErrNoProfile, args[0]))
				}
				if c.cli.JSON || c.cli.YAML {
					return output.Emit(cmd.OutOrStdout(), c.cli.YAML, maskProfile(p))
				}
				rows := [][2]string{
					{"profile", args[0]},
					{"api_url", cli.RedactedURL(p.APIURL)},
					{"store_id", orDash(p.StoreID)},
					{"model_id", orDash(p.ModelID)},
					{"headers", headerSummary(p.Headers)},
				}
				return output.KeyValues(cmd.OutOrStdout(), append(rows, authRows(p.ResolvedAuth())...))
			}
			r, err := c.cli.Resolve()
			if err != nil {
				return err
			}
			if c.cli.JSON || c.cli.YAML {
				// Never emit the token (masked or raw) into machine output;
				// report only whether one is configured.
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]any{
					"profile":   r.Profile,
					"api_url":   cli.RedactedURL(r.APIURL),
					"store_id":  r.StoreID,
					"model_id":  r.ModelID,
					"auth":      authName(r.Auth),
					"has_token": r.APIToken() != "",
					// Names only: an extra header is there to authenticate
					// against a gateway, so its value is a credential.
					"header_names": headerNames(r.Headers),
				})
			}
			rows := [][2]string{
				{"profile (active)", r.Profile},
				{"api_url", cli.RedactedURL(r.APIURL)},
				{"store_id", orDash(r.StoreID)},
				{"model_id", orDash(r.ModelID)},
				{"headers", headerSummary(r.Headers)},
			}
			return output.KeyValues(cmd.OutOrStdout(), append(rows, authRows(r.Auth)...))
		},
	}
}

func (c *Command) useCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "use <profile>",
		ValidArgsFunction: c.completeNames,
		Short:             "Switch the active profile",
		Example:           "  ofga profiles use prod",
		Args:              cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			prev := c.cli.Config.Active
			if err := c.cli.Config.Use(args[0]); err != nil {
				return clierr.WithCode(clierr.CodeUsage, err)
			}
			if err := c.cli.SaveConfig(); err != nil {
				_ = c.cli.Config.Use(prev)
				return err
			}
			if c.cli.JSON || c.cli.YAML {
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]string{"active": args[0]})
			}
			if output.Plain {
				return output.KeyValues(cmd.OutOrStdout(), [][2]string{{"active", args[0]}})
			}
			output.Successf(cmd.ErrOrStderr(), "switched to profile %s", style.Bold.Render(args[0]))
			return nil
		},
	}
}

func (c *Command) setCmd() *cobra.Command {
	var (
		valueFile  string
		valueStdin bool
	)
	cmd := &cobra.Command{
		Use:   "set <key> <value>...",
		Short: "Set a field on a profile",
		Long: "Set a field on the active profile (or --profile).\n\n" +
			"Connection: api_url, store_id, model_id.\n" +
			"Auth: auth_method (none|api_token|client_credentials|private_key_jwt), token,\n" +
			"client_id, client_secret, token_url, audience, api_audience, key_file,\n" +
			"private_key, signing_method, key_id, scopes (space- or comma-separated).\n" +
			"Headers: headers — extra request headers as 'Name: value', for a gateway\n" +
			"that authenticates OpenFGA itself. Pass every header in one command; they\n" +
			"replace the profile's list. Clear them with `ofga profiles unset headers`.\n\n" +
			"For secrets (token, client_secret, private_key) prefer --value-file or\n" +
			"--value-stdin so the value never appears in `ps` output or your shell\n" +
			"history. token, client_secret, and private_key are stored in the OS keyring.",
		Example: `  ofga profiles set api_url http://localhost:8080
  ofga profiles set auth_method api_token
  ofga profiles set token --value-stdin < token.txt
  ofga profiles set client_secret --value-file ./secret
  ofga profiles set private_key --value-file ./key.pem
  ofga profiles set headers 'CF-Access-Client-Id: abc' 'CF-Access-Client-Secret: xyz'`,
		// headers takes a list, so it accepts more than one value; every other
		// key still takes at most one.
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: completeKeys,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 2 && !isHeadersKey(args[0]) {
				return clierr.WithCode(clierr.CodeUsage,
					fmt.Errorf("%q takes a single value, but %d were given", args[0], len(args)-1))
			}
			name := c.activeProfile()
			p, ok := c.cli.Config.Get(name)
			if !ok {
				return clierr.WithCode(clierr.CodeUsage, fmt.Errorf("%w: %q", config.ErrNoProfile, name))
			}
			var literal string
			switch {
			case isHeadersKey(args[0]):
				// A list of plain header lines: no secret plumbing, and the
				// values are taken from the arguments below.
				if len(args) < 2 {
					return clierr.WithCode(clierr.CodeUsage,
						errors.New("provide at least one header as 'Name: value'"))
				}
			case len(args) == 2:
				if k := strings.ToLower(args[0]); k == "token" || k == "api_token" || k == "client_secret" || k == "private_key" {
					return fmt.Errorf("refusing to read %s from the command line (it would leak to `ps` and shell history); use --value-file or --value-stdin", k)
				}
				literal = args[1]
			case valueFile == "" && !valueStdin:
				return errors.New("value required: pass it as an argument, or use --value-file/--value-stdin")
			}
			val, err := readSecret(cmd.InOrStdin(), literal, valueFile, valueStdin)
			if err != nil {
				return err
			}
			key := strings.ToLower(args[0])
			previous := p
			var cleanupFields []string
			var notice string
			switch key {
			case "api_url", "url":
				p.APIURL = val
			case "store_id", "store":
				if val != p.StoreID {
					// A different store invalidates any model id pinned for the old
					// one; leaving it stale makes the TUI 404 and falsely report the
					// new store has no model (mirrors the TUI's own persistStore).
					p.ModelID = ""
				}
				p.StoreID = val
			case "model_id", "model":
				p.ModelID = val
			case "auth_method", "auth":
				switch val {
				case config.AuthNone, config.AuthAPIToken, config.AuthClientCredentials, config.AuthPrivateKeyJWT:
				default:
					return clierr.WithCode(clierr.CodeUsage, fmt.Errorf("invalid auth_method %q (use none, api_token, client_credentials or private_key_jwt)", val))
				}
				cleanupFields = p.Auth.ConfiguredSecretFields()
				p.Auth = authForMethod(p.Auth, val)
			case "api_token", "token":
				cleanupFields = p.Auth.ConfiguredSecretFields()
				p.Auth = authForMethod(p.Auth, config.AuthAPIToken)
				p.Auth.Token = val
			case "client_id":
				notice = oauthAutoSwitchNotice(p.Auth, "client_id")
				if notice != "" {
					p.Auth.Method = config.AuthClientCredentials
				}
				p.Auth.ClientID = val
			case "client_secret":
				notice = oauthAutoSwitchNotice(p.Auth, "client_secret")
				if notice != "" {
					p.Auth.Method = config.AuthClientCredentials
				}
				p.Auth.ClientSecret = val
			case "token_url":
				notice = oauthAutoSwitchNotice(p.Auth, "token_url")
				if notice != "" {
					p.Auth.Method = config.AuthClientCredentials
				}
				p.Auth.TokenURL = val
			case "audience":
				p.Auth.Audience = val
			case "api_audience":
				p.Auth.APIAudience = val
			case "key_file":
				p.Auth.KeyFile = val
			case "private_key":
				p.Auth.PrivateKey = val
			case "signing_method":
				p.Auth.SigningMethod = val
			case "key_id":
				p.Auth.KeyID = val
			case "scopes":
				p.Auth.Scopes = splitScopes(val)
			case "headers", "header":
				hdrs := args[1:]
				// Rejected here rather than at the next request, so a reserved or
				// malformed header cannot be written into the config at all.
				if _, err := client.ParseHeaders(hdrs); err != nil {
					return clierr.WithCode(clierr.CodeUsage, err)
				}
				p.Headers = hdrs
			default:
				return clierr.WithCode(clierr.CodeUsage, fmt.Errorf("unknown key %q (see `ofga profiles set --help`)", args[0]))
			}
			c.cli.Config.Set(name, p)
			moved := c.newServerNotice(name, previous, p)
			if len(cleanupFields) > 0 {
				saved, err := c.cli.SaveConfigWithSecretCleanup(name, false, cleanupFields...)
				if err != nil {
					if !saved {
						c.cli.Config.Set(name, previous)
					}
					return err
				}
			} else if err := c.cli.SaveConfig(); err != nil {
				c.cli.Config.Set(name, previous)
				return err
			}
			if notice != "" {
				output.Infof(cmd.ErrOrStderr(), "%s", notice)
			}
			if moved != "" {
				output.Warnf(cmd.ErrOrStderr(), "%s", moved)
			}
			if c.cli.JSON || c.cli.YAML {
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]string{"profile": name, "set": key})
			}
			if output.Plain {
				return output.KeyValues(cmd.OutOrStdout(), [][2]string{{"profile", name}, {"set", key}})
			}
			output.Successf(cmd.ErrOrStderr(), "set %s on profile %s", style.Key.Render(key), style.Bold.Render(name))
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&valueFile, "value-file", "", "read the value from a file instead of an argument")
	f.BoolVar(&valueStdin, "value-stdin", false, "read the value from stdin instead of an argument")
	return cmd
}

func authForMethod(a config.Auth, method string) config.Auth {
	switch method {
	case config.AuthAPIToken:
		return config.Auth{Method: method, Token: a.Token, SecretRevision: a.SecretRevision}
	case config.AuthClientCredentials:
		return config.Auth{
			Method: method, ClientID: a.ClientID, ClientSecret: a.ClientSecret,
			TokenURL: a.TokenURL, Audience: a.Audience, Scopes: a.Scopes,
			SecretRevision: a.SecretRevision,
		}
	case config.AuthPrivateKeyJWT:
		return config.Auth{
			Method: method, ClientID: a.ClientID, TokenURL: a.TokenURL,
			Audience: a.Audience, APIAudience: a.APIAudience, Scopes: a.Scopes,
			KeyFile: a.KeyFile, PrivateKey: a.PrivateKey,
			SigningMethod: a.SigningMethod, KeyID: a.KeyID,
			SecretRevision: a.SecretRevision,
		}
	default:
		return config.Auth{Method: config.AuthNone}
	}
}

// oauthAutoSwitchNotice reports whether key is consumed by a's current auth
// method (CLI-80). client_id and token_url are read by both OAuth grant
// types; client_secret only by client_credentials. When key is not consumed,
// it returns a notice to print and the caller switches the profile's method
// to client_credentials — the fix does NOT clear any other field (unlike
// `set auth_method`/`set token`, which reset unrelated fields): forcibly
// dropping, say, an existing api_token would destroy a credential the user
// may still need, so an auto-switch only ever changes the method label.
func oauthAutoSwitchNotice(a config.Auth, key string) string {
	var used bool
	switch key {
	case "client_id", "token_url":
		used = a.Method == config.AuthClientCredentials || a.Method == config.AuthPrivateKeyJWT
	case "client_secret":
		used = a.Method == config.AuthClientCredentials
	}
	if used {
		return ""
	}
	return fmt.Sprintf(
		"auth_method auto-switched from %s to %s (%s is not used by %s); run `ofga profiles set auth_method <method>` to change it",
		authName(a), config.AuthClientCredentials, key, authName(a),
	)
}

// newServerNotice says what of a profile's sign-in and extra headers goes to a
// server it was not set up for. Both are kept, as scripts rely on it. Values
// are never named.
func (c *Command) newServerNotice(name string, was, is config.Profile) string {
	from, _ := server(was.APIURL)
	to, host := server(is.APIURL)
	// With no host to name, nothing can be sent there yet.
	if from == to || host == "" {
		return ""
	}
	// Always named: OPENFGA_PROFILE may pick another profile than the active one.
	flag := " --profile " + cli.ShellWord(name)
	var kept, remove []string
	if a := is.Auth; a.Method != "" && a.Method != config.AuthNone {
		what := "the sign-in (" + authName(a) + ")"
		if a.Method == config.AuthAPIToken {
			what = "the API token"
		}
		kept = append(kept, what)
		remove = append(remove, "`ofga profiles unset auth"+flag+"`")
	}
	if len(is.Headers) > 0 {
		kept = append(kept, "the extra headers ("+strings.Join(headerNames(is.Headers), ", ")+")")
		remove = append(remove, "`ofga profiles unset headers"+flag+"`")
	}
	if len(kept) == 0 {
		return ""
	}
	return fmt.Sprintf("profile %s keeps %s, now sent to %s; remove with %s",
		name, strings.Join(kept, " and "), style.SanitizeTerminal(host), strings.Join(remove, " and "))
}

// server is what tells one server from another, and the host to call it by:
// "" for an address that can't be read, any part of which may be a password.
func server(apiURL string) (id, host string) {
	u, err := url.Parse(cmp.Or(apiURL, config.DefaultAPIURL))
	if err != nil || apilog.UnreadableUserinfo(apiURL) {
		return apiURL, ""
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return u.Scheme + "://" + strings.ToLower(u.Hostname()) + ":" + port, u.Host
}

func (c *Command) unsetCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "unset <key>",
		Short: "Clear a field on a profile",
		Long: "Clear a field on the active profile (or --profile).\n\n" +
			"`auth` (alias `auth_method`) clears the ENTIRE auth config — method, client_id,\n" +
			"token_url, audience and any keyring-stored secrets — not just the method. It\n" +
			"prompts for confirmation unless --force is given.",
		Example:           "  ofga profiles unset store_id\n  ofga profiles unset headers\n  ofga profiles unset auth --force",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeKeys,
		RunE: func(cmd *cobra.Command, args []string) error {
			name := c.activeProfile()
			p, ok := c.cli.Config.Get(name)
			if !ok {
				return clierr.WithCode(clierr.CodeUsage, fmt.Errorf("%w: %q", config.ErrNoProfile, name))
			}
			previous := p
			key := strings.ToLower(args[0])
			var secretFields []string
			switch key {
			case "api_url", "url":
				p.APIURL = config.DefaultAPIURL
			case "store_id", "store":
				p.StoreID = ""
			case "model_id", "model":
				p.ModelID = ""
			case "auth", "auth_method":
				if err := prompt.Confirm(cmd,
					fmt.Sprintf("clear the entire auth config for profile %s (method, ids, and any keyring secrets)", name), force); err != nil {
					return err
				}
				secretFields = p.Auth.ConfiguredSecretFields()
				p.Auth = config.Auth{}
			case "api_token", "token":
				if p.Auth.Token != "" {
					secretFields = []string{"token"}
				}
				p.Auth.Token = ""
			case "client_id":
				p.Auth.ClientID = ""
			case "client_secret":
				if p.Auth.ClientSecret != "" {
					secretFields = []string{"client_secret"}
				}
				p.Auth.ClientSecret = ""
			case "token_url":
				p.Auth.TokenURL = ""
			case "audience":
				p.Auth.Audience = ""
			case "api_audience":
				p.Auth.APIAudience = ""
			case "headers", "header":
				p.Headers = nil
			case "key_file":
				p.Auth.KeyFile = ""
			case "private_key":
				if p.Auth.PrivateKey != "" {
					secretFields = []string{"private_key"}
				}
				p.Auth.PrivateKey = ""
			case "signing_method":
				p.Auth.SigningMethod = ""
			case "key_id":
				p.Auth.KeyID = ""
			case "scopes":
				p.Auth.Scopes = nil
			default:
				return clierr.WithCode(clierr.CodeUsage, fmt.Errorf("unknown key %q (see `ofga profiles unset --help`)", args[0]))
			}
			c.cli.Config.Set(name, p)
			moved := c.newServerNotice(name, previous, p)
			saved, err := c.cli.SaveConfigWithSecretCleanup(name, false, secretFields...)
			if err != nil {
				if !saved {
					c.cli.Config.Set(name, previous)
				}
				return err
			}
			if moved != "" {
				output.Warnf(cmd.ErrOrStderr(), "%s", moved)
			}
			if c.cli.JSON || c.cli.YAML {
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]string{"profile": name, "unset": key})
			}
			if output.Plain {
				return output.KeyValues(cmd.OutOrStdout(), [][2]string{{"profile", name}, {"unset", key}})
			}
			output.Successf(cmd.ErrOrStderr(), "cleared %s on profile %s", style.Key.Render(key), style.Bold.Render(name))
			return nil
		},
	}
	cmd.Flags().BoolVarP(&force, "force", "f", false, "skip the confirmation prompt when clearing auth")
	return cmd
}

func (c *Command) addCmd() *cobra.Command {
	var (
		apiURL, storeID, modelID        string
		token, tokenFile                string
		tokenStdin, activate            bool
		authMethod                      string
		clientID, clientSecret          string
		clientSecretFile                string
		clientSecretStdin               bool
		tokenURL, audience, apiAudience string
		scopes                          []string
		keyFile, signingMethod, keyID   string
	)
	cmd := &cobra.Command{
		Use:     "add <profile>",
		Aliases: []string{"create"},
		Short:   "Create a new profile",
		Long: "Create a named connection profile. The auth method defaults to a bearer\n" +
			"token when --token* is given, otherwise none. For OAuth flows pass\n" +
			"--auth-method client_credentials or private_key_jwt with their fields.",
		Example: `  ofga profiles add dev --api-url http://localhost:8080 --use
  ofga profiles add prod --api-url https://fga.example.com --token-stdin < token.txt
  ofga profiles add ci --auth-method client_credentials \
    --client-id abc --client-secret-stdin --token-url https://issuer/oauth/token \
    --audience https://api.fga.example.com`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if _, exists := c.cli.Config.Get(name); exists {
				return fmt.Errorf("profile %q already exists", name)
			}
			// Refuse secrets passed literally on argv: they leak to `ps` and
			// shell history. Consistent with `profiles set token`.
			if token != "" {
				return errors.New("refusing to read the token from --token (it would leak to `ps` and shell history); use --token-file or --token-stdin")
			}
			if clientSecret != "" {
				return errors.New("refusing to read the client secret from --client-secret (it would leak to `ps` and shell history); use --client-secret-file or --client-secret-stdin")
			}
			token, err := readSecret(cmd.InOrStdin(), token, tokenFile, tokenStdin)
			if err != nil {
				return err
			}
			secret, err := readSecret(cmd.InOrStdin(), clientSecret, clientSecretFile, clientSecretStdin)
			if err != nil {
				return err
			}
			if apiURL == "" {
				apiURL = config.DefaultAPIURL
			}

			method := authMethod
			if method == "" {
				if token != "" {
					method = config.AuthAPIToken
				} else {
					method = config.AuthNone
				}
			}
			p := config.Profile{APIURL: apiURL, StoreID: storeID, ModelID: modelID}
			switch method {
			case config.AuthNone:
			case config.AuthAPIToken:
				p.Auth = config.Auth{Method: config.AuthAPIToken, Token: token}
			case config.AuthClientCredentials:
				// StringSlice splits on commas; re-split so a single
				// space-separated value works too, as OPENFGA_SCOPES does.
				p.Auth = config.Auth{Method: method, ClientID: clientID, ClientSecret: secret,
					TokenURL: tokenURL, Audience: audience, Scopes: splitScopes(strings.Join(scopes, " "))}
			case config.AuthPrivateKeyJWT:
				p.Auth = config.Auth{Method: method, ClientID: clientID, TokenURL: tokenURL,
					Audience: audience, APIAudience: apiAudience, KeyFile: keyFile,
					SigningMethod: signingMethod, KeyID: keyID}
			default:
				return clierr.WithCode(clierr.CodeUsage, fmt.Errorf("invalid auth_method %q (use none, api_token, client_credentials or private_key_jwt)", method))
			}
			if err := p.Auth.Validate(); err != nil {
				return err
			}

			prevActive := c.cli.Config.Active
			c.cli.Config.Set(name, p)
			if activate {
				_ = c.cli.Config.Use(name)
			}
			if err := c.cli.SaveConfig(); err != nil {
				c.cli.Config.Active = ""
				_ = c.cli.Config.Remove(name)
				c.cli.Config.Active = prevActive
				return err
			}
			if c.cli.JSON || c.cli.YAML {
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]any{"created": name, "active": activate})
			}
			if output.Plain {
				return output.KeyValues(cmd.OutOrStdout(), [][2]string{{"created", name}, {"active", fmt.Sprint(activate)}})
			}
			output.Successf(cmd.ErrOrStderr(), "created profile %s", style.Bold.Render(name))
			if activate {
				output.Infof(cmd.ErrOrStderr(), "now the active profile")
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&apiURL, "api-url", "", "API URL (default "+config.DefaultAPIURL+")")
	f.StringVar(&storeID, "store-id", "", "store ID to save in the profile")
	f.StringVar(&modelID, "model-id", "", "authorization model ID to save in the profile")
	f.StringVar(&authMethod, "auth-method", "", "none | api_token | client_credentials | private_key_jwt")
	_ = cmd.RegisterFlagCompletionFunc("auth-method", cobra.FixedCompletions(authMethods, cobra.ShellCompDirectiveNoFileComp))
	cmdmeta.SetEnum(cmd, "auth-method", authMethods...)
	f.StringVar(&token, "token", "", "rejected: use --token-file or --token-stdin")
	f.StringVar(&tokenFile, "token-file", "", "read the API token from a file")
	f.BoolVar(&tokenStdin, "token-stdin", false, "read the API token from stdin")
	// OAuth (client_credentials / private_key_jwt).
	f.StringVar(&clientID, "client-id", "", "OAuth client ID")
	f.StringVar(&clientSecret, "client-secret", "", "rejected: use --client-secret-file or --client-secret-stdin")
	f.StringVar(&clientSecretFile, "client-secret-file", "", "read the client secret from a file")
	f.BoolVar(&clientSecretStdin, "client-secret-stdin", false, "read the client secret from stdin")
	f.StringVar(&tokenURL, "token-url", "", "OAuth token endpoint URL")
	f.StringVar(&audience, "audience", "", "OAuth audience")
	f.StringSliceVar(&scopes, "scopes", nil, "OAuth scopes (comma- or space-separated)")
	f.StringVar(&apiAudience, "api-audience", "", "API audience (private_key_jwt)")
	f.StringVar(&keyFile, "key-file", "", "PEM signing key path (private_key_jwt)")
	f.StringVar(&signingMethod, "signing-method", "", "JWT signing method, e.g. RS256 (private_key_jwt)")
	f.StringVar(&keyID, "key-id", "", "signing key ID (private_key_jwt)")
	f.BoolVar(&activate, "use", false, "switch to this profile after creating it")
	_ = f.MarkHidden("token")
	_ = f.MarkHidden("client-secret")
	return cmd
}

func (c *Command) removeCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:               "remove <profile>",
		Aliases:           []string{"rm", "delete"},
		ValidArgsFunction: c.completeNames,
		Short:             "Delete a profile",
		Example:           "  ofga profiles remove old --force",
		Args:              cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, ok := c.cli.Config.Get(args[0]); !ok {
				return clierr.WithCode(clierr.CodeUsage, fmt.Errorf("%w: %q", config.ErrNoProfile, args[0]))
			}
			// Config.Remove guards the file's active_profile; also refuse the
			// profile selected via --profile or OPENFGA_PROFILE, which would
			// otherwise leave the session pointing at a deleted profile.
			if args[0] == c.activeProfile() {
				return fmt.Errorf("cannot remove the active profile %q; switch first", args[0])
			}
			if err := prompt.Confirm(cmd,
				fmt.Sprintf("remove profile %s and its saved credentials", args[0]), force); err != nil {
				return err
			}
			previous, _ := c.cli.Config.Get(args[0])
			if err := c.cli.Config.Remove(args[0]); err != nil {
				return err
			}
			saved, err := c.cli.SaveConfigWithSecretCleanup(args[0], true, previous.Auth.ConfiguredSecretFields()...)
			if err != nil {
				if !saved {
					c.cli.Config.Set(args[0], previous)
				}
				return err
			}
			if c.cli.JSON || c.cli.YAML {
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]string{"removed": args[0]})
			}
			if output.Plain {
				return output.KeyValues(cmd.OutOrStdout(), [][2]string{{"removed", args[0]}})
			}
			output.Successf(cmd.ErrOrStderr(), "removed profile %s", style.Bold.Render(args[0]))
			return nil
		},
	}
	cmd.Flags().BoolVarP(&force, "force", "f", false, "skip the confirmation prompt")
	return cmd
}

func (c *Command) cleanupCredentialsCmd() *cobra.Command {
	var purge, force bool
	cmd := &cobra.Command{
		Use:     "cleanup-credentials",
		Short:   "Retry pending OS-keyring cleanup (or --purge all ofga secrets)",
		Example: "  ofga profiles cleanup-credentials\n  ofga profiles cleanup-credentials --purge",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if purge {
				if err := prompt.Confirm(cmd,
					"delete ALL ofga credentials from the OS keyring (including any orphaned by a deleted config)", force); err != nil {
					return err
				}
				if err := config.PurgeAllSecrets(); err != nil {
					return err
				}
				if c.cli.JSON || c.cli.YAML {
					return output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]bool{"purged": true})
				}
				output.Successf(cmd.ErrOrStderr(), "purged all ofga OS-keyring credentials")
				return nil
			}
			remaining, err := c.cli.RetrySecretCleanup()
			if err != nil {
				return err
			}
			if c.cli.JSON || c.cli.YAML {
				return output.Emit(cmd.OutOrStdout(), c.cli.YAML, map[string]int{"pending": remaining})
			}
			if output.Plain {
				return output.KeyValues(cmd.OutOrStdout(), [][2]string{{"pending", fmt.Sprint(remaining)}})
			}
			output.Successf(cmd.ErrOrStderr(), "credential cleanup complete")
			return nil
		},
	}
	cmd.Flags().BoolVar(&purge, "purge", false, "delete ALL ofga secrets from the OS keyring, including orphans from deleted configs")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "skip the confirmation prompt (with --purge)")
	return cmd
}

// authMethods are the accepted auth_method values, for completion.
var authMethods = []string{
	config.AuthNone, config.AuthAPIToken, config.AuthClientCredentials, config.AuthPrivateKeyJWT,
}

// settableKeys are the keys `profiles set` accepts, in the order its help lists
// them. `unset` accepts the same set.
var settableKeys = []string{
	"api_url", "store_id", "model_id",
	"auth_method", "token", "client_id", "client_secret", "token_url",
	"audience", "api_audience", "key_file", "private_key", "signing_method",
	"key_id", "scopes",
	"headers",
}

// completeKeys suggests the settable keys for the first positional argument,
// and the accepted values for a key that has a closed set.
func completeKeys(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	switch {
	case len(args) == 0:
		return settableKeys, cobra.ShellCompDirectiveNoFileComp
	case len(args) == 1 && (strings.ToLower(args[0]) == "auth_method" || strings.ToLower(args[0]) == "auth"):
		return authMethods, cobra.ShellCompDirectiveNoFileComp
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// isHeadersKey reports whether key names the profile's extra-header list, which
// is the one `profiles set` key that takes more than a single value.
func isHeadersKey(key string) bool {
	switch strings.ToLower(key) {
	case "headers", "header":
		return true
	}
	return false
}

// splitScopes accepts OAuth scopes separated by spaces or commas. `profiles
// add --scopes` documented commas and `profiles set scopes` documented spaces
// for the same field; the environment variable has always taken either.
func splitScopes(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
}

// headerNames lists the configured headers by name. Values are omitted because
// an extra header exists to authenticate against a gateway, so it holds a
// credential.
func headerNames(headers []string) []string {
	names := make([]string, 0, len(headers))
	for _, h := range headers {
		name, _, ok := strings.Cut(h, ":")
		if !ok {
			continue
		}
		names = append(names, strings.TrimSpace(name))
	}
	return names
}

// maskProfile returns a copy of p whose header values are replaced with
// "<hidden>" and whose URL secrets are hidden, for machine output: a stored
// header is there to authenticate against a gateway, so its value is a
// credential, and so is URL userinfo. The original is untouched.
func maskProfile(p config.Profile) config.Profile {
	p.APIURL = cli.RedactedURL(p.APIURL)
	// Auth is a value in the copy, so this leaves the stored one alone.
	p.Auth.TokenURL = cli.RedactedURL(p.Auth.TokenURL)
	if len(p.Headers) == 0 {
		return p
	}
	masked := make([]string, len(p.Headers))
	for i, h := range p.Headers {
		if name, _, ok := strings.Cut(h, ":"); ok {
			masked[i] = strings.TrimSpace(name) + ": <hidden>"
		} else {
			masked[i] = "<hidden>"
		}
	}
	p.Headers = masked
	return p
}

// headerSummary renders the configured headers for the human view: the names,
// without their credential values.
func headerSummary(headers []string) string {
	names := headerNames(headers)
	if len(names) == 0 {
		return "—"
	}
	return strings.Join(names, ", ") + style.Faint.Render(" (values hidden)")
}

// authName returns a profile auth method label, defaulting to "none".
func authName(a config.Auth) string {
	if a.Method == "" {
		return config.AuthNone
	}
	return a.Method
}

// authMethod returns a profile's effective auth method label (folding the
// legacy top-level token into api_token).
func authMethod(p config.Profile) string { return authName(p.ResolvedAuth()) }

// authRows renders an auth config as key/value rows for `profiles show`, with
// secrets masked.
func authRows(a config.Auth) [][2]string {
	rows := [][2]string{{"auth", authName(a)}}
	switch a.Method {
	case config.AuthAPIToken:
		rows = append(rows, [2]string{"token", tokenState(a.Token)})
	case config.AuthClientCredentials:
		rows = append(rows,
			[2]string{"client_id", orDash(a.ClientID)},
			[2]string{"client_secret", tokenState(a.ClientSecret)},
			[2]string{"token_url", orDash(cli.RedactedURL(a.TokenURL))},
			[2]string{"audience", orDash(a.Audience)},
		)
		if len(a.Scopes) > 0 {
			rows = append(rows, [2]string{"scopes", strings.Join(a.Scopes, " ")})
		}
	case config.AuthPrivateKeyJWT:
		rows = append(rows,
			[2]string{"client_id", orDash(a.ClientID)},
			[2]string{"token_url", orDash(cli.RedactedURL(a.TokenURL))},
			[2]string{"audience", orDash(a.Audience)},
			[2]string{"api_audience", orDash(a.APIAudience)},
			[2]string{"key_file", orDash(a.KeyFile)},
			[2]string{"private_key", tokenState(a.PrivateKey)},
			[2]string{"signing_method", orDash(a.SigningMethod)},
		)
		if a.KeyID != "" {
			rows = append(rows, [2]string{"key_id", a.KeyID})
		}
		if len(a.Scopes) > 0 {
			rows = append(rows, [2]string{"scopes", strings.Join(a.Scopes, " ")})
		}
	}
	return rows
}

// readSecret returns a value from exactly one of: a literal (an argument or
// flag), a file, or stdin. It lets tokens and client secrets be supplied
// without appearing as command-line arguments, where they leak into `ps` output
// and shell history. Trailing whitespace/newlines — common in files and in
// `echo secret | ofga …` — are trimmed.
func readSecret(stdin io.Reader, literal, file string, fromStdin bool) (string, error) {
	sources := 0
	for _, set := range []bool{literal != "", file != "", fromStdin} {
		if set {
			sources++
		}
	}
	if sources > 1 {
		return "", errors.New("provide the value only once (as an argument, --*-file, or --*-stdin)")
	}
	switch {
	case file != "":
		b, err := readlimit.File(file, readlimit.Secret, "secret file")
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	case fromStdin:
		b, err := readlimit.All(stdin, readlimit.Secret, "secret from stdin")
		if err != nil {
			return "", fmt.Errorf("read secret from stdin: %w", err)
		}
		return strings.TrimSpace(string(b)), nil
	default:
		return literal, nil
	}
}

// tokenState reports whether a secret is set without leaking any of its
// characters — a fixed mask, never a plaintext fragment of the real value.
func tokenState(tok string) string {
	if tok == "" {
		return "—"
	}
	return "••••••••"
}
