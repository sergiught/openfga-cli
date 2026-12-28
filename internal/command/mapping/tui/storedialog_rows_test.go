package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestStoreListIsNoTallerThanItsRows(t *testing.T) {
	for n := 1; n <= 5; n++ {
		var stores []Store
		for i := range n {
			stores = append(stores, Store{ID: fmt.Sprintf("id-%d", i), Name: fmt.Sprintf("store-%d", i)})
		}
		view := ansi.Strip(newStoreList(&Session{}, stores, "").View(60, 30))
		lines := strings.Split(view, "\n")
		// Two per store, and two for the row that takes an ID.
		if len(lines) != 2*(n+1) || strings.TrimSpace(lines[len(lines)-1]) == "" {
			t.Errorf("%d stores in %d lines:\n%s", n, len(lines), view)
		}
	}
}
