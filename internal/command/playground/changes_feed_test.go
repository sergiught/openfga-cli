package playground

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sergiught/go-openfga/openfga"

	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
)

var feedNow = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// fakeFeed answers ReadChanges over timestamps in ascending order.
type fakeFeed struct {
	times       []time.Time
	ignoreStart bool
	rejectPast  time.Time // a start time after this is a 400, as when our clock is ahead
	failAt      int       // the request that fails, counting from 1
	requests    int
}

func (f *fakeFeed) read(ctx context.Context, opts *openfga.ReadChangesOptions) (*openfga.ReadChangesResponse, error) {
	f.requests++
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.requests == f.failAt {
		return nil, errors.New("boom")
	}
	from := 0
	if opts.ContinuationToken != "" {
		from, _ = strconv.Atoi(opts.ContinuationToken)
	} else if opts.StartTime != "" {
		start, err := time.Parse(time.RFC3339Nano, opts.StartTime)
		if err != nil {
			return nil, err
		}
		if !f.rejectPast.IsZero() && start.After(f.rejectPast) {
			return nil, &openfga.ValidationError{ErrorResponse: &openfga.ErrorResponse{Response: &http.Response{StatusCode: http.StatusBadRequest}}}
		}
		if !f.ignoreStart {
			from, _ = slices.BinarySearchFunc(f.times, start, time.Time.Compare)
		}
	}
	page := &openfga.ReadChangesResponse{}
	to := min(from+opts.PageSize, len(f.times))
	for _, at := range f.times[from:to] {
		page.Changes = append(page.Changes, openfga.TupleChange{Timestamp: at})
	}
	if to > from {
		page.ContinuationToken = strconv.Itoa(to)
	}
	return page, nil
}

// spread is n timestamps, step apart, from start.
func spread(n int, start time.Time, step time.Duration) []time.Time {
	times := make([]time.Time, n)
	for i := range times {
		times[i] = start.Add(time.Duration(i) * step)
	}
	return times
}

// endingAt is n timestamps a minute apart, the last at end.
func endingAt(n int, end time.Time) []time.Time {
	return spread(n, end.Add(-time.Duration(n-1)*time.Minute), time.Minute)
}

func readFeed(t *testing.T, f *fakeFeed) changeFeed {
	t.Helper()
	feed, err := readLatestChanges(context.Background(), f.read, feedNow, changesDisplayCap, changesRequestCap)
	if err != nil {
		t.Fatalf("readLatestChanges: %v", err)
	}
	if f.requests > changesRequestCap {
		t.Fatalf("%d requests, want at most %d", f.requests, changesRequestCap)
	}
	t.Logf("%d requests, %d rows, kind %d", f.requests, len(feed.changes), feed.kind)
	if !slices.IsSortedFunc(feed.changes, func(a, b openfga.TupleChange) int { return b.Timestamp.Compare(a.Timestamp) }) {
		t.Fatal("changes are not newest first")
	}
	return feed
}

// wantRows checks that the feed's rows are exactly these timestamps, newest first.
func wantRows(t *testing.T, feed changeFeed, ascending []time.Time) {
	t.Helper()
	if len(feed.changes) != len(ascending) {
		t.Fatalf("%d rows, want %d", len(feed.changes), len(ascending))
	}
	for i, ch := range feed.changes {
		if want := ascending[len(ascending)-1-i]; !ch.Timestamp.Equal(want) {
			t.Fatalf("row %d at %v, want %v", i, ch.Timestamp, want)
		}
	}
}

func TestSmallFeedIsReadWholeAndExact(t *testing.T) {
	for _, n := range []int{0, 1, 100, 200} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			f := &fakeFeed{times: endingAt(n, feedNow.Add(-time.Hour))}
			feed := readFeed(t, f)
			if feed.kind != feedExact || f.requests > 4 {
				t.Fatalf("kind %d after %d requests, want exact within 4", feed.kind, f.requests)
			}
			wantRows(t, feed, f.times)
		})
	}
}

func TestFeedJustOverTheCapReturnsItsLatestChanges(t *testing.T) {
	f := &fakeFeed{times: endingAt(201, feedNow.Add(-48*time.Hour))}
	feed := readFeed(t, f)
	if feed.kind != feedLatest {
		t.Fatalf("kind %d, want latest", feed.kind)
	}
	wantRows(t, feed, f.times[1:])
}

