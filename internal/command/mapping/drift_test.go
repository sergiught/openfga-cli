package mapping

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
)

const driftMapping = `version: "1"
rules:
  - name: organization.member.added
    when: input.type == "organization.member.added" || input.type == "snapshot.organization.member"
    tuples:
      - user: "user:{{ input.user }}"
        relation: member
        object: "organization:{{ input.org }}"
  - name: organization.member.removed
    when: input.type == "user.deleted"
    action: delete
    tuples:
      - user: "user:{{ input.user }}"
        relation: member
        object: "organization:{{ input.org }}"
  - name: user.updated
    when: input.type == "user.updated"
    tuples:
      - user: "user:{{ input.user }}"
        relation: identity
        object: "connection:{{ input.conn }}"
`

// driftConditionMapping writes the member tuple with a condition.
const driftConditionMapping = `version: "1"
rules:
  - name: organization.member.added
    when: input.type == "snapshot.organization.member"
    tuples:
      - user: "user:{{ input.user }}"
        relation: member
        object: "organization:{{ input.org }}"
        condition: in_office
`

func member(user string) map[string]any {
	return map[string]any{"user": "user:" + user, "relation": "member", "object": "organization:o1"}
}

// memberResult is a snapshot with one member event per user.
func memberResult(users ...string) *snapshot.Result {
	res := fakeResult()
	res.Events = nil
	for _, u := range users {
		res.Events = append(res.Events, map[string]any{"type": "snapshot.organization.member", "user": u, "org": "o1"})
	}
	return res
}

func runDrift(t *testing.T, c *cli.CLI, stdin io.Reader, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	return runSnapshotCmd(t, c, stdin, "drift", args...)
}

func driftArgs(t *testing.T, mapping string, extra ...string) []string {
	t.Helper()
	return append([]string{writeFile(t, t.TempDir(), "m.yaml", mapping), "--provider", "fake"}, extra...)
}

func TestDriftNoDrift(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"), member("u2"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	stdout, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping)...)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "no drift: 2 tuples match Fake") || !strings.Contains(stdout, "Store  ") {
		t.Errorf("stdout:\n%s\nstderr:\n%s", stdout, stderr)
	}
	if fs.writeCount() != 0 {
		t.Fatal("wrote with nothing to fix")
	}
}

func TestDriftNoDriftDryRunExitsZero(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	if _, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--dry-run")...); err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
}

func identityTuple() map[string]any {
	return map[string]any{"user": "user:u9", "relation": "identity", "object": "connection:c1"}
}

func TestDriftReport(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"), member("gone"), identityTuple())
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	stdout, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--dry-run")...)
	if clierr.Code(err) != clierr.CodeTestFailed || !clierr.IsSilent(err) {
		t.Fatalf("code = %d err = %v\n%s", clierr.Code(err), err, stderr)
	}
	for _, want := range []string{"Store  ", "acme", "3 tuples", "Fake   ",
		"MISSING", "1 tuple in Fake, not in the store", "+ user:u2 member organization:o1",
		"STALE", "1 tuple in the store, not in Fake", "- user:gone member organization:o1",
		"Drift  + 1 missing · ~ 0 changed · - 1 stale · 1 in sync",
		"NOT CHECKED", "user.updated", "user identity connection"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "user:u9") || strings.Contains(stdout, "CHANGED") {
		t.Errorf("identity tuple counted, or empty section printed:\n%s", stdout)
	}
	if fs.writeCount() != 0 {
		t.Fatal("dry run wrote")
	}
}

func TestDriftStoreReadBeforeProvider(t *testing.T) {
	configtest.Isolate(t)
	pinNow(t, time.Minute)
	var log []string
	fs := newFakeStore(t, member("u1"))
	fs.log = &log
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1"), log: &log})
	stdout, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping)...)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if len(log) < 2 || log[0] != "store read" || log[len(log)-1] != "provider read" {
		t.Fatalf("order = %v", log)
	}
	if !strings.Contains(stdout, "Store  acme · 14:03:13 UTC · 1 tuple") {
		t.Errorf("stdout:\n%s", stdout)
	}
}

