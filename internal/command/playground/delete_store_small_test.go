package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"
)

// The question before deleting a store shows which store and where to type from
// the start, in a small window too.
func TestDeletingAStoreShowsItsNameAndTheInputAtOnce(t *testing.T) {
	const id = "01JZ8Q4M7N2P5R8T1V3X6Y9B00"
	for _, sz := range [][2]int{{40, 10}, {40, 12}, {80, 24}} {
		m := sizedModel(t, sz[0], sz[1])
		m.profile = "default"
		m, _ = send(t, m, storesLoadedMsg{stores: []openfga.Store{{ID: id, Name: "temporal-access"}}})
		m = typed(t, sectionOf(m, secStores), "d")
		v := plainView(m)
		if !strings.Contains(v, "temporal-access") || !inputRowShown(v, id) {
			t.Errorf("%dx%d:\n%s", sz[0], sz[1], v)
		}
		if sz[1] >= 12 && !strings.Contains(v, "Gone for good") {
			t.Errorf("%dx%d: no warning:\n%s", sz[0], sz[1], v)
		}
		// A wrong letter takes the ghost away, so the ID is named, and the
		// store stays on screen.
		m = typed(t, m, "x")
		v = plainView(m)
		if !strings.Contains(v, "temporal-access") || !strings.Contains(v, "> x") || !strings.Contains(v, id) {
			t.Errorf("%dx%d after a wrong letter:\n%s", sz[0], sz[1], v)
		}
	}
}

// A pasted text longer than the box scrolls in its one row, so the ID to type
// stays on screen.
func TestAPastedWrongIDKeepsOneRow(t *testing.T) {
	const id = "01JZ8Q4M7N2P5R8T1V3X6Y9B00"
	m := sizedModel(t, 40, 12)
	m, _ = send(t, m, storesLoadedMsg{stores: []openfga.Store{{ID: id, Name: "temporal-access"}}})
	m = typed(t, sectionOf(m, secStores), "d")
	m, _ = send(t, m, tea.PasteMsg{Content: strings.Repeat("WRONG", 8) + "-END"})
	v := plainView(m)
	if !strings.Contains(v, "temporal-access") || !strings.Contains(v, "-END") || !strings.Contains(v, id) {
		t.Errorf("after a long paste:\n%s", v)
	}
}
