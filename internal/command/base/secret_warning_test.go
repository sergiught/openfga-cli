//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package base

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/client"
)

// A full-screen program covers what was written to stderr before it started.
func TestTheSecretFileWarningWaitsForAFullScreenProgramToo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("t"), 0o644); err != nil { //nolint:gosec // what the warning is about
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	c := &Command{cli: &cli.CLI{APITokenFile: path}, cmd: &cobra.Command{}}
	c.cmd.SetErr(&stderr)

	if err := c.applySecretFiles(); err != nil {
		t.Fatal(err)
	}

	want := "API token file " + path + " is accessible by other users; restrict it with chmod 600"
	if got := stderr.String(); got != "warning: "+want+"\n" {
		t.Errorf("stderr = %q", got)
	}
	release := c.cli.HoldWarnings()
	got := client.TakeWarnings()
	release()
	if !slices.Contains(got, want) {
		t.Errorf("a full-screen program is told %s, want %q", strings.Join(got, "; "), want)
	}
}
