package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func paletteModel(t *testing.T, h int) tea.Model {
	t.Helper()
	m := newTestModel()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: h})
	m, _ = m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if !m.(Model).paletteOpen {
		t.Fatal("ctrl+k should open the command palette")
	}
	return m
}

func TestPaletteShowsEightRowsAtHeight40(t *testing.T) {
	m := paletteModel(t, 40)
	for _, r := range "go to" { // the action rows come first; narrow to the section rows
		m, _ = m.Update(key(string(r)))
	}
	plain := stripANSIView(m.(Model).viewString())
	rows := 0
	for _, ln := range strings.Split(plain, "\n") {
		if strings.Contains(ln, "Go to ") {
			rows++
		}
	}
	if rows < 8 {
		t.Fatalf("palette shows %d rows at height 40, want >= 8:\n%s", rows, plain)
	}
}

func TestPaletteRowIsOneLineWithRightAlignedSection(t *testing.T) {
	m := paletteModel(t, 40)
	for _, r := range "go to" {
		m, _ = m.Update(key(string(r)))
	}
	for _, ln := range strings.Split(stripANSIView(m.(Model).viewString()), "\n") {
		if strings.Contains(ln, "Go to Tuples") {
			if !strings.Contains(ln, "section 4") {
				t.Fatalf("the section label must share the row: %q", ln)
			}
			return
		}
	}
	t.Fatal("Tuples row missing")
}

func TestPaletteFiltersWhileTypingWithoutSlash(t *testing.T) {
	m := paletteModel(t, 40)
	for _, r := range "tup" {
		m, _ = m.Update(key(string(r)))
	}
	plain := stripANSIView(m.(Model).viewString())
	if !strings.Contains(plain, "› tup") {
		t.Errorf("the query must show on the prompt row:\n%s", plain)
	}
	if !strings.Contains(plain, "Go to Tuples") {
		t.Errorf("Tuples must match %q:\n%s", "tup", plain)
	}
	if strings.Contains(plain, "Go to Profiles") {
		t.Errorf("Profiles must be filtered out:\n%s", plain)
	}
	m, _ = m.Update(key("enter"))
	if got := m.(Model).section; got != secTuples {
		t.Errorf("enter after filtering went to section %v, want Tuples", got)
	}
	if m.(Model).paletteOpen {
		t.Error("enter should close the palette")
	}
}

func TestPaletteBackspaceAndReopenResetQuery(t *testing.T) {
	m := paletteModel(t, 40)
	m, _ = m.Update(key("t"))
	m, _ = m.Update(key("z"))
	m, _ = m.Update(key("backspace"))
	if q := m.(Model).paletteQuery; q != "t" {
		t.Fatalf("query after backspace = %q, want t", q)
	}
	m, _ = m.Update(key("esc"))
	m, _ = m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if q := m.(Model).paletteQuery; q != "" {
		t.Fatalf("reopened palette kept the query %q", q)
	}
}

func TestFormHintIsPrecededByABlankLine(t *testing.T) {
	m := newTestModel().(Model)
	nm, _ := m.enterForm(formWriteTuple)
	lines := strings.Split(stripANSIView(nm.(Model).viewString()), "\n")
	for i, ln := range lines {
		if strings.Contains(ln, "ctrl+s submit") && strings.Contains(ln, "tab move") {
			if i == 0 {
				t.Fatal("hint is on the first row")
			}
			prev := lines[i-1]
			if a, b := strings.Index(prev, "│"), strings.LastIndex(prev, "│"); a < 0 || a == b {
				t.Fatalf("row above the hint is not inside the dialog frame: %q", prev)
			} else {
				prev = prev[a+len("│") : b]
			}
			if strings.TrimSpace(prev) != "" {
				t.Fatalf("hint must follow a blank line, got %q", lines[i-1])
			}
			return
		}
	}
	t.Fatal("form hint line not found")
}
