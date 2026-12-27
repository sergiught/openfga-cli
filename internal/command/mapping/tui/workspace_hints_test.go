package tui

import (
	"slices"
	"testing"

	"github.com/sergiught/openfga-cli/internal/mapping"
	"github.com/sergiught/openfga-cli/internal/ui/field"
	shell "github.com/sergiught/openfga-cli/internal/ui/shell"
)

func footerKeys(h *wsHarness) []string { return h.w.keys() }

func wantKeys(t *testing.T, label string, got []string, want ...string) {
	t.Helper()
	for _, k := range want {
		if !slices.Contains(got, k) {
			t.Errorf("%s: %q missing from %q", label, k, got)
		}
	}
}

func wantNoKeys(t *testing.T, label string, got []string, bad ...string) {
	t.Helper()
	for _, k := range bad {
		if slices.Contains(got, k) {
			t.Errorf("%s: %q must not be offered in %q", label, k, got)
		}
	}
}

func TestRulesFilterTypingFooter(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.press("/", "m")
	if !h.w.typing() {
		t.Fatal("fixture: / did not start the filter")
	}
	keys := footerKeys(h)
	wantKeys(t, "rules filter", keys, "↵ accept filter", "esc clear filter")
	wantNoKeys(t, "rules filter", keys, "? help", "esc quit", "d delete", "a add")
}

func TestTestsFilterTypingFooter(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.press("3", "/", "m")
	if !h.w.typing() || h.w.active != paneTests {
		t.Fatalf("fixture: typing %v, active %d", h.w.typing(), h.w.active)
	}
	keys := footerKeys(h)
	wantKeys(t, "tests filter", keys, "↵ accept filter", "esc clear filter")
	wantNoKeys(t, "tests filter", keys, "? help", "esc back", "d delete", "a add")
}

func TestCtrlTHintOnlyWhenItWorks(t *testing.T) {
	h := loadedWs(t, twoRules)
	// The preview's own header offers it, to press, and the palette lists it:
	// the status row does not.
	ctrlT := func() bool {
		h.view()
		_, drawn := h.w.sh.Regions().Find("key:ctrl+t")
		listed := slices.ContainsFunc(h.w.paneActions(), func(a action) bool { return a.key == "ctrl+t" })
		if drawn != listed {
			t.Errorf("ctrl+t drawn %v, in the palette %v", drawn, listed)
		}
		return drawn || listed
	}
	works := h.w.previewShown()
	if works {
		_, works = h.w.preview.Switch()
	}
	if !works {
		t.Fatal("fixture: the preview should have something to switch to on Rules")
	}
	if !ctrlT() {
		t.Error("Rules with a preview does not offer ctrl+t")
	}
	h.press("3")
	if ctrlT() {
		t.Error("Tests pane offers ctrl+t")
	}
	h.press("4")
	if ctrlT() {
		t.Error("Apply pane offers ctrl+t")
	}
	h.resize(80, 24) // no room for the preview
	h.press("1")
	if h.w.previewShown() {
		t.Fatal("fixture: the preview should be hidden at 80x24")
	}
	if ctrlT() {
		t.Error("Rules without a preview offers ctrl+t")
	}
}

func TestEscClearsAppliedFilterFirst(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.press("/")
	h.typeText("removed")
	h.press("enter")
	hub := topAsWs[*rulesHub](t, h)
	if !hub.list.FilterApplied() {
		t.Fatal("fixture: the filter is not applied")
	}
	wantKeys(t, "applied filter", footerKeys(h), "esc clear filter")
	h.press("esc")
	if h.w.focus != shell.FocusPanel || hub.list.FilterApplied() {
		t.Fatalf("first esc: focus %d, applied %v; want the filter cleared and the focus kept", h.w.focus, hub.list.FilterApplied())
	}
	wantNoKeys(t, "cleared filter", footerKeys(h), "esc clear filter")
	h.press("esc")
	if h.w.focus != shell.FocusSidebar {
		t.Fatalf("second esc: focus %d, want the sidebar", h.w.focus)
	}
}

