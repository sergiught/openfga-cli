package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

// The file only says that a token is in the keyring, so a token replaced there
// has to show in some other way.
func TestATokenReplacedMeanwhileIsNotOverwritten(t *testing.T) {
	for name, also := range map[string]func(*Profile){
		"the token alone":     func(*Profile) {},
		"the token and more":  func(p *Profile) { p.Headers = []string{"X-A: 1"} },
		"a whole new sign-in": func(p *Profile) { p.Auth = Auth{Method: AuthAPIToken, Token: p.Auth.Token} },
	} {
		t.Run(name, func(t *testing.T) {
			path, ours, theirs := twoLoads(t)
			profile(func(p *Profile) { p.Auth.Token = "theirs"; also(p) })(theirs)
			if err := theirs.Save(); err != nil {
				t.Fatal(err)
			}
			profile(func(p *Profile) { p.Auth.Token = "ours" })(ours)
			err := ours.Save()
			var conflict *ConflictError
			if !errors.As(err, &conflict) || !strings.Contains(err.Error(), `auth of profile "prod"`) {
				t.Fatalf("want a conflict naming the sign-in, got %v", err)
			}
			got, _ := LoadFrom(path)
			r, err := got.Resolve(Overrides{Profile: "prod"})
			if err != nil || r.Auth.Token != "theirs" {
				t.Fatalf("token = %q (%v), want the one the other program stored", r.Auth.Token, err)
			}
		})
	}
}

// An unrelated change still goes in beside a replaced token.
func TestAReplacedTokenDoesNotBlockOtherChanges(t *testing.T) {
	path, ours, theirs := twoLoads(t)
	profile(func(p *Profile) { p.Auth.Token = "theirs" })(theirs)
	if err := theirs.Save(); err != nil {
		t.Fatal(err)
	}
	profile(func(p *Profile) { p.StoreID = "01B" })(ours)
	if err := ours.Save(); err != nil {
		t.Fatal(err)
	}
	got, _ := LoadFrom(path)
	r, err := got.Resolve(Overrides{Profile: "prod"})
	if err != nil || r.Auth.Token != "theirs" || r.StoreID != "01B" {
		t.Fatalf("token %q, store %q (%v)", r.Auth.Token, r.StoreID, err)
	}
}

func TestAnEmptyListInTheFileIsNotAChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	const file = "version = 1\nactive_profile = \"prod\"\n[profiles.prod]\napi_url = \"https://prod.example\"\nheaders = []\n[profiles.prod.auth]\nscopes = []\n"
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	ours, _ := LoadFrom(path)
	theirs, _ := LoadFrom(path)
	profile(func(p *Profile) { p.Headers, p.Auth.Scopes = []string{"X-A: 1"}, []string{"read"} })(theirs)
	if err := theirs.Save(); err != nil {
		t.Fatal(err)
	}
	ours.Theme = "nord"
	if err := ours.Save(); err != nil {
		t.Fatalf("only the theme is ours: %v", err)
	}
	got, _ := LoadFrom(path)
	if p, _ := got.Get("prod"); got.Theme != "nord" || len(p.Headers) != 1 || len(p.Auth.Scopes) != 1 {
		t.Fatalf("theme %q, profile %+v", got.Theme, p)
	}
}

// `ofga profiles use` cannot help while the environment picks the profile.
func TestNoProfileHintKnowsTheEnvironmentPicked(t *testing.T) {
	for _, env := range []string{"OPENFGA_PROFILE", "FGA_PROFILE"} {
		t.Setenv("OPENFGA_PROFILE", "")
		t.Setenv("FGA_PROFILE", "")
		t.Setenv(env, "gone")
		c := New()
		c.Active = "gone"
		_, err := c.Resolve(Overrides{})
		if !errors.Is(err, ErrNoProfile) || strings.Contains(err.Error(), "profiles use") {
			t.Fatalf("%s: %v", env, err)
		}
	}
}

// A reload counts as a merge only when the file is another one.
func TestAReloadCountsOnlyANewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	load := func() *Config {
		c, err := LoadFrom(path)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if err := load().Save(); err != nil {
		t.Fatal(err)
	}
	ours, theirs := load(), load()
	for want := range 2 {
		if err := ours.Reload(); err != nil {
			t.Fatal(err)
		}
		if ours.Merges() != want {
			t.Fatalf("%d merges, want %d", ours.Merges(), want)
		}
		theirs.Theme = "nord"
		if err := theirs.Save(); err != nil {
			t.Fatal(err)
		}
	}
}

// A save that failed must not leave a token looking replaced by us.
func TestAFailedSaveDoesNotClashOverTheToken(t *testing.T) {
	keyring.MockInit()
	path := filepath.Join(t.TempDir(), "config.toml")
	const file = "version = 1\nactive_profile = \"prod\"\n[profiles.prod]\napi_url = \"https://prod.example\"\n[profiles.prod.auth]\nmethod = \"api_token\"\ntoken = \"by hand\"\n"
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	ours, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	ours.path = t.TempDir() // a file can't be renamed over a folder
	if err := ours.writeLocked(); err == nil {
		t.Fatal("the save should fail")
	}
	ours.path = path
	if err := theirs.Save(); err != nil {
		t.Fatal(err)
	}
	ours.Theme = "nord"
	if err := ours.Save(); err != nil {
		t.Fatalf("only the theme is ours: %v", err)
	}
}
