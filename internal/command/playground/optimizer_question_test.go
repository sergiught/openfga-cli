package playground

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// ctrl+c over the Write dialog asks in front of it: what is read is what the
// keys and the pointer answer, and Cancel returns to the dialog.
func TestOptimizer_QuitQuestionCoversTheWriteDialog(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {40, 10}} {
		m := sized(t, review(t, referenceDSL(t)).(Model), size[0], size[1])
		m = feed(t, m, key("a"))
		m = feed(t, m, key("w"))
		if !m.opt.dialog {
			t.Fatalf("%v: no write dialog", size)
		}
		before := seen(m)

		asked := feed(t, m, key("ctrl+c"))
		out := seen(asked)
		if !strings.Contains(out, "Quit and lose") || strings.Contains(out, "Write optimized model?") {
			t.Fatalf("%v: the question is not what is drawn:\n%s", size, out)
		}
		back := clickID(t, asked, "type:esc")
		if back.confirm != nil || seen(back) != before {
			t.Errorf("%v: Cancel did not bring the dialog back:\n%s", size, seen(back))
		}
		x, y := regionAt(t, asked, "type:y")
		asked.guard = m.guard
		_, cmd := asked.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if cmd == nil {
			t.Errorf("%v: a press on Quit did nothing", size)
		}
	}
}

// A palette row that does more than change section asks before it does any of
// it: Cancel leaves all as it was, Discard lands where the row said.
func TestOptimizer_PaletteRowsAskBeforeActing(t *testing.T) {
	t.Parallel()
	accepted := func(t *testing.T) Model {
		m := review(t, referenceDSL(t)).(Model)
		m = feed(t, m, key("a"))
		m.tuples = []openfga.Tuple{{Key: openfga.TupleKey{User: "user:anne", Relation: "owner", Object: "document:1"}}}
		return m
	}
	rows := map[string]func(Model) []paletteCmd{
		"Run a check":    (Model).paletteCommands,
		"List objects":   (Model).paletteCommands,
		"List users":     (Model).paletteCommands,
		"List relations": (Model).paletteCommands,
		"user:anne":      (Model).tupleCommands,
	}
	for title, cmds := range rows {
		m := accepted(t)
		var row paletteCmd
		for _, c := range cmds(m) {
			if strings.HasPrefix(c.title, title) {
				row = c
			}
		}
		if row.run == nil {
			t.Fatalf("no palette row %q", title)
		}
		m.tuplesList.Model.SetFilterText("zzz")
		nm, _ := row.run(m)
		asked := nm.(Model)
		if asked.confirm == nil || asked.editing || !asked.tuplesList.FilterApplied() {
			t.Errorf("%s: acted before the answer: confirm=%v editing=%v", title, asked.confirm != nil, asked.editing)
			continue
		}
		no := feed(t, asked, key("n"))
		if no.section != secModel || no.editing || no.opt.view != optReview || !no.tuplesList.FilterApplied() {
			t.Errorf("%s: Cancel left section=%v editing=%v view=%v", title, no.section, no.editing, no.opt.view)
		}
		yes := feed(t, asked, key("y"))
		switch {
		case title == "user:anne":
			if yes.section != secTuples || yes.tuplesList.FilterApplied() {
				t.Errorf("%s: Discard landed in %v", title, yes.section)
			}
		case yes.section != secQuery || !yes.editing || yes.qmode != slices.Index([]string{"Run a check", "List objects", "List users", "List relations"}, title):
			t.Errorf("%s: Discard landed in %v editing=%v mode=%d", title, yes.section, yes.editing, yes.qmode)
		}
	}
}

// Cancel after a sidebar digit or click gives the focus back to the sidebar.
func TestOptimizer_CancelKeepsTheSidebarFocus(t *testing.T) {
	t.Parallel()
	for name, act := range map[string]func(*testing.T, Model) Model{
		"digit": func(t *testing.T, m Model) Model { return feed(t, m, key("4")) },
		"click": func(t *testing.T, m Model) Model { return clickID(t, m, "nav:3") },
	} {
		m := sized(t, review(t, referenceDSL(t)).(Model), 100, 30)
		m = feed(t, m, key("a"))
		m.focus = shell.FocusSidebar
		asked := act(t, m)
		if asked.confirm == nil {
			t.Fatalf("%s: no question", name)
		}
		no := feed(t, asked, key("n"))
		if no.focus != shell.FocusSidebar || no.section != secModel || len(no.opt.accepted) != 4 {
			t.Errorf("%s: after Cancel focus=%v section=%v", name, no.focus, no.section)
		}
		yes := feed(t, asked, key("y"))
		if yes.focus != shell.FocusPanel || yes.section == secModel {
			t.Errorf("%s: after Discard focus=%v section=%v", name, yes.focus, yes.section)
		}
	}
}

// The advice card keeps its finding and the reason behind it apart.
func TestOptimizer_AdviceCardHeadsTheReason(t *testing.T) {
	t.Parallel()
	m := sized(t, review(t, adviceOnlyDSL).(Model), 140, 40)
	m = feed(t, m, key("down"))
	out := seen(m)
	at := strings.Index(out, "why it costs")
	if at < 0 || at > strings.Index(out, "Exclusion present") {
		t.Errorf("no heading over the reason:\n%s", out)
	}
}

// A late reply that takes the review's store away says what went with it.
func TestOptimizer_StoreDeletedUnderTheReviewIsSaid(t *testing.T) {
	t.Parallel()
	m := review(t, referenceDSL(t)).(Model)
	m = feed(t, m, key("a"))
	m.storeDeleteGen++
	m = feed(t, m, storeDeletedMsg{origin: m.mutationOrigin("", "", m.storeDeleteGen), id: m.storeID})
	out := strings.Join(strings.Fields(strings.NewReplacer("│", " ", "┃", " ").Replace(seen(m))), " ")
	if m.opt.view == optReview || !strings.Contains(out, "accepted rewrites were dropped") {
		t.Errorf("view=%v:\n%s", m.opt.view, seen(m))
	}
}

// So does a store that somebody else deleted.
func TestOptimizer_StoreGoneUnderTheReviewIsSaid(t *testing.T) {
	t.Parallel()
	m := feed(t, review(t, referenceDSL(t)).(Model), key("a"))
	m.loseStore()
	out := strings.Join(strings.Fields(strings.NewReplacer("│", " ", "┃", " ").Replace(seen(m))), " ")
	for _, want := range []string{"accepted rewrites were dropped", "This store is gone from the server"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, seen(m))
		}
	}
}

// The question on the way changes nothing about where a digit lands: Tuple
// Queries opens typing.
func TestOptimizer_DiscardForTupleQueriesOpensTyping(t *testing.T) {
	t.Parallel()
	m := feed(t, review(t, referenceDSL(t)).(Model), key("a"))
	m.focus = shell.FocusPanel
	m = feed(t, feed(t, m, key("6")), key("y"))
	if m.section != secQuery || !m.editing {
		t.Errorf("section=%v editing=%v", m.section, m.editing)
	}
}
