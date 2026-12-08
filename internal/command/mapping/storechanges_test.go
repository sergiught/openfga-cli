package mapping

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/openfga/mapper/language"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/mapping/snapshot/workfile"
)

// changesClient is a storeClient for fs.
func changesClient(t *testing.T, fs *fakeStore) storeClient {
	t.Helper()
	cl, err := openfga.NewClient(fs.srv.URL, openfga.WithStoreID(applyStoreID))
	if err != nil {
		t.Fatal(err)
	}
	return storeClient{cl}
}

func addChanges(fs *fakeStore, typ, relation string, n int, at time.Time) {
	for i := range n {
		key := map[string]any{"user": fmt.Sprintf("user:u%d", i), "relation": relation, "object": fmt.Sprintf("%s:o%d", typ, i)}
		fs.changes = append(fs.changes, fakeChange{Op: "TUPLE_OPERATION_WRITE", Key: key, At: at})
	}
}

func keepAll(language.Tuple) bool { return true }

type appliedPage struct {
	typ   string
	n     int
	token string
}

func TestReadChangesAppliesEveryStream(t *testing.T) {
	fs := newFakeStore(t)
	addChanges(fs, "organization", "member", 250, time.Now())
	addChanges(fs, "role", "member", 30, time.Now())
	var pages []appliedPage
	got := map[string][]workfile.Change{}
	read, kept, err := changesClient(t, fs).ReadChanges(context.Background(),
		[]changeStream{{Type: "organization"}, {Type: "role"}}, keepAll,
		func(typ string, page []workfile.Change, token string) error {
			pages = append(pages, appliedPage{typ, len(page), token})
			got[typ] = append(got[typ], page...)
			return nil
		}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if read != 280 || kept != 280 || len(got["organization"]) != 250 || len(got["role"]) != 30 {
		t.Fatalf("read %d kept %d org %d role %d", read, kept, len(got["organization"]), len(got["role"]))
	}
	for i, c := range got["organization"] {
		if want := fmt.Sprintf("organization:o%d", i); c.Tuple.Object != want || c.Delete {
			t.Fatalf("change %d = %+v, want object %s", i, c, want)
		}
	}
	last := map[string]string{}
	for _, p := range pages {
		last[p.typ] = p.token
	}
	if last["organization"] != "organization|250" || last["role"] != "role|30" {
		t.Fatalf("last tokens = %v", last)
	}
	orgReqs := 0
	for _, r := range fs.changeRequests() {
		if r.Type == "organization" {
			orgReqs++
		}
		if r.PageSize != readPageSize {
			t.Fatalf("page size %d, want %d", r.PageSize, readPageSize)
		}
	}
	if orgReqs < 3 {
		t.Fatalf("organization requests = %d, want at least 3", orgReqs)
	}
}

func TestReadChangesKeepFilter(t *testing.T) {
	fs := newFakeStore(t)
	addChanges(fs, "organization", "owner", 100, time.Now()) // first page: nothing kept
	addChanges(fs, "organization", "member", 20, time.Now())
	fs.changes = append(fs.changes, fakeChange{Op: "TUPLE_OPERATION_DELETE", At: time.Now(),
		Key: map[string]any{"user": "user:x", "relation": "member", "object": "organization:x"}})
	var pages []appliedPage
	deletes := 0
	read, kept, err := changesClient(t, fs).ReadChanges(context.Background(),
		[]changeStream{{Type: "organization"}}, func(tp language.Tuple) bool { return tp.Relation == "member" },
		func(typ string, page []workfile.Change, token string) error {
			pages = append(pages, appliedPage{typ, len(page), token})
			for _, c := range page {
				if c.Delete {
					deletes++
				}
			}
			return nil
		}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if read != 121 || kept != 21 || deletes != 1 {
		t.Fatalf("read %d kept %d deletes %d", read, kept, deletes)
	}
	if len(pages) < 2 || pages[0].n != 0 || pages[0].token != "organization|100" {
		t.Fatalf("pages = %+v, want the first page applied empty with its token", pages)
	}
}

func TestReadChangesStartTimeAndToken(t *testing.T) {
	base := time.Now().Add(-time.Hour)
	fs := newFakeStore(t)
	addChanges(fs, "organization", "member", 150, base)
	cl := changesClient(t, fs)
	noop := func(string, []workfile.Change, string) error { return nil }

	read, _, err := cl.ReadChanges(context.Background(), []changeStream{{Type: "organization", Start: base.Add(time.Minute)}}, keepAll, noop, nil)
	if err != nil {
		t.Fatal(err)
	}
	if read != 0 {
		t.Fatalf("read %d changes after the last one, want 0", read)
	}
	reqs := fs.changeRequests()
	if reqs[0].StartTime == "" {
		t.Fatalf("first request has no start_time: %+v", reqs[0])
	}

	fs.mu.Lock()
	fs.changeReqs = nil
	fs.mu.Unlock()
	read, _, err = cl.ReadChanges(context.Background(), []changeStream{{Type: "organization", Start: base}}, keepAll, noop, nil)
	if err != nil {
		t.Fatal(err)
	}
	reqs = fs.changeRequests()
	if read != 150 || len(reqs) < 2 || reqs[0].StartTime == "" {
		t.Fatalf("read %d, requests %+v", read, reqs)
	}
	for _, r := range reqs[1:] {
		if r.StartTime != "" {
			t.Fatalf("later request carries start_time: %+v", r)
		}
	}

	fs.mu.Lock()
	fs.changeReqs = nil
	fs.mu.Unlock()
	read, _, err = cl.ReadChanges(context.Background(), []changeStream{{Type: "organization", Token: "organization|100", Start: base}}, keepAll, noop, nil)
	if err != nil {
		t.Fatal(err)
	}
	if read != 50 {
		t.Fatalf("read %d from the token, want 50", read)
	}
	for _, r := range fs.changeRequests() {
		if r.StartTime != "" {
			t.Fatalf("request with a token carries start_time: %+v", r)
		}
	}
}

func TestReadChangesRefused(t *testing.T) {
	fs := newFakeStore(t)
	fs.refuseChanges = true
	_, _, err := changesClient(t, fs).ReadChanges(context.Background(), []changeStream{{Type: "organization", Token: "organization|5"}}, keepAll,
		func(string, []workfile.Change, string) error { return nil }, nil)
	if !errors.Is(err, errChangesRefused) {
		t.Fatalf("err = %v, want errChangesRefused", err)
	}
	if got := err.Error(); !strings.Contains(got, "changes refused") {
		t.Fatalf("err %q does not carry the server's message", got)
	}
}

func TestReadChangesStopsOnApplyError(t *testing.T) {
	fs := newFakeStore(t)
	addChanges(fs, "organization", "member", 350, time.Now())
	boom := errors.New("boom")
	calls := 0
	_, _, err := changesClient(t, fs).ReadChanges(context.Background(), []changeStream{{Type: "organization"}}, keepAll,
		func(string, []workfile.Change, string) error {
			calls++
			if calls == 2 {
				return boom
			}
			return nil
		}, nil)
	if !errors.Is(err, boom) || calls != 2 {
		t.Fatalf("err = %v, apply calls = %d, want boom after 2", err, calls)
	}
}
