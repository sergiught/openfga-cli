package tui

import (
	"strings"
	"testing"
)

func TestAPressOnRulesGoesUpFromARule(t *testing.T) {
	h := loadedWs(t, explainSrc)
	h.resize(140, 40)
	for _, press := range []func(){
		func() { h.clickText("Rules ›") },
		func() { h.click(2, cellOfRow(h, "Rules")) },
	} {
		h.press("1", "enter")
		if h.w.stacks[paneRules].Depth() != 2 {
			t.Fatalf("not inside a rule:\n%s", h.view())
		}
		press()
		if h.w.stacks[paneRules].Depth() != 1 {
			t.Errorf("the press did not go up:\n%s", h.view())
		}
	}
}

// cellOfRow is the first line of the screen with text in its first 12 cells,
// where the sidebar is.
func cellOfRow(h *wsHarness, text string) int {
	for y, line := range strings.Split(h.view(), "\n") {
		if r := []rune(line); strings.Contains(string(r[:min(len(r), 12)]), text) {
			return y
		}
	}
	h.t.Fatalf("%q is not in the sidebar:\n%s", text, h.view())
	return 0
}
