package tui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/sergiught/openfga-cli/internal/mapping"
)

// esc on "Name the file" goes back one step, to the recipe the user accepted,
// and the rule the recipe added is not kept.
func TestNameFileEscReturnsToPreview(t *testing.T) {
	h := newStartHarness(t, nil)
	h.choose("New from Auth0 events")
	h.press("enter", "/")
	h.typeText("user.created")
	h.press("enter", "enter", "enter")
	if _, ok := h.s.st.top().(*nameFile); !ok {
		t.Fatalf("top is %T, want the file name", h.s.st.top())
	}
	h.press("esc")
	if _, ok := h.s.st.top().(*recipeView); !ok {
		t.Fatalf("after esc top is %T, want the event preview", h.s.st.top())
	}
	if n := len(h.s.st.items[0].(*start).s.Doc.Rules); n != 0 {
		t.Fatalf("%d rules kept while back on the preview", n)
	}
	if !strings.Contains(h.view(), "Pick an event") {
		t.Fatalf("breadcrumb lost the pick:\n%s", h.view())
	}
	// The preview still works: accept again, name, and finish.
	h.press("enter", "enter")
	if h.s.chosen == nil || len(h.s.chosen.doc.Rules) == 0 {
		t.Fatalf("chosen = %+v", h.s.chosen)
	}
}

func TestFileNameMustBeYAML(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, nil, nil, func(s *Session) component { return newNameFile(s, dir) })
	h.typeText("??1")
	h.press("enter")
	if h.closed {
		t.Fatal("mapping.yaml??1 was accepted")
	}
	if v := plain(h.view(60, 10)); !strings.Contains(v, "name must end in .yaml or .yml") {
		t.Fatalf("no inline refusal:\n%s", v)
	}
	h.press("ctrl+a", "ctrl+k")
	h.typeText("ok.yml")
	h.press("enter")
	if !h.closed {
		t.Fatal("ok.yml was refused")
	}
}

// A fresh file is dirty and unnamed rules are problems. On the Check pane the
// count is the pane's own, so the left side of the status row does not repeat
// it, and the row does not cut one copy.
func TestProblemCountShownOnce(t *testing.T) {
	h := freshWs(t, &mapping.Document{Rules: []mapping.Rule{{}, {}}})
	h.resize(60, 16)
	h.w.show(paneCheck)
	rows := strings.Split(h.view(), "\n")
	var status string
	for _, r := range rows {
		if strings.Contains(r, "unsaved") || strings.Contains(r, "problem") {
			status += r + "\n"
		}
	}
	if n := len(regexp.MustCompile(`\d+ p`).FindAllString(status, -1)); n > 1 {
		t.Fatalf("%d mentions of the problem count:\n%s", n, h.view())
	}
	if strings.Contains(status, "p…") {
		t.Fatalf("a copy was cut:\n%s", status)
	}
}

// A blank mapping has done nothing wrong yet: it opens with no problems and no
// marks, and they appear with the first edit.
func TestBlankMappingStartsWithoutProblems(t *testing.T) {
	h := freshWs(t, &mapping.Document{Rules: []mapping.Rule{{}}})
	v := h.view()
	if strings.Contains(v, "problem") || strings.Contains(v, "✗") {
		t.Fatalf("a blank mapping opens with problems:\n%s", v)
	}
	if len(h.w.findings) != 0 {
		t.Fatalf("findings = %v", h.w.findings)
	}
	// Visiting Check is asking for the problems.
	h.w.show(paneCheck)
	if len(h.w.findings) == 0 {
		t.Fatal("the Check pane shows no problems for an unnamed rule")
	}
}
