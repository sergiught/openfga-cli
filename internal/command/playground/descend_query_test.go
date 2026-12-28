package playground

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func TestDigitJumpIntoQueryStartsTyping(t *testing.T) {
	m := newTestModel().(Model)
	m.storeID = "store-1"
	m.section = secStores
	m.focus = shell.FocusPanel

	got := press(t, m, "6")
	if got.section != secQuery || got.focus != shell.FocusPanel || !got.editing {
		t.Fatalf("after 6: section=%v focus=%v editing=%v, want query/panel/editing", got.section, got.focus, got.editing)
	}
	// Once the fields let go, the digits are sections again.
	got = press(t, press(t, got, "esc"), "7")
	if got.section != secAssertions {
		t.Fatalf("after esc, 7: section=%v, want secAssertions", got.section)
	}

	t.Run("descend from sidebar still edits", func(t *testing.T) {
		m := newTestModel().(Model)
		m.storeID = "store-1"
		m.section = secQuery
		m.focus = shell.FocusSidebar
		got := press(t, m, "enter")
		if !got.editing {
			t.Fatal("enter on the Tuple Queries sidebar row should start editing")
		}
	})
}

func press(t *testing.T, m Model, k string) Model {
	t.Helper()
	var tm tea.Model = m
	tm, _ = tm.Update(key(k))
	return tm.(Model)
}
