// Package configtest isolates the CLI's on-disk config so a test never reads
// or writes the developer's real one.
package configtest

import (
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
// OPENFGA_API_URL or OPENFGA_STORE_ID cannot leak into a test.
func Isolate(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("OPENFGA_CONFIG", path)
	t.Setenv("OPENFGA_PLAYGROUND_DB", filepath.Join(t.TempDir(), "playground.db"))
	// A test run from inside a coding agent must not flip into agent mode.
	for _, k := range agentmode.EnvVars() {
		t.Setenv(k, "")
	}
	for _, k := range connectionEnv {
		t.Setenv(k, "")
	}
	return path
}
