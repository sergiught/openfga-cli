package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

// q at a panel backs out one layer, as esc does; it quits only from the sidebar.
func TestQBacksOutOfAPanelAndQuitsFromTheSidebar(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.press("enter") // the rule's spoke
	h.press("q")
	h.run()
	if h.quit || h.w.overlay != nil || h.w.focus != shell.FocusPanel || h.w.stacks[paneRules].Depth() != 1 {
		t.Fatalf("q on the spoke: quit %v, asked %v, focus %d, depth %d; want the hub",
			h.quit, h.w.overlay != nil, h.w.focus, h.w.stacks[paneRules].Depth())
	}
	h.press("q")
	h.run()
	if h.quit || h.w.overlay != nil || h.w.focus != shell.FocusSidebar {
		t.Fatalf("q on the hub: quit %v, asked %v, focus %d; want the sidebar", h.quit, h.w.overlay != nil, h.w.focus)
	}
	h.press("q")
	h.run()
	if !h.quit {
		t.Fatal("q at the sidebar did not quit")
	}
}

func TestQAtTheSidebarAsksWhenDirty(t *testing.T) {
	h := freshWs(t, sampleDoc(memberAddedEvent()))
	h.press("q") // the panel: back to the sidebar, no prompt
	if h.w.overlay != nil || h.quit || h.w.focus != shell.FocusSidebar {
		t.Fatalf("q at a panel with unsaved edits: asked %v, quit %v, focus %d", h.w.overlay != nil, h.quit, h.w.focus)
	}
	h.press("q")
	if h.w.overlay == nil || h.quit {
		t.Fatalf("q at the sidebar with unsaved edits: asked %v, quit %v", h.w.overlay != nil, h.quit)
	}
}

func TestQIsTypedInAForm(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.press("enter", "enter") // the trigger form
	if _, ok := h.topOf(paneRules).(*triggerForm); !ok {
		t.Fatalf("top is %T, want the trigger form", h.topOf(paneRules))
	}
	h.press("q")
	if h.quit || h.w.overlay != nil || h.w.stacks[paneRules].Depth() != 3 {
		t.Fatalf("q in a form: quit %v, asked %v, depth %d; want it typed", h.quit, h.w.overlay != nil, h.w.stacks[paneRules].Depth())
	}
	if f := h.topOf(paneRules).(*triggerForm); !strings.Contains(strings.Join(f.form.Values(), "|"), "q") {
		t.Fatalf("the form did not get the q: %v", f.form.Values())
	}
}

func TestRulesHubKeysMatchWorkingKeys(t *testing.T) {
	h := loadedWs(t, twoRules)
	if keys := h.w.keys(); !slices.Contains(keys, "/ filter") {
		t.Fatalf("the hub keys %q lack / filter", keys)
	}
	h.press("/")
	if !h.topOf(paneRules).(*rulesHub).filtering() {
		t.Fatal("/ did not start a filter on the hub")
	}
	h.press("esc")
	// s is no key of the hub: ctrl+s saves.
	h.rename(0, "renamed")
	h.press("s")
	h.run()
	if !h.w.dirty {
		t.Fatal("s saved from the hub; ctrl+s is the save key")
	}
	if !strings.Contains(plain(h.w.helpBody(100, 200)), "/") {
		t.Fatal("the hub help does not mention /")
	}
}

func TestCheckPaneHintsAndHelp(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.press("2")
	h.press("enter")
	if keys := h.topOf(paneCheck).Keys(); !slices.ContainsFunc(keys, func(k string) bool { return strings.HasPrefix(k, "esc ") }) {
		t.Fatalf("the Check keys %q have no esc hint", keys)
	}
	_, text := h.topOf(paneCheck).(*checkView).help()
	for _, want := range []string{"m ", "/ "} {
		if !strings.Contains(text, want) {
			t.Errorf("the Check help lacks %q: %s", want, text)
		}
	}
}

func TestHelpScrollsByPageAndToTheEnds(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.resize(80, 24)
	h.press("?")
	top := h.view()
	if !strings.Contains(top, "↑↓ scroll") {
		t.Fatalf("the status row does not say the help scrolls:\n%s", top)
	}
	var seen []string
	for _, k := range []string{"pgdown", "end"} {
		h.press(k)
		v := h.view()
		if !h.w.help || v == top {
			t.Fatalf("%s: help %v; want it open and scrolled", k, h.w.help)
		}
		seen = append(seen, v)
	}
	for _, k := range []string{"pgup", "home", "g"} {
		h.press(k)
	}
	if h.view() != top {
		t.Fatalf("home did not return to the top:\n%s", h.view())
	}
	h.press("G")
	if h.view() != seen[1] {
		t.Fatalf("G is not end:\n%s", h.view())
	}
	if !h.w.help {
		t.Fatal("a scroll key closed the help")
	}
}

// One pgdn moves the rows that show text: the first and last visible rows can
// be "more" markers that hide a line, so a page of every visible row would skip
// the line under each marker.
func TestHelpPageStepIsTheVisibleRows(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.resize(80, 24)
	h.press("?")
	h.view()
	_, dh := h.w.sh.DialogSize()
	h.press("pgdown")
	if want := dh - 3; h.w.helpOff != want {
		t.Fatalf("pgdn moved the help to row %d; want %d (the rows that show text)", h.w.helpOff, want)
	}
}

func TestHelpCloseHintSameAsPlayground(t *testing.T) {
	const want = "esc close"
	h := loadedWs(t, twoRules)
	h.press("?")
	if keys := strings.Join(h.w.keys(), "|"); !strings.Contains(keys, want) {
		t.Errorf("status hint %q lacks %q", keys, want)
	}
	// The hint names one key; the others close the help too.
	for _, k := range []string{"esc", "?", "q", "enter"} {
		h.w.help = true
		h.press(k)
		if h.w.help {
			t.Errorf("%s left the help open", k)
		}
	}
}

// A hint left out of the status row is still a key, and ? still has it.
func TestQuietHintsStillWorkAndAreInTheHelp(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.resize(150, 42)
	for _, hint := range quietHints {
		assert.Contains(t, h.w.paneKeys(), hint)
		assert.NotContains(t, h.w.keys(), hint)
	}
	help := strings.Join(strings.Fields(plain(h.w.helpBody(100, 200))), " ")
	assert.Contains(t, help, "t tests")
	assert.Contains(t, help, "sidebar")

	h.press("t")
	assert.Equal(t, paneTests, h.w.active, "t did not open the rule's tests")
	h.press("1", "esc")
	assert.Equal(t, shell.FocusSidebar, h.w.focus, "esc did not reach the sidebar")
}
