package mapping

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot/workfile"
)

func TestChangeTypes(t *testing.T) {
	got := changeTypes([]string{"user member organization", "organization#member assigned role", "user admin organization"})
	if want := []string{"organization", "role"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	got = changeTypes([]string{"user member organization", "*"})
	if want := []string{""}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestStoreReadFlagErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
		wind bool
	}{
		{"bad value", []string{"--store-read", "most"}, "--store-read takes one of: auto, full, changes", false},
		{"with resume", []string{"--store-read", "full", "--resume"}, "--store-read cannot be used with --resume: a resumed run reuses the store read it saved", false},
		{"users only since", []string{"--store-read", "full", "--since", "2h"}, "--store-read does not apply: with --since every shape this mapping writes is windowed, so the store is read object by object after the provider", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configtest.Isolate(t)
			fs := newFakeStore(t)
			mp, types, res := driftMapping, fakeTypes(), memberResult("u1")
			if tc.wind {
				mp, types, res = userSnapshotMapping, windowedTypes(), windowedResult()
			}
			useFakeProvider(t, fakeProvider{types: types, result: res})
			_, _, err := runDrift(t, fs.cli(), nil, driftArgs(t, mp, append(tc.args, "--dry-run")...)...)
			if clierr.Code(err) != clierr.CodeUsage || err == nil || err.Error() != tc.want {
				t.Errorf("code %d, err = %v, want %q", clierr.Code(err), err, tc.want)
			}
		})
	}
}

var tupleCount = regexp.MustCompile(`\d+ tuples?`)

// changeLogged puts tuples in the store and, as a log of how they got there, in
// its change log, with a mapped tuple written and deleted again.
func changeLogged(t *testing.T, stored ...map[string]any) *fakeStore {
	t.Helper()
	fs := newFakeStore(t, stored...)
	at := time.Now().Add(-time.Hour)
	for _, k := range stored {
		fs.changes = append(fs.changes, fakeChange{Op: "TUPLE_OPERATION_WRITE", Key: k, At: at})
	}
	gone := member("tmp")
	fs.changes = append(fs.changes,
		fakeChange{Op: "TUPLE_OPERATION_WRITE", Key: gone, At: at},
		fakeChange{Op: "TUPLE_OPERATION_DELETE", Key: gone, At: at})
	return fs
}

var howLines = regexp.MustCompile(` · from the change log|\n+ *The change log can be [^\n]*`)

// withoutHow drops what a report says about reading the change log, so a
// report of that read can be compared with one of a whole read.
func withoutHow(report string) string { return howLines.ReplaceAllString(report, "") }

func TestStoreReadChangesFromTheBeginning(t *testing.T) {
	other := func(d string) map[string]any {
		return map[string]any{"user": "user:x", "relation": "viewer", "object": "document:" + d}
	}
	stored := []map[string]any{member("u1"), member("u2"), member("gone"), other("d1"), other("d2")}
	pinNow(t, 0) // the reports hold the store-read time
	report := func(mode string) (string, *fakeStore) {
		configtest.Isolate(t)
		fs := changeLogged(t, stored...)
		useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2", "u3")})
		stdout, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--store-read", mode, "--dry-run")...)
		if clierr.Code(err) != clierr.CodeTestFailed {
			t.Fatalf("%s: err = %v\n%s", mode, err, stderr)
		}
		return withoutHow(tupleCount.ReplaceAllString(stdout, "N tuples")), fs
	}
	full, _ := report("full")
	changes, fs := report("changes")
	if full != changes {
		t.Errorf("reports differ:\n%s\n%s", full, changes)
	}
	for _, r := range fs.readRequests() {
		if len(r.TupleKey) == 0 {
			t.Errorf("unfiltered /read made: %+v", r)
		}
	}
	var types []string
	for _, r := range fs.changeRequests() {
		if r.StartTime != "" {
			t.Errorf("request %+v carries a start time", r)
		}
		if r.ContinuationToken == "" {
			types = append(types, r.Type)
		}
	}
	slices.Sort(types)
	if !slices.Equal(types, []string{"connection", "organization"}) {
		t.Errorf("first-page /changes types = %v, want organization and connection", types)
	}
}

