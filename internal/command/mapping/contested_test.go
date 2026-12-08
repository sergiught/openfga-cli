package mapping

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
)

// blockedMapping deletes a blocked user's memberships on a user event and
// writes memberships on member events, which are read after the users.
const blockedMapping = `version: "1"
rules:
  - name: blocked
    when: input.type == "snapshot.user" && input.blocked == true
    tuple_filters:
      - user: "user:{{ input.user_id }}"
        object: "organization:"
        action: delete
  - name: member
    when: input.type == "snapshot.organization.member"
    tuples:
      - user: "user:{{ input.user_id }}"
        relation: member
        object: "organization:{{ input.org }}"
`

// blockedResult has a blocked user u1 and a user u2, both members of o1. With
// bothBlocked, u2 is blocked too.
func blockedResult(bothBlocked ...bool) *snapshot.Result {
	res := fakeResult()
	res.Events = nil
	for _, u := range []string{"u1", "u2"} {
		res.Events = append(res.Events, map[string]any{"type": "snapshot.user", "user_id": u, "blocked": u == "u1" || len(bothBlocked) > 0})
	}
	for _, u := range []string{"u1", "u2"} {
		res.Events = append(res.Events, map[string]any{"type": "snapshot.organization.member", "user_id": u, "org": "o1"})
	}
	return res
}

func TestBackfillForceWritesOnlyTheTupleReplayCanVouchFor(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t)
	useFakeProvider(t, fakeProvider{types: userFirstTypes(), result: blockedResult()})
	stdout, stderr, err := runBackfill(t, fs.cli(), nil, writeFile(t, t.TempDir(), "m.yaml", blockedMapping), "--provider", "fake", "--force")
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if fs.writeCount() != 1 || !strings.Contains(fs.writes[0], "user:u2") || strings.Contains(fs.writes[0], "user:u1") {
		t.Fatalf("writes = %v", fs.writes)
	}
	if !strings.Contains(stdout, "NOT CHECKED") || !strings.Contains(stdout, "blocked") {
		t.Errorf("stdout:\n%s", stdout)
	}
}

func TestBackfillJSONListsNotChecked(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t)
	useFakeProvider(t, fakeProvider{types: userFirstTypes(), result: blockedResult()})
	c := fs.cli()
	c.JSON = true
	stdout, stderr, err := runBackfill(t, c, nil, writeFile(t, t.TempDir(), "m.yaml", blockedMapping), "--provider", "fake", "--dry-run")
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	var got backfillResult
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.NotChecked) != 1 || got.NotChecked[0].Rule != "blocked" || len(got.NotChecked[0].Tuples) != 1 || got.NotChecked[0].Tuples[0].User != "user:u1" {
		t.Errorf("not_checked = %+v", got.NotChecked)
	}
	if len(got.Missing) != 1 || got.Missing[0].User != "user:u2" {
		t.Errorf("missing = %+v", got.Missing)
	}

	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	stdout, _, err = runBackfill(t, c, nil, writeFile(t, t.TempDir(), "m.yaml", memberSnapshotMapping), "--provider", "fake", "--dry-run")
	if err != nil || !strings.Contains(stdout, `"not_checked": []`) {
		t.Errorf("err = %v\n%s", err, stdout)
	}
}

func TestBackfillPlainCountsNotChecked(t *testing.T) {
	configtest.Isolate(t)
	plainReport(t)
	fs := newFakeStore(t)
	useFakeProvider(t, fakeProvider{types: userFirstTypes(), result: blockedResult()})
	stdout, stderr, err := runBackfill(t, fs.cli(), nil, writeFile(t, t.TempDir(), "m.yaml", blockedMapping), "--provider", "fake", "--dry-run")
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	for _, want := range []string{"\nnot checked\n  blocked  removes tuples", "\nwrites\t0\nnot_checked\t1\n"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}
}

func TestBackfillWritesNothingWhenEveryTupleIsContested(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t)
	useFakeProvider(t, fakeProvider{types: userFirstTypes(), result: blockedResult(true)})
	stdout, stderr, err := runBackfill(t, fs.cli(), nil, writeFile(t, t.TempDir(), "m.yaml", blockedMapping), "--provider", "fake", "--force")
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if fs.writeCount() != 0 {
		t.Fatalf("writes = %v", fs.writes)
	}
	if !strings.Contains(stdout, "NOT CHECKED") || !strings.Contains(stdout, "not compared: 2 tuples of user member organization") {
		t.Errorf("stdout:\n%s", stdout)
	}
}

// userFirstTypes is fakeTypes with the users first, as a real provider lists
// them. The work file replays events by type in this order, so blockedMapping's
// user event runs before the member events it must be able to contest.
func userFirstTypes() []snapshot.Type {
	ts := fakeTypes()
	return append(ts[2:], ts[:2]...)
}