func TestSteadyFeedReturnsItsLatestChanges(t *testing.T) {
	f := &fakeFeed{times: endingAt(50_000, feedNow.Add(-time.Second))}
	feed := readFeed(t, f)
	if feed.kind != feedLatest {
		t.Fatalf("kind %d, want latest", feed.kind)
	}
	if n := len(feed.changes); n < 100 || n > 200 {
		t.Fatalf("%d rows, want 100 to 200", n)
	}
	wantRows(t, feed, f.times[len(f.times)-len(feed.changes):])
}

func TestAFeedJustPastTheStartReadShowsAFullList(t *testing.T) {
	// The smaller list shows only a few rows, so a third of it is enough.
	for _, limits := range []struct{ keep, budget, atLeast int }{
		{changesDisplayCap, changesRequestCap, changesDisplayCap / 2},
		{100, 10, 100 / 3},
	} {
		for _, n := range []int{201, 250, 300, 301, 320, 400, 500} {
			t.Run(fmt.Sprintf("keep %d of %d", limits.keep, n), func(t *testing.T) {
				f := &fakeFeed{times: spread(n, feedNow.Add(-240*time.Hour-time.Duration(n-1)*time.Hour), time.Hour)}
				feed, err := readLatestChanges(context.Background(), f.read, feedNow, limits.keep, limits.budget)
				if err != nil {
					t.Fatalf("readLatestChanges: %v", err)
				}
				t.Logf("%d requests, %d rows, kind %d", f.requests, len(feed.changes), feed.kind)
				if f.requests > limits.budget {
					t.Fatalf("%d requests, want at most %d", f.requests, limits.budget)
				}
				if feed.kind != feedLatest {
					t.Fatalf("kind %d, want latest", feed.kind)
				}
				if rows := len(feed.changes); rows < limits.atLeast || rows > limits.keep {
					t.Fatalf("%d rows, want %d to %d", rows, limits.atLeast, limits.keep)
				}
				wantRows(t, feed, f.times[n-len(feed.changes):])
			})
		}
	}
}

// anImport is a million changes written in two minutes, three days ago.
func anImport() []time.Time {
	return spread(1_000_000, feedNow.Add(-72*time.Hour), 120*time.Microsecond)
}

func TestImportThenQuietStaysWithinTheBudget(t *testing.T) {
	f := &fakeFeed{times: anImport()}
	feed := readFeed(t, f)
	if len(feed.changes) == 0 {
		t.Fatal("no rows")
	}
	last := f.times[len(f.times)-1]
	newest := feed.changes[0].Timestamp
	switch feed.kind {
	case feedLatest:
		if !newest.Equal(last) {
			t.Fatalf("labelled latest but the first row is at %v, want %v", newest, last)
		}
	case feedRecent:
		if oldest := feed.changes[len(feed.changes)-1].Timestamp; last.Sub(oldest) > time.Minute {
			t.Fatalf("recent rows reach back to %v, want the last minute before %v", oldest, last)
		}
	default:
		t.Fatalf("kind %d, want latest or recent", feed.kind)
	}
}

func TestImportThenAFewChangesShowsThoseFew(t *testing.T) {
	few := spread(3, feedNow.Add(-30*time.Minute), time.Minute)
	f := &fakeFeed{times: append(anImport(), few...)}
	feed := readFeed(t, f)
	if feed.kind != feedLatest || len(feed.changes) < 3 {
		t.Fatalf("kind %d with %d rows, want latest with at least 3", feed.kind, len(feed.changes))
	}
	wantRows(t, changeFeed{changes: feed.changes[:3]}, few)
}

// bulkThenFew is n changes written 100 to a request, each request's changes at
// one time and 3ms after the last, then few changes a second apart, the last of
// them a minute ago. gap is the quiet between the two.
func bulkThenFew(n, few int, gap time.Duration) []time.Time {
	first := feedNow.Add(-time.Minute - time.Duration(few-1)*time.Second)
	after := spread(few, first, time.Second)
	start := first.Add(-gap - time.Duration(n/100)*3*time.Millisecond)
	times := make([]time.Time, n)
	for i := range times {
		times[i] = start.Add(time.Duration(i/100) * 3 * time.Millisecond)
	}
	return append(times, after...)
}

