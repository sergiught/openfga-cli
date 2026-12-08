package mapping

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// TestSnapshotExits pins how backfill and drift end when nothing asks a
// question: a write that was not approved exits 3, one that was approved exits 0
// even when stale tuples remain.
func TestSnapshotExits(t *testing.T) {
	allBackfilled := []map[string]any{storedTuple("u1", "member"), storedTuple("u1", "reader"), storedTuple("u2", "member"), storedTuple("u2", "reader")}
	tests := []struct {
		name   string
		cmd    string // "backfill" or "drift"
		stored []map[string]any
		users  []string // drift snapshot members
		flags  []string
		code   int
		stderr string
	}{
		{name: "backfill cannot ask, missing", cmd: "backfill", flags: []string{"--provider", "fake"}, code: clierr.CodeTestFailed, stderr: "to write: mappings backfill"},
		{name: "backfill cannot ask, nothing missing", cmd: "backfill", stored: allBackfilled, flags: []string{"--provider", "fake"}},
		{name: "backfill dry run", cmd: "backfill", flags: []string{"--provider", "fake", "--dry-run"}},
		{name: "drift force, wrote and stale left", cmd: "drift", stored: []map[string]any{member("u1"), member("gone")}, users: []string{"u1", "u2"}, flags: []string{"--force"}, stderr: "wrote 1 missing; 1 stale left; to delete them: mappings drift"},
		{name: "drift force, only stale", cmd: "drift", stored: []map[string]any{member("gone")}, flags: []string{"--force"}, stderr: "1 stale left; to delete them: mappings drift"},
		{name: "drift stale only without force", cmd: "drift", stored: []map[string]any{member("gone")}, code: clierr.CodeTestFailed},
		{name: "drift report only with a difference", cmd: "drift", stored: []map[string]any{member("u1")}, users: []string{"u1", "u2"}, code: clierr.CodeTestFailed},
		{name: "drift dry run with a difference", cmd: "drift", stored: []map[string]any{member("u1")}, users: []string{"u1", "u2"}, flags: []string{"--dry-run"}, code: clierr.CodeTestFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configtest.Isolate(t)
			fs := newFakeStore(t, tt.stored...)
			var stderr string
			var err error
			if tt.cmd == "backfill" {
				useFakeProvider(t, fakeProvider{types: fakeTypes(), result: fakeResult()})
				mp := writeFile(t, t.TempDir(), "m.yaml", memberSnapshotMapping)
				_, stderr, err = runBackfill(t, fs.cli(), nil, append([]string{mp}, tt.flags...)...)
			} else {
				useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult(tt.users...)})
				_, stderr, err = runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, tt.flags...)...)
			}
			if got := clierr.Code(err); got != tt.code {
				t.Fatalf("exit = %d, want %d (err = %v)\n%s", got, tt.code, err, stderr)
			}
			if !strings.Contains(stderr, tt.stderr) {
				t.Errorf("stderr missing %q:\n%s", tt.stderr, stderr)
			}
		})
	}
}

func TestDriftForceReportsRemaining(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("a"), member("b"), member("c"), member("d"), member("e"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult()})
	c := fs.cli()
	c.JSON = true
	stdout, _, err := runDrift(t, c, nil, driftArgs(t, driftMapping, "--force")...)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	var got driftResult
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout %q: %v", stdout, err)
	}
	if got.Remaining == nil || *got.Remaining != (remainingOut{Stale: 5}) {
		t.Errorf("remaining = %+v", got.Remaining)
	}
}
