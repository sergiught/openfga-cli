package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
)

// changesScreen is Changes with its selected change not the tuple selected in
// Tuples.
func changesScreen(t *testing.T, s *checkedServer) Model {
	t.Helper()
	m := s.screen(t, 120, 30, annesTuple)
	m.section = secChanges
	m.changes = []openfga.TupleChange{{TupleKey: bethsTuple, Operation: "TUPLE_OPERATION_WRITE"}}
	m.populateChanges()
	return m
}

func TestCheckThisTupleInChangesUsesTheSelectedChange(t *testing.T) {
	t.Run("palette", func(t *testing.T) {
		s := &checkedServer{}
		m := changesScreen(t, s)
		before := len(s.requests())
		m, cmd := pickPalette(t, openPaletteOn(t, m), "Check this tuple")
		wantAsked(t, s, m, cmd, before, bethsTuple)
	})
	t.Run("c", func(t *testing.T) {
		s := &checkedServer{}
		m := changesScreen(t, s)
		if got := footerText(m); !strings.Contains(got, "c check") {
			t.Errorf("footer: %s", got)
		}
		wantChecked(t, s, m, bethsTuple)
	})
	t.Run("y", func(t *testing.T) {
		m := changesScreen(t, &checkedServer{})
		wantCopied(t, m, "user:beth viewer doc:2021-roadmap", "Copied the tuple")
	})
	t.Run("no change selected", func(t *testing.T) {
		s := &checkedServer{}
		m := changesScreen(t, s)
		m.changes = nil
		m.populateChanges()
		if _, cmd := m.Update(tea.Msg(key("c"))); cmd != nil {
			t.Error("c with no row sent a command")
		}
		for _, c := range m.paletteCommands() {
			if c.title == "Check this tuple" {
				t.Error("listed with no change selected")
			}
		}
	})
	t.Run("not offered from elsewhere", func(t *testing.T) {
		m := changesScreen(t, &checkedServer{})
		m.section = secStores
		for _, c := range m.paletteCommands() {
			if c.title == "Check this tuple" {
				t.Error("offered for a tuple that is not on screen")
			}
		}
	})
}
