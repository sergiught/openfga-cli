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
		if strings.Contains(r, "Rules") && strings.Contains(r, "/ filter") {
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
	// The unsaved mark is not part of what gives way.
	h.w.dirty = true
	title = h.w.mainTitle()
	if !strings.HasPrefix(title, "● ") || !strings.HasSuffix(title, "Tuples") || lipgloss.Width(title) > editorWidth(mw) {
		t.Errorf("unsaved title %q in %d columns", title, editorWidth(mw))
	}
}

// Beside the preview the heading has one column, and a subtitle too long for it
// goes rather than take rows from the body. A form keeps its line: ? types a
// character there, so the line is the only help on screen.
func TestASubtitleTakesNoBodyRowBesideThePreview(t *testing.T) {
	d := identitiesDoc()
	d.Rules[0].Name = "organization.member.role.assigned"
	d.Rules[0].Filters = []mapping.TupleFilter{{Object: "organization:"}}
	h := freshWs(t, d)
	s := h.w.sess
	for _, tc := range []struct {
		name string
		c    component
		form bool
	}{
		{"rules", newRulesHub(s), false},
		{"rule", newRuleSpoke(s, Focus{}), false},
		{"action", newActionPick(s, Focus{}), false},
		{"variables", newVarList(s, Focus{}), false},
		{"iterator", newIterHub(s, Focus{}), false},
		{"filters", newFilterList(s, Focus{}), false},
		{"tuples", newTupleList(s, Focus{}), false},
		{"iterator tuples", newTupleList(s, Focus{InIter: true}), false},
		{"trigger", newTriggerForm(s, Focus{}), true},
		{"variable", newVarForm(s, Focus{}, -1), true},
		{"iterator form", newIterForm(s, Focus{}, 0), true},
		{"filter form", newFilterForm(s, Focus{}, 0), true},
		{"tuple form", newTupleForm(s, Focus{}, 0), true},
	} {
		h.w.stacks[paneRules] = OpenRules(s)
		st := h.w.stacks[paneRules]
		if tc.name != "rules" {
			st.push(tc.c)
		}
		if st.Typing() != tc.form {
			t.Fatalf("%s: typing = %v", tc.name, st.Typing())
		}
		_, sub := st.Heading()
		if sub == "" {
			t.Fatalf("%s: no subtitle, so nothing is tested", tc.name)
		}
		for _, width := range []int{104, 160, 80} {
			h.resize(width, 40)
			mw, _ := h.w.mainSize()
			if h.w.previewShown() != (width > 80) {
				t.Fatalf("%s at %d: preview shown = %v in %d columns", tc.name, width, h.w.previewShown(), mw)
			}
			column := mw
			if h.w.previewShown() {
				column = editorWidth(mw)
			}
			beside, _ := h.w.subtitle()
			head := plain(h.w.paneHead(paneRules, column))
			switch {
			case beside != "":
				if head != "" {
					t.Errorf("%s at %d: the line is on the heading and in the body: %q", tc.name, width, head)
				}
			case tc.form || !h.w.previewShown():
				want := sub
				// A list gives its explanation up rather than rows.
				if st.Filter() != nil {
					_, want, _ = strings.Cut(sub, "\n\n")
				}
				if flat(head) != flat(want) {
					t.Errorf("%s at %d: body head = %q, want %q", tc.name, width, head, want)
				}
			case head != "":
				t.Errorf("%s at %d: the body lost rows to %q", tc.name, width, head)
			}
		}
	}
}
