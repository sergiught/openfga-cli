package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func queryModeModel(t *testing.T) Model {
	t.Helper()
	m := newTestModel()
	m, _ = m.Update(key("6"))
	return m.(Model)
}

// The mode strip must start in the same column as the field labels below it.
func TestQueryModeStripAlignedWithFields(t *testing.T) {
	m := queryModeModel(t)
	lines := strings.Split(ansi.Strip(m.queryBody()), "\n")
	strip := lines[0]
	var userLine string
	for _, l := range lines[1:] {
		if strings.Contains(l, "User") {
			userLine = l
			break
		}
	}
	if userLine == "" {
		t.Fatalf("no User field label in:\n%s", strings.Join(lines, "\n"))
	}
	if a, b := strings.Index(strip, "check"), strings.Index(userLine, "User"); a != b {
		t.Fatalf("mode strip starts at col %d, field labels at col %d\n%s", a, b, strings.Join(lines, "\n"))
	}
}

// Clicking the first and last column of each drawn label selects that mode;
// the gap between labels selects nothing.
func TestQueryModeChipClickMatchesStrip(t *testing.T) {
	base := queryModeModel(t)
	strip := strings.Split(ansi.Strip(base.queryBody()), "\n")[0]
	bx, by := base.sh.MainBodyOrigin()
	click := func(col int) int {
		m := base
		m.qmode = 1
		nm, _ := m.Update(tea.MouseClickMsg{X: bx + col, Y: by, Button: tea.MouseLeft})
		return nm.(Model).qmode
	}
	for i, name := range queryModes {
		start := strings.Index(strip, name)
		if start < 0 {
			t.Fatalf("mode %q not drawn in %q", name, strip)
		}
		for _, col := range []int{start, start + len(name) - 1} {
			if got := click(col); got != i {
				t.Errorf("click col %d on %q selected mode %d, want %d", col, name, got, i)
			}
		}
		if i < len(queryModes)-1 {
			if got := click(start + len(name)); got != 1 {
				t.Errorf("click in gap after %q changed mode to %d", name, got)
			}
		}
	}
}

func TestQueryTabSwitchesModeWhileEditing(t *testing.T) {
	m := queryModeModel(t)
	nm0, _ := m.Update(key("enter"))
	m = nm0.(Model)
	for _, r := range "user:anne" {
		nm, _ := m.Update(key(string(r)))
		m = nm.(Model)
	}
	step := func(k string) {
		nm, _ := m.Update(key(k))
		m = nm.(Model)
		if !m.editing {
			t.Fatalf("%s left editing", k)
		}
	}
	step("tab")
	if m.qform.FocusedIndex() != 0 {
		t.Fatalf("focus = %d, want 0", m.qform.FocusedIndex())
	}
	if queryModes[m.qmode] != "list-objects" {
		t.Fatalf("mode = %s, want list-objects", queryModes[m.qmode])
	}
	if got := m.qform.Values(); got[2] != "user:anne" {
		t.Fatalf("User (field 2 in list-objects) = %q, want user:anne", got)
	}
	step("shift+tab")
	if queryModes[m.qmode] != "check" {
		t.Fatalf("mode = %s, want check", queryModes[m.qmode])
	}
	m.setQueryMode(len(queryModes) - 1)
	step("tab")
	if queryModes[m.qmode] != "check" {
		t.Fatalf("tab from last mode = %s, want wrap to check", queryModes[m.qmode])
	}
}

func TestQueryTabSwitchesModeOutsideEditing(t *testing.T) {
	m := queryModeModel(t)
	m.focus = 1
	nm, _ := m.handleSectionKey("tab", key("tab"))
	got := nm.(Model)
	if got.editing {
		t.Fatal("tab must not start editing")
	}
	// Same through the full Update path with panel focus.
	p := queryModeModel(t)
	p.focus = shell.FocusPanel
	p.editing = false
	nm, _ = p.Update(key("tab"))
	if g := nm.(Model); g.editing || queryModes[g.qmode] != "list-objects" {
		t.Fatalf("Update tab: editing=%v mode=%s", g.editing, queryModes[g.qmode])
	}
	if queryModes[got.qmode] != "list-objects" {
		t.Fatalf("mode = %s, want list-objects", queryModes[got.qmode])
	}
}

func TestQueryArrowsMoveFieldsWhileEditing(t *testing.T) {
	m := queryModeModel(t)
	nm, _ := m.Update(key("enter"))
	m = nm.(Model)
	before := m.qform.FocusedIndex()
	nm, _ = m.Update(key("down"))
	m = nm.(Model)
	if m.qform.FocusedIndex() != before+1 {
		t.Fatalf("down: focus %d -> %d", before, m.qform.FocusedIndex())
	}
}

func TestQueryCtrlWShowsWhyWhileEditing(t *testing.T) {
	m := queryModeModel(t)
	m.editing = true
	m.hasResult = true
	m.result = queryResultMsg{badge: true, mode: "check", vals: [3]string{"user:a", "viewer", "document:r"}}
	_, cmd := m.handleQueryForm(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+w should open the resolution flow")
	}
	nm, _ := m.handleQueryForm(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if !nm.(Model).editing {
		t.Fatal("ctrl+r must no longer open the resolution flow")
	}
}

// Switching mode across the n=3 / n=2 boundary keeps the toggle and the
// context fields focused, not whatever lands on the same raw index.
func TestQueryModeSwitchKeepsFocusedControl(t *testing.T) {
	m := queryModeModel(t)
	nm, _ := m.Update(key("enter"))
	m = nm.(Model)
	m.setQueryMode(3) // list-relations: toggle at 2
	m.qform.FocusIndex(2)
	press := func(k string) {
		nm, _ := m.Update(key(k))
		m = nm.(Model)
	}
	press("shift+tab") // list-users: toggle at 3
	press("shift+tab") // list-objects
	press("shift+tab") // check
	if got := m.qform.FocusedLabel(); got == "Object" || m.qform.FocusedIndex() != 3 {
		t.Fatalf("toggle lost: index %d label %q", m.qform.FocusedIndex(), got)
	}
	press("tab") // list-objects
	press("tab") // list-users
	press("tab") // list-relations
	if m.qform.FocusedIndex() != 2 {
		t.Fatalf("toggle in list-relations = %d, want 2", m.qform.FocusedIndex())
	}

	// With context on, Context JSON stays focused.
	press(" ") // flip the toggle on (rebuilds, stays on the toggle)
	if !m.qShowContext || m.qform.FocusedIndex() != 2 {
		t.Fatalf("context on=%v focus=%d, want on and toggle", m.qShowContext, m.qform.FocusedIndex())
	}
	press("down") // Context JSON (index 3 in list-relations)
	label := m.qform.FocusedLabel()
	press("shift+tab") // list-users: JSON at 4
	if m.qform.FocusedLabel() != label || m.qform.FocusedIndex() != 4 {
		t.Fatalf("context JSON lost: index %d label %q, want %q", m.qform.FocusedIndex(), m.qform.FocusedLabel(), label)
	}
	press("tab")
	if m.qform.FocusedLabel() != label || m.qform.FocusedIndex() != 3 {
		t.Fatalf("context JSON lost back: index %d label %q", m.qform.FocusedIndex(), m.qform.FocusedLabel())
	}
}