func TestDriftMappingProblemCostsNoStoreRead(t *testing.T) {
	configtest.Isolate(t)
	var log []string
	fs := newFakeStore(t)
	fs.log = &log
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	args := driftArgs(t, strings.Replace(driftMapping, ` || input.type == "snapshot.organization.member"`, "", 1))
	if _, _, err := runDrift(t, fs.cli(), nil, args...); err == nil {
		t.Fatal("want an error")
	}
	if len(log) != 0 {
		t.Fatalf("read the store: %v", log)
	}
}

func TestDriftPruneForce(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("gone"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	_, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--prune", "--force")...)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if fs.writeCount() != 2 || !strings.Contains(fs.writes[0], `"writes"`) || !strings.Contains(fs.writes[1], `"deletes"`) {
		t.Fatalf("writes = %v", fs.writes)
	}
	for _, want := range []string{"sent 1 write to store acme (Fake state as of 14:05:40 UTC)", "deleted 1 stale tuple from store acme"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q:\n%s", want, stderr)
		}
	}
}

func TestDriftForceWithoutPruneLeavesStale(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("gone"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	args := driftArgs(t, driftMapping, "--force")
	_, stderr, err := runDrift(t, fs.cli(), nil, args...)
	if err != nil {
		t.Fatalf("code = %d err = %v", clierr.Code(err), err)
	}
	if fs.writeCount() != 1 || strings.Contains(fs.writes[0], `"deletes"`) {
		t.Fatalf("writes = %v", fs.writes)
	}
	if want := "wrote 1 missing; 1 stale left; to delete them: mappings drift " + args[0] + " --force --provider fake --prune\n"; !strings.Contains(stderr, want) {
		t.Errorf("stderr:\n%s", stderr)
	}
}

func TestDriftForceWithoutPruneLeavesSeveralStale(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("gone1"), member("gone2"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	args := driftArgs(t, driftMapping, "--force")
	_, stderr, _ := runDrift(t, fs.cli(), nil, args...)
	if want := "wrote 1 missing; 2 stale left; to delete them: mappings drift " + args[0] + " --force --provider fake --prune\n"; !strings.Contains(stderr, want) {
		t.Errorf("stderr:\n%s", stderr)
	}
}

func TestDriftNoDriftSingular(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	_, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping)...)
	if err != nil || !strings.Contains(stderr, "no drift: 1 tuple matches Fake") {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
}

func TestDriftDryRunSaysNothingWritten(t *testing.T) {
	const note = "dry run: nothing written"
	configtest.Isolate(t)
	fs := newFakeStore(t, member("gone"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	_, stderr, _ := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--dry-run")...)
	if !strings.Contains(stderr, note) || strings.Contains(stderr, "Snapshot is") {
		t.Errorf("stderr:\n%s", stderr)
	}
	c := fs.cli()
	c.JSON = true
	_, stderr, _ = runDrift(t, c, nil, driftArgs(t, driftMapping, "--dry-run")...)
	if strings.Contains(stderr, note) {
		t.Errorf("machine mode said it:\n%s", stderr)
	}
}

func TestDriftForceHasNoAgeLine(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("gone"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	_, stderr, _ := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--force", "--prune")...)
	if strings.Contains(stderr, "Snapshot is") {
		t.Errorf("stderr:\n%s", stderr)
	}
}

func TestDriftSuccessCountsChangedTuples(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	_, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftConditionMapping, "--force")...)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "sent 1 write to store acme, replacing 1 changed tuple (Fake state as of 14:05:40 UTC)") {
		t.Errorf("stderr:\n%s", stderr)
	}
}

func TestDriftStoreLineUsesDatesAcrossMidnight(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	res := memberResult("u1")
	res.StartedAt = time.Date(2026, 11, 19, 23, 59, 50, 0, time.UTC)
	res.FinishedAt = time.Date(2026, 11, 20, 0, 0, 10, 0, time.UTC)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: res})
	old := now
	now = func() time.Time { return time.Date(2026, 11, 19, 23, 59, 40, 0, time.UTC) }
	t.Cleanup(func() { now = old })
	stdout, _, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping)...)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"acme · 2026-11-19 23:59:40 UTC", "2026-11-19 23:59:50 → 2026-11-20 00:00:10 UTC"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}
}

