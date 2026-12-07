package mapping

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot/workfile"
)

// fullKeyReads counts the /read requests that name user, relation and object.
func (fs *fakeStore) fullKeyReads() int {
	n := 0
	for _, r := range fs.readRequests() {
		if r.TupleKey["user"] != "" && r.TupleKey["relation"] != "" && r.TupleKey["object"] != "" {
			n++
		}
	}
	return n
}

// lagged is a write the store holds but its change log withholds.
func (fs *fakeStore) lagged(del bool, key map[string]any) {
	fs.change(del, key)
	fs.mu.Lock()
	fs.lagChanges++
	fs.mu.Unlock()
}

func TestConfirmDropsWhatTheStoreAlreadyHolds(t *testing.T) {
	configtest.Isolate(t)
	fs := newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "gone", "u2", "u3")})
	mp, state := driftMapping, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, fs, mp, state)
	fs.lagged(false, member("u2"))
	fs.lagged(false, member("u3"))
	reads := fs.fullKeyReads()

	got, stderr := driftVerdict(t, fs, mp, state, "--keep-state")
	if len(got.Missing) != 0 {
		t.Errorf("missing = %v, want none\n%s", got.Missing, stderr)
	}
	if n := fs.fullKeyReads() - reads; n != 2 {
		t.Errorf("%d full-key /read in the second run, want 2", n)
	}
	for _, r := range fs.readRequests()[max(0, len(fs.readRequests())-2):] {
		if r.Consistency != "HIGHER_CONSISTENCY" || len(r.TupleKey) != 3 {
			t.Errorf("confirm read = %+v", r)
		}
	}
}

func TestConfirmDropsDeletedStale(t *testing.T) {
	configtest.Isolate(t)
	fs := newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	mp, state := driftMapping, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, fs, mp, state)
	fs.lagged(true, member("gone"))

	_, stderr, err := runDrift(t, fs.cli(), nil, stateArgs(t, mp, state, "--prune", "--force")...)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	for _, w := range fs.writes {
		if strings.Contains(w, "gone") {
			t.Errorf("a write carries the deleted tuple: %s", w)
		}
	}
}

// conditionalDrift writes a tuple with a context; mapper renders the level as a
// string, so a stored numeric level differs.
var conditionalDrift = strings.Replace(conditional, `input.type == "grant"`, `input.type == "snapshot.organization.member"`, 1)

func TestConfirmReplacesCondition(t *testing.T) {
	configtest.Isolate(t)
	stored := map[string]any{
		"user": "user:u1", "relation": "member", "object": "team:t1",
		"condition": map[string]any{"name": "in_office", "context": map[string]any{"level": 5}},
	}
	fs := newFakeStore(t, stored)
	at := time.Now().Add(-time.Hour)
	fs.changes = append(fs.changes, fakeChange{Op: "TUPLE_OPERATION_WRITE", Key: stored, At: at})
	res := fakeResult()
	res.Events = []map[string]any{{"type": "snapshot.organization.member", "user": "u1", "team": "t1", "level": 5}}
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: res})
	mp, state := conditionalDrift, filepath.Join(t.TempDir(), "w.db")
	if v, stderr := driftVerdict(t, fs, mp, state, "--keep-state"); len(v.Changed) != 1 {
		t.Fatalf("first run changed = %v\n%s", v.Changed, stderr)
	}
	fixed := map[string]any{
		"user": "user:u1", "relation": "member", "object": "team:t1",
		"condition": map[string]any{"name": "in_office", "context": map[string]any{"level": "5"}},
	}
	fs.mu.Lock()
	fs.tuples = []map[string]any{fixed}
	fs.changes = append(fs.changes, fakeChange{Op: "TUPLE_OPERATION_WRITE", Key: fixed, At: at})
	fs.lagChanges++
	fs.mu.Unlock()

	v, stderr := driftVerdict(t, fs, mp, state, "--keep-state")
	if len(v.Changed) != 0 || len(v.Missing) != 0 {
		t.Errorf("second run found %+v\n%s", v, stderr)
	}
}

// confirmSetup is a work file whose desired side holds missing users and whose
// copy holds a stale one, over a fake store that holds exactly the copy.
func confirmSetup(t *testing.T, missing int) (*fakeStore, *workfile.File, workfile.Counts, []mapping.Shape) {
	t.Helper()
	ctx := context.Background()
	wf, err := workfile.Create(filepath.Join(t.TempDir(), "w.db"), workfile.Meta{Command: "drift", CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = wf.Close() })
	tup := func(u string) language.Tuple {
		return language.Tuple{User: "user:" + u, Relation: "member", Object: "organization:o1"}
	}
	for i := range missing {
		if err := wf.AddDesired(ctx, tup("m"+string(rune('a'+i%26))+string(rune('a'+i/26)))); err != nil {
			t.Fatal(err)
		}
	}
	if err := wf.FlushDesired(ctx); err != nil {
		t.Fatal(err)
	}
	if err := wf.AddStore(ctx, []language.Tuple{tup("stale")}); err != nil {
		t.Fatal(err)
	}
	owned := []mapping.Shape{{UserType: "user", Relation: "member", ObjectType: "organization"}}
	counts, err := wf.Compare(ctx, owned, nil)
	if err != nil {
		t.Fatal(err)
	}
	return newFakeStore(t, member("stale")), wf, counts, owned
}

func TestConfirmKeepsRealDifferences(t *testing.T) {
	fs, wf, first, owned := confirmSetup(t, 3)
	got, conf, err := confirmDiff(context.Background(), changesClient(t, fs), wf, owned, nil, first)
	if err != nil {
		t.Fatal(err)
	}
	if got != first || got.Missing != 3 || got.Stale != 1 {
		t.Errorf("counts = %+v, first = %+v", got, first)
	}
	if want := (confirmation{Ran: true, Checked: 4, Dropped: 0}); conf != want {
		t.Errorf("confirmation = %+v, want %+v", conf, want)
	}
}

func TestConfirmSkippedAboveLimit(t *testing.T) {
	fs, wf, first, owned := confirmSetup(t, confirmLimit+1)
	got, conf, err := confirmDiff(context.Background(), changesClient(t, fs), wf, owned, nil, first)
	if err != nil {
		t.Fatal(err)
	}
	if conf.Ran || got != first {
		t.Errorf("counts = %+v, confirmation = %+v", got, conf)
	}
	if n := fs.fullKeyReads(); n != 0 {
		t.Errorf("%d full-key /read, want none", n)
	}
}

func TestConfirmFailureStopsTheRun(t *testing.T) {
	configtest.Isolate(t)
	fs := newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2")})
	mp, state := driftMapping, filepath.Join(t.TempDir(), "w.db")
	keptCopy(t, fs, mp, state)
	fs.failReadUser = "user:u2"

	_, _, err := runDrift(t, fs.cli(), nil, stateArgs(t, mp, state, "--force")...)
	if err == nil {
		t.Fatal("err = nil, want the read failure")
	}
	if n := fs.writeCount(); n != 0 {
		t.Errorf("%d /write after a failed confirm", n)
	}
}

func TestConfirmWorkFileFailureNamesTheFile(t *testing.T) {
	fs, wf, first, owned := confirmSetup(t, 2)
	if err := wf.Close(); err != nil {
		t.Fatal(err)
	}
	_, _, err := confirmDiff(context.Background(), changesClient(t, fs), wf, owned, nil, first)
	if err == nil || !strings.Contains(err.Error(), wf.Path()) {
		t.Errorf("err = %v, want it to name %s", err, wf.Path())
	}
}
