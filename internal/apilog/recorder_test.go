package apilog

import (
	"sync"
	"testing"
)

func TestRecorderRingEvictsOldest(t *testing.T) {
	r := NewRecorder(2)
	r.Add(Entry{URL: "a"})
	r.Add(Entry{URL: "b"})
	r.Add(Entry{URL: "c"})
	got := r.Snapshot()
	if len(got) != 2 || got[0].URL != "b" || got[1].URL != "c" {
		t.Fatalf("want [b c], got %+v", got)
	}
}

func TestSnapshotIsIndependentCopy(t *testing.T) {
	r := NewRecorder(4)
	r.Add(Entry{URL: "a"})
	snap := r.Snapshot()
	snap[0].URL = "mutated"
	if r.Snapshot()[0].URL != "a" {
		t.Fatal("Snapshot must return an independent copy")
	}
}

func TestClearEmpties(t *testing.T) {
	r := NewRecorder(4)
	r.Add(Entry{URL: "a"})
	r.Clear()
	if len(r.Snapshot()) != 0 {
		t.Fatal("Clear must empty the buffer")
	}
}

func TestNotifyFiresOnAddAndIsNilSafe(t *testing.T) {
	r := NewRecorder(4)
	r.Add(Entry{}) // nil notify must not panic
	var mu sync.Mutex
	n := 0
	r.SetNotify(func() { mu.Lock(); n++; mu.Unlock() })
	r.Add(Entry{})
	r.Add(Entry{})
	mu.Lock()
	defer mu.Unlock()
	if n != 2 {
		t.Fatalf("want 2 notifications, got %d", n)
	}
}

func TestRecorderSince(t *testing.T) {
	urls := func(es []Entry) string {
		var s string
		for _, e := range es {
			s += e.URL
		}
		return s
	}
	r := NewRecorder(3)
	check := func(seen int, want string, total int) {
		t.Helper()
		got, n := r.Since(seen)
		// Each URL is one letter, so the length also catches empty entries.
		if urls(got) != want || len(got) != len(want) || n != total {
			t.Errorf("Since(%d) = %q, %d; want %q, %d", seen, urls(got), n, want, total)
		}
	}
	for _, u := range []string{"a", "b", "c", "d", "e"} {
		r.Add(Entry{URL: u})
	}
	// The ring wrapped: a and b are gone, whatever was seen.
	check(0, "cde", 5)
	check(3, "de", 5)
	check(5, "", 5)
	// Clear keeps the count, so an entry seen before never comes back as new.
	r.Clear()
	check(3, "", 5)
	r.Add(Entry{URL: "f"})
	check(5, "f", 6)
	check(0, "f", 6)
	check(6, "", 6)
}
