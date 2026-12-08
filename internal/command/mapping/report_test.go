package mapping

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/openfga/mapper/language"

	"github.com/sergiught/openfga-cli/internal/mapping/snapshot"
	"github.com/sergiught/openfga-cli/internal/output"
)

func lines(ls ...string) string { return strings.Join(ls, "\n") + "\n" }

func tup(user, rel, obj string) language.Tuple {
	return language.Tuple{User: user, Relation: rel, Object: obj}
}

func withCond(t language.Tuple, cond string, ctx map[string]any) language.Tuple {
	t.Condition, t.Context = cond, ctx
	return t
}

// reportRun is a run of the fake provider that read the types it lists.
func reportRun(desired int, counts ...snapshot.Count) *snapshotRun {
	res := fakeResult()
	res.Counts = counts
	return &snapshotRun{Provider: fakeProvider{}, Result: res, Desired: snapshot.Slice(make([]language.Tuple, desired))}
}

// colorless renders with fn and strips the styling, as a pipe would.
func colorless(t *testing.T, fn func(w *bytes.Buffer) error) string {
	t.Helper()
	var buf bytes.Buffer
	if err := fn(&buf); err != nil {
		t.Fatal(err)
	}
	return ansi.Strip(buf.String())
}

func setInteractive(t *testing.T, on bool) {
	t.Helper()
	prev := output.Interactive
	output.Interactive = on
	t.Cleanup(func() { output.Interactive = prev })
}

var storeAt = time.Date(2026, 11, 19, 14, 3, 13, 0, time.UTC)

func TestRenderBackfillReport(t *testing.T) {
	setInteractive(t, false)
	run := reportRun(4, snapshot.Count{Type: "snapshot.user", N: 4})
	diff := snapshot.Diff{
		Missing: []language.Tuple{tup("user:a", "member", "organization:o1")},
		Changed: []language.Tuple{withCond(tup("user:b", "member", "organization:o1"), "in_office", nil)},
		Was:     []language.Tuple{tup("user:b", "member", "organization:o1")},
	}
	got := colorless(t, func(w *bytes.Buffer) error {
		return renderBackfillReport(w, run, "demo", storeAt, 3, 0, run.Desired, diff.Lists(), 2, nil)
	})
	want := lines(
		"  Fake      tenant.example · 14:02:13 → 14:05:40 UTC",
		"            snapshot.user  4",
		"  Store     demo · 14:03:13 UTC · 3 tuples",
		"",
		"  Backfill  + 1 missing · ~ 1 with a different condition · 2 already there · 4 from Fake",
		"",
		"  MISSING  1 tuple in Fake, not in the store",
		"  user member organization · 1",
		"    + user:a member organization:o1",
		"",
		"  CHANGED  1 tuple whose condition differs",
		"  user member organization · 1",
		"    ~ user:b member organization:o1 (in_office)  was unconditional",
	)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderBackfillReportNothingDesired(t *testing.T) {
	setInteractive(t, false)
	run := reportRun(0, snapshot.Count{Type: "snapshot.user", N: 0})
	got := colorless(t, func(w *bytes.Buffer) error {
		return renderBackfillReport(w, run, "demo", time.Time{}, 0, 0, run.Desired, snapshot.Diff{}.Lists(), 0, nil)
	})
	want := lines(
		"  Fake      tenant.example · 14:02:13 → 14:05:40 UTC",
		"            snapshot.user  0",
		"",
		"  Backfill  0 tuples from Fake",
	)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderShapeLines(t *testing.T) {
	ts := []language.Tuple{tup("user:a", "member", "organization:o"), tup("user:b", "member", "organization:o"), tup("user:a", "viewer", "document:d")}
	got := colorless(t, func(w *bytes.Buffer) error { return renderShapeLines(w, snapshot.Slice(ts)) })
	if want := lines("  STALE  3 tuples to delete", "  user member organization · 2", "  user viewer document · 1"); got != want {
		t.Errorf("got:\n%s", got)
	}
}
