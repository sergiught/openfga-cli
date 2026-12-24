package configcmd

import (
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"charm.land/log/v2"
	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"

	"github.com/sergiught/openfga-cli/internal/agentmode"
	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestInitModelIDFlag(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OPENFGA_CONFIG", filepath.Join(dir, "config.toml"))

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	c := cli.New(log.New(io.Discard), cfg, "test")
	cmd := NewInit(c)
	cmd.SetArgs([]string{"prod", "--api-url", "https://api.example", "--store-id", "01STORE", "--model-id", "01MODEL", "--force"})
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	reloaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := reloaded.Get("prod")
	if !ok {
		t.Fatal("init did not create the profile")
	}
	if p.StoreID != "01STORE" || p.ModelID != "01MODEL" {
		t.Fatalf("persisted store/model wrong: store=%q model=%q", p.StoreID, p.ModelID)
	}
}

func TestInitRefusesWithoutFlagsInAgentMode(t *testing.T) {
	configtest.Isolate(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	c := cli.New(log.New(io.Discard), cfg, "test")
	c.Agent = agentmode.State{Enabled: true, Reason: "CLAUDECODE=1"}
	cmd := NewInit(c)
	cmd.SetArgs(nil)
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	err = cmd.Execute()
	if err == nil || clierr.Code(err) != clierr.CodeUsage || !strings.Contains(err.Error(), "agent mode is on") {
		t.Fatalf("code=%d err=%v", clierr.Code(err), err)
	}
}

const keptHeader = "X-Gateway-Key: abc123"

// signIns is one sign-in per method, each with a secret and with fields the
// wizard's form does not show.
func signIns() map[string]config.Auth {
	return map[string]config.Auth{
		"none":      {},
		"api token": {Method: config.AuthAPIToken, Token: "old-token"},
		"client credentials": {
			Method: config.AuthClientCredentials, ClientID: "cid", ClientSecret: "old-secret",
			TokenURL: "https://issuer.example/token", Audience: "aud", Scopes: []string{"read", "write"},
			APIAudience: "hidden",
		},
		"key file": {
			Method: config.AuthPrivateKeyJWT, ClientID: "cid", TokenURL: "https://issuer.example/token",
			KeyFile: "/keys/key.pem", APIAudience: "api", Audience: "hidden", SigningMethod: "ES256",
			KeyID: "kid", Scopes: []string{"read"},
		},
		"inline key": {
			Method: config.AuthPrivateKeyJWT, ClientID: "cid", TokenURL: "https://issuer.example/token",
			PrivateKey: "old-pem",
		},
	}
}

// profileCLI saves prod to an isolated config and loads it back, as a second
// run of ofga would see it.
func profileCLI(t *testing.T, prod config.Profile) *cli.CLI {
	t.Helper()
	keyring.MockInit()
	configtest.Isolate(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Set("prod", prod)
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Load()
	if err != nil {
		t.Fatal(err)
	}
	return cli.New(log.New(io.Discard), cfg, "test")
}

func oldProfile(auth config.Auth) config.Profile {
	return config.Profile{
		APIURL: serverA, StoreID: "01S2", ModelID: "01M2", Auth: auth,
		Headers: []string{keptHeader, "X-Other: 1"},
	}
}

func runInit(t *testing.T, c *cli.CLI, args ...string) config.Profile {
	t.Helper()
	cmd := NewInit(c)
	cmd.SetArgs(args)
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init failed: %v", err)
	}
	return saved(t)
}

func saved(t *testing.T) config.Profile {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := cfg.Get("prod")
	if !ok {
		t.Fatal("no prod profile")
	}
	return p
}

func TestInitKeepsHeadersStoreAndModel(t *testing.T) {
	for name, args := range map[string][]string{
		"no url":         {"prod", "--force"},
		"same url":       {"prod", "--force", "--api-url", serverA},
		"trailing slash": {"prod", "--force", "--api-url", serverA + "/"},
	} {
		t.Run(name, func(t *testing.T) {
			p := runInit(t, profileCLI(t, oldProfile(config.Auth{})), args...)
			if strings.TrimSuffix(p.APIURL, "/") != serverA || p.StoreID != "01S2" || p.ModelID != "01M2" {
				t.Fatalf("saved %+v", p)
			}
			if !reflect.DeepEqual(p.Headers, []string{keptHeader, "X-Other: 1"}) {
				t.Fatalf("headers = %q", p.Headers)
			}
		})
	}
}

func TestInitOnAnotherServerKeepsNothing(t *testing.T) {
	auth := signIns()["api token"]
	p := runInit(t, profileCLI(t, oldProfile(auth)), "prod", "--force", "--api-url", serverB)
	if p.APIURL != serverB || p.StoreID != "" || p.ModelID != "" || p.Headers != nil || !reflect.DeepEqual(p.Auth, config.Auth{}) {
		t.Fatalf("saved %+v", p)
	}
}

func TestInitFlagsWinOverTheExistingProfile(t *testing.T) {
	p := runInit(t, profileCLI(t, oldProfile(config.Auth{})), "prod", "--force",
		"--store-id", "01NEW", "--model-id", "01NEWMODEL")
	if p.StoreID != "01NEW" || p.ModelID != "01NEWMODEL" || len(p.Headers) != 2 {
		t.Fatalf("saved %+v", p)
	}
}

func TestInitChangedStoreDropsTheModel(t *testing.T) {
	p := runInit(t, profileCLI(t, oldProfile(config.Auth{})), "prod", "--force", "--store-id", "01NEW")
	if p.StoreID != "01NEW" || p.ModelID != "" {
		t.Fatalf("saved %+v", p)
	}
}

func TestInitUnchangedKeepsTheKeyringSecret(t *testing.T) {
	for name, auth := range signIns() {
		t.Run(name, func(t *testing.T) {
			c := profileCLI(t, oldProfile(auth))
			before := saved(t)
			m, _, fake := existingWizard(t, c)
			enterToReview(t, m, fake)
			if err := saveInit(&cobra.Command{}, c, "prod", m.values); err != nil {
				t.Fatal(err)
			}
			if after := saved(t); !reflect.DeepEqual(after, before) {
				t.Fatalf("saved %+v, want %+v", after, before)
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			r, err := cfg.Resolve(config.Overrides{Profile: "prod"})
			// Resolve rebuilds an OAuth grant, so only the secrets compare.
			got := r.Auth
			if err != nil || got.Token != auth.Token || got.ClientSecret != auth.ClientSecret || got.PrivateKey != auth.PrivateKey {
				t.Fatalf("resolved %+v, err %v", r.Auth, err)
			}
		})
	}
}