// The provider read fits in one day, but the store was read the day before.
func TestDriftStoreLineIsDatedWhenReadTheDayBefore(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	res := memberResult("u1")
	res.StartedAt = time.Date(2026, 11, 20, 0, 0, 1, 0, time.UTC)
	res.FinishedAt = time.Date(2026, 11, 20, 0, 0, 5, 0, time.UTC)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: res})
	old := now
	now = func() time.Time { return time.Date(2026, 11, 19, 23, 59, 58, 0, time.UTC) }
	t.Cleanup(func() { now = old })
	stdout, _, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping)...)
	if err != nil {
		t.Fatal(err)
	}
	if want := "acme · 2026-11-19 23:59:58 UTC"; !strings.Contains(stdout, want) {
		t.Errorf("stdout missing %q:\n%s", want, stdout)
	}
}

// The document's times are UTC whatever the machine's zone.
func TestDriftJSONTimesAreUTC(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	zone := time.FixedZone("EET", 2*60*60)
	res := memberResult("u1")
	res.StartedAt, res.FinishedAt = res.StartedAt.In(zone), res.FinishedAt.In(zone)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: res})
	old := now
	now = func() time.Time { return snapStart.In(zone) }
	t.Cleanup(func() { now = old })
	c := fs.cli()
	c.JSON = true
	stdout, _, err := runDrift(t, c, nil, driftArgs(t, driftMapping)...)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("%v:\n%s", err, stdout)
	}
	for _, k := range []string{"store_read_at", "snapshot_started_at", "snapshot_finished_at"} {
		if v, _ := doc[k].(string); !strings.HasSuffix(v, "Z") {
			t.Errorf("%s = %q, want a UTC time", k, v)
		}
	}
}

func TestSnapshotAge(t *testing.T) {
	res := &snapshot.Result{StartedAt: snapStart}
	for _, tc := range []struct {
		after time.Duration
		want  string
	}{
		{30 * time.Second, "Snapshot is 30s old; changes since then are not reflected."},
		{6 * time.Minute, "Snapshot is 6m old; changes since then are not reflected."},
	} {
		pinNow(t, tc.after)
		if got := snapshotAge(res); got != tc.want {
			t.Errorf("after %v: %q, want %q", tc.after, got, tc.want)
		}
	}
}

func TestDriftProviderProblemCostsNoStoreRead(t *testing.T) {
	configtest.Isolate(t)
	var log []string
	fs := newFakeStore(t)
	fs.log = &log
	providers["fake"] = providerEntry{
		Label: "Fake",
		Types: fakeTypes,
		New:   func(*cobra.Command) (snapshot.Provider, error) { return nil, errors.New("missing domain") },
	}
	t.Cleanup(func() { delete(providers, "fake") })
	if _, _, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping)...); err == nil || !strings.Contains(err.Error(), "missing domain") {
		t.Fatalf("err = %v", err)
	}
	if len(log) != 0 {
		t.Fatalf("read store: %v", log)
	}
}

func TestDriftForceFixesMissingExitsZero(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	if _, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--force")...); err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if fs.writeCount() != 1 || !strings.Contains(fs.writes[0], "user:u2") {
		t.Fatalf("writes = %v", fs.writes)
	}
}

func TestDriftNonInteractiveReportsOnly(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("gone"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	c := fs.cli()
	c.JSON = true
	args := driftArgs(t, driftMapping)
	stdout, stderr, err := runDrift(t, c, nil, args...)
	if clierr.Code(err) != clierr.CodeTestFailed {
		t.Fatalf("code = %d err = %v", clierr.Code(err), err)
	}
	var got driftResult
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	if got.StoreReadAt.IsZero() || got.StartedAt.IsZero() || got.FinishedAt.IsZero() ||
		len(got.Missing) != 1 || len(got.Stale) != 1 || got.Changed == nil || got.Sent != (sentOut{}) {
		t.Fatalf("result = %+v", got)
	}
	if want := "report only; to write: mappings drift " + args[0] + " --provider fake --force\n"; !strings.Contains(stderr, want) || fs.writeCount() != 0 {
		t.Errorf("writes = %d, want %q\n%s", fs.writeCount(), want, stderr)
	}
}

func TestDriftEmptySnapshotKeepsTuplesWithoutPrune(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("a"), member("b"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult()})
	stdout, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--force")...)
	if err != nil {
		t.Fatalf("code = %d err = %v", clierr.Code(err), err)
	}
	if !strings.Contains(stderr, "2 stale left; to delete them: ") || strings.Contains(stderr, "wrote") {
		t.Errorf("stderr:\n%s", stderr)
	}
	if !strings.Contains(stdout, "2 tuples") || fs.writeCount() != 0 {
		t.Errorf("writes = %d\n%s", fs.writeCount(), stdout)
	}
}