func TestEscClearsAppliedFilterInDeeperLists(t *testing.T) {
	h := loadedWs(t, twoRules)
	openSelectedTuples(h)
	h.press("/")
	h.typeText("member")
	h.press("enter")
	l := topAsWs[*tupleList](t, h)
	if !l.list.FilterApplied() {
		t.Fatal("fixture: the filter is not applied")
	}
	h.press("esc")
	if _, ok := h.topOf(paneRules).(*tupleList); !ok || l.list.FilterApplied() {
		t.Fatalf("esc with a filter applied: top %T, applied %v; want the filter cleared in place", h.topOf(paneRules), l.list.FilterApplied())
	}
}

func TestNewLineHintOnlyOnMultiLineField(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.press("enter", "enter") // trigger form: Rule name (line), When (area)
	h.press("shift+tab")      // an existing rule opens in When
	f := topAsWs[*triggerForm](t, h)
	if f.form.FocusedIndex() != 0 {
		t.Fatalf("fixture: focus %d", f.form.FocusedIndex())
	}
	wantNoKeys(t, "name field", f.Keys(), "alt+↵ new line")
	h.press("tab")
	wantKeys(t, "when field", f.Keys(), "alt+↵ new line")

	// The variable, iterator and tuple forms follow the same rule per field.
	sess := h.w.sess
	r := sess.rule(0)
	r.Variables = append(r.Variables, mapping.Variable{Name: "org", Expr: "input.x"})
	areas := map[string]bool{"Expression": true, "Source (expression)": true, "When (optional)": true}
	vf, itf, tf := newVarForm(sess, Focus{Rule: 0}, 0), newIterForm(sess, Focus{Rule: 0}, 0), newTupleForm(sess, Focus{Rule: 0}, 0)
	for name, c := range map[string]struct {
		form *field.Form
		keys func() []string
	}{"var": {vf.form, vf.Keys}, "iter": {itf.form, itf.Keys}, "tuple": {tf.form, tf.Keys}} {
		for i := 0; i < 8; i++ {
			label := c.form.FocusedLabel()
			if got := slices.Contains(c.keys(), "alt+↵ new line"); got != areas[label] {
				t.Errorf("%s form, field %q: new-line hint %v, multi-line %v", name, label, got, areas[label])
			}
			c.form.Update(wsKey("tab"))
		}
	}
}

func TestEmptyListsOfferOnlyAdd(t *testing.T) {
	h := loadedWs(t, twoRules)
	h.press("enter", "down", "down", "enter")
	vars := topAsWs[*varList](t, h)
	wantKeys(t, "empty variables", vars.Keys(), "a add", "esc back", "? help")
	wantNoKeys(t, "empty variables", vars.Keys(), "↵ edit", "d delete")
	h.press("esc", "down", "down", "enter")
	fl := topAsWs[*filterList](t, h)
	wantKeys(t, "empty filters", fl.Keys(), "a add", "esc back", "? help")
	wantNoKeys(t, "empty filters", fl.Keys(), "↵ edit", "d delete")
	h.press("esc", "up", "up", "up", "up", "up", "up")
	// A rule with no tuples at all.
	h2 := loadedWs(t, "version: \"1\"\nrules:\n  - name: r\n    when: input.type == \"x\"\n")
	h2.press("enter", "down", "down", "down", "down", "down", "enter")
	tl := topAsWs[*tupleList](t, h2)
	wantKeys(t, "empty tuples", tl.Keys(), "a add", "esc back", "? help")
	wantNoKeys(t, "empty tuples", tl.Keys(), "↵ edit", "d delete")
}

func TestMappingFootersSayHelp(t *testing.T) {
	h := loadedWs(t, twoRules)
	check := func(label string) {
		t.Helper()
		keys := footerKeys(h)
		if h.w.typing() {
			return
		}
		wantKeys(t, label, keys, "? help")
		wantNoKeys(t, label, keys, "? more")
	}
	check("rules hub")
	h.press("enter")
	check("spoke")
	h.press("down", "down", "enter")
	check("variables")
	h.press("esc", "down", "down", "enter")
	check("filters")
	h.press("esc", "esc", "2")
	check("check")
	h.press("3")
	check("tests")
	h.press("4")
	check("apply")
}

func topAsWs[T component](t *testing.T, h *wsHarness) T {
	t.Helper()
	c, ok := h.topOf(h.w.active).(T)
	if !ok {
		t.Fatalf("top is %T", h.topOf(h.w.active))
	}
	return c
}
