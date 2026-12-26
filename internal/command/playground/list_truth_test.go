package playground

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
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
