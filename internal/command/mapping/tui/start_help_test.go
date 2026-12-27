package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/mapping/auth0"
)

// A recipe on the start screen promises "? why this mapping".
func TestStartHelpExplainsTheRecipe(t *testing.T) {
	var e auth0.Event // the longest explanation, which 80x24 cannot hold
	for _, c := range auth0.Catalog() {
		if c.Recipe.Maps() && len(c.Recipe.Explain) > len(e.Recipe.Explain) {
			e = c
		}
	}
	h := newStartScreen(context.Background(), Options{Dir: t.TempDir()})
	s := NewSession(context.Background(), &mapping.Document{}, nil)
	h.st = newStack(s, newRecipeView(s, e))
	h.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.Update(wsKey("?"))

	seen := func() string { return strings.Join(strings.Fields(ansi.Strip(h.View())), " ") }
	top := seen()
	why := strings.Index(top, strings.Join(strings.Fields(clean(e.Recipe.Explain))[:3], " "))
	if why < 0 {
		t.Fatalf("no explanation in the help:\n%s", ansi.Strip(h.View()))
	}
	if keys := strings.Index(top, "ctrl+c"); keys < 0 || keys > why {
		t.Errorf("the keys do not come before the explanation:\n%s", ansi.Strip(h.View()))
	}
	if strings.Contains(top, "shift+drag") {
		t.Fatalf("the help fits, so this proves no scrolling:\n%s", ansi.Strip(h.View()))
	}
	h.Update(wsKey("end"))
	if !strings.Contains(seen(), "shift+drag") || !h.help {
		t.Errorf("end does not reach the foot of the help:\n%s", ansi.Strip(h.View()))
	}
	h.Update(wsKey("home"))
	if seen() != top {
		t.Errorf("home does not go back to the top:\n%s", ansi.Strip(h.View()))
	}
	h.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if seen() == top {
		t.Error("the wheel does not scroll the help")
	}
	h.Update(wsKey("esc"))
	h.Update(wsKey("?"))
	if seen() != top {
		t.Error("the help does not open at the top again")
	}
}

func TestStartHelpOpensAtTheTopWithTheMouseToo(t *testing.T) {
	h := newStartScreen(context.Background(), Options{Dir: t.TempDir()})
	h.Update(tea.WindowSizeMsg{Width: 60, Height: 16})
	seen := func() string { return ansi.Strip(h.View()) }
	h.Update(wsKey("?"))
	top := seen()
	h.Update(wsKey("end"))
	if seen() == top {
		t.Fatalf("the help fits, so this proves nothing:\n%s", top)
	}
	h.Update(wsKey("esc"))
	seen() // draws the hint to press
	r, ok := h.sh.Regions().Find("key:?")
	if !ok {
		t.Fatalf("no ? hint:\n%s", seen())
	}
	h.Update(leftClick(r.X, r.Y))
	if seen() != top {
		t.Errorf("not at the top:\n%s", seen())
	}
}