func TestStoreReadChangesTemplatedMapping(t *testing.T) {
	const templated = `version: "1"
rules:
  - name: member
    when: input.type == "snapshot.organization.member"
    tuples:
      - user: "user:{{ input.user }}"
        relation: "{{ input.role }}"
        object: "organization:{{ input.org }}"
`
	stored := []map[string]any{member("u1"), member("gone")}
	pinNow(t, 0) // the reports hold the store-read time
	report := func(mode string) (string, *fakeStore) {
		configtest.Isolate(t)
		fs := changeLogged(t, stored...)
		res := memberResult("u1", "u2")
		for _, e := range res.Events {
			e["role"] = "member"
		}
		useFakeProvider(t, fakeProvider{types: fakeTypes(), result: res})
		stdout, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, templated, "--store-read", mode, "--dry-run")...)
		if clierr.Code(err) != clierr.CodeTestFailed {
			t.Fatalf("%s: err = %v\n%s", mode, err, stderr)
		}
		return withoutHow(tupleCount.ReplaceAllString(stdout, "N tuples")), fs
	}
	full, _ := report("full")
	changes, fs := report("changes")
	if full != changes {
		t.Errorf("reports differ:\n%s\n%s", full, changes)
	}
	first := 0
	for _, r := range fs.changeRequests() {
		if r.ContinuationToken == "" {
			first++
			if r.Type != "" {
				t.Errorf("type = %q, want none", r.Type)
			}
		}
	}
	if first != 1 {
		t.Errorf("%d streams, want 1", first)
	}
}

