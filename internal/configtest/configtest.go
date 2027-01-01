// Package configtest isolates the CLI's on-disk config so a test never reads
// or writes the developer's real one.
package configtest

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/sergiught/openfga-cli/internal/agentmode"
)

// connectionEnv lists the variables that select a server, store, model, profile
// or credentials, with their FGA_ aliases (see the environment table in
// internal/command/base/help.go).
var connectionEnv = []string{
	"OPENFGA_API_URL", "OPENFGA_STORE_ID", "OPENFGA_MODEL_ID", "OPENFGA_AUTHORIZATION_MODEL_ID",
	"OPENFGA_PROFILE", "OPENFGA_API_TOKEN", "OPENFGA_CLIENT_ID", "OPENFGA_CLIENT_SECRET",
	"OPENFGA_TOKEN_URL", "OPENFGA_API_AUDIENCE", "OPENFGA_SCOPES", "OPENFGA_KEY_FILE",
	"FGA_API_URL", "FGA_STORE_ID", "FGA_MODEL_ID", "FGA_AUTHORIZATION_MODEL_ID",
	"FGA_PROFILE", "FGA_API_TOKEN", "FGA_CLIENT_ID", "FGA_CLIENT_SECRET",
	"FGA_TOKEN_URL", "FGA_API_AUDIENCE", "FGA_SCOPES", "FGA_KEY_FILE",
	"FGA_API_TOKEN_ISSUER", "FGA_API_SCOPES",
}

// Isolate points the CLI's config at a fresh file under t.TempDir() for the
// duration of t, and returns that path.
//
// It sets OPENFGA_CONFIG rather than XDG_CONFIG_HOME because only the former is
// honored on every platform: on macOS the default config lives under
// ~/Library/Application Support and XDG_CONFIG_HOME is ignored entirely, so a
// test that relies on it silently falls through to the real config — and the
// TUI writes config on exit.
//
// It also clears the agent-mode variables (see agentmode.EnvVars) and the
// connection variables (connectionEnv), so a developer's exported
// OPENFGA_API_URL or OPENFGA_STORE_ID cannot leak into a test, and NO_COLOR, so
// theirs does not strip the colours a test looks for.
func Isolate(t *testing.T) string {
	t.Helper()
	return isolate(t.TempDir(), t.Setenv)
}

// Main runs a package's tests, for its TestMain, with the config isolated once
// for all of them, and returns the exit code. A test that only reads then needs
// no Isolate, which sets variables and so keeps a test from running in parallel.
// Nothing may write that shared config: if a test does, the run fails.
func Main(m *testing.M) int {
	dir, err := os.MkdirTemp("", "configtest")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	isolate(dir, func(k, v string) { _ = os.Setenv(k, v) })
	code := m.Run()
	if left, err := os.ReadDir(dir); err != nil || len(left) > 0 {
		fmt.Fprintf(os.Stderr, "a test wrote the shared config: it must call configtest.Isolate(t): %v %v\n", left, err)
		return 1
	}
	return code
}

func isolate(dir string, setenv func(key, value string)) string {
	path := filepath.Join(dir, "config.toml")
	setenv("OPENFGA_CONFIG", path)
	setenv("OPENFGA_PLAYGROUND_DB", filepath.Join(dir, "playground.db"))
	// A test run from inside a coding agent must not flip into agent mode.
	for _, k := range agentmode.EnvVars() {
		setenv(k, "")
	}
	for _, k := range connectionEnv {
		setenv(k, "")
	}
	setenv("NO_COLOR", "")
	return path
}
