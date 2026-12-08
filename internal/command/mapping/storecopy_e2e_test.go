package mapping

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"testing"

	"charm.land/log/v2"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/cli"
	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/config"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/modeltest"
)

const modesModel = `model
  schema 1.1
type user
type organization
  relations
    define member: [user]
    define admin: [user]
type role
  relations
    define assignee: [user]
type document
  relations
    define viewer: [user]
`

const modesMapping = `version: "1"
rules:
  - name: member
    when: input.type == "snapshot.organization.member"
    tuples:
      - user: "user:{{ input.user }}"
        relation: member
        object: "organization:{{ input.org }}"
      - user: "user:{{ input.user }}"
        relation: assignee
        object: "role:{{ input.org }}"
`

// embeddedStore starts an embedded engine with model and returns the config
// that points the CLI at it and a client for seeding it.
func embeddedStore(t *testing.T, model string) (*config.Config, *openfga.Client) {
	t.Helper()
	ctx := context.Background()
	lm, err := modeltest.LoadModelBytes([]byte(model))
	if err != nil {
		t.Fatal(err)
	}
	eng, err := modeltest.NewEmbeddedEngine(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	storeID, modelID, err := eng.Setup(ctx, lm.Proto, nil)
	if err != nil {
		t.Fatal(err)
	}
	endpoint, stop, err := modeltest.ServeHTTP(ctx, eng)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	cfg := config.New()
	cfg.Set("default", config.Profile{APIURL: endpoint, StoreID: storeID, ModelID: modelID})
	cl, err := openfga.NewClient(endpoint, openfga.WithStoreID(storeID), openfga.WithAuthorizationModelID(modelID))
	if err != nil {
		t.Fatal(err)
	}
	return cfg, cl
}

// TestStoreReadModesAgree runs drift against a real engine with every way of
// reading the store and checks that they find the same drift, including a copy
// caught up after more changes.
func TestStoreReadModesAgree(t *testing.T) {
	configtest.Isolate(t)
	ctx := context.Background()
	cfg, cl := embeddedStore(t, modesModel)

	// The provider backs half of the users of each organization.
	var res = memberResult()
	for u := range 20 {
		for o := range 3 {
			res.Events = append(res.Events, map[string]any{"type": "snapshot.organization.member", "user": fmt.Sprintf("u%d", u), "org": fmt.Sprintf("o%d", o)})
		}
	}
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: res})

	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a fixed seed: the same churn on every run
	present := map[openfga.TupleKey]bool{}
	churn := func(n int) {
		t.Helper()
		for range n {
			var k openfga.TupleKey
			user := fmt.Sprintf("user:u%d", rng.IntN(40))
			switch rng.IntN(4) {
			case 0:
				k = openfga.NewTupleKey(user, "member", fmt.Sprintf("organization:o%d", rng.IntN(4)))
			case 1:
				k = openfga.NewTupleKey(user, "assignee", fmt.Sprintf("role:o%d", rng.IntN(4)))
			case 2:
				k = openfga.NewTupleKey(user, "admin", fmt.Sprintf("organization:o%d", rng.IntN(4)))
			default:
				k = openfga.NewTupleKey(user, "viewer", fmt.Sprintf("document:d%d", rng.IntN(4)))
			}
			req := &openfga.WriteRequest{Writes: &openfga.WriteRequestTuples{TupleKeys: []openfga.TupleKey{k}}}
			if present[k] {
				req = &openfga.WriteRequest{Deletes: &openfga.WriteRequestTuples{TupleKeys: []openfga.TupleKey{k}}}
			}
			if err := cl.Tuples.Write(ctx, req); err != nil {
				t.Fatal(err)
			}
			present[k] = !present[k]
		}
	}
	dir := t.TempDir()
	drift := func(state string, args ...string) driftResult {
		t.Helper()
		c := cli.New(log.New(io.Discard), cfg, "test")
		c.JSON = true
		args = append(stateArgs(t, modesMapping, filepath.Join(dir, state), "--dry-run"), args...)
		stdout, stderr, err := runSnapshotCmd(t, c, nil, "drift", args...)
		if err != nil && clierr.Code(err) != clierr.CodeTestFailed {
			t.Fatalf("drift %v: %v\n%s", args, err, stderr)
		}
		var got driftResult
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("drift %v: %v\n%s", args, err, stdout)
		}
		return got
	}

	churn(300)
	a := verdictOf(drift("a.db", "--store-read", "full", "--keep-state"))
	bRes := drift("b.db", "--store-read", "changes")
	// The store is quiet during each run, so the copy has to be right on its
	// own: the confirm step must have nothing to drop.
	quiet(t, bRes)
	b := verdictOf(bRes)
	if len(a.Missing)+len(a.Changed)+len(a.Stale) == 0 {
		t.Fatal("the churned store has no drift; the comparison proves nothing")
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("full found %+v, changes found %+v", a, b)
	}
	churn(100)
	cRes := drift("a.db")
	quiet(t, cRes)
	c := verdictOf(cRes)
	d := verdictOf(drift("d.db", "--store-read", "full"))
	if !reflect.DeepEqual(c, d) {
		t.Errorf("catch-up found %+v, full found %+v", c, d)
	}
}

const writeModel = `model
  schema 1.1
type user
type organization
  relations
    define member: [user, user with in_office]
condition in_office(level: string) {
  level == "5"
}
`