func TestStoreReadDefaultIsTodaysRead(t *testing.T) {
	configtest.Isolate(t)
	fs := newFakeStore(t, member("u1"), member("gone"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	if _, stderr, err := runDrift(t, fs.cli(), nil, driftArgs(t, driftMapping, "--dry-run")...); clierr.Code(err) != clierr.CodeTestFailed {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if n := len(fs.changeRequests()); n != 0 {
		t.Errorf("%d /changes requests, want none", n)
	}
	if len(fs.readRequests()) == 0 || strings.TrimSpace(fs.readRequests()[0].Consistency) == "" {
		t.Errorf("reads = %+v", fs.readRequests())
	}
}

// change applies a write or a delete to the fake store and logs it, as a real
// store does.
func (fs *fakeStore) change(del bool, key map[string]any) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	op := "TUPLE_OPERATION_WRITE"
	same := func(k map[string]any) bool {
		return k["user"] == key["user"] && k["relation"] == key["relation"] && k["object"] == key["object"]
	}
	if del {
		op = "TUPLE_OPERATION_DELETE"
		fs.tuples = slices.DeleteFunc(fs.tuples, same)
	} else if !slices.ContainsFunc(fs.tuples, same) {
		fs.tuples = append(fs.tuples, key)
	}
	fs.changes = append(fs.changes, fakeChange{Op: op, Key: key, At: fs.clock()})
}

// replayLog sets the stored tuples to what the change log leaves.
func (fs *fakeStore) replayLog() {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.tuples = nil
	for _, c := range fs.changes {
		same := func(k map[string]any) bool {
			return k["user"] == c.Key["user"] && k["relation"] == c.Key["relation"] && k["object"] == c.Key["object"]
		}
		fs.tuples = slices.DeleteFunc(fs.tuples, same)
		if c.Op == "TUPLE_OPERATION_WRITE" {
			fs.tuples = append(fs.tuples, c.Key)
		}
	}
}

func connection(user string) map[string]any {
	return map[string]any{"user": "user:" + user, "relation": "identity", "object": "connection:c1"}
}

func (fs *fakeStore) unfilteredReads() int {
	n := 0
	for _, r := range fs.readRequests() {
		if len(r.TupleKey) == 0 {
			n++
		}
	}
	return n
}

// verdict is what a drift run found, as sorted tuple strings.
type verdict struct{ Missing, Changed, Stale []string }

func verdictOf(r driftResult) verdict {
	str := func(ts []tupleOut) []string {
		out := []string{}
		for _, t := range ts {
			out = append(out, t.User+"#"+t.Relation+"@"+t.Object)
		}
		slices.Sort(out)
		return out
	}
	return verdict{str(r.Missing), str(r.Changed), str(r.Stale)}
}

// driftRun runs a dry drift under -o json and returns the report.
func driftRun(t *testing.T, fs *fakeStore, mp, state string, extra ...string) (driftResult, string) {
	t.Helper()
	args := append(stateArgs(t, mp, state, "--dry-run"), extra...)
	got, stderr, err := jsonDrift(t, fs.cli(), args...)
	if err != nil && clierr.Code(err) != clierr.CodeTestFailed {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	return got, stderr
}

// driftVerdict runs a dry drift under -o json and returns what it found.
func driftVerdict(t *testing.T, fs *fakeStore, mp, state string, extra ...string) (verdict, string) {
	t.Helper()
	got, stderr := driftRun(t, fs, mp, state, extra...)
	return verdictOf(got), stderr
}

// storeTable is the store copy in the work file at path: every row's id and
// tuple (condition included), as JSON.
func storeTable(t *testing.T, path string) map[string]string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.Query(`SELECT id, tuple FROM store`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, blob string
		if err := rows.Scan(&id, &blob); err != nil {
			t.Fatal(err)
		}
		out[id] = blob
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// copyEqualsWholeRead fails when the kept copy in state differs from what a
// whole read of the same store gives for the same mapping. The confirm step
// repairs the differences a wrong copy shows, so the verdicts alone cannot see
// it, and it never sees a tuple the copy lost that nothing asks about.
func copyEqualsWholeRead(t *testing.T, fs *fakeStore, mp, state string) {
	t.Helper()
	whole := filepath.Join(t.TempDir(), "whole.db")
	driftVerdict(t, fs, mp, whole, "--store-read", "full", "--keep-state")
	got, want := storeTable(t, state), storeTable(t, whole)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the kept copy holds %d rows, a whole read %d:\ncopy:  %v\nwhole: %v", len(got), len(want), got, want)
	}
}

// quiet fails when the confirm step dropped a difference: with the store quiet
// during the run, the copy itself should have been right.
func quiet(t *testing.T, res driftResult) {
	t.Helper()
	if res.Confirm != nil && res.Confirm.Dropped != 0 {
		t.Errorf("the confirm step dropped %d differences, so the copy was wrong", res.Confirm.Dropped)
	}
}

// freshVerdict is what a run with no kept copy finds.
func freshVerdict(t *testing.T, fs *fakeStore, mp string) verdict {
	t.Helper()
	v, _ := driftVerdict(t, fs, mp, filepath.Join(t.TempDir(), "fresh.db"), "--store-read", "full")
	return v
}

// runDriftCtx is runDrift with a context the test can cancel.
func runDriftCtx(t *testing.T, ctx context.Context, c *cli.CLI, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := New(c).Command()
	var out, errb bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errb)
	root.SetArgs(append([]string{"drift"}, args...))
	root.SilenceUsage, root.SilenceErrors = true, true
	err = root.ExecuteContext(ctx)
	return ansi.Strip(out.String()), ansi.Strip(errb.String()), err
}

// keptCopy runs the first drift of a test: a whole read that keeps its file.
func keptCopy(t *testing.T, fs *fakeStore, mp, state string, extra ...string) {
	t.Helper()
	driftVerdict(t, fs, mp, state, append([]string{"--keep-state"}, extra...)...)
}

func newLoggedStore(t *testing.T) *fakeStore {
	t.Helper()
	return changeLogged(t, member("u1"), member("gone"), connection("c"))
}

func TestKeptCopyIsCaughtUp(t *testing.T) {
	configtest.Isolate(t)
	t0 := time.Now().UTC().Truncate(time.Second)
	old := now
	now = func() time.Time { return t0 }
	t.Cleanup(func() { now = old })
	fs := newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2", "u3")})
	mp, state := driftMapping, filepath.Join(t.TempDir(), "w.db")

	keptCopy(t, fs, mp, state)
	fs.change(false, member("u2"))
	fs.change(false, member("zz"))
	fs.change(true, member("gone"))
	reads, reqs := fs.unfilteredReads(), len(fs.changeRequests())

	res, _ := driftRun(t, fs, mp, state, "--keep-state")
	got := verdictOf(res)
	quiet(t, res)
	if n := fs.unfilteredReads() - reads; n != 0 {
		t.Errorf("%d unfiltered /read in the second run", n)
	}
	first := map[string]string{}
	for _, r := range fs.changeRequests()[reqs:] {
		if r.ContinuationToken == "" {
			first[r.Type] = r.StartTime
		}
	}
	want := t0.Add(-5 * time.Minute).Format(time.RFC3339Nano)
	if len(first) != 2 || first["organization"] != want || first["connection"] != want {
		t.Errorf("first requests = %v, want organization and connection from %s", first, want)
	}
	if fresh := freshVerdict(t, fs, mp); !reflect.DeepEqual(got, fresh) {
		t.Errorf("catch-up found %+v, a whole read found %+v", got, fresh)
	}
	copyEqualsWholeRead(t, fs, mp, state)

	reqs = len(fs.changeRequests())
	reads = fs.unfilteredReads()
	driftVerdict(t, fs, mp, state, "--keep-state")
	var tokens []string
	for _, r := range fs.changeRequests()[reqs:] {
		tokens = append(tokens, r.ContinuationToken)
	}
	slices.Sort(tokens)
	if want := []string{"", "organization|7"}; !slices.Equal(tokens, want) {
		t.Errorf("third run requests carry tokens %v, want %v", tokens, want)
	}
	if n := fs.unfilteredReads() - reads; n != 0 {
		t.Errorf("%d unfiltered /read in the third run", n)
	}
	copyEqualsWholeRead(t, fs, mp, state)
}

const sinceMapping = driftMapping + `  - name: user.created
    when: input.type == "snapshot.user"
    tuples:
      - user: "user:{{ input.user }}"
        relation: viewer
        object: "document:o1"
`

func TestKeptCopyAcrossSinceAndTypes(t *testing.T) {
	configtest.Isolate(t)
	fs := newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: windowedTypes(), result: memberResult("u1", "u2")})
	mp, state := sinceMapping, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, fs, mp, state)
	fs.change(false, member("u2"))
	reads := fs.unfilteredReads()
	res, stderr := driftRun(t, fs, mp, state, "--since", "24h", "--keep-state")
	got := verdictOf(res)
	quiet(t, res)
	if n := fs.unfilteredReads() - reads; n != 0 {
		t.Errorf("%d unfiltered /read with --since:\n%s", n, stderr)
	}
	if fresh := freshVerdict(t, fs, mp); !reflect.DeepEqual(got, fresh) {
		t.Errorf("catch-up found %+v, a whole read found %+v", got, fresh)
	}
	copyEqualsWholeRead(t, fs, mp, state)
}

