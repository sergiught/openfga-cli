package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// clickFooter clicks the footer action whose text starts at action ("r reload").
func clickFooter(t *testing.T, m Model, action string) (Model, tea.Cmd) {
	t.Helper()
	frame := strings.Split(ansi.Strip(m.viewString()), "\n")
	row := len(frame) - 1
	i := strings.Index(frame[row], action)
	if i < 0 {
		t.Fatalf("footer %q lacks %q", frame[row], action)
	}
	col := ansi.StringWidth(frame[row][:i])
	next, cmd := m.Update(tea.MouseClickMsg{X: col + 1, Y: row, Button: tea.MouseLeft})
	return next.(Model), cmd
}

func sidebarModel(sec section) Model {
	m := newTestModel().(Model)
	m.storeID = "store-1"
	m.section = sec
	m.focus = shell.FocusSidebar
	m.width, m.height = 140, 40
	m.resize()
	// As after launch: the selection's overview is already being followed, so
	// an input starts no read of its own.
	m.overviewFor = m.selectedForOverview()
	return m
}

// Reload has no footer entry, yet its key works from the sidebar, and a footer
// press from there goes into the panel.
func TestSidebarReloadsStoresAndItsFooterPresses(t *testing.T) {
	nm, cmd := sidebarModel(secStores).Update(key("r"))
	if got := nm.(Model); cmd == nil || got.focus != shell.FocusPanel {
		t.Errorf("r did not reload: cmd=%v focus=%v", cmd != nil, got.focus)
	}
	got, _ := clickFooter(t, sidebarModel(secStores), "a add")
	if got.formKind != formCreateStore || got.focus != shell.FocusPanel {
		t.Errorf("click did not add: form=%v focus=%v", got.formKind, got.focus)
	}
}

func TestSidebarKeyRunsAdvertisedPanelAction(t *testing.T) {
	m := sidebarModel(secTuples)
	nm, _ := m.Update(key("v"))
	got := nm.(Model)
	if !got.compact || got.focus != shell.FocusPanel {
		t.Errorf("v from the sidebar: compact=%v focus=%v", got.compact, got.focus)
	}
	// Keys with a sidebar meaning keep it.
	nm, _ = sidebarModel(secTuples).Update(key("j"))
	if g := nm.(Model); g.section != secChanges || g.focus != shell.FocusSidebar {
		t.Errorf("j moved to section %v focus %v", g.section, g.focus)
	}
}

func TestSidebarFooterOffersThePalette(t *testing.T) {
	m := sidebarModel(secStores)
	acts, _ := m.footerActions()
	// Copying is a button of the panel, so nothing comes after it.
	if acts[len(acts)-1].Key != "ctrl+k" {
		t.Fatalf("actions = %+v, want ctrl+k palette last", acts)
	}
	got, _ := clickFooter(t, m, "ctrl+k palette")
	if got.pal == nil {
		t.Error("clicking ctrl+k palette did not open the palette")
	}
	m.focus = shell.FocusPanel
	for _, a := range func() []shell.Action { a, _ := m.footerActions(); return a }() {
		if a.Key == "ctrl+k" {
			t.Error("panel focus should not advertise the palette")
		}
	}
}

// A quiet action stays out of the footer while "?" lists it and its key works.
func TestQuietActionsAreOutOfTheFooterButWork(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		m         Model
		worked    func(Model, tea.Cmd) bool
	}{
		{"panel", "v", func() Model {
			m := sidebarModel(secTuples)
			m.focus = shell.FocusPanel
			return m
		}(), func(m Model, _ tea.Cmd) bool { return m.compact }},
		{"sidebar", "r", sidebarModel(secStores), func(_ Model, cmd tea.Cmd) bool { return cmd != nil }},
	} {
		acts, _ := tc.m.footerActions()
		for _, a := range acts {
			if a.Key == tc.key {
				t.Errorf("%s: footer offers quiet %q", tc.name, tc.key)
			}
		}
		if !inHelp(tc.m, tc.key) {
			t.Errorf("%s: ? does not name %q", tc.name, tc.key)
		}
		if nm, cmd := tc.m.Update(key(tc.key)); !tc.worked(nm.(Model), cmd) {
			t.Errorf("%s: %q did nothing", tc.name, tc.key)
		}
	}
}

// A form holds no hint line of its own: its keys are in the status row.
func TestFormKeysAreInTheStatusRow(t *testing.T) {
	m := sidebarModel(secTuples)
	m.focus = shell.FocusPanel
	m = press(t, m, "a")
	frame := strings.Split(ansi.Strip(m.viewString()), "\n")
	row := frame[len(frame)-1]
	for _, want := range []string{"ctrl+s save", "tab next", "esc cancel"} {
		if !strings.Contains(row, want) {
			t.Errorf("status row lacks %q: %s", want, row)
		}
		if n := strings.Count(strings.Join(frame, "\n"), want); n != 1 {
			t.Errorf("%q is on screen %d times", want, n)
		}
	}
}