func TestDriftProviderErrorComputesNothing(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("a"))
	boom := errors.New("tenant unreachable")
	useFakeProvider(t, fakeProvider{types: fakeTypes(), err: boom})
	stdout, _, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--force", "--prune")...)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(stdout, "stale") || strings.Contains(stdout, "missing") || fs.writeCount() != 0 {
		t.Errorf("writes = %d\n%s", fs.writeCount(), stdout)
	}
}

func TestDriftCanceledDuringSnapshot(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("a"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), err: context.Canceled})
	stdout, _, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--force")...)
	if clierr.Code(err) != clierr.CodeCanceled {
		t.Fatalf("code = %d err = %v", clierr.Code(err), err)
	}
	if strings.Contains(stdout, "missing") || strings.Contains(stdout, "stale") {
		t.Errorf("stdout:\n%s", stdout)
	}
}

func TestDriftPartialFailure(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t)
	fs.failFrom = 2
	users := make([]string, 250)
	for i := range users {
		users[i] = fmt.Sprintf("u%03d", i)
	}
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult(users...)})
	c := fs.cli()
	c.JSON = true
	args := driftArgs(t, driftMapping, "--force")
	stdout, _, err := runDrift(t, c, nil, args...)
	if k := clierr.NewEnvelope(err).Error.Code; k != clierr.KindPartialFailure {
		t.Fatalf("kind = %v err = %v", k, err)
	}
	var got driftResult
	if jerr := json.Unmarshal([]byte(stdout), &got); jerr != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", jerr, stdout)
	}
	// Requests go out side by side, so which one got through before the
	// failure varies: the first to arrive succeeds, of 100 or 50 changes.
	if got.Sent.Writes != 100 && got.Sent.Writes != 50 {
		t.Fatalf("sent = %+v", got.Sent)
	}
	if got.Remaining == nil || *got.Remaining != (remainingOut{Missing: 250 - got.Sent.Writes}) {
		t.Errorf("remaining = %+v, want %d missing", got.Remaining, 250-got.Sent.Writes)
	}
	want := fmt.Sprintf("sent %d of 250 changes before the failure", got.Sent.Writes)
	env := clierr.NewEnvelope(err).Error
	if !strings.Contains(env.Message, want) || strings.Contains(env.Message, "to send the rest") {
		t.Errorf("message = %q, want %q", env.Message, want)
	}
	if wantHint := "to continue: mappings drift " + args[0] + " --force --provider fake --resume"; !strings.Contains(env.Hint, wantHint) {
		t.Errorf("hint = %q, want %q", env.Hint, wantHint)
	}
}

func TestDriftCapsLongLists(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t)
	users := make([]string, 80)
	for i := range users {
		users[i] = fmt.Sprintf("u%02d", i)
	}
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult(users...)})
	stdout, _, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--dry-run")...)
	if clierr.Code(err) != clierr.CodeTestFailed {
		t.Fatalf("err = %v", err)
	}
	if n := strings.Count(stdout, "+ user:"); n != 50 || !strings.Contains(stdout, "… 30 more\n") || !strings.Contains(stdout, "-o json lists all 80\n") {
		t.Errorf("tuple lines = %d\n%s", n, stdout)
	}
}

func TestDriftWithoutTerminalReportsOnly(t *testing.T) {
	for _, tc := range []struct {
		name    string
		noInput bool
	}{{"no terminal", false}, {"no-input", true}} {
		t.Run(tc.name, func(t *testing.T) {
			configtest.Isolate(t)
			fs := newFakeStore(t, member("gone"))
			useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
			c := fs.cli()
			c.NoInput = tc.noInput
			args := driftArgs(t, driftMapping)
			_, stderr, err := runDrift(t, c, strings.NewReader(""), args...)
			if clierr.Code(err) != clierr.CodeTestFailed || !clierr.IsSilent(err) {
				t.Fatalf("code = %d err = %v", clierr.Code(err), err)
			}
			if want := "report only; to write: mappings drift " + args[0] + " --provider fake --force\n"; !strings.Contains(stderr, want) || fs.writeCount() != 0 {
				t.Errorf("writes = %d, want %q\n%s", fs.writeCount(), want, stderr)
			}
		})
	}
}