func TestKeptCopyUsersOnlySinceNeverAdopts(t *testing.T) {
	configtest.Isolate(t)
	fs := newLoggedStore(t)
	state := filepath.Join(t.TempDir(), "w.db")
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	keptCopy(t, fs, driftMapping, state)
	rows := storeRows(t, state)

	useFakeProvider(t, fakeProvider{types: windowedTypes(), result: windowedResult()})
	reqs, reads := len(fs.changeRequests()), len(fs.readRequests())
	_, stderr, err := runDrift(t, fs.cli(), nil, stateArgs(t, userSnapshotMapping, state, "--since", "2h", "--dry-run", "--keep-state")...)
	if clierr.Code(err) != clierr.CodeUsage {
		t.Fatalf("code = %d, err = %v\n%s", clierr.Code(err), err, stderr)
	}
	if !strings.Contains(err.Error(), "holds a kept store copy") || !strings.Contains(err.Error(), state) {
		t.Errorf("error does not name the file and the copy: %v", err)
	}
	if hint := clierr.NewEnvelope(err).Error.Hint; !strings.Contains(hint, "another --state path") {
		t.Errorf("hint = %q", hint)
	}
	if strings.Contains(stderr, "discarding") {
		t.Errorf("the kept file was discarded:\n%s", stderr)
	}
	if n := len(fs.changeRequests()) - reqs; n != 0 {
		t.Errorf("a users-only run made %d /changes requests", n)
	}
	if n := len(fs.readRequests()) - reads; n != 0 {
		t.Errorf("a refused run made %d /read requests", n)
	}
	if got := storeRows(t, state); got != rows {
		t.Errorf("store rows = %d, want %d", got, rows)
	}
}

