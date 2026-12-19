package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/apilog"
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
	return m
}

func TestFooterClickFromSidebarReloadsStores(t *testing.T) {
	m := sidebarModel(secStores)
	got, cmd := clickFooter(t, m, "r reload")
	if cmd == nil || got.focus != shell.FocusPanel {
		t.Errorf("click did not reload: cmd=%v focus=%v", cmd != nil, got.focus)
	}
}

func TestFooterClickFromSidebarTabSwitchesLogTab(t *testing.T) {
	m := sidebarModel(secAPILogs)
	m.recorder = apilog.NewRecorder(apiLogHistory)
	m.recorder.Add(sampleEntry())
	m.refreshAPILogVP()
	got, _ := clickFooter(t, m, "tab section")
	if got.section != secAPILogs || got.apiLogTab != 0 {
		t.Errorf("section=%v tab=%d, want API Logs tab 0 (opens on Resp Body, tab wraps)", got.section, got.apiLogTab)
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
	if last := acts[len(acts)-1]; last.Key != "ctrl+k" {
		t.Fatalf("last action = %+v, want ctrl+k palette", last)
	}
	got, _ := clickFooter(t, m, "ctrl+k palette")
	if !got.paletteOpen {
		t.Error("clicking ctrl+k palette did not open the palette")
	}
	m.focus = shell.FocusPanel
	for _, a := range func() []shell.Action { a, _ := m.footerActions(); return a }() {
		if a.Key == "ctrl+k" {
			t.Error("panel focus should not advertise the palette")
		}
	}
}
