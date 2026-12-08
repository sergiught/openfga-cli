package mapping

import (
	"testing"

	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

func clearAuth0Env(t *testing.T) {
	t.Helper()
	for _, v := range []string{"AUTH0_DOMAIN", "AUTH0_CLIENT_ID", "AUTH0_CLIENT_SECRET"} {
		t.Setenv(v, "")
	}
}

func TestProviderDefaultsToAuth0(t *testing.T) {
	configtest.Isolate(t)
	clearAuth0Env(t)
	fs := newFakeStore(t)
	mp := writeFile(t, t.TempDir(), "m.yaml", memberSnapshotMapping)
	_, _, err := runDrift(t, fs.cli(), nil, mp)
	const want = "missing Auth0 settings: --auth0-domain or AUTH0_DOMAIN, --auth0-client-id or AUTH0_CLIENT_ID, --auth0-client-secret-file or AUTH0_CLIENT_SECRET"
	if clierr.Code(err) != clierr.CodeUsage || err.Error() != want {
		t.Fatalf("code = %d err = %v", clierr.Code(err), err)
	}
}

func TestAuth0SettingsListsOnlyTheMissing(t *testing.T) {
	configtest.Isolate(t)
	clearAuth0Env(t)
	fs := newFakeStore(t)
	mp := writeFile(t, t.TempDir(), "m.yaml", memberSnapshotMapping)
	_, _, err := runDrift(t, fs.cli(), nil, mp, "--auth0-domain", "example.us.auth0.com")
	const want = "missing Auth0 settings: --auth0-client-id or AUTH0_CLIENT_ID, --auth0-client-secret-file or AUTH0_CLIENT_SECRET"
	if clierr.Code(err) != clierr.CodeUsage || err.Error() != want {
		t.Fatalf("code = %d err = %v", clierr.Code(err), err)
	}
}

func TestAuth0TenantFlagIsGone(t *testing.T) {
	configtest.Isolate(t)
	clearAuth0Env(t)
	fs := newFakeStore(t)
	mp := writeFile(t, t.TempDir(), "m.yaml", memberSnapshotMapping)
	_, _, err := runDrift(t, fs.cli(), nil, mp, "--auth0-tenant", "x")
	if err == nil || err.Error() != "unknown flag: --auth0-tenant" {
		t.Fatalf("err = %v", err)
	}
}
