package playground

import (
	"testing"

	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func navBadge(items []shell.NavItem, label string) (string, bool) {
	for _, it := range items {
		if it.Label == label {
			return it.Badge, true
		}
	}
	return "", false
}

func TestSidebarCountsAfterLoad(t *testing.T) {
	m := newTestModel().(Model)
	items := m.sidebarNav()
	for label, want := range map[string]string{"Stores": "2", "Tuples": "1", "Changes": "1", "Assertions": "1"} {
		if got, ok := navBadge(items, label); !ok || got != want {
			t.Errorf("%s badge = %q (found %v), want %q", label, got, ok, want)
		}
	}
	for _, label := range []string{"Model", "Tuple Queries"} {
		if got, _ := navBadge(items, label); got != "" {
			t.Errorf("%s badge = %q, want none", label, got)
		}
	}
}

func TestSidebarCountsZeroOnceLoadedNothingBefore(t *testing.T) {
	m := newTestModel().(Model)
	// Invalidate (as a tuple write does): changes become unknown again.
	m.changes, m.changesStale = nil, true
	m.changesLoaded = false
	if got, _ := navBadge(m.sidebarNav(), "Changes"); got != "" {
		t.Errorf("unknown Changes badge = %q, want none", got)
	}
	m.tuples, m.changes = nil, nil
	m.tuplesLoaded, m.changesLoaded = true, true
	items := m.sidebarNav()
	for _, label := range []string{"Tuples", "Changes"} {
		if got, _ := navBadge(items, label); got != "0" {
			t.Errorf("loaded-empty %s badge = %q, want 0", label, got)
		}
	}
}

func TestSidebarCountsClearOnStoreSwitchAndDelete(t *testing.T) {
	m := newTestModel().(Model)
	m.selectStore(m.stores[1])
	items := m.sidebarNav()
	for _, label := range []string{"Tuples", "Changes"} {
		if got, _ := navBadge(items, label); got != "" {
			t.Errorf("after store switch %s badge = %q, want none", label, got)
		}
	}

	m = newTestModel().(Model)
	tm, _ := m.Update(storeDeletedMsg{id: m.storeID})
	items = tm.(Model).sidebarNav()
	for _, label := range []string{"Tuples", "Changes"} {
		if got, _ := navBadge(items, label); got != "" {
			t.Errorf("after deleting active store %s badge = %q, want none", label, got)
		}
	}
}
