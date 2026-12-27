package tui

import (
	"strings"
	"testing"
)

func TestATestShowsItsEventBesideTheExpectedTuples(t *testing.T) {
	h := loadedWs(t, explainSrc)
	for _, size := range [][2]int{{100, 30}, {60, 20}} {
		h.resize(size[0], size[1])
		h.press("3")
		if _, ok := h.w.stacks[paneTests].top().(*testEditor); !ok {
			h.press("enter")
		}
		v := h.view()
		for _, want := range []string{"organization:other", `"user_id": "alice"`} {
			if !strings.Contains(v, want) {
				t.Errorf("%v: the test editor lacks %q:\n%s", size, want, v)
			}
		}
	}
}

func TestAnExpectedTupleCanBeEdited(t *testing.T) {
	h := loadedWs(t, explainSrc)
	h.press("3", "enter", "down", "down")
	if v := h.view(); !strings.Contains(v, "edit") {
		t.Fatalf("no edit hint on the expected tuple:\n%s", v)
	}
	h.press("enter")
	if v := h.view(); !strings.Contains(v, "organization:other") {
		t.Fatalf("the form does not hold the tuple:\n%s", v)
	}
	h.press("tab", "tab", "end") // to the object
	h.press("backspace", "backspace", "backspace", "backspace", "backspace")
	h.typeText("acme")
	h.press("enter", "enter", "enter", "enter", "enter", "enter")
	got := h.w.doc.Tests[0].ExpectTuples
	if len(got) != 1 || got[0].Object != "organization:acme" || got[0].User != "user:alice" || got[0].Action != "" {
		t.Fatalf("expected tuples = %+v", got)
	}
}