func TestDriftPartialPruneCountsDeletesSent(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t)
	for i := range 250 {
		fs.tuples = append(fs.tuples, member(fmt.Sprintf("gone%03d", i)))
	}
	fs.failFrom = 2
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult()})
	c := fs.cli()
	c.JSON = true
	args := driftArgs(t, driftMapping, "--prune", "--force")
	stdout, _, err := runDrift(t, c, nil, args...)
	var got driftResult
	if jerr := json.Unmarshal([]byte(stdout), &got); jerr != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", jerr, stdout)
	}
	// Requests go out side by side, so which one got through before the
	// failure varies: the first to arrive succeeds, of 100, 100 or 50 changes.
	if got.Sent.Deletes != 100 && got.Sent.Deletes != 50 || got.Pruned != got.Sent.Deletes {
		t.Fatalf("sent = %+v pruned = %d, want 100 or 50 of each", got.Sent, got.Pruned)
	}
	want := fmt.Sprintf("sent %d of 250 changes before the failure", got.Sent.Deletes)
	env := clierr.NewEnvelope(err).Error
	if !strings.Contains(env.Message, want) || strings.Contains(env.Message, "to send the rest") {
		t.Errorf("message = %q, want %q", env.Message, want)
	}
	if wantHint := "to continue: mappings drift " + args[0] + " --force --provider fake --prune --resume"; !strings.Contains(env.Hint, wantHint) {
		t.Errorf("hint = %q, want %q", env.Hint, wantHint)
	}
}

func TestDriftCanceledDuringWrite(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fs.onWrite = func(n int) bool {
		if n == 2 {
			cancel()
		}
		return n == 2
	}
	users := make([]string, 250)
	for i := range users {
		users[i] = fmt.Sprintf("u%03d", i)
	}
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult(users...)})
	root := New(fs.cli()).Command()
	var out, errb bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errb)
	root.SetArgs(append([]string{"drift"}, driftArgs(t, driftMapping, "--force")...))
	root.SilenceUsage, root.SilenceErrors = true, true
	err := root.ExecuteContext(ctx)
	if clierr.Code(err) != clierr.CodeCanceled {
		t.Fatalf("code = %d err = %v", clierr.Code(err), err)
	}
	// Which requests finished before the cancellation varies.
	if !strings.Contains(err.Error(), " of 250 changes before the failure") {
		t.Errorf("err = %v", err)
	}
}

func TestFailureReportPrintsTheErrorOnce(t *testing.T) {
	err := &url.Error{Op: "Post", URL: "http://store.example/write", Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}}
	var buf bytes.Buffer
	_ = reportSnapshotFailure(context.Background(), &buf, false, "sent 0 of 1 write before the failure", snapshot.Sent{}, applyHints(err), err)
	if n := strings.Count(buf.String(), "connection refused"); n != 1 {
		t.Errorf("error printed %d times:\n%s", n, buf.String())
	}
}

// jsonDrift runs drift under -o json and decodes the one document it prints.
func jsonDrift(t *testing.T, c *cli.CLI, args ...string) (driftResult, string, error) {
	t.Helper()
	c.JSON = true
	stdout, stderr, err := runDrift(t, c, nil, args...)
	var got driftResult
	if jerr := json.Unmarshal([]byte(stdout), &got); jerr != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", jerr, stdout)
	}
	return got, stderr, err
}

func TestDriftRejectedRewriteRestoresStoredVersion(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	fs.failAt = map[int]bool{2: true} // the rewrite
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	got, _, err := jsonDrift(t, fs.cli(), driftArgs(t, driftConditionMapping, "--force")...)
	if err == nil || clierr.Code(err) == 0 {
		t.Fatalf("err = %v, want a failure", err)
	}
	if msg := clierr.NewEnvelope(err).Error.Message; !strings.Contains(msg, "stored versions are in place, nothing was replaced") {
		t.Errorf("message = %q", msg)
	}
	if fs.writeCount() != 3 || !strings.Contains(fs.writes[0], `"deletes"`) || !strings.Contains(fs.writes[2], `"writes"`) ||
		!strings.Contains(fs.writes[2], "user:u1") || strings.Contains(fs.writes[2], "in_office") {
		t.Fatalf("writes = %v", fs.writes)
	}
	if got.Sent != (sentOut{}) {
		t.Errorf("sent = %+v, want zero", got.Sent)
	}
}

