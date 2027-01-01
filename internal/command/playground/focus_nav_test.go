package playground

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func TestDigitFromSidebarFocusesPanel(t *testing.T) {
	for _, w := range []int{110, 70} {
		m := newTestModel()
		m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 32})
		m, _ = m.Update(key("4"))
		got := m.(Model)
		if got.section != secTuples || got.focus != shell.FocusPanel {
			t.Errorf("width %d: section=%v focus=%v, want tuples + panel", w, got.section, got.focus)
		}
	}
}

func TestSidebarTabDoesNotChangeSection(t *testing.T) {
	var m tea.Model = sidebarModel(secStores)
	for _, k := range []string{"tab", "shift+tab"} {
		m, _ = m.Update(key(k))
		if got := m.(Model); got.section != secStores || got.focus != shell.FocusSidebar {
			t.Fatalf("%s: section=%v focus=%v", k, got.section, got.focus)
		}
	}
}

func TestSidebarRightEntersPanel(t *testing.T) {
	for _, k := range []string{"l", "right"} {
		var m tea.Model = sidebarModel(secStores)
		m, _ = m.Update(key(k))
		if got := m.(Model); got.section != secStores || got.focus != shell.FocusPanel {
			t.Errorf("%s: section=%v focus=%v, want stores + panel", k, got.section, got.focus)
		}
	}
	for _, k := range []string{"h", "left"} {
		var m tea.Model = sidebarModel(secStores)
		m, _ = m.Update(key(k))
		if got := m.(Model); got.section != secStores || got.focus != shell.FocusSidebar {
			t.Errorf("%s must be a no-op: section=%v focus=%v", k, got.section, got.focus)
		}
	}
}

func TestPanelQBacksOut(t *testing.T) {
	var m tea.Model = sidebarModel(secTuples)
	m, _ = m.Update(key("enter"))
	m, cmd := m.Update(key("q"))
	if got := m.(Model); got.focus != shell.FocusSidebar {
		t.Fatalf("q in a panel should return to the sidebar, focus=%v", got.focus)
	}
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("q in a panel must not quit")
		}
	}

	// Query: the resolution tree closes first.
	qm := sidebarModel(secQuery)
	qm.focus = shell.FocusPanel
	qm.showRes = true
	next, _ := qm.Update(key("q"))
	if got := next.(Model); got.showRes || got.focus != shell.FocusPanel {
		t.Fatalf("q should close the tree first: showRes=%v focus=%v", got.showRes, got.focus)
	}

	// Model: the optimizer closes first.
	om := sidebarModel(secModel)
	om.focus = shell.FocusPanel
	om.opt.view = optReview
	next, _ = om.Update(key("q"))
	if got := next.(Model); got.opt.view != optNone || got.focus != shell.FocusPanel {
		t.Fatalf("q should close the optimizer first: view=%v focus=%v", got.opt.view, got.focus)
	}
}

func TestQTypedIntoFilterIsText(t *testing.T) {
	var m tea.Model = sidebarModel(secStores)
	m, _ = m.Update(key("enter"))
	m, _ = m.Update(key("/"))
	m, _ = m.Update(key("q"))
	got := m.(Model)
	if got.focus != shell.FocusPanel || !strings.Contains(got.storesList.Model.FilterValue(), "q") {
		t.Fatalf("q should be filter text: focus=%v filter=%q", got.focus, got.storesList.Model.FilterValue())
	}
}

func TestPanelListDimsWhileSidebarFocused(t *testing.T) {
	sgr := regexp.MustCompile(`\x1b\[([0-9;:]*)m`)
	isBold := func(s string) bool {
		for _, m := range sgr.FindAllStringSubmatch(s, -1) {
			for _, p := range strings.Split(m[1], ";") {
				if p == "1" {
					return true
				}
			}
		}
		return false
	}
	selectedRow := func(m Model) string {
		for _, ln := range strings.Split(m.viewString(), "\n") {
			if plain := ansi.Strip(ln); strings.Contains(plain, "demo") && strings.Contains(plain, "store-1") {
				// The sidebar's own active row can share this screen row; judge
				// only the list side, from the name on.
				return ln[strings.LastIndex(ln[:strings.LastIndex(ln, "demo")], "\x1b["):]
			}
		}
		t.Fatalf("no selected store row:\n%s", ansi.Strip(m.viewString()))
		return ""
	}
	m := sidebarModel(secStores)
	m.compact = true // the panel's own heading would share the row, in bold
	m.storesList.SelectIndex(0)
	if isBold(selectedRow(m)) {
		t.Error("sidebar focus: the Stores selection should not be bold")
	}
	m.focus = shell.FocusPanel
	if !isBold(selectedRow(m)) {
		t.Error("panel focus: the Stores selection should be bold")
	}
}
