package shell

import "testing"

func TestFitPositionDropsWholeSegmentsFromTheRight(t *testing.T) {
	const pos = "4 types · 12 relations"
	for _, c := range []struct {
		max  int
		want string
	}{{22, pos}, {21, "4 types"}, {7, "4 types"}, {6, ""}, {0, ""}} {
		if got := fitPosition(pos, c.max); got != c.want {
			t.Errorf("fitPosition(%q, %d) = %q, want %q", pos, c.max, got, c.want)
		}
	}
}
