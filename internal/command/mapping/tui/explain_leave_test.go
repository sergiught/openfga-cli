package tui

import (
	"strings"
	"testing"
)

func TestAPressOnRulesLeavesAFormThatKeepsAsItIsTyped(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(h *wsHarness)
	}{
		{"trigger", func(h *wsHarness) { openPart(h, 0) }},
		{"variable", func(h *wsHarness) { openPart(h, 2); h.press("a") }},
		{"iterator", func(h *wsHarness) { openPart(h, 3); h.press("enter") }},
		{"filter", func(h *wsHarness) { openPart(h, 4); h.press("a") }},
		{"tuple", func(h *wsHarness) { openPart(h, 5); h.press("enter") }},
	} {
		for _, text := range []string{"Rules ›", "Rules"} {
			h := loadedWs(t, explainSrc)
			h.resize(140, 40)
			tc.open(h)
			if st := h.w.stacks[paneRules]; !st.Typing() || formOf(st.top()) == nil {
				t.Fatalf("%s: not in a form:\n%s", tc.name, h.view())
			}
			if text == "Rules" {
				h.click(2, cellOfRow(h, text))
			} else {
				h.clickText(text)
			}
			if h.w.stacks[paneRules].Depth() != 1 {
				t.Errorf("%s: a press on %q did not leave the form:\n%s", tc.name, text, h.view())
			}
		}
	}
}

func TestAPressThatWouldDropWhatWasTypedSaysHowToLeave(t *testing.T) {
	for name, keys := range map[string][]string{
		"expected tuple": {"3", "enter", "a"},
		"test name":      {"3", "enter", "enter"},
	} {
		h := loadedWs(t, explainSrc)
		h.resize(140, 40)
		h.press(keys...)
		h.typeText("x")
		depth := h.w.stacks[paneTests].Depth()
		h.clickText("Tests ›")
		if h.w.stacks[paneTests].Depth() != depth {
			t.Errorf("%s: the press dropped the form:\n%s", name, h.view())
		}
		if v := spaced(h.view()); !strings.Contains(v, "leaves this form first, and what you typed") {
			t.Errorf("%s: nothing says how to leave:\n%s", name, h.view())
		}
	}
}

func TestAPressOnRulesPutsAwayThePreviewOverIt(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {60, 20}} {
		h := loadedWs(t, explainSrc)
		h.resize(size[0], size[1])
		h.press("enter", "v")
		if !h.w.covered() {
			t.Fatalf("%v: the preview is not over the list:\n%s", size, h.view())
		}
		h.clickID("nav:0")
		if h.w.covered() {
			t.Errorf("%v: Rules left the preview up:\n%s", size, h.view())
		}
	}
}
