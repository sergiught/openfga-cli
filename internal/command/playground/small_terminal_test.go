package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

func sizedModel(t *testing.T, w, h int) Model {
	t.Helper()
	configtest.Isolate(t)
	nm, _ := newTestModel().Update(tea.WindowSizeMsg{Width: w, Height: h})
	return nm.(Model)
}

func TestPaletteSmallShowsFourRows(t *testing.T) {
	m := sizedModel(t, 48, 15)
	m.openPalette()
	view := ansi.Strip(m.View().Content)
	rows := 0
	for _, c := range m.paletteRows() {
		if strings.Contains(view, c.title) {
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
	rows := strings.Split(view, "\n")
	status := rows[len(rows)-1]
	if !strings.Contains(status, "ctrl+s save   tab next   esc cancel") ||
		!strings.Contains(view, "Write     ") {
		t.Fatalf("Write Tuple hint missing:\n%s", view)
	}
}

func TestFormDialogsSmallKeepLastFieldAndHint(t *testing.T) {
	cases := []struct {
		name  string
		kind  formKind
		sec   section
		tabs  int
		label string
		hint  string
	}{
		{"filter", formTupleFilter, secTuples, 2, "Object", "esc cancel"},
		{"assertion", formWriteAssertion, secAssertions, 3, "Expect", "ctrl+s save"},
		{"create store", formCreateStore, secStores, 0, "Store name", "esc cancel"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := sizedModel(t, 48, 15)
			m.section = c.sec
			nm, _ := m.enterForm(c.kind)
			for range c.tabs {
				nm, _ = nm.Update(tea.KeyPressMsg{Code: tea.KeyTab})
			}
			view := ansi.Strip(nm.(Model).View().Content)
			if !strings.Contains(view, c.label) || !strings.Contains(view, c.hint) {
				t.Fatalf("want %q and %q in view:\n%s", c.label, c.hint, view)
			}
			if n := len(strings.Split(view, "\n")); n > 15 {
				t.Fatalf("view is %d rows", n)
			}
		})
	}
}

func TestFilterTuplesLongReasonKeepsHint(t *testing.T) {
	m := sizedModel(t, 48, 15)
	m.section = secTuples
	nm, _ := m.enterForm(formTupleFilter)
	m = nm.(Model)
	m.tupleFilters.draft = tupleFilter{Object: "document:"}
	m.tupleFilters.answered = true
	m.tupleFilters.reason = strings.Repeat("the server really dislikes this filter ", 12)
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "esc cancel") {
		t.Fatalf("hint pushed off-screen:\n%s", view)
	}
}

// At 40x10 the Write Tuple and Filter Tuples dialogs keep both borders and
// leave the status row alone.
func TestTupleDialogsFitAtMinimumSize(t *testing.T) {
	for kind, verb := range map[formKind]string{formWriteTuple: "save", formTupleFilter: "apply"} {
		m := sizedModel(t, 40, 10)
		m.section = secTuples
		nm, _ := m.enterForm(kind)
		rows := strings.Split(ansi.Strip(nm.(Model).View().Content), "\n")
		if len(rows) != 10 {
			t.Fatalf("kind %v: view is %d rows, want 10", kind, len(rows))
		}
		if v := strings.Join(rows, "\n"); !strings.Contains(v, "╭") || !strings.Contains(v, "╰") {
			t.Errorf("kind %v: a dialog border is missing:\n%s", kind, v)
		}
		if last := strings.TrimSpace(rows[len(rows)-1]); last != "ctrl+s "+verb+"   tab next   esc cancel" {
			t.Errorf("kind %v: status row overdrawn: %q", kind, last)
		}
	}
}
