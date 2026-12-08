package mapping

import (
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
)

const unreadReason = "read with --since: could have removed these for a snapshot.user that was not read; not compared: 2 tuples of user member organization"

// sinceBlockedResult is what --since reads under blockedMapping when u1 was
// blocked before the window: one snapshot.user event, for u2, and the
// memberships of both users, which are always read in full.
func sinceBlockedResult() *snapshot.Result {
	res := blockedResult()
	res.Events = []map[string]any{
		{"type": "snapshot.user", "user_id": "u2", "blocked": false},
		{"type": "snapshot.organization.member", "user_id": "u1", "org": "o1"},
		{"type": "snapshot.organization.member", "user_id": "u2", "org": "o1"},
	}
	res.Counts = []snapshot.Count{
		{Type: "snapshot.user", N: 1, Windowed: true},
		{Type: "snapshot.organization.member", N: 2},
	}
	return res
}

func TestBackfillSinceSetsAsideWhatAnUnreadUserMayHaveRemoved(t *testing.T) {
	configtest.Isolate(t)
	pinNow(t, 0)
	fs := newFakeStore(t)
	useFakeProvider(t, fakeProvider{types: windowedTypes(), result: sinceBlockedResult()})
	stdout, stderr, err := runBackfill(t, fs.cli(), nil, writeFile(t, t.TempDir(), "m.yaml", blockedMapping), "--provider", "fake", "--since", "2h", "--force")
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if fs.writeCount() != 0 {
		t.Fatalf("writes = %v", fs.writes)
	}
	for _, want := range []string{"NOT CHECKED", "blocked", unreadReason} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}
}