func TestABulkLoadIsListedBelowTheFewChangesAfterIt(t *testing.T) {
	for _, c := range []struct {
		n, keep, budget int
		longest         time.Duration
	}{
		{300, changesDisplayCap, changesRequestCap, 100 * 24 * time.Hour},
		{730, changesDisplayCap, changesRequestCap, 100 * 24 * time.Hour},
		{3000, changesDisplayCap, changesRequestCap, 72 * time.Hour},
		{5000, changesDisplayCap, changesRequestCap, 72 * time.Hour},
		{300, overviewChangesKeep, overviewChangesBudget, 100 * 24 * time.Hour},
	} {
		for _, gap := range []time.Duration{5 * time.Second, time.Hour, 72 * time.Hour, 100 * 24 * time.Hour} {
			if gap > c.longest {
				continue
			}
			t.Run(fmt.Sprintf("keep %d of %d after %v", c.keep, c.n, gap), func(t *testing.T) {
				f := &fakeFeed{times: bulkThenFew(c.n, 2, gap)}
				feed, err := readLatestChanges(context.Background(), f.read, feedNow, c.keep, c.budget)
				if err != nil {
					t.Fatalf("readLatestChanges: %v", err)
				}
				t.Logf("%d requests, %d rows, kind %d", f.requests, len(feed.changes), feed.kind)
				if f.requests > c.budget {
					t.Fatalf("%d requests, want at most %d", f.requests, c.budget)
				}
				if feed.kind != feedLatest {
					t.Fatalf("kind %d, want latest", feed.kind)
				}
				if rows := len(feed.changes); rows < c.keep/2 || rows > c.keep {
					t.Fatalf("%d rows, want %d to %d", rows, c.keep/2, c.keep)
				}
				wantRows(t, feed, f.times[len(f.times)-len(feed.changes):])
			})
		}
	}
}

// What came before a bulk load, or a pace that never changes, must not use up
// the requests that the newest changes need.
func TestTheNewestChangesAreFoundWhateverCameBefore(t *testing.T) {
	load := bulkThenFew(5000, 2, 5*time.Second)
	for name, times := range map[string][]time.Time{
		"a bulk load after older changes": append(spread(300, load[0].Add(-10*24*time.Hour), time.Second), load...),
		"a steady pace ten days ago":      spread(5000, feedNow.Add(-10*24*time.Hour-4999*time.Second), time.Second),
		"a bulk load and nothing after":   bulkThenFew(800, 0, time.Hour),
		"a bulk load after another":       append(bulkThenFew(5500, 0, 72*time.Hour), bulkThenFew(200, 0, time.Hour)...),
	} {
		t.Run(name, func(t *testing.T) {
			feed := readFeed(t, &fakeFeed{times: times})
			if feed.kind != feedLatest {
				t.Fatalf("kind %d, want latest", feed.kind)
			}
			if n := len(feed.changes); n < changesDisplayCap/2 {
				t.Fatalf("%d rows, want at least %d", n, changesDisplayCap/2)
			}
			wantRows(t, feed, times[len(times)-len(feed.changes):])
		})
	}
}

func TestServerIgnoringStartTimeIsLabelledOldest(t *testing.T) {
	f := &fakeFeed{times: endingAt(50_000, feedNow), ignoreStart: true}
	feed := readFeed(t, f)
	if feed.kind != feedOldest {
		t.Fatalf("kind %d, want oldest", feed.kind)
	}
	wantRows(t, feed, f.times[:changesDisplayCap])
}

func TestClockAheadOfTheServerIsNotAnError(t *testing.T) {
	serverNow := feedNow.Add(-2 * time.Hour)
	f := &fakeFeed{times: endingAt(50_000, serverNow), rejectPast: serverNow}
	feed := readFeed(t, f)
	if feed.kind != feedLatest {
		t.Fatalf("kind %d, want latest", feed.kind)
	}
	wantRows(t, feed, f.times[len(f.times)-len(feed.changes):])
}