// storeRows is how many tuples the complete store copy in path holds.
func storeRows(t *testing.T, path string) int {
	t.Helper()
	wf, err := workfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = wf.Close() }()
	if _, ok := wf.StoreComplete(); !ok {
		t.Fatalf("%s holds no complete store copy", path)
	}
	n, err := wf.StoreCount()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestKeptCopyUsersOnlySinceKeepsItsOwnDefaultFile(t *testing.T) {
	configtest.Isolate(t)
	useCacheDir(t)
	fs := newLoggedStore(t)
	mp := writeFile(t, t.TempDir(), "m.yaml", userSnapshotMapping)
	useFakeProvider(t, fakeProvider{types: windowedTypes(), result: windowedResult()})
	args := []string{mp, "--provider", "fake", "--dry-run", "--keep-state"}
	if _, stderr, err := runDrift(t, fs.cli(), nil, args...); err != nil && clierr.Code(err) != clierr.CodeTestFailed {
		t.Fatalf("full drift: %v\n%s", err, stderr)
	}
	fullPath, err := workPath(&stateFlags{}, mp, "", "drift")
	if err != nil {
		t.Fatal(err)
	}
	// The store id is the fake store's; find the kept file by its key instead.
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(fullPath), "m-*.db"))
	if len(matches) != 1 {
		t.Fatalf("kept files after full drift = %v", matches)
	}
	full := matches[0]
	rows := storeRows(t, full)

	reads, unfiltered, changes := len(fs.readRequests()), fs.unfilteredReads(), len(fs.changeRequests())
	usersArgs := append(args[:len(args):len(args)], "--since", "2h")
	_, stderr, err := runDrift(t, fs.cli(), nil, usersArgs...)
	if err != nil && clierr.Code(err) != clierr.CodeTestFailed {
		t.Fatalf("users-only: %v\n%s", err, stderr)
	}
	if strings.Contains(stderr, "discarding") {
		t.Errorf("a file was discarded:\n%s", stderr)
	}
	if got := storeRows(t, full); got != rows {
		t.Errorf("full drift's copy rows = %d, want %d", got, rows)
	}
	if len(fs.readRequests()) == reads {
		t.Error("the users-only run made no /read")
	}
	// ReadMatchingFrom first tries one unfiltered page, in case the store is small;
	// it never reads the store whole or walks its change log.
	if n := fs.unfilteredReads() - unfiltered; n > 1 {
		t.Errorf("a users-only run made %d unfiltered /read requests, want at most the one small-store probe", n)
	}
	if n := len(fs.changeRequests()) - changes; n != 0 {
		t.Errorf("a users-only run made %d /changes requests", n)
	}
	matches, _ = filepath.Glob(filepath.Join(filepath.Dir(fullPath), "m-*.db"))
	if len(matches) != 2 {
		t.Fatalf("files after the users-only run = %v, want its own beside the full one", matches)
	}

	// Its own --keep-state and --resume find that same file.
	_, stderr, err = runDrift(t, fs.cli(), nil, append(usersArgs[:len(usersArgs):len(usersArgs)], "--resume")...)
	if err != nil && clierr.Code(err) != clierr.CodeTestFailed {
		t.Fatalf("resume: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "resuming from ") || strings.Contains(stderr, full) {
		t.Errorf("resume did not use the users-only file:\n%s", stderr)
	}
	if got := storeRows(t, full); got != rows {
		t.Errorf("full drift's copy rows after resume = %d, want %d", got, rows)
	}
}

const newShapeMapping = driftMapping + `  - name: viewer
    when: input.type == "snapshot.organization.member"
    tuples:
      - user: "user:{{ input.user }}"
        relation: viewer
        object: "document:{{ input.org }}"
`

func TestKeptCopyNewShape(t *testing.T) {
	configtest.Isolate(t)
	fs := newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	dir := t.TempDir()
	mp, mp2 := driftMapping, newShapeMapping
	state := filepath.Join(dir, "w.db")
	state2 := filepath.Join(dir, "w2.db")
	keptCopy(t, fs, mp, state)
	keptCopy(t, fs, mp, state2)
	fs.change(false, member("u2"))

	reads := fs.unfilteredReads()
	_, stderr := driftVerdict(t, fs, mp2, state, "--keep-state")
	if fs.unfilteredReads() != reads+1 {
		t.Errorf("auto: %d unfiltered /read, want 1", fs.unfilteredReads()-reads)
	}
	if want := "the mapping now writes user viewer document, which the kept copy lacks; reading the whole store"; !strings.Contains(stderr, want) {
		t.Errorf("auto: no note %q in:\n%s", want, stderr)
	}
	copyEqualsWholeRead(t, fs, mp2, state)

	reads, reqs := fs.unfilteredReads(), len(fs.changeRequests())
	res, _ := driftRun(t, fs, mp2, state2, "--keep-state", "--store-read", "changes")
	got := verdictOf(res)
	quiet(t, res)
	if fs.unfilteredReads() != reads {
		t.Errorf("changes: unfiltered /read made")
	}
	var doc *changeReq
	for _, r := range fs.changeRequests()[reqs:] {
		if r.Type == "document" && r.ContinuationToken == "" {
			doc = &r
		}
	}
	if doc == nil || doc.StartTime != "" {
		t.Errorf("changes: the document stream = %+v, want one with no token and no start time", doc)
	}
	if fresh := freshVerdict(t, fs, mp2); !reflect.DeepEqual(got, fresh) {
		t.Errorf("changes found %+v, a whole read found %+v", got, fresh)
	}
	copyEqualsWholeRead(t, fs, mp2, state2)
}

