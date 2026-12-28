package config

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

// twoLoads is one saved file read by two programs.
func twoLoads(t *testing.T) (path string, ours, theirs *Config) {
	t.Helper()
	keyring.MockInit()
	path = filepath.Join(t.TempDir(), "config.toml")
	first, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	first.Set("prod", Profile{APIURL: "https://prod.example", StoreID: "01A", Auth: Auth{Method: AuthAPIToken, Token: "t0p-s3cret"}})
	if err := first.Save(); err != nil {
		t.Fatal(err)
	}
	ours, _ = LoadFrom(path)
	theirs, _ = LoadFrom(path)
	return path, ours, theirs
}

func TestConfigChangedOnDiskIsReappliedNotBlocked(t *testing.T) {
	path, ours, theirs := twoLoads(t)
	theirs.Set("staging", Profile{APIURL: "https://staging.example"})
	p, _ := theirs.Get("prod")
	p.Headers = []string{"X-A: 1"}
	theirs.Set("prod", p)
	if err := theirs.Save(); err != nil {
		t.Fatal(err)
	}

	p, _ = ours.Get("prod")
	p.StoreID = "01B"
	ours.Set("prod", p)
	ours.Theme = "nord"
	if err := ours.Save(); err != nil {
		t.Fatalf("our change should be applied to the file as it is now: %v", err)
	}

	got, _ := LoadFrom(path)
	prod, _ := got.Get("prod")
	if _, ok := got.Get("staging"); !ok || got.Theme != "nord" || prod.StoreID != "01B" || len(prod.Headers) != 1 {
		t.Fatalf("both changes should survive: theme %q, prod %+v, profiles %v", got.Theme, prod, got.ProfileNames())
	}
	if _, ok := ours.Get("staging"); !ok {
		t.Fatal("memory should hold the file as saved")
	}
	// A second save has nothing to argue about.
	if err := ours.Save(); err != nil {
		t.Fatal(err)
	}
}

func TestConfigChangedTwiceIsNotWrittenAndSaysWhich(t *testing.T) {
	for _, tc := range []struct {
		name         string
		theirs, ours func(*Config)
		want         string
	}{
		{"same value", func(c *Config) { c.Theme = "nord" }, func(c *Config) { c.Theme = "dracula" }, "theme"},
		{"same profile value", profile(func(p *Profile) { p.StoreID = "01B" }),
			profile(func(p *Profile) { p.StoreID = "01C" }), `store_id of profile "prod"`},
		// What goes with one server must not end up beside another's address.
		{"moved there, store here", profile(func(p *Profile) { p.APIURL = "https://new.example" }),
			profile(func(p *Profile) { p.StoreID = "01C" }), `api_url of profile "prod"`},
		{"sign-in there, moved here", profile(func(p *Profile) { p.Auth.ClientID = "an0ther" }),
			profile(func(p *Profile) { p.APIURL = "https://new.example" }), `api_url of profile "prod"`},
		{"removed there", func(c *Config) { delete(c.Profiles, "prod") },
			profile(func(p *Profile) { p.StoreID = "01C" }), `profile "prod"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, ours, theirs := twoLoads(t)
			tc.theirs(theirs)
			if err := theirs.Save(); err != nil {
				t.Fatal(err)
			}
			want, _ := LoadFrom(path)

			tc.ours(ours)
			err := ours.Save()
			var conflict *ConflictError
			if !errors.As(err, &conflict) || !strings.Contains(err.Error(), tc.want) ||
				!strings.Contains(err.Error(), "another program changed") {
				t.Fatalf("want a conflict naming %s, got %v", tc.want, err)
			}
			if strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "an0ther") {
				t.Fatalf("a secret in the message: %v", err)
			}
			got, _ := LoadFrom(path)
			if got.fingerprint != want.fingerprint {
				t.Fatal("the file must be left as it was")
			}
			if err := ours.Reload(); err != nil {
				t.Fatal(err)
			}
			if ours.fingerprint != want.fingerprint {
				t.Fatal("reload should read the file")
			}
		})
	}
}

func profile(change func(*Profile)) func(*Config) {
	return func(c *Config) {
		p, _ := c.Get("prod")
		change(&p)
		c.Set("prod", p)
	}
}
