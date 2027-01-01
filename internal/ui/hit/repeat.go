package hit

import "time"

// burst is how soon a press on the same place belongs to the one before it.
const burst = 500 * time.Millisecond

// Repeat remembers the last press, for people who double click everything: the
// first press may change the screen, and the second must not act on what came
// up in its place.
type Repeat struct {
	x, y int
	on   string
	at   time.Time
}

// Stray reports whether a press is the rest of a double click that began on
// something else, and remembers it. on names the pressed thing and the screen
// it is on, since a button may have the same ID on the next screen.
func (r *Repeat) Stray(x, y int, on string, now time.Time) bool {
	same := y == r.y && x >= r.x-1 && x <= r.x+1 && now.Sub(r.at) < burst
	r.at = now
	if same && on != r.on {
		return true
	}
	r.x, r.y, r.on = x, y, on
	return false
}
