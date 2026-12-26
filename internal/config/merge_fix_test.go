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
