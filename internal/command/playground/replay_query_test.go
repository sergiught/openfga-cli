package playground

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func queryReplayModel() Model {
	m := sidebarModel(secQuery)
	m.hasResult = true
	m.result = queryResultMsg{badge: true, vals: [3]string{"user:anne", "reader", "doc:1"}, mode: "check"}
	m.history = []histEntry{{mode: "check", vals: [3]string{"user:anne", "reader", "doc:1"}, ok: true}}
	m.qform.SetValues(m.result.vals[:]) // the fields still hold what was asked
	return m
}

func TestSidebarHOpensHistoryWithoutEditing(t *testing.T) {
	got := press(t, queryReplayModel(), "H")
	if !got.historyPicking || got.editing {
		t.Fatalf("historyPicking=%v editing=%v, want true/false", got.historyPicking, got.editing)
	}
	got = press(t, got, "j")
	for i, v := range got.qform.Values()[:3] {
		if v != queryReplayModel().qform.Values()[i] {
			t.Fatalf("field %d = %q after j in the picker, want it unchanged", i, v)
		}
	}
}

func TestSidebarWDoesNotLeaveEditing(t *testing.T) {
	m := queryReplayModel()
	nm, cmd := m.Update(key("w"))
	got := nm.(Model)
	if got.editing || cmd == nil {
		t.Fatalf("w: editing=%v cmd=%v, want not editing and an expand command", got.editing, cmd != nil)
	}
	// The expand command needs a server; feed its result back directly.
	nm, _ = got.Update(resolutionMsg{storeID: got.storeID, modelID: got.modelID, gen: got.resGen, root: &fga.ResNode{Name: "doc:1#reader", Granted: true}})
	got = nm.(Model)
	if !got.showRes || got.editing {
		t.Fatalf("after result: showRes=%v editing=%v, want true/false", got.showRes, got.editing)
	}
	got.focus = shell.FocusSidebar
	got = press(t, got, "w")
	if got.showRes || got.editing {
		t.Fatalf("second w: showRes=%v editing=%v, want false/false", got.showRes, got.editing)
	}
}

func TestFooterClickReplaysWithoutTyping(t *testing.T) {
	for _, tc := range []struct {
		action  string
		editing bool
	}{{"↵ open", false}, {"H recent", false}} {
		t.Run(tc.action, func(t *testing.T) {
			m := queryReplayModel()
			// Under an answer the recent questions are left to "?" and the palette.
			m.hasResult = tc.action != "H recent"
			got, _ := clickFooter(t, m, tc.action)
			for i, v := range got.qform.Values()[:3] {
				if v != queryReplayModel().qform.Values()[i] {
					t.Fatalf("field %d = %q, want it unchanged", i, v)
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
	m.stores = []openfga.Store{{ID: "01MA55ABCDEFGHJKMNPQRSGB9Q", Name: "demo"}}
	m.populateStores()
	if _, ok := m.storesList.Selected(); !ok {
		t.Fatal("expected a selected store")
	}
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
	if got.focus != shell.FocusPanel || !got.editorOpen {
		t.Fatalf("e on Model: focus=%v editorOpen=%v, want panel/open", got.focus, got.editorOpen)
	}
}

func TestSidebarFooterOpenAndQuit(t *testing.T) {
	m := sidebarModel(secStores)
	m.stores = []openfga.Store{{ID: "01MA55ABCDEFGHJKMNPQRSGB9Q", Name: "demo"}}
	m.populateStores()
	m.overviewFor = m.stores[0].ID // its overview's pause is already running
	got, cmd := clickFooter(t, m, "open")
	if got.focus != shell.FocusPanel {
		t.Fatalf("open: focus=%v, want panel", got.focus)
	}
	// Opening only descends: no store is switched to, so the active store and
	// its model are untouched and no command was issued for it.
	if got.storeID != "store-1" || cmd != nil {
		t.Fatalf("open switched stores: storeID=%q cmd=%v", got.storeID, cmd != nil)
	}
	_, cmd = clickFooter(t, sidebarModel(secStores), "q quit")
	if cmd == nil {
		t.Fatal("q quit returned no command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q quit click did not yield tea.QuitMsg")
	}
}
