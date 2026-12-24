package tui

import (
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/mapping/auth0"
)

func TestNoPaneSubtitleEndsWithAFullStop(t *testing.T) {
	d := identitiesDoc()
	d.Rules[0].Filters = []mapping.TupleFilter{{Object: "organization:"}}
	d.Rules = append(d.Rules, mapping.Rule{Name: "bare"})
	s := NewSession(t.Context(), d, nil)
	broken := newTestList(s, Focus{})
	broken.res.Compiled = false
	for name, c := range map[string]headed{
		"paste":           &applyPaste{},
		"event pick":      &eventPick{},
		"event paste":     &eventPaste{},
		"event file":      &eventFile{},
		"filters":         newFilterList(s, Focus{}),
		"no filters":      newFilterList(s, Focus{Rule: 1}),
		"filter form":     &filterForm{},
		"iterator":        &iterHub{},
		"iterator form":   &iterForm{},
		"name file":       &nameFile{},
		"path pick":       &pathPicker{},
		"rule":            &ruleSpoke{s: s},
		"action":          &actionPick{},
		"rules":           &rulesHub{},
		"start":           &start{},
		"test name":       &testNameForm{},
		"expected tuple":  &expectForm{},
		"trigger":         &triggerForm{},
		"tuple form":      &tupleForm{},
		"tuples":          newTupleList(s, Focus{}),
		"iterator tuples": newTupleList(s, Focus{InIter: true}),
		"variables":       &varList{},
		"variable":        &varForm{},
		"recipe":          &recipeView{},
		"mapping recipe":  &recipeView{e: auth0.Catalog()[0]},
		"tests":           newTestList(s, Focus{}),
		"tests not run":   broken,
	} {
		_, sub := c.heading()
		for _, part := range strings.Split(sub, "\n") {
			if strings.HasSuffix(part, ".") || strings.Contains(part, ". ") {
				t.Errorf("%s: %q has a full stop", name, sub)
			}
		}
	}
	res := runTests(t.Context(), d, nil)
	for _, v := range []string{res.verdict("none"), TestResults{}.verdict("none"), notRun} {
		if strings.HasSuffix(v, ".") {
			t.Errorf("verdict %q has a full stop", v)
		}
	}
}

// With room for the preview, its title is on the heading line beside the
// pane's, and its file starts on the first body row.
func TestThePreviewIsTitledOnTheHeadingLine(t *testing.T) {
	h := freshWs(t, recipeDoc(t, "organization.member.added"))
	h.resize(160, 40)
	rows := strings.Split(plain(h.w.View()), "\n")
	at := -1
	for i, r := range rows {
		if strings.Contains(r, "Rules  Each rule") {
			at = i
			break
		}
	}
	if at < 0 {
		t.Fatalf("no heading row:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[at], "mapping.yaml") || !strings.Contains(rows[at], "ctrl+t input payload") {
		t.Errorf("the preview's title and switch are not on the heading row: %q", rows[at])
	}
	if !strings.Contains(rows[at+2], "version:") {
		t.Errorf("the file does not start on the first body row: %q", rows[at+2])
	}
}

// The list's heading has only its own column beside the preview, so a long
// breadcrumb gives way from the front and keeps where the user is.
func TestALongBreadcrumbBesideThePreviewKeepsTheCurrentHop(t *testing.T) {
	d := recipeDoc(t, "organization.member.added")
	d.Rules[0].Name = "organization.member.role.assigned.and.more"
	h := freshWs(t, d)
	h.resize(104, 40)
	h.press("enter", "down", "down", "down", "down", "down", "enter")
	title := h.w.mainTitle()
	mw, _ := h.w.mainSize()
	if !h.w.previewShown() {
		t.Fatal("no preview, so nothing is tested")
	}
	if !strings.HasSuffix(title, "Tuples") || lipgloss.Width(title) > editorWidth(mw) {
		t.Errorf("title %q in %d columns", title, editorWidth(mw))
	}
}
