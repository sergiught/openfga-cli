package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// TestNoHelpHintWhereQuestionMarkIsTyped covers the states whose handleKey
// types or swallows "?": the footer must not offer "? help" or "? more" there,
// and "?" must not open the help.
func TestNoHelpHintWhereQuestionMarkIsTyped(t *testing.T) {
	tests := []struct {
		name string
		sec  section
		keys []string
		set  func(*Model)
	}{
		{"tuple form", secTuples, []string{"a"}, nil},
		{"error dialog", secTuples, nil, func(m *Model) { m.formErr = "the server said no" }},
		{"dsl editor", secModel, []string{"e"}, nil},
		{"query editing", secQuery, []string{"enter"}, nil},
		{"model picker", secModel, []string{"m"}, nil},
		{"history picker", secQuery, []string{"H"}, func(m *Model) {
			m.history = []histEntry{{mode: "check", vals: [3]string{"user:anne", "viewer", "document:roadmap"}, ok: true}}
		}},
		{"new test prompt", secTestResults, nil, func(m *Model) { m.wb.newPromptOpen = true }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestModel().(Model)
			m.section, m.focus = tc.sec, shell.FocusPanel
			if tc.set != nil {
				tc.set(&m)
			}
			var tm tea.Model = m
			for _, k := range tc.keys {
				tm, _ = tm.Update(key(k))
			}
			m = tm.(Model)
			if !m.questionIsTyped() {
				t.Fatalf("state not reached: %+v", m.formKind)
			}
			row := statusRow(m)
			for _, bad := range []string{"? help", "? more"} {
				if strings.Contains(row, bad) {
					t.Errorf("status row offers %q: %s", bad, row)
				}
			}
			tm, _ = m.Update(key("?"))
			if tm.(Model).helpOpen {
				t.Error("? opened the help")
			}
		})
	}
}

// With glyphs off the "1–9" hint is spelled "1-9" everywhere it appears.
func TestGlyphsOffFoldsTheDigitRangeDash(t *testing.T) {
	prev := icons.Current()
	t.Cleanup(func() { icons.Apply(prev) })
	icons.Apply(icons.ModeOff)
	m := newTestModel().(Model)
	m.helpOpen = true
	if got := ansi.Strip(m.viewString()); strings.Contains(got, "–") || !strings.Contains(got, "1-9") {
		t.Errorf("help body with glyphs off:\n%s", got)
	}
	m.helpOpen = false
	m.focus = shell.FocusSidebar
	if row := statusRow(m); strings.Contains(row, "–") {
		t.Errorf("status row with glyphs off keeps an en dash: %s", row)
	}
	m.firstRun = true
	texts := bootNoticeTexts(m.Init())
	if len(texts) == 0 {
		t.Fatal("Init emitted no first-run notice")
	}
	for _, tx := range texts {
		if strings.Contains(tx, "–") {
			t.Errorf("first-run notice with glyphs off keeps an en dash: %s", tx)
		}
	}
}

func footerKeys(m Model) string {
	acts, _ := m.footerActions()
	var parts []string
	for _, a := range acts {
		parts = append(parts, a.Key+" "+a.Label)
	}
	return strings.Join(parts, " | ")
}

func TestModelFooterWithoutSelectionLeadsWithTab(t *testing.T) {
	m := newTestModel().(Model)
	m.section, m.focus = secModel, shell.FocusPanel
	if m.graphSel != "" {
		t.Fatalf("setup: a card is already selected: %q", m.graphSel)
	}
	got := footerKeys(m)
	if !strings.HasPrefix(got, "tab select") || strings.Contains(got, "↵ expand") || strings.Contains(got, "a edges") {
		t.Errorf("no selection: %s", got)
	}
	tm, _ := m.Update(key("tab"))
	m = tm.(Model)
	if got := footerKeys(m); !strings.Contains(got, "↵ expand") || !strings.Contains(got, "a edges") {
		t.Errorf("after tab (sel %q): %s", m.graphSel, got)
	}
}

func TestSidebarFooterOffersOnlyKeysThatWork(t *testing.T) {
	for _, sec := range []section{secQuery, secAPILogs} {
		m := newTestModel().(Model)
		m.section, m.focus = sec, shell.FocusSidebar
		got := footerKeys(m)
		for _, bad := range []string{"tab ", "ctrl+s", "J/K"} {
			if strings.Contains(got, bad) {
				t.Errorf("%s sidebar footer offers %q: %s", sectionNames[sec], bad, got)
			}
		}
	}
}

func TestSidebarEnterSaysOpen(t *testing.T) {
	for i, name := range sectionNames {
		m := newTestModel().(Model)
		m.section, m.focus = section(i), shell.FocusSidebar
		got := footerKeys(m)
		want := "↵ open"
		if section(i) == secQuery {
			want = "↵ edit"
		}
		if !strings.Contains(got, want) {
			t.Errorf("%s sidebar footer lacks %q: %s", name, want, got)
		}
	}
}

func TestPaletteSameNameStoresSwitchToTheirOwnStore(t *testing.T) {
	m := newTestModel().(Model)
	m.stores = []openfga.Store{{ID: "01AAAAAAAAAAAAAAAAAAAAAAA1", Name: "staging"}, {ID: "01BBBBBBBBBBBBBBBBBBBBBBB2", Name: "staging"}}
	var tm tea.Model = m
	for _, k := range []string{"ctrl+k", "s", "t", "a", "g", "i", "n", "g", "down", "enter"} {
		tm, _ = tm.Update(key(k))
	}
	if got := tm.(Model).storeID; got != "01BBBBBBBBBBBBBBBBBBBBBBB2" {
		t.Errorf("storeID = %q, want the second staging store", got)
	}
	titles := map[string]bool{}
	for _, c := range m.paletteCommands() {
		if strings.Contains(c.title, "staging") {
			titles[c.title] = true
		}
	}
	if len(titles) != 2 {
		t.Errorf("same-name store rows are not told apart: %v", titles)
	}
}

func TestCostViewFooters(t *testing.T) {
	m := newTestModel().(Model)
	m.section, m.graphView = secModel, 1
	m.focus = shell.FocusSidebar
	if got := footerKeys(m); !strings.Contains(got, "v diagram") || strings.Contains(got, "a edges") {
		t.Errorf("sidebar: %s", got)
	}
	m.focus = shell.FocusPanel
	got := footerKeys(m)
	for _, w := range []string{"v diagram", "e ", "m ", "o ", "B ", "r "} {
		if !strings.Contains(got, w) {
			t.Errorf("panel footer lacks %q: %s", w, got)
		}
	}
	row := func(m Model) string {
		for _, c := range m.paletteCommands() {
			if c.title == "Cost view" || c.title == "Diagram view" {
				return c.title
			}
		}
		return ""
	}
	if got := row(m); got != "Diagram view" {
		t.Errorf("cost view palette row = %q", got)
	}
	m.graphView = 0
	if got := row(m); got != "Cost view" {
		t.Errorf("diagram palette row = %q", got)
	}
}