func TestKeptCopyFullDiscards(t *testing.T) {
	configtest.Isolate(t)
	fs := newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	mp, state := driftMapping, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, fs, mp, state)
	fs.change(false, member("u2"))
	keptCopy(t, fs, mp, state) // a catch-up: it saves positions
	wf, err := workfile.Open(state)
	if err != nil || wf.Position("organization") == "" {
		t.Fatalf("no position saved after a catch-up: %v", err)
	}
	_ = wf.Close()

	reads, reqs := fs.unfilteredReads(), len(fs.changeRequests())
	keptCopy(t, fs, mp, state, "--store-read", "full")
	if fs.unfilteredReads() != reads+1 || len(fs.changeRequests()) != reqs {
		t.Errorf("full: %d unfiltered /read, %d /changes", fs.unfilteredReads()-reads, len(fs.changeRequests())-reqs)
	}
	wf, err = workfile.Open(state)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = wf.Close() }()
	if p := wf.Position("organization"); p != "" {
		t.Errorf("position %q survived a full read", p)
	}
	if _, ok := wf.StoreComplete(); !ok {
		t.Error("the full read left no complete copy")
	}
}

func TestKeptCopyRefusedPosition(t *testing.T) {
	configtest.Isolate(t)
	fs := newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	mp, state := driftMapping, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, fs, mp, state)
	fs.change(false, member("u2"))
	fs.refuseChanges = true

	reads := fs.unfilteredReads()
	got, stderr := driftVerdict(t, fs, mp, state, "--keep-state")
	if want := "the store refused the saved change-log position (changes refused); reading the whole store"; !strings.Contains(stderr, want) {
		t.Errorf("auto: no note %q in:\n%s", want, stderr)
	}
	if fs.unfilteredReads() != reads+1 {
		t.Errorf("auto: %d unfiltered /read, want 1", fs.unfilteredReads()-reads)
	}
	fs.refuseChanges = false
	if fresh := freshVerdict(t, fs, mp); !reflect.DeepEqual(got, fresh) {
		t.Errorf("auto found %+v, a whole read found %+v", got, fresh)
	}
	copyEqualsWholeRead(t, fs, mp, state)

	fs.refuseChanges = true
	_, stderr, err := runDrift(t, fs.cli(), nil, stateArgs(t, mp, state, "--dry-run", "--store-read", "changes")...)
	if err == nil || clierr.Code(err) != clierr.CodeError {
		t.Fatalf("changes: code %d, err = %v\n%s", clierr.Code(err), err, stderr)
	}
	if h := clierr.NewEnvelope(err).Error.Hint; !strings.Contains(h, "to read the whole store instead: ") || !strings.Contains(h, "--store-read full") || strings.Contains(h, "--store-read changes") {
		t.Errorf("hint = %q", h)
	}
}

func TestKeptCopyLocked(t *testing.T) {
	configtest.Isolate(t)
	fs := newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	mp, state := driftMapping, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, fs, mp, state)
	held, err := workfile.Open(state)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = runDrift(t, fs.cli(), nil, stateArgs(t, mp, state, "--dry-run")...)
	_ = held.Close()
	if err == nil || !strings.Contains(err.Error(), workfile.ErrLocked.Error()) {
		t.Fatalf("err = %v, want the locked message", err)
	}
	wf, err := workfile.Open(state)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = wf.Close() }()
	if _, ok := wf.StoreComplete(); !ok {
		t.Error("the locked run changed the file")
	}
}

// interruptedCatchUp keeps a copy, adds 250 changes to the organization log and
// runs a drift that is canceled as the second page of that log is asked for.
func interruptedCatchUp(t *testing.T) (fs *fakeStore, mp, state string) {
	t.Helper()
	configtest.Isolate(t)
	fs = newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	mp, state = driftMapping, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, fs, mp, state)
	for i := range 250 {
		fs.change(false, member(fmt.Sprintf("m%03d", i)))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fs.onChanges = func(r changeReq) {
		if r.ContinuationToken == "organization|104" {
			cancel()
		}
	}
	_, stderr, err := runDriftCtx(t, ctx, fs.cli(), stateArgs(t, mp, state, "--dry-run")...)
	// A request the cancel cut off can still be in the handler, which reads
	// the hook under the lock.
	fs.mu.Lock()
	fs.onChanges = nil
	fs.mu.Unlock()
	if clierr.Code(err) != clierr.CodeCanceled {
		t.Fatalf("code %d, err = %v\n%s", clierr.Code(err), err, stderr)
	}
	wf, err := workfile.Open(state)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = wf.Close() }()
	if _, ok := wf.StoreComplete(); !ok {
		t.Error("the interrupted catch-up lost the complete mark")
	}
	if p := wf.Position("organization"); p != "organization|104" {
		t.Errorf("position = %q, want the first page's token", p)
	}
	return fs, mp, state
}

