package tui

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestANewItemSaysWhatToTypeBeforeItsErrors(t *testing.T) {
	for _, tc := range []struct {
		part      int
		say, edit string
	}{
		{2, "Type a name, then an expression", "v"},
		{4, "Type the object", "v"},
		{5, "Type a user, a relation and an object", "v"},
	} {
		h := loadedWs(t, explainSrc)
		h.resize(150, 40)
		openPart(h, tc.part)
		h.press("a")
		h.run()
		h.settleDebounce()
		v := spaced(h.view())
		if !strings.Contains(v, tc.say) || strings.Contains(v, "is required") || strings.Contains(v, "token EOF") || strings.Contains(v, "must be set") {
			t.Errorf("part %d: the new item does not start with %q alone:\n%s", tc.part, tc.say, h.view())
		}
		h.typeText(tc.edit)
		h.settleDebounce()
		if v := spaced(h.view()); strings.Contains(v, tc.say) {
			t.Errorf("part %d: the sentence stays once the item was edited:\n%s", tc.part, h.view())
		}
	}
}

// esc drops an item nothing was typed into, so it is not a problem of the file.
func TestANewEmptyItemIsNotCountedAsAProblem(t *testing.T) {
	counts := regexp.MustCompile(`\d+ problems?|✗ \d+`)
	for _, part := range []int{2, 4, 5} {
		h := loadedWs(t, explainSrc)
		h.resize(150, 40)
		openPart(h, part)
		before := counts.FindAllString(spaced(h.view()), -1)
		h.press("a")
		h.run()
		h.settleDebounce()
		if now := counts.FindAllString(spaced(h.view()), -1); !slices.Equal(before, now) {
			t.Errorf("part %d: counted %v before the new item and %v with it:\n%s", part, before, now, h.view())
		}
		h.typeText("v")
		h.settleDebounce()
		if now := counts.FindAllString(spaced(h.view()), -1); slices.Equal(before, now) {
			t.Errorf("part %d: an item typed into is not counted: %v:\n%s", part, now, h.view())
		}
	}
	// What a save writes into the file is counted, typed into or not.
	for _, part := range []int{2, 4, 5} {
		h := loadedWs(t, explainSrc)
		h.resize(150, 40)
		openPart(h, part)
		before := counts.FindAllString(spaced(h.view()), -1)
		h.press("a")
		h.run()
		h.press("ctrl+s")
		h.run()
		h.settleDebounce()
		if h.w.dirty {
			t.Fatalf("part %d: not saved:\n%s", part, h.view())
		}
		if now := counts.FindAllString(spaced(h.view()), -1); slices.Equal(before, now) {
			t.Errorf("part %d: the saved item is not counted: %v:\n%s", part, now, h.view())
		}
	}
}
