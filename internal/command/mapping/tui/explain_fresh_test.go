package tui

import (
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