const writeMapping = `version: "1"
rules:
  - name: member
    when: input.type == "snapshot.organization.member"
    tuples:
      - user: "user:{{ input.user }}"
        relation: member
        object: "organization:{{ input.org }}"
        condition: in_office
        context:
          level: "5"
`

// TestDriftWriteThenReuse repairs a store with one run, then checks that every
// way of reading it back finds no drift. The fake store's /write does not change
// what its /read answers, so only a real engine can show a copy that folded its
// own writes in.
func TestDriftWriteThenReuse(t *testing.T) {
	configtest.Isolate(t)
	ctx := context.Background()
	cfg, cl := embeddedStore(t, writeModel)

	res := memberResult()
	for _, u := range []string{"u0", "u1", "u2", "u3", "u4"} {
		res.Events = append(res.Events, map[string]any{"type": "snapshot.organization.member", "user": u, "org": "o1"})
	}
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: res})

	in := &openfga.RelationshipCondition{Name: "in_office", Context: map[string]any{"level": "5"}}
	seed := func(user, org string, cond *openfga.RelationshipCondition) openfga.TupleKey {
		k := openfga.NewTupleKey("user:"+user, "member", "organization:"+org)
		k.Condition = cond
		return k
	}
	// u0 is right, u1 is stored without its condition (changed), u2..u4 are
	// missing, s1 and s2 are stale.
	err := cl.Tuples.Write(ctx, &openfga.WriteRequest{Writes: &openfga.WriteRequestTuples{TupleKeys: []openfga.TupleKey{
		seed("u0", "o1", in), seed("u1", "o1", nil), seed("s1", "o9", nil), seed("s2", "o8", nil),
	}}})
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	drift := func(state string, wantCode int, args ...string) (driftResult, string) {
		t.Helper()
		c := cli.New(log.New(io.Discard), cfg, "test")
		c.JSON = true
		args = append(stateArgs(t, writeMapping, filepath.Join(dir, state)), args...)
		stdout, stderr, err := runSnapshotCmd(t, c, nil, "drift", args...)
		if clierr.Code(err) != wantCode {
			t.Fatalf("drift %v: code %d, err = %v\n%s", args, clierr.Code(err), err, stderr)
		}
		var got driftResult
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("drift %v: %v\n%s", args, err, stdout)
		}
		return got, stderr
	}
	none := func(label string, got driftResult) {
		t.Helper()
		if v := verdictOf(got); len(v.Missing)+len(v.Changed)+len(v.Stale) != 0 {
			t.Errorf("%s found drift: %+v", label, v)
		}
		if got.Confirm != nil && got.Confirm.Dropped != 0 {
			t.Errorf("%s: the confirm step dropped %d differences", label, got.Confirm.Dropped)
		}
	}

	first, _ := drift("a.db", 0, "--force", "--prune", "--keep-state")
	if len(first.Missing) != 3 || len(first.Changed) != 1 || len(first.Stale) != 2 {
		t.Fatalf("first run found %d missing, %d changed, %d stale", len(first.Missing), len(first.Changed), len(first.Stale))
	}

	second, stderr := drift("a.db", 0, "--keep-state")
	none("the second run", second)
	if second.StoreRead != "copy" {
		t.Errorf("second run store_read = %q, want copy\n%s", second.StoreRead, stderr)
	}
	third, _ := drift("c.db", 0, "--store-read", "changes", "--keep-state")
	none("--store-read changes", third)
	fourth, _ := drift("d.db", 0, "--store-read", "full", "--dry-run", "--keep-state")
	none("--store-read full", fourth)

	// Out of band: one tuple the provider does not back, one expected tuple gone.
	if err := cl.Tuples.Write(ctx, &openfga.WriteRequest{
		Writes:  &openfga.WriteRequestTuples{TupleKeys: []openfga.TupleKey{seed("u9", "o7", nil)}},
		Deletes: &openfga.WriteRequestTuples{TupleKeys: []openfga.TupleKey{seed("u3", "o1", in)}},
	}); err != nil {
		t.Fatal(err)
	}
	third2, stderr3 := drift("a.db", clierr.CodeTestFailed, "--dry-run", "--keep-state")
	fresh, _ := drift("e.db", clierr.CodeTestFailed, "--store-read", "full", "--dry-run", "--keep-state")
	for label, got := range map[string]driftResult{"the copy": third2, "a fresh full read": fresh} {
		if len(got.Missing) != 1 || len(got.Stale) != 1 || len(got.Changed) != 0 ||
			got.Missing[0].User != "user:u3" || got.Stale[0].User != "user:u9" {
			t.Errorf("%s found %+v, want user:u3 missing and user:u9 stale\n%s", label, verdictOf(got), stderr3)
		}
		if got.Confirm != nil && got.Confirm.Dropped != 0 {
			t.Errorf("%s: the confirm step dropped %d", label, got.Confirm.Dropped)
		}
	}
	if third2.StoreRead != "copy" && third2.StoreRead != "changes" {
		t.Errorf("third run store_read = %q", third2.StoreRead)
	}

	// The reused copy is the store as a whole read sees it.
	want := storeTable(t, filepath.Join(dir, "e.db"))
	for _, name := range []string{"a.db"} {
		if got := storeTable(t, filepath.Join(dir, name)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s holds %v, a whole read %v", name, got, want)
		}
	}
}
