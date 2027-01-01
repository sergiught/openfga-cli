package hit

import (
	"testing"
	"time"
)

func TestTheRestOfADoubleClickDoesNotReachTheNextScreen(t *testing.T) {
	start := time.Now()
	press := func(r *Repeat, x, y int, on string, ms int) bool {
		return r.Stray(x, y, on, start.Add(time.Duration(ms)*time.Millisecond))
	}

	var r Repeat
	if press(&r, 0, 0, "models/row:2", 0) {
		t.Fatal("the first press ever must act")
	}
	if press(&r, 0, 0, "models/row:2", 100) {
		t.Error("a second press on the same thing must act")
	}
	if !press(&r, 1, 0, "review/save", 200) || !press(&r, 0, 0, "review/save", 500) {
		t.Error("the rest of the burst must not act on what came up in its place")
	}
	if press(&r, 0, 0, "review/save", 1000) {
		t.Error("a press after a pause must act")
	}
	if press(&r, 0, 1, "review/back", 1100) {
		t.Error("a quick press on another row must act")
	}
	if press(&r, 9, 1, "review/next", 1200) {
		t.Error("a quick press further along must act")
	}
}