func firstOrganizationToken(fs *fakeStore, after int) string {
	for _, r := range fs.changeRequests()[after:] {
		if r.Type == "organization" {
			return r.ContinuationToken
		}
	}
	return "none"
}

func TestKeptCopyInterruptedCatchUp(t *testing.T) {
	fs, mp, state := interruptedCatchUp(t)
	reqs := len(fs.changeRequests())
	res, stderr := driftRun(t, fs, mp, state, "--keep-state")
	got := verdictOf(res)
	quiet(t, res)
	if tok := firstOrganizationToken(fs, reqs); tok != "organization|104" {
		t.Errorf("the next run started from %q", tok)
	}
	if !strings.Contains(stderr, "discarding the unfinished run at ") {
		t.Errorf("no unfinished-run line:\n%s", stderr)
	}
	if fresh := freshVerdict(t, fs, mp); !reflect.DeepEqual(got, fresh) {
		t.Errorf("found %+v, a whole read found %+v", got, fresh)
	}
	copyEqualsWholeRead(t, fs, mp, state)
}

func TestKeptCopyInterruptedCatchUpResumed(t *testing.T) {
	fs, mp, state := interruptedCatchUp(t)
	reqs, reads := len(fs.changeRequests()), fs.unfilteredReads()
	res, stderr := driftRun(t, fs, mp, state, "--resume", "--keep-state")
	got := verdictOf(res)
	quiet(t, res)
	if fs.unfilteredReads() != reads {
		t.Errorf("a resumed run read the whole store:\n%s", stderr)
	}
	if tok := firstOrganizationToken(fs, reqs); tok != "organization|104" {
		t.Errorf("the resumed run started from %q", tok)
	}
	if fresh := freshVerdict(t, fs, mp); !reflect.DeepEqual(got, fresh) {
		t.Errorf("found %+v, a whole read found %+v", got, fresh)
	}
	copyEqualsWholeRead(t, fs, mp, state)
}

func TestKeptCopyAfterFailedWrites(t *testing.T) {
	configtest.Isolate(t)
	fs := newLoggedStore(t)
	fs.maxChanges = 1 // one tuple per request, so the second request is a second tuple
	fs.failAt = map[int]bool{2: true}
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2", "u3")})
	mp, state := driftMapping, filepath.Join(t.TempDir(), "w.db")
	if _, stderr, err := runDrift(t, fs.cli(), nil, stateArgs(t, mp, state, "--force", "--keep-state")...); err == nil {
		t.Fatalf("run 1 did not fail:\n%s", stderr)
	}
	if fs.writeCount() < 1 {
		t.Fatal("run 1 wrote nothing")
	}
	fs.failAt = nil
	fs.replayLog() // the fake does not apply /write to its tuples itself
	got, stderr := driftVerdict(t, fs, mp, state)
	if !strings.Contains(stderr, "discarding the unfinished run at ") {
		t.Errorf("no unfinished-run line:\n%s", stderr)
	}
	if fresh := freshVerdict(t, fs, mp); !reflect.DeepEqual(got, fresh) {
		t.Errorf("found %+v, a whole read found %+v", got, fresh)
	}
}

func TestKeptCopyUnfinishedRunLine(t *testing.T) {
	configtest.Isolate(t)
	fs := newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	mp, state := driftMapping, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, fs, mp, state)
	_, stderr := driftVerdict(t, fs, mp, state, "--keep-state")
	if strings.Contains(stderr, "discarding") {
		t.Errorf("a kept finished run was reported as unfinished:\n%s", stderr)
	}
	useFakeProvider(t, fakeProvider{types: fakeTypes(), err: fmt.Errorf("provider down")})
	if _, _, err := runDrift(t, fs.cli(), nil, stateArgs(t, mp, state, "--dry-run")...); err == nil {
		t.Fatal("the failing run succeeded")
	}
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	_, stderr = driftVerdict(t, fs, mp, state)
	if want := "discarding the unfinished run at " + state + "; keeping its store copy"; strings.Count(stderr, want) != 1 {
		t.Errorf("want one line %q:\n%s", want, stderr)
	}
}

