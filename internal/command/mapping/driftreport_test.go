package mapping

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/clierr"
	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
)

const (
	lagLine     = "The change log can be about 2 minutes behind the store."
	rereadLine  = " Each difference below was read again just now."
	skippedLine = "More than 1,000 differences: they were not read again, so some may already be fixed in the store."
)

func TestDriftReportStoredSide(t *testing.T) {
	plainReport(t)
	storeLine := "store read  14:03:13 UTC  1 tuple  demo"
	for _, tc := range []struct {
		name  string
		how   string
		conf  *confirmOut
		store string
		notes []string
	}{
		{"full", "full", nil, storeLine, nil},
		{"unnamed", "", nil, storeLine, nil},
		{"changes", "changes", nil, storeLine + " · from the change log", []string{lagLine}},
		{"copy", "copy", nil, storeLine + " · kept copy, caught up from the change log", []string{lagLine}},
		{"changes, confirmed", "changes", &confirmOut{Ran: true, Checked: 2}, storeLine + " · from the change log", []string{lagLine + rereadLine}},
		{"dropped", "full", &confirmOut{Ran: true, Checked: 5, Dropped: 3}, storeLine, []string{"3 differences were gone when read again and are not listed."}},
		{"dropped one", "full", &confirmOut{Ran: true, Checked: 5, Dropped: 1}, storeLine, []string{"1 difference was gone when read again and is not listed."}},
		{"skipped", "full", &confirmOut{}, storeLine, []string{skippedLine}},
		{"copy, dropped", "copy", &confirmOut{Ran: true, Checked: 4, Dropped: 2}, storeLine + " · kept copy, caught up from the change log",
			[]string{lagLine + rereadLine, "2 differences were gone when read again and are not listed."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := reportRun(1)
			var buf bytes.Buffer
			diff := snapshot.Diff{Missing: []language.Tuple{tup("user:anne", "member", "organization:acme")}}
			if err := renderDrift(&buf, run, "demo", tc.how, storeAt, 1, 0, false, run.Desired, diff.Lists(), nil, tc.conf); err != nil {
				t.Fatal(err)
			}
			got := buf.String()
			if !strings.HasPrefix(got, tc.store+"\n") {
				t.Errorf("store line, want %q:\n%s", tc.store, got)
			}
			if len(tc.notes) == 0 {
				if strings.Contains(got, "behind the store") || strings.Contains(got, "read again") {
					t.Errorf("unexpected note:\n%s", got)
				}
				return
			}
			if want := "\n\n" + strings.Join(tc.notes, "\n") + "\n"; !strings.HasSuffix(got, want) {
				t.Errorf("notes, want suffix %q:\n%s", want, got)
			}
		})
	}
}

func TestDriftJSONStoredSide(t *testing.T) {
	configtest.Isolate(t)
	pinNow(t, 0)
	// u2 and u3 are written to the store after the copy was kept, but the
	// change log withholds them: the first comparison lists them as missing and
	// the confirm step finds them in the store and drops them.
	fs := newLoggedStore(t)
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1", "u2", "u3", "u4")})
	mp, state := driftMapping, t.TempDir()+"/w.db"
	keptCopy(t, fs, mp, state)
	fs.lagged(false, member("u2"))
	fs.lagged(false, member("u3"))

	got, stderr, err := jsonDrift(t, fs.cli(), stateArgs(t, mp, state, "--dry-run")...)
	if clierr.Code(err) != clierr.CodeTestFailed {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if got.StoreRead != "copy" {
		t.Errorf("store_read = %q, want copy", got.StoreRead)
	}
	if want := (&confirmOut{Ran: true, Checked: 4, Dropped: 2}); got.Confirm == nil || *got.Confirm != *want {
		t.Errorf("confirm = %+v, want %+v", got.Confirm, want)
	}

	// A whole read says so.
	fs2 := changeLogged(t, member("u1"))
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult("u1")})
	got, stderr, err = jsonDrift(t, fs2.cli(), stateArgs(t, mp, t.TempDir()+"/x.db", "--dry-run", "--store-read", "full")...)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if got.StoreRead != "full" || got.Confirm != nil {
		t.Errorf("store_read = %q, confirm = %+v, want full and none", got.StoreRead, got.Confirm)
	}
}

func TestDriftJSONConfirmSkipped(t *testing.T) {
	configtest.Isolate(t)
	pinNow(t, 0)
	fs := newLoggedStore(t)
	users := make([]string, confirmLimit+1)
	for i := range users {
		users[i] = fmt.Sprintf("n%04d", i)
	}
	useFakeProvider(t, fakeProvider{types: fakeTypes(), result: memberResult(append(users, "u1")...)})
	got, stderr, err := jsonDrift(t, fs.cli(), driftArgs(t, driftMapping, "--dry-run")...)
	if clierr.Code(err) != clierr.CodeTestFailed {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if got.Confirm == nil || got.Confirm.Ran || got.Confirm.Checked != 0 {
		t.Errorf("confirm = %+v, want ran false", got.Confirm)
	}
}