func TestAnErrorAfterTheStartKeepsWhatWasFound(t *testing.T) {
	// Nothing found yet: the first changes are all there is to show.
	f := &fakeFeed{times: endingAt(50_000, feedNow), failAt: 4}
	feed := readFeed(t, f)
	if feed.kind != feedOldest || f.requests != 4 {
		t.Fatalf("kind %d after %d requests, want oldest after 4", feed.kind, f.requests)
	}
	wantRows(t, feed, f.times[:changesDisplayCap])

	// The last hour was read whole before the failure.
	f = &fakeFeed{times: endingAt(50_000, feedNow), failAt: 6}
	feed = readFeed(t, f)
	if feed.kind != feedLatest {
		t.Fatalf("kind %d, want latest", feed.kind)
	}
	wantRows(t, feed, f.times[len(f.times)-len(feed.changes):])
}

func TestAnErrorReadingTheStartIsReturnedByTheFeed(t *testing.T) {
	f := &fakeFeed{times: endingAt(50_000, feedNow), failAt: 2}
	if _, err := readLatestChanges(context.Background(), f.read, feedNow, changesDisplayCap, changesRequestCap); err == nil {
		t.Fatal("want an error")
	}
}

func TestACancelledReadReturnsItsError(t *testing.T) {
	f := &fakeFeed{times: endingAt(50_000, feedNow)}
	ctx, cancel := context.WithCancel(context.Background())
	read := func(c context.Context, opts *openfga.ReadChangesOptions) (*openfga.ReadChangesResponse, error) {
		if f.requests == 4 { // well into the search
			cancel()
		}
		return f.read(c, opts)
	}
	if _, err := readLatestChanges(ctx, read, feedNow, changesDisplayCap, changesRequestCap); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestChangesCountWording(t *testing.T) {
	cases := []struct {
		kind           feedKind
		rows           int
		plain, matched string
	}{
		{feedExact, 7, "7", "1 of 7"},
		{feedLatest, 7, "latest 7 of 200+", "1 of latest 7"},
		{feedRecent, 7, "7 recent of 200+ (newer ones may exist)", "1 of 7 recent"},
		{feedRecent, 1, "1 recent of 200+ (newer ones may exist)", "1 of 1 recent"},
		{feedOldest, 7, "first 7 of 200+", "1 of first 7"},
	}
	for _, c := range cases {
		m := sevenRowsModel()
		m.section = secChanges
		m.changes, m.changesKind = m.changes[:c.rows], c.kind
		m.populateChanges()
		if got := m.sectionStatus(); got != c.plain {
			t.Errorf("status = %q, want %q", got, c.plain)
		}
		m.changesList.Model.SetFilterText("n0")
		if got := m.sectionStatus(); got != c.matched {
			t.Errorf("filtered status = %q, want %q", got, c.matched)
		}

		wantBadge := itoa(c.rows)
		if c.kind != feedExact {
			wantBadge = "200+"
		}
		m.changesLoaded = true
		if got := m.sidebarNav()[secChanges].Badge; got != wantBadge {
			t.Errorf("changes badge = %q, want %q", got, wantBadge)
		}
	}

	m := sevenRowsModel()
	m.tuplesLoaded = true
	if got := m.sidebarNav()[secTuples].Badge; got != "7" {
		t.Errorf("tuples badge = %q, want 7", got)
	}
	m.tuplesCapped = true
	if got := m.sidebarNav()[secTuples].Badge; got != "500+" {
		t.Errorf("capped tuples badge = %q, want 500+", got)
	}
}

// A change says who, what on, whether it was written or deleted, and when; a
// narrower list gives up the time first and then the word, never a name.
func TestChangeRowsFitTheirWidth(t *testing.T) {
	m := agedChangesModel(t, time.Now())
	for _, size := range []struct {
		w, h  int
		table bool
		state []string
	}{
		{150, 42, true, []string{"＋ written", "－ deleted", "When", "just now"}},
		{100, 30, true, []string{"＋ written", "－ deleted", "When"}},
		{80, 24, true, []string{"＋ written", "－ deleted"}},
		{60, 16, false, []string{"＋ written", "－ deleted"}},
	} {
		m = sized(t, m, size.w, size.h)
		got := seen(m)
		for _, want := range append(size.state, "user:anne", "user:bob", "document:a", "document:b", "viewer") {
			if !strings.Contains(got, want) {
				t.Errorf("%dx%d: no %q:\n%s", size.w, size.h, want, got)
			}
		}
		for _, line := range strings.Split(stripANSIView(m.changesList.View()), "\n") {
			if strings.Contains(line, "…") {
				t.Errorf("%dx%d: cut row %q", size.w, size.h, line)
			}
		}
		if size.table != strings.Contains(got, "Relation") {
			t.Errorf("%dx%d: table = %v:\n%s", size.w, size.h, size.table, got)
		}
	}
}

func TestChangeColumnsGiveWayInOrder(t *testing.T) {
	for _, c := range []struct {
		width, last int
		short       bool
	}{{79, 5, false}, {78, 5, true}, {70, 5, true}, {69, 4, true}} {
		cols, short := tupleColumns(20, 10, 20, c.width, uilist.Column{Title: "Change", Min: 10}, uilist.Column{Title: "When", Min: 8, Drop: 1})
		shown := len(cols)
		need := tableRowPad + 2*(len(cols)-1)
		for _, col := range cols {
			need += col.Min
		}
		if need > c.width {
			shown--
		}
		if shown != c.last || short != c.short {
			t.Errorf("width %d: %d columns, short %v; want %d, %v", c.width, shown, short, c.last, c.short)
		}
	}
}

// The demo's names at the four sizes: the word, then the time, then the names.
func TestDemoNamesKeepTheTimeBeforeTheWord(t *testing.T) {
	m := agedChangesModel(t, time.Now())
	m.changes[0].TupleKey.User = "organization:openfga#member"
	m.changes[0].TupleKey.Relation = "repo_admin"
	m.changes[0].TupleKey.Object = "repo:openfga/openfga"
	m.populateChanges()
	for _, c := range []struct {
		w, h              int
		word, when, whole bool
	}{{150, 42, false, false, true}, {100, 30, true, true, true}, {80, 24, false, false, true}, {60, 16, true, false, false}} {
		m = sized(t, m, c.w, c.h)
		got := stripANSIView(m.changesList.View())
		// Beside an open panel the list has no room for the time; the panel says it.
		if m.panelShown() && !strings.Contains(seen(m), "just now") {
			t.Errorf("%dx%d: the time is nowhere:\n%s", c.w, c.h, seen(m))
		}
		if word := strings.Contains(got, "written"); word != c.word {
			t.Errorf("%dx%d: word = %v:\n%s", c.w, c.h, word, got)
		}
		if when := strings.Contains(got, "just now"); c.w >= 80 && when != c.when {
			t.Errorf("%dx%d: time = %v:\n%s", c.w, c.h, when, got)
		}
		whole := strings.Contains(got, "organization:openfga#member") && strings.Contains(got, "repo:openfga/openfga")
		if c.whole && !whole {
			t.Errorf("%dx%d: names are cut:\n%s", c.w, c.h, got)
		}
		if !strings.Contains(got, "＋") || !strings.Contains(got, "－") {
			t.Errorf("%dx%d: a sign is gone:\n%s", c.w, c.h, got)
		}
	}
}

// With long names the time goes and the state is down to a whole sign, and a
// two-line row drops the age rather than cut it.
func TestLongNamesTakeTheTimeAndTheWordFirst(t *testing.T) {
	m := agedChangesModel(t, time.Now())
	m.changes[0].TupleKey.User = "team:openfga/backend#member"
	m.changes[0].TupleKey.Relation = "member"
	m.changes[0].TupleKey.Object = "team:openfga/backend"
	m.populateChanges()
	m = sized(t, m, 80, 24)
	if got := stripANSIView(m.changesList.View()); !strings.Contains(got, "＋ ") || !strings.Contains(got, "－ ") || strings.Contains(got, "written") || strings.Contains(got, "just now") {
		t.Errorf("80x24: want whole signs and no time:\n%s", got)
	}
	for w := 56; w <= 66; w++ {
		m = sized(t, m, w, 16)
		if got := stripANSIView(m.changesList.View()); strings.Contains(got, "just n…") || strings.Contains(got, "just …") {
			t.Errorf("%d: the age is cut:\n%s", w, got)
		}
	}
}