func TestOldOrBrokenFileIsReplaced(t *testing.T) {
	configtest.Isolate(t)
	fs := newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	mp, state := driftMapping, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, fs, mp, state)
	db, err := sql.Open("sqlite", state)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE meta SET value = '0' WHERE key = 'schema_version'`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	reads := fs.unfilteredReads()
	got, stderr := driftVerdict(t, fs, mp, state)
	if n := strings.Count(stderr, "work file at "+state+" cannot be reused ("); n != 1 || !strings.Contains(stderr, "); reading the whole store") {
		t.Errorf("want one cannot-be-reused line:\n%s", stderr)
	}
	if fs.unfilteredReads() != reads+1 {
		t.Errorf("%d unfiltered /read, want 1", fs.unfilteredReads()-reads)
	}
	if fresh := freshVerdict(t, fs, mp); !reflect.DeepEqual(got, fresh) {
		t.Errorf("found %+v, a whole read found %+v", got, fresh)
	}
}

func TestCopyOfAnotherStoreIsNotReused(t *testing.T) {
	configtest.Isolate(t)
	const otherStore = "01ARZ3NDEKTSV4RRFFQ69G5FAW"
	fs := newLoggedStore(t)
	fs.altStore = otherStore
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	mp, state := driftMapping, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, fs, mp, state)
	reads := fs.unfilteredReads()
	_, stderr, err := jsonDrift(t, fs.cliFor(otherStore), stateArgs(t, mp, state, "--dry-run")...)
	if err != nil && clierr.Code(err) != clierr.CodeTestFailed {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if want := "work file at " + state + " cannot be reused ("; !strings.Contains(stderr, want) || !strings.Contains(stderr, "another store") {
		t.Errorf("no line %q about another store:\n%s", want, stderr)
	}
	if fs.unfilteredReads() != reads+1 {
		t.Errorf("%d unfiltered /read, want 1", fs.unfilteredReads()-reads)
	}
}

func TestKeptCopyCatchesUpAConditionChange(t *testing.T) {
	configtest.Isolate(t)
	stored := map[string]any{
		"user": "user:u1", "relation": "member", "object": "team:t1",
		"condition": map[string]any{"name": "in_office", "context": map[string]any{"level": 5}},
	}
	fs := newFakeStore(t, stored)
	fs.changes = append(fs.changes, fakeChange{Op: "TUPLE_OPERATION_WRITE", Key: stored, At: time.Now().Add(-time.Hour)})
	res := fakeResult()
	res.Events = []map[string]any{{"type": "snapshot.organization.member", "user": "u1", "team": "t1", "level": 5}}
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: res})
	mp, state := conditionalDrift, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, fs, mp, state)

	// The store now holds the desired version, and says so in its change log.
	fixed := map[string]any{
		"user": "user:u1", "relation": "member", "object": "team:t1",
		"condition": map[string]any{"name": "in_office", "context": map[string]any{"level": "5"}},
	}
	fs.mu.Lock()
	fs.tuples = []map[string]any{fixed}
	fs.changes = append(fs.changes, fakeChange{Op: "TUPLE_OPERATION_WRITE", Key: fixed, At: time.Now().Add(-time.Minute)})
	fs.mu.Unlock()

	got, _ := driftRun(t, fs, mp, state, "--keep-state")
	if v := verdictOf(got); len(v.Changed) != 0 || len(v.Missing) != 0 || len(v.Stale) != 0 {
		t.Errorf("found %+v, want no difference", v)
	}
	quiet(t, got)
	copyEqualsWholeRead(t, fs, mp, state)
}

func TestKeptCopyNotReusedForAnotherAPIURL(t *testing.T) {
	configtest.Isolate(t)
	first, second := newLoggedStore(t), newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2", "u3")})
	mp, state := driftMapping, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, first, mp, state)

	_, stderr := driftRun(t, second, mp, state, "--keep-state")
	if !strings.Contains(stderr, "cannot be reused") || !strings.Contains(stderr, "another API URL") {
		t.Errorf("stderr lacks the reuse refusal:\n%s", stderr)
	}
	if n := second.unfilteredReads(); n != 1 {
		t.Errorf("the second endpoint got %d unfiltered /read, want 1", n)
	}
}
