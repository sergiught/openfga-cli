package playground

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// crumbX finds a screen column on row 0 that hits the named breadcrumb
// segment, or -1 when the segment is not drawn.
func crumbX(m Model, name string) int {
	for x := 0; x < m.width; x++ {
		if h, _ := m.sh.Regions().Press(x, 0); h.ID == "crumb:"+name {
			return x
		}
	}
	return -1
}

func TestBreadcrumbClicks(t *testing.T) {
	for _, width := range []int{140, 70} {
		for _, tc := range []struct {
			seg  string
			want section
		}{
			{"profile", secProfiles},
			{"store", secStores},
			{"model", secModel},
		} {
			m := newTestModel().(Model)
			m.modelID = "model-1"
			m.section = secTuples
			m.focus = shell.FocusSidebar
			m.width, m.height = width, 40
			m.resize()
			_ = m.viewString()
			x := crumbX(m, tc.seg)
			if x < 0 {
				t.Fatalf("width %d: %s segment not clickable", width, tc.seg)
			}
			nm, _ := m.Update(tea.MouseClickMsg{X: x, Y: 0, Button: tea.MouseLeft})
			got := nm.(Model)
			if got.section != tc.want || got.focus != shell.FocusPanel {
				t.Fatalf("width %d: click %s -> section %v focus %v, want %v panel", width, tc.seg, got.section, got.focus, tc.want)
			}
		}
	}
}

// A breadcrumb click under a dialog only closes the dialog, like esc; it does
// not also jump to the segment's section.
func TestBreadcrumbClickUnderDialogOnlyCloses(t *testing.T) {
	m := newTestModel().(Model)
	m.width, m.height = 140, 40
	m.resize()
	m.section = secTuples
	_ = m.viewString()
	// Read where the segment is before the dialog is drawn over the frame.
	x := crumbX(m, "store")
	if x < 0 {
		t.Fatal("store segment not drawn")
	}
	nm, _ := m.enterForm(formWriteTuple)
	m = nm.(Model)
	_ = m.viewString()
	nm, _ = m.Update(tea.MouseClickMsg{X: x, Y: 0, Button: tea.MouseLeft})
	if got := nm.(Model); got.section != secTuples || got.formKind != formNone {
		t.Fatalf("breadcrumb click under a form: section %v form %v, want tuples and the form closed", got.section, got.formKind)
	}
}

func TestFirstRunHint(t *testing.T) {
	const hint = "1–9 sections · ctrl+k commands · ? help"
	m := newTestModel().(Model)
	for _, tx := range bootNoticeTexts(m.Init()) {
		if tx == hint {
			t.Fatal("hint shown without first run")
		}
	}
	m.firstRun = true
	found := false
	for _, tx := range bootNoticeTexts(m.Init()) {
		found = found || tx == hint
	}
	if !found {
		t.Fatal("first run Init lacks the hint")
	}
}
