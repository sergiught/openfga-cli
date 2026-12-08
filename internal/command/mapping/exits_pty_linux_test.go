package mapping

import (
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/configtest"
)

// TestSnapshotExitsAnswered covers the rows that need a terminal: a yes counts
// like --force, a no leaves the run unwritten.
func TestSnapshotExitsAnswered(t *testing.T) {
	t.Run("backfill declined", func(t *testing.T) {
		configtest.Isolate(t)
		fs := newFakeStore(t)
		useFakeProvider(t, fakeProvider{types: fakeTypes(), result: fakeResult()})
		mp := writeFile(t, t.TempDir(), "m.yaml", memberSnapshotMapping)
		master, tty := openPTY(t)
		if _, err := master.WriteString("n\n\n"); err != nil {
			t.Fatal(err)
		}
		_, stderr, err := runBackfill(t, fs.cli(), tty, mp, "--provider", "fake")
		if clierr.Code(err) != clierr.CodeTestFailed || !strings.Contains(stderr, "to write: mappings backfill") || fs.writeCount() != 0 {
			t.Fatalf("exit = %d err = %v\n%s", clierr.Code(err), err, stderr)
		}
	})
	t.Run("drift answered yes, stale left", func(t *testing.T) {
		configtest.Isolate(t)
		fs := newFakeStore(t, member("u1"), member("gone"))
		useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
		_, stderr, err := driftAnswering(t, fs, "y\n", driftArgs(t, driftMapping)...)
		if err != nil || !strings.Contains(stderr, "wrote 1 missing; 1 stale left; to delete them: ") {
			t.Fatalf("exit = %d err = %v\n%s", clierr.Code(err), err, stderr)
		}
	})
	t.Run("drift declined", func(t *testing.T) {
		configtest.Isolate(t)
		fs := newFakeStore(t, member("u1"))
		useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
		_, _, err := driftAnswering(t, fs, "n\n", driftArgs(t, driftMapping)...)
		if clierr.Code(err) != clierr.CodeTestFailed || fs.writeCount() != 0 {
			t.Fatalf("exit = %d err = %v", clierr.Code(err), err)
		}
	})
}