func TestDriftRejectedRewriteSaysSoInHumanMode(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	fs.failAt = map[int]bool{2: true}
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	_, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftConditionMapping, "--force")...)
	if err == nil || !strings.Contains(stderr, "could not replace 1 changed tuple; the stored versions are in place, nothing was replaced") {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
}

func TestDriftFailedDeleteIsPutBack(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	fs.failAt = map[int]bool{1: true} // the delete
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	got, _, err := jsonDrift(t, fs.cli(), driftArgs(t, driftConditionMapping, "--force")...)
	if msg := clierr.NewEnvelope(err).Error.Message; !strings.Contains(msg, "could not replace 1 changed tuple; the stored versions are in place") {
		t.Errorf("message = %q", msg)
	}
	// The failed delete may still have been applied, so the stored version is written again.
	if fs.writeCount() != 2 || !strings.Contains(fs.writes[1], `"writes"`) || strings.Contains(fs.writes[1], "in_office") {
		t.Fatalf("writes = %v", fs.writes)
	}
	if got.Sent != (sentOut{}) {
		t.Errorf("sent = %+v, want zero", got.Sent)
	}
}

func TestDriftUnconfirmedDeleteNamesTheTuples(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	fs.failFrom = 1 // the delete and the restore
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	got, stderr, err := jsonDrift(t, fs.cli(), driftArgs(t, driftConditionMapping, "--force")...)
	if msg := clierr.NewEnvelope(err).Error.Message; !strings.Contains(msg, "deleting 1 tuple failed and so did writing the stored version back; the store may have lost what is listed below") {
		t.Errorf("message = %q", msg)
	}
	if !strings.Contains(stderr, "- user:u1 member organization:o1") {
		t.Errorf("stderr does not name the tuple:\n%s", stderr)
	}
	if got.Sent != (sentOut{}) {
		t.Errorf("sent = %+v, want zero: the delete was never confirmed", got.Sent)
	}
}

func TestDriftLostTuplesAreNamed(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	fs.failFrom = 2 // the rewrite and the restore
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	c := fs.cli()
	c.JSON = true
	stdout, stderr, err := runDrift(t, c, nil, driftArgs(t, driftConditionMapping, "--force")...)
	if err == nil {
		t.Fatal("want an error")
	}
	if !strings.Contains(stderr, "- user:u1 member organization:o1") {
		t.Errorf("stderr does not name the lost tuple:\n%s", stderr)
	}
	if msg := clierr.NewEnvelope(err).Error.Message; !strings.Contains(msg, "deleted 1 tuple and could not write the stored version back") {
		t.Errorf("message = %q", msg)
	}
	var got driftResult
	if jerr := json.Unmarshal([]byte(stdout), &got); jerr != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", jerr, stdout)
	}
	if got.Sent.Deletes != 1 || got.Sent.Writes != 0 {
		t.Errorf("sent = %+v, want 1 delete", got.Sent)
	}
	// The store is now without the tuple, so it is left as missing, not changed.
	if got.Remaining == nil || *got.Remaining != (remainingOut{Missing: 1}) {
		t.Errorf("remaining = %+v, want 1 missing", got.Remaining)
	}
}

func TestDriftMissingWriteFailureDeletesNothing(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	fs.failFrom = 1
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	if _, _, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftConditionMapping, "--force")...); err == nil {
		t.Fatal("want an error")
	}
	if fs.writeCount() != 1 || strings.Contains(fs.writes[0], `"deletes"`) {
		t.Fatalf("writes = %v, want only the failed missing write", fs.writes)
	}
}

