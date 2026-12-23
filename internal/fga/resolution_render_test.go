package fga

import (
	"testing"

	"github.com/sergiught/openfga-cli/internal/style"
)

// Only the way from a parent to the children that grant is coloured; the rest
// of the line between siblings granted nothing.
func TestBusColoursOnlyTheWayToTheGrantingChildren(t *testing.T) {
	kid := func(granted bool) *dispNode { return &dispNode{label: "user:anne", granted: granted} }
	for granting := range 3 {
		parent := &dispNode{label: "viewer", granted: true, kids: []*dispNode{kid(false), kid(false), kid(false)}}
		parent.kids[granting].granted = true
		b := layoutDBox(parent)
		placeDBox(b, 0, 0)
		c := newCanvas(b.subW+1, dboxHeight(b))
		drawBus(c, b)

		from, to := min(b.cx, b.kids[granting].cx), max(b.cx, b.kids[granting].cx)
		for x := b.kids[0].cx; x <= b.kids[2].cx; x++ {
			want := style.Subtle
			if x >= from && x <= to {
				want = style.Green
			}
			if got := c.cells[b.y+dbBoxH][x].fg; got != want {
				t.Errorf("child %d grants: column %d = %v, want %v", granting, x, got, want)
			}
		}
	}
}

func TestTTULabelWithoutParents(t *testing.T) {
	if got := ttuLabel(&ResNode{TTUFrom: "document:1#parent"}); got != "from document:1#parent" {
		t.Errorf("label = %q", got)
	}
}
