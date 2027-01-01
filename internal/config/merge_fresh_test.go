package config

import (
	"errors"
	"testing"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

// Two programs start with no config file; one of them writes it first.
func TestAFileMadeMeanwhileIsMergedIntoNotRefused(t *testing.T) {
	configtest.Isolate(t)
	ours, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	theirs, _ := Load()
	theirs.Theme = "nord" // writes the made-up default profile out unchanged
	if err := theirs.Save(); err != nil {
		t.Fatal(err)
	}
	ours.Set("default", Profile{APIURL: "https://mine.example", StoreID: "01S"})
	if err := ours.Save(); err != nil {
		t.Fatal(err)
	}
	got, _ := Load()
	if p, _ := got.Get("default"); got.Theme != "nord" || p.StoreID != "01S" || p.APIURL != "https://mine.example" {
		t.Fatalf("theme %q, profile %+v", got.Theme, p)
	}
	if ours.Theme != "nord" || ours.Merges() != 1 {
		t.Fatalf("memory should hold the file as saved: theme %q, merges %d", ours.Theme, ours.Merges())
	}
}

func TestAFileMadeMeanwhileWithTheSameSettingIsAConflict(t *testing.T) {
	configtest.Isolate(t)
	ours, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	theirs, _ := Load()
	theirs.Theme = "nord"
	if err := theirs.Save(); err != nil {
		t.Fatal(err)
	}
	ours.Theme = "dracula"
	var conflict *ConflictError
	if err := ours.Save(); !errors.As(err, &conflict) {
		t.Fatalf("want a conflict, got %v", err)
	}
}