func TestDriftDryRunWinsOverForce(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("gone"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	_, _, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--dry-run", "--force", "--prune")...)
	if clierr.Code(err) != clierr.CodeTestFailed || fs.writeCount() != 0 {
		t.Fatalf("code = %d writes = %d err = %v", clierr.Code(err), fs.writeCount(), err)
	}
}

func TestDriftPruneForceJSONReportsEverything(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"), member("gone"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	got, stderr, err := jsonDrift(t, fs.cli(), driftArgs(t, driftConditionMapping, "--prune", "--force")...)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if want := (sentOut{Writes: 2, Deletes: 2}); got.Sent != want || got.Pruned != 1 {
		t.Errorf("sent = %+v pruned = %d, want %+v and 1", got.Sent, got.Pruned, want)
	}
	if len(got.Missing) != 1 || len(got.Changed) != 1 || len(got.Stale) != 1 {
		t.Errorf("missing/changed/stale = %d/%d/%d, want 1 each", len(got.Missing), len(got.Changed), len(got.Stale))
	}
}

func TestDriftReadsOneHundredTuplesARequest(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	if _, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--dry-run")...); err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	reads := fs.readRequests()
	if len(reads) != 1 || reads[0].PageSize != 100 || len(reads[0].TupleKey) != 0 {
		t.Fatalf("reads = %+v, want one unfiltered read with page_size 100", reads)
	}
}

func TestDriftIgnoresStoredRelationsTheMappingDoesNotWrite(t *testing.T) {
	configtest.Isolate(t)
	pinNow(t, 0)
	other := map[string]any{"user": "user:x", "relation": "viewer", "object": "document:d1"}
	run := func(stored ...map[string]any) string {
		fs := newFakeStore(t, stored...)
		useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
		stdout, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--dry-run")...)
		if clierr.Code(err) != clierr.CodeTestFailed {
			t.Fatalf("err = %v\n%s", err, stderr)
		}
		return stdout
	}
	with := run(member("u1"), member("gone"), other, other)
	without := run(member("u1"), member("gone"))
	if !strings.Contains(with, "4 tuples") || !strings.Contains(without, "2 tuples") {
		t.Errorf("the store line must count every tuple read:\n%s\n%s", with, without)
	}
	strip := func(s string) string { return strings.NewReplacer("4 tuples", "N", "2 tuples", "N").Replace(s) }
	if strip(with) != strip(without) {
		t.Errorf("report differs:\n%s\n%s", with, without)
	}
}

func TestDriftReportOnlyHintNamesPruneWhenOnlyStaleRemains(t *testing.T) {
	for _, tc := range []struct {
		name  string
		extra []string
		want  string
	}{
		{"without prune", nil, "report only; to delete 1 stale tuple: mappings drift %s --provider fake --prune --force"},
		{"with prune", []string{"--prune"}, "report only; to delete 1 stale tuple: mappings drift %s --provider fake --prune --force"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configtest.Isolate(t)
			fs := newFakeStore(t, member("gone"), member("u1"))
			useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
			args := driftArgs(t, driftMapping, tc.extra...)
			_, stderr, err := runDrift(t, fs.cli(), strings.NewReader(""), args...)
			if clierr.Code(err) != clierr.CodeTestFailed {
				t.Fatalf("code = %d err = %v", clierr.Code(err), err)
			}
			if want := fmt.Sprintf(tc.want, args[0]); !strings.Contains(stderr, want+"\n") || fs.writeCount() != 0 {
				t.Errorf("writes = %d, want hint %q\n%s", fs.writeCount(), want, stderr)
			}
		})
	}
}

func TestDriftFailedPruneNamesPruneInTheAdvice(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("gone"))
	fs.failAt = map[int]bool{1: true} // the delete
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult()})
	args := driftArgs(t, driftMapping, "--prune", "--force")
	_, stderr, err := runDrift(t, fs.cli(), nil, args...)
	if err == nil || !strings.Contains(stderr, "to continue: mappings drift "+args[0]+" --force --provider fake --prune --resume\n") || strings.Count(stderr, "--resume") != 1 {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
}

func TestDriftFailedReplaceSaysTheMissingTuplesWereWritten(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"))
	fs.failAt = map[int]bool{3: true} // the rewrite, after the missing write and the delete
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	_, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftConditionMapping, "--force")...)
	if err == nil || !strings.Contains(stderr, "wrote 1 missing tuple, then could not replace 1 changed tuple") {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
}
