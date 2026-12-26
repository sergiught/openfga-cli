package tui

import "testing"

// A click leaves a find with no hit, as any other find.
func TestAClickLeavesAFindWithNoHit(t *testing.T) {
	h := narrowWs(t)
	list := func() *rulesHub { return h.w.stacks[paneRules].top().(*rulesHub) }
	h.press("/")
	h.typeText("zzq")
	list().list.ResyncFilter()
	h.clickID("nav:2")
	if h.w.stacks[paneRules].FilterTyping() {
		t.Errorf("still typing %q behind the pane clicked", list().list.Model.FilterValue())
	}
}
