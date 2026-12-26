package playground

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergiught/go-openfga/openfga"

	"github.com/sergiught/openfga-cli/internal/configtest"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// openStore is the test model, sized, on a section with the panel focused.
func openStore(t *testing.T, sec section) Model {
	t.Helper()
	configtest.Isolate(t)
	m := newTestModel().(Model)
	m.section, m.focus = sec, shell.FocusPanel
	return m
}

func otherStores(m Model) storesLoadedMsg {
	return storesLoadedMsg{gen: m.storesGen, stores: []openfga.Store{{ID: "store-2", Name: "other"}}}
}

func TestOpenStoreDeletedElsewhereSaysSoAndOpensStores(t *testing.T) {
	m := openStore(t, secTuples)
	m, _ = send(t, m, otherStores(m))
	view := plainView(m)
	if !strings.Contains(view, "This store is gone from the server") {
		t.Errorf("the view does not say the store is gone:\n%s", view)
	}
	if m.section != secStores || m.storeID != "" {
		t.Errorf("section %v, store %q; want Stores with no store open", m.section, m.storeID)
	}
	// The next list must not open another store for the person.
	m, _ = send(t, m, otherStores(m))
	if m.storeID != "" {
		t.Errorf("store %q was opened unasked", m.storeID)
	}
}

func TestStoreNotFoundFromALoadLeavesTheStore(t *testing.T) {
	m := openStore(t, secTuples)
	m, _ = send(t, m, tuplesLoadedMsg{storeID: "store-1", gen: m.tuplesGen, err: errors.New("404 store_id_not_found: Store ID not found")})
	view := plainView(m)
	if !strings.Contains(view, "This store is gone from the server") || m.section != secStores {
		t.Errorf("section %v, view:\n%s", m.section, view)
	}
}

func TestFormOpenWhenTheStoreGoesWritesNowhere(t *testing.T) {
	m := openStore(t, secTuples)
	m = press(t, m, "a")
	m.form.SetValues([]string{"user:anne", "viewer", "document:x"})
	m, _ = send(t, m, otherStores(m))
	if m.formKind != formWriteTuple || m.section != secTuples {
		t.Fatalf("the form and what was typed must stay: form %v, section %v", m.formKind, m.section)
	}
	m, _ = send(t, m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.tupleMutating {
		t.Error("a write was sent")
	}
	if view := plainView(m); !strings.Contains(view, "This store is gone from the server") {
		t.Errorf("the form does not say why:\n%s", view)
	}
}

func TestDeletingTheOpenStoreSaysWhichOneIsOpenNow(t *testing.T) {
	m := openStore(t, secStores)
	m, _ = send(t, m, storeDeletedMsg{id: "store-1"})
	m, _ = send(t, m, otherStores(m))
	view := plainView(m)
	if !strings.Contains(view, "Store deleted, now on other") {
		t.Errorf("the view does not say which store is open now:\n%s", view)
	}
}

// cutTuples is a list that holds only part of the store's tuples.
func cutTuples(t *testing.T, m Model) Model {
	t.Helper()
	tuples := make([]openfga.Tuple, tuplesDisplayCap)
	for i := range tuples {
		tuples[i].Key = openfga.TupleKey{User: "user:u" + itoa(i), Relation: "owner", Object: "document:d"}
	}
	m, _ = send(t, m, tuplesLoadedMsg{storeID: "store-1", gen: m.tuplesGen, tuples: tuples, capped: true})
	return m
}

func tupleBadge(m Model) string { return m.sidebarNav()[secTuples].Badge }

func TestCutCountReadsTheSameEverywhere(t *testing.T) {
	m := cutTuples(t, openStore(t, secTuples))
	if got, badge := m.sectionStatus(), tupleBadge(m); got != "500+" || badge != "500+" {
		t.Errorf("title %q, sidebar %q; want 500+ in both", got, badge)
	}
	m.tuplesList.Model.SetFilterText("u499")
	if got := m.sectionStatus(); got != "1 of 500+" {
		t.Errorf("filtered title %q, want %q", got, "1 of 500+")
	}
}

func TestServerFilteredCountIsNotTheStoresCount(t *testing.T) {
	m := openStore(t, secTuples)
	f := tupleFilter{Object: "document:roadmap"}
	m.tupleFilters.request(f)
	m, _ = send(t, m, tuplesLoadedMsg{storeID: "store-1", gen: m.tuplesGen, filter: f, tuples: m.tuples})
	if badge := tupleBadge(m); badge != "" {
		t.Errorf("sidebar %q for a filtered list, want none", badge)
	}
}

func TestOpenStoreOverviewCountsWhatTheSidebarCounts(t *testing.T) {
	m := openStore(t, secStores)
	// An older read of the same store: it says eight, the list holds one.
	m, _ = send(t, m, overviewLoadedMsg{storeID: "store-1", ov: &storeOverview{
		types: 1, relations: 1, tuples: 8, byType: []typeCount{{"document", 8}},
	}})
	card := ansi.Strip(m.storeOverviewBody(m.stores[0]))
	if !strings.Contains(card, "▆ 1\n") || strings.Contains(card, "▆ 8") {
		t.Errorf("the overview disagrees with the sidebar (%q):\n%s", tupleBadge(m), card)
	}
}

func TestReloadingStoresReadsTheOpenStoresTuplesAgain(t *testing.T) {
	m := openStore(t, secStores)
	gen := m.tuplesGen
	m = press(t, m, "r")
	if m.tuplesGen == gen {
		t.Error("r read the stores and left the open store's count as it was")
	}
}

func TestFilterWithNoHitInACutListSaysWhereElseToLook(t *testing.T) {
	m := cutTuples(t, openStore(t, secTuples))
	m = press(t, m, "/")
	for _, r := range "zzz" {
		var cmd tea.Cmd
		m, cmd = send(t, m, key(string(r)))
		for _, msg := range collectMsgs(cmd) {
			m, _ = send(t, m, msg)
		}
	}
	if view := plainView(m); !strings.Contains(view, "Not in the first 500: f asks the server") {
		t.Errorf("view:\n%s", view)
	}
}

func TestClearingAFilterKeepsTheSelectedRow(t *testing.T) {
	for _, sec := range []section{secStores, secTuples, secChanges, secAssertions} {
		t.Run(sectionNames[sec], func(t *testing.T) {
			configtest.Isolate(t)
			m := sevenRowsModel()
			m.section, m.focus = sec, shell.FocusPanel
			l := m.activeList()
			l.Model.SetFilterText("qqq")
			m = press(t, m, "esc")
			it, ok := m.activeList().Selected()
			if !ok || it.Index != 3 || m.activeList().FilterApplied() {
				t.Errorf("selected row %d after clearing, want 3", it.Index)
			}
		})
	}
}
