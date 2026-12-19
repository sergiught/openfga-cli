package playground

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func queryReplayModel() Model {
	m := sidebarModel(secQuery)
	m.hasResult = true
	m.result = queryResultMsg{badge: true, vals: [3]string{"user:anne", "reader", "doc:1"}, mode: "check"}
	m.history = []histEntry{{mode: "check", vals: [3]string{"user:anne", "reader", "doc:1"}, ok: true}}
	return m
}

func TestSidebarHOpensHistoryWithoutEditing(t *testing.T) {
	got := press(t, queryReplayModel(), "H")
	if !got.historyPicking || got.editing {
		t.Fatalf("historyPicking=%v editing=%v, want true/false", got.historyPicking, got.editing)
	}
	got = press(t, got, "j")
	for i, v := range got.qform.Values()[:3] {
		if v != "" {
			t.Fatalf("field %d = %q after j in the picker, want empty", i, v)
		}
	}
}

func TestSidebarWDoesNotLeaveEditing(t *testing.T) {
	m := queryReplayModel()
	got, cmd := func() (Model, tea.Cmd) {
		nm, c := m.Update(key("w"))
		return nm.(Model), c
	}()
	if got.editing || cmd == nil {
		t.Fatalf("w: editing=%v cmd=%v, want not editing and an expand command", got.editing, cmd != nil)
	}
	m.showRes = true
	got = press(t, m, "w")
	if got.showRes || got.editing {
		t.Fatalf("second w: showRes=%v editing=%v, want false/false", got.showRes, got.editing)
	}
}

func TestFooterClickReplaysWithoutTyping(t *testing.T) {
	for _, tc := range []struct {
		action  string
		editing bool
	}{{"i edit", true}, {"w why", false}, {"H recent", false}} {
		t.Run(tc.action, func(t *testing.T) {
			got, _ := clickFooter(t, queryReplayModel(), tc.action)
			for i, v := range got.qform.Values()[:3] {
				if v != "" {
					t.Fatalf("field %d = %q, want empty", i, v)
				}
			}
			if got.editing != tc.editing {
				t.Fatalf("editing=%v, want %v", got.editing, tc.editing)
			}
		})
	}
}

func TestSidebarDDoesNotReplay(t *testing.T) {
	m := sidebarModel(secStores)
	m.stores = nil
	got := press(t, m, "d")
	if got.confirm != nil || got.focus != shell.FocusSidebar {
		t.Fatalf("d on Stores: confirm=%v focus=%v, want none/sidebar", got.confirm != nil, got.focus)
	}
	got = press(t, sidebarModel(secProfiles), "e")
	if got.formKind != formNone || got.focus != shell.FocusSidebar {
		t.Fatalf("e on Profiles: formKind=%v focus=%v, want none/sidebar", got.formKind, got.focus)
	}
}

func TestSidebarEReplaysOnModel(t *testing.T) {
	got := press(t, sidebarModel(secModel), "e")
	if got.focus != shell.FocusPanel {
		t.Fatalf("e on Model: focus=%v, want panel", got.focus)
	}
}

func TestSidebarFooterOpenAndQuit(t *testing.T) {
	got, cmd := clickFooter(t, sidebarModel(secStores), "open")
	if got.focus != shell.FocusPanel {
		t.Fatalf("open: focus=%v, want panel", got.focus)
	}
	if cmd != nil {
		if _, isQuit := cmd().(tea.QuitMsg); isQuit {
			t.Fatal("open must not quit")
		}
	}
	_, cmd = clickFooter(t, sidebarModel(secStores), "q quit")
	if cmd == nil {
		t.Fatal("q quit returned no command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q quit click did not yield tea.QuitMsg")
	}
}
