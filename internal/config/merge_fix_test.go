package config

import (
	"errors"
	"strings"
	"testing"
)

// One side makes a profile active and the other removes it.
func TestMergeNeverLeavesTheActiveProfileMissing(t *testing.T) {
	use := func(c *Config) { c.Active = "prod" }
	remove := func(c *Config) { delete(c.Profiles, "prod") }
	for _, tc := range []struct {
		name         string
		theirs, ours func(*Config)
	}{
		{"removed there, used here", remove, use},
		{"used there, removed here", use, remove},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, ours, theirs := twoLoads(t)
			tc.theirs(theirs)
			if err := theirs.Save(); err != nil {
				t.Fatal(err)
			}
			tc.ours(ours)
			err := ours.Save()
			var conflict *ConflictError
			if !errors.As(err, &conflict) || !strings.Contains(err.Error(), "active_profile") {
				t.Fatalf("want a conflict naming active_profile, got %v", err)
			}
			got, _ := LoadFrom(path)
			if _, ok := got.Get(got.Active); !ok {
				t.Fatalf("active %q is not a profile: %v", got.Active, got.ProfileNames())
			}
		})
	}
}

// An empty list is written like no list, so it is not a change.
func TestAnEmptyListIsNotAChange(t *testing.T) {
	path, ours, _ := twoLoads(t)
	ours.Set("cc", Profile{APIURL: "https://a.example", Headers: []string{}, Auth: Auth{
		Method: AuthClientCredentials, ClientID: "i", ClientSecret: "s", TokenURL: "https://t.example", Scopes: []string{},
	}})
	if err := ours.Save(); err != nil {
		t.Fatal(err)
	}
	theirs, _ := LoadFrom(path)
	p, _ := theirs.Get("cc")
	p.Auth.ClientID, p.Headers = "rotated", []string{"X-A: 1"}
	theirs.Set("cc", p)
	if err := theirs.Save(); err != nil {
		t.Fatal(err)
	}
	ours.Theme = "nord"
	if err := ours.Save(); err != nil {
		t.Fatalf("only the theme is ours: %v", err)
	}
}
