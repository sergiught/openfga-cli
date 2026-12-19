package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/configtest"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
)

func sizedModel(t *testing.T, w, h int) Model {
	t.Helper()
	configtest.Isolate(t)
	nm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: w, Height: h})
	return nm.(Model)
}

func TestPaletteSmallShowsFourRows(t *testing.T) {
	m := sizedModel(t, 48, 15)
	m.paletteOpen = true
	m.paletteQuery = ""
	m.populatePalette()
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "↑↓ · ⏎ · esc") {
		t.Fatalf("small palette hint missing:\n%s", view)
	}
	if strings.Contains(view, "Command palette") {
		t.Fatalf("small palette kept its title:\n%s", view)
	}
	rows := 0
	for _, it := range m.paletteList.Model.Items() {
		if strings.Contains(view, it.(uilist.Item).Filter) {
			rows++
		}
	}
	if rows < 4 {
		t.Fatalf("palette shows %d rows, want >= 4:\n%s", rows, view)
	}
}

func TestWriteTupleSmallKeepsHintAndFocus(t *testing.T) {
	m := sizedModel(t, 48, 15)
	m.section = secTuples
	nm, _ := m.enterForm(formWriteTuple)
	m = nm.(Model)
	nm, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	nm, _ = nm.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = nm.(Model)
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Object") {
		t.Fatalf("focused Object field not visible:\n%s", view)
	}
	if !strings.Contains(view, "ctrl+s save") {
		t.Fatalf("hint line not visible:\n%s", view)
	}
	lines := strings.Split(view, "\n")
	if len(lines) > 15 {
		t.Fatalf("view is %d rows, want <= 15", len(lines))
	}
}

func TestWriteTupleHintLine(t *testing.T) {
	m := sizedModel(t, 150, 45)
	m.section = secTuples
	nm, _ := m.enterForm(formWriteTuple)
	view := ansi.Strip(nm.(Model).View().Content)
	if !strings.Contains(view, "tab move · ctrl+s save · esc cancel") {
		t.Fatalf("Write Tuple hint missing:\n%s", view)
	}
}
