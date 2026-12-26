package playground

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

func queryModeModel(t *testing.T) Model {
	t.Helper()
	m := newTestModel()
	m, _ = m.Update(key("6"))
	m, _ = m.Update(key("esc")) // at rest
	return m.(Model)
}

// The mode in use is the filled label, in every layout; under the mono theme,
// which has no colours to fill with, it is reversed.
func TestQueryModeInUseIsFilled(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	for _, name := range []string{theme.Default().Name, "mono"} {
		th, _ := theme.Get(name)
		style.Apply(th)
		for _, width := range []int{140, 100, 44} {
			for i, mode := range queryModes {
				m := atSize(t, width, 34)
				m.setQueryMode(i)
				strip := strings.Split(m.queryBody(), "\n")[0]
				for _, other := range queryModes {
					if got := strings.Contains(strip, style.Badge(" "+other+" ", style.Primary)); got != (other == mode) {
						t.Errorf("%s, %d columns, %s in use: %s filled = %v", name, width, mode, other, got)
					}
				}
			}
		}
	}
}

// Over stacked fields, the first tab drawn starts in the column of the field
// labels and its name in the column of what is typed, both a cell further in
// where the narrow strip's cue comes first.
func TestQueryModeStripAlignedWithFields(t *testing.T) {
	column := func(row, text string) int {
		before, _, found := strings.Cut(row, text)
		if !found {
			return -1
		}
		return lipgloss.Width(before)
	}
	for _, size := range [][2]int{{89, 34}, {80, 24}, {76, 24}, {60, 16}} {
		for i, mode := range queryModes {
			m := atSize(t, size[0], size[1])
			m.setQueryMode(i)
			m.qform.SetValues([]string{"user:anne"})
			body, top := m.queryLayout()
			rows := strings.Split(ansi.Strip(body), "\n")
			first, cue := queryModes[0], 0
			if m.queryStripNarrow() {
				first, cue = mode, 1
			}
			name, label, input := column(rows[0], first), column(rows[top], "User"), column(rows[top+1], "user:anne")
			// Two cells of fill stand before a tab's name.
			if name < 0 || name != label+2+cue || input != label+2 {
				t.Errorf("%dx%d %s: name at %d, label at %d, input at %d", size[0], size[1], mode, name, label, input)
			}
		}
	}
}

// Clicking the first and last column of each drawn tab selects that mode. The
// tabs touch, so the next column is the next one's, and past the last is nothing.
func TestQueryModeChipClickMatchesStrip(t *testing.T) {
	base := queryModeModel(t)
	strip := strings.Split(ansi.Strip(base.queryBody()), "\n")[0]
	bx, by := base.sh.MainBodyOrigin()
	click := func(col int) int {
		m := base
		m.qmode = 1
		return clickAt(m, bx+col, by).qmode
	}
	for i, name := range queryModes {
		label := "  " + name + "  " // as wide as its fill
		start := strings.Index(strip, label)
		if start < 0 {
			t.Fatalf("mode %q not drawn in %q", name, strip)
		}
		for _, col := range []int{start, start + len(label) - 1} {
			if got := click(col); got != i {
				t.Errorf("click col %d on %q selected mode %d, want %d", col, name, got, i)
			}
		}
		want := i + 1
		if want == len(queryModes) {
			want = 1 // the mode already in use
		}
		if got := click(start + len(label)); got != want {
			t.Errorf("click just after %q selected mode %d, want %d", name, got, want)
		}
	}
}

// In the narrow strip the cues either side of the label switch modes, and the
// label, its fill included, is the mode already in use.
func TestNarrowQueryStripClicksMatchWhatIsDrawn(t *testing.T) {
	base := atSize(t, 44, 34)
	base.setQueryMode(1)
	bx, by := base.sh.MainBodyOrigin()
	fill := len("  " + queryModes[1] + "  ")
	for col, want := range map[int]int{0: 0, 1: 1, fill: 1, fill + 1: 2} {
		if got := clickAt(base, bx+col, by).qmode; got != want {
			t.Errorf("click col %d of %q selected mode %d, want %d", col, strings.Split(ansi.Strip(base.queryBody()), "\n")[0], got, want)
		}
	}
}

func TestTabSwitchesModeOnceTheFieldsLetGo(t *testing.T) {
	m := queryModeModel(t)
	press := func(k string) {
		nm, _ := m.Update(key(k))
		m = nm.(Model)
	}
	press("enter")
	for _, r := range "user:anne" {
		press(string(r))
	}
	press("esc")
	press("tab")
	if m.editing || queryModes[m.qmode] != "list-objects" {
		t.Fatalf("tab: editing=%v mode=%s", m.editing, queryModes[m.qmode])
	}
	// User was focused in check; it is the first field in list-objects too.
	if m.qform.FocusedLabel() != "User" || m.qform.FocusedIndex() != 0 {
		t.Fatalf("focus = %d (%s), want User at 0", m.qform.FocusedIndex(), m.qform.FocusedLabel())
	}
	if got := m.qform.Values(); got[0] != "user:anne" {
		t.Fatalf("User (field 0 in list-objects) = %q, want user:anne", got)
	}
	press("shift+tab")
	if queryModes[m.qmode] != "check" {
		t.Fatalf("mode = %s, want check", queryModes[m.qmode])
	}
	m.setQueryMode(len(queryModes) - 1)
	press("tab")
	if queryModes[m.qmode] != "check" {
		t.Fatalf("tab from last mode = %s, want wrap to check", queryModes[m.qmode])
	}
}

// browseKey is m after k, pressed with the fields let go, then back in them.
func browseKey(m Model, k string) Model {
	for _, k := range []string{"esc", k, "enter"} {
		nm, _ := m.Update(key(k))
		m = nm.(Model)
	}
	return m
}

func TestQueryTabSwitchesModeOutsideEditing(t *testing.T) {
	m := queryModeModel(t)
	m.focus = 1
	nm, _ := m.handleSectionKey("tab", key("tab"))
	got := nm.(Model)
	if got.editing {
		t.Fatal("tab must not start editing")
	}
	// Same through the full Update path with panel focus.
	p := queryModeModel(t)
	p.focus = shell.FocusPanel
	p.editing = false
	nm, _ = p.Update(key("tab"))
	if g := nm.(Model); g.editing || queryModes[g.qmode] != "list-objects" {
		t.Fatalf("Update tab: editing=%v mode=%s", g.editing, queryModes[g.qmode])
	}
	if queryModes[got.qmode] != "list-objects" {
		t.Fatalf("mode = %s, want list-objects", queryModes[got.qmode])
	}
}

func TestQueryArrowsMoveFieldsWhileEditing(t *testing.T) {
	m := queryModeModel(t)
	nm, _ := m.Update(key("enter"))
	m = nm.(Model)
	before := m.qform.FocusedIndex()
	nm, _ = m.Update(key("down"))
	m = nm.(Model)
	if m.qform.FocusedIndex() != before+1 {
		t.Fatalf("down: focus %d -> %d", before, m.qform.FocusedIndex())
	}
}

func TestQueryCtrlWShowsWhyWhileEditing(t *testing.T) {
	m := queryModeModel(t)
	m.editing = true
	m.hasResult = true
	m.result = queryResultMsg{badge: true, mode: "check", vals: [3]string{"user:a", "viewer", "document:r"}}
	_, cmd := m.handleQueryForm(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+w should open the resolution flow")
	}
	nm, _ := m.handleQueryForm(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if !nm.(Model).editing {
		t.Fatal("ctrl+r must no longer open the resolution flow")
	}
}

// Switching mode across the n=3 / n=2 boundary keeps the toggle and the
// context fields focused, not whatever lands on the same raw index.
func TestQueryModeSwitchKeepsFocusedControl(t *testing.T) {
	m := queryModeModel(t)
	nm, _ := m.Update(key("enter"))
	m = nm.(Model)
	m.setQueryMode(3) // list-relations: toggle at 2
	m.qform.FocusIndex(2)
	press := func(k string) {
		nm, _ := m.Update(key(k))
		m = nm.(Model)
	}
	mode := func(k string) { m = browseKey(m, k) }
	mode("shift+tab") // list-users: toggle at 3
	mode("shift+tab") // list-objects
	mode("shift+tab") // check
	if got := m.qform.FocusedLabel(); got == "Object" || m.qform.FocusedIndex() != 3 {
		t.Fatalf("toggle lost: index %d label %q", m.qform.FocusedIndex(), got)
	}
	mode("tab") // list-objects
	mode("tab") // list-users
	mode("tab") // list-relations
	if m.qform.FocusedIndex() != 2 {
		t.Fatalf("toggle in list-relations = %d, want 2", m.qform.FocusedIndex())
	}

	// With context on, Context JSON stays focused.
	press(" ") // flip the toggle on (rebuilds, stays on the toggle)
	if !m.qShowContext || m.qform.FocusedIndex() != 2 {
		t.Fatalf("context on=%v focus=%d, want on and toggle", m.qShowContext, m.qform.FocusedIndex())
	}
	press("down") // Context JSON (index 3 in list-relations)
	label := m.qform.FocusedLabel()
	mode("shift+tab") // list-users: JSON at 4
	if m.qform.FocusedLabel() != label || m.qform.FocusedIndex() != 4 {
		t.Fatalf("context JSON lost: index %d label %q, want %q", m.qform.FocusedIndex(), m.qform.FocusedLabel(), label)
	}
	mode("tab")
	if m.qform.FocusedLabel() != label || m.qform.FocusedIndex() != 3 {
		t.Fatalf("context JSON lost back: index %d label %q", m.qform.FocusedIndex(), m.qform.FocusedLabel())
	}
}

// Each mode keeps its own last result: leaving a mode and coming back shows it
// again, and ctrl+w / w explain it when it was a check.
func TestQueryResultKeptPerMode(t *testing.T) {
	m := queryModeModel(t)
	vals := [3]string{"user:anne", "viewer", "document:roadmap"}
	m.qform.SetValues(vals[:])
	nm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", vals: vals})
	m = nm.(Model)
	if !m.hasResult {
		t.Fatal("the check result should show")
	}
	m.cycleQueryMode(1) // list-objects: nothing run there yet
	if m.hasResult {
		t.Fatal("list-objects has no result of its own, so none should show")
	}
	nm, _ = m.Update(queryResultMsg{mode: "list-objects", lines: []string{"document:a"}, vals: [3]string{"user:anne", "viewer", "document"}})
	m = nm.(Model)
	if !m.hasResult || m.result.mode != "list-objects" {
		t.Fatalf("list-objects result should show, got hasResult=%v mode=%q", m.hasResult, m.result.mode)
	}
	m.cycleQueryMode(-1) // back to check
	if !m.hasResult || m.result.mode != "check" || m.result.vals != vals {
		t.Fatalf("the check result should come back, got hasResult=%v %+v", m.hasResult, m.result)
	}
	m.editing = true
	before := m.resGen
	nm, cmd := m.Update(key("ctrl+w"))
	if nm.(Model).resGen == before || cmd == nil {
		t.Fatal("ctrl+w should open the tree for the restored check result")
	}
	m.cycleQueryMode(1)
	m.cycleQueryMode(-1)
	if m.result.mode != "check" {
		t.Fatalf("switching away and back lost the check result: %+v", m.result)
	}
}

// A result that lands for a mode the user has already left is kept for that
// mode and does not replace what the current mode shows.
func TestQueryResultForOtherModeDoesNotReplaceCurrent(t *testing.T) {
	m := queryModeModel(t)
	m.cycleQueryMode(1) // list-objects
	nm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{"u", "r", "o"}})
	m = nm.(Model)
	if m.hasResult {
		t.Fatalf("a check result must not show under list-objects: %+v", m.result)
	}
	m.cycleQueryMode(-1)
	if !m.hasResult || m.result.mode != "check" {
		t.Fatalf("the check result should be waiting in check mode, got %v %+v", m.hasResult, m.result)
	}
}

// The focused input follows its label across a mode switch; the offset
// remap is only the fallback.
func TestQueryModeSwitchFocusFollowsLabel(t *testing.T) {
	m := queryModeModel(t)
	nm, _ := m.Update(key("enter"))
	m = nm.(Model)
	mode := func(k string) { m = browseKey(m, k) }
	m.qform.FocusIndex(2) // check: Object
	mode("tab")           // list-objects: User, Relation, Object type
	// Object has no twin here, so the index remap keeps field 2.
	if got := m.qform.FocusedLabel(); got != "Object type" || m.qform.FocusedIndex() != 2 {
		t.Fatalf("no twin label: focus = %d (%s), want Object type at 2", m.qform.FocusedIndex(), got)
	}
	mode("tab")           // list-users: User type, Relation, Object
	m.qform.FocusIndex(2) // Object
	mode("tab")           // list-relations: User, Object
	if got := m.qform.FocusedLabel(); got != "Object" || m.qform.FocusedIndex() != 1 {
		t.Fatalf("Object should stay Object in list-relations at 1, got %q at %d", got, m.qform.FocusedIndex())
	}
	mode("shift+tab") // list-users: Object at 2
	if got := m.qform.FocusedLabel(); got != "Object" || m.qform.FocusedIndex() != 2 {
		t.Fatalf("Object should stay Object in list-users at 2, got %q at %d", got, m.qform.FocusedIndex())
	}
}

// A value whose label the intermediate mode lacks still comes back: check's
// Object has no twin in list-objects, yet check shows it again.
func TestQueryModeValuesSurviveRoundTrip(t *testing.T) {
	m := queryModeModel(t)
	m.qform.SetValues([]string{"user:anne", "reader", "repo:x"})
	m.cycleQueryMode(1)
	m.cycleQueryMode(-1)
	got := m.qform.Values()
	for i, want := range []string{"user:anne", "reader", "repo:x"} {
		if got[i] != want {
			t.Fatalf("field %d = %q after round trip, want %q (all %v)", i, got[i], want, got)
		}
	}
}

// A history rerun parks the current mode's result and restores the target's,
// the same as tab does, and its own result lands under its mode only.
func TestRerunHistorySwapsKeptResults(t *testing.T) {
	m := queryModeModel(t)
	nm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{"user:anne", "viewer", "document:r"}})
	m = nm.(Model)
	nm, _ = m.rerunHistory(histEntry{mode: "list-objects", vals: [3]string{"user:anne", "viewer", "document"}})
	m = nm.(Model)
	if m.hasResult {
		t.Fatalf("check result must not show under list-objects while pending: %+v", m.result)
	}
	nm, _ = m.Update(queryResultMsg{mode: "list-objects", lines: []string{"document:a"}, gen: m.queryGen})
	m = nm.(Model)
	if !m.hasResult || m.result.mode != "list-objects" {
		t.Fatalf("list-objects result should show, got %v %+v", m.hasResult, m.result)
	}
	m.cycleQueryMode(-1)
	if !m.hasResult || m.result.mode != "check" {
		t.Fatalf("check result should be restored, got %v %+v", m.hasResult, m.result)
	}
}

// A rerun that fails validation shows its error in its own mode and leaves the
// other mode's kept result alone.
func TestRerunHistoryErrorKeepsOtherResult(t *testing.T) {
	m := queryModeModel(t)
	nm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{"a", "b", "c"}})
	m = nm.(Model)
	nm, _ = m.rerunHistory(histEntry{mode: "list-relations", vals: [3]string{"user:anne", "not-an-object", ""}})
	m = nm.(Model)
	if !m.hasResult || m.result.err == nil {
		t.Fatalf("list-relations should show the validation error, got %v %+v", m.hasResult, m.result)
	}
	m.cycleQueryMode(1) // wraps to check
	if !m.hasResult || m.result.mode != "check" || m.result.err != nil {
		t.Fatalf("check result was clobbered: %v %+v", m.hasResult, m.result)
	}
}

// A model change drops every mode's result, so ctrl+w can never explain a
// result computed against the old model.
func TestModelChangeClearsKeptResults(t *testing.T) {
	m := queryModeModel(t)
	m.modelID = "old"
	nm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{"a", "b", "c"}, modelID: "old"})
	m = nm.(Model)
	if !m.hasResult {
		t.Fatal("setup: the check result should show before the model changes")
	}
	nm, _ = m.Update(modelLoadedMsg{storeID: m.storeID, gen: m.modelGen, modelID: "new"})
	m = nm.(Model)
	m.cycleQueryMode(1)
	m.cycleQueryMode(-1)
	if m.hasResult {
		t.Fatalf("result survived a model change: %+v", m.result)
	}
	m.editing = true
	before := m.resGen
	nm, cmd := m.Update(key("ctrl+w"))
	if nm.(Model).resGen != before || (cmd != nil && nm.(Model).loading) {
		t.Fatal("ctrl+w must not expand a result from the old model")
	}
}

// Assertions w seeds the check mode: the list-objects result the user left
// behind must come back intact and no check verdict may leak into it.
func TestAssertWKeepsOtherModeResult(t *testing.T) {
	var m tea.Model = twoAssertionModel()
	mm := m.(Model)
	mm.section = secQuery
	mm.cycleQueryMode(1)
	m = mm
	m, _ = m.Update(queryResultMsg{mode: "list-objects", lines: []string{"document:a"}, vals: [3]string{"user:anne", "viewer", "document"}})
	m, _ = m.Update(key("7"))
	m, _ = m.Update(key("enter"))
	m, _ = m.Update(key("w"))
	m, _ = m.Update(assertOneMsg{gen: m.(Model).assertGen, idx: 0, result: assertResult{ran: true, expected: true, got: true, pass: true}})
	m, _ = m.Update(resolutionMsg{gen: m.(Model).resGen})
	m, _ = m.Update(key("esc"))
	m, _ = m.Update(key("6"))
	got := m.(Model)
	if got.qmode != 0 || !got.hasResult || got.result.mode != "check" {
		t.Fatalf("want check mode with the check result, got qmode %d has %v %+v", got.qmode, got.hasResult, got.result)
	}
	got.cycleQueryMode(1)
	if !got.hasResult || got.result.mode != "list-objects" || len(got.result.lines) != 1 {
		t.Fatalf("list-objects result lost: %v %+v", got.hasResult, got.result)
	}
	for i, k := range got.modeKept {
		if k.has && k.res.mode != queryModes[i] {
			t.Fatalf("modeKept[%d] holds a %q result", i, k.res.mode)
		}
	}
}

// queryBody never draws a result that belongs to another mode.
func TestQueryBodyIgnoresForeignModeResult(t *testing.T) {
	m := queryModeModel(t)
	m.cycleQueryMode(1)
	m.hasResult = true
	m.result = queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{"a", "b", "c"}}
	if body := ansi.Strip(m.queryBody()); strings.Contains(body, "ALLOWED") || strings.Contains(body, "Result") {
		t.Fatalf("foreign check result rendered under list-objects:\n%s", body)
	}
}

// A late result for another mode is parked without closing the open tree and
// its toast names the mode.
func TestLateOtherModeResultKeepsTree(t *testing.T) {
	m := queryModeModel(t)
	nm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{"user:anne", "viewer", "document:r"}})
	m = nm.(Model)
	m.cycleQueryMode(1)
	m.queryGen++
	slow := m.queryGen
	m.queryPendingGen = slow
	m.cycleQueryMode(-1)
	nm, _ = m.Update(key("enter")) // descend into the panel, editing
	nm, _ = nm.Update(key("esc"))  // the tree only opens off the form
	nm, _ = nm.Update(key("w"))
	nm, _ = nm.Update(resolutionMsg{gen: nm.(Model).resGen, root: &fga.ResNode{Name: "tree"}})
	m = nm.(Model)
	if m.resTree == nil || !m.showRes {
		t.Fatalf("tree should be open: has %v badge %v mode %q focus-status %q", m.hasResult, m.result.badge, m.result.mode, m.status)
	}
	nm, _ = m.Update(queryResultMsg{mode: "list-objects", badge: true, lines: []string{"document:a"}, gen: slow})
	m = nm.(Model)
	if m.resTree == nil || !m.showRes {
		t.Fatal("a parked result closed the open tree")
	}
	if m.status == "query complete" || !strings.Contains(m.status, "list objects") {
		t.Fatalf("status should name the mode, got %q", m.status)
	}
	if !m.modeKept[1].has || m.modeKept[1].res.mode != "list-objects" {
		t.Fatal("list-objects result should be parked")
	}
}

// A check verdict that lands after the user moved to another mode shows in
// that mode's slot only: list-objects stays clean and check has it on return.
func TestLateCheckVerdictLandsInCheckMode(t *testing.T) {
	m := queryModeModel(t)
	m.queryGen++
	slow := m.queryGen
	m.queryPendingGen = slow
	m.cycleQueryMode(1)
	nm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", vals: [3]string{"user:anne", "viewer", "document:r"}, gen: slow})
	m = nm.(Model)
	if m.hasResult || strings.Contains(ansi.Strip(m.queryBody()), "ALLOWED") {
		t.Fatalf("list-objects shows a check verdict: %v %+v", m.hasResult, m.result)
	}
	m.cycleQueryMode(-1)
	if !m.hasResult || !m.result.badge || !m.result.ok || m.result.mode != "check" {
		t.Fatalf("check mode lost its verdict: %v %+v", m.hasResult, m.result)
	}
}

// The same through Assertions w: the verdict from assertOneMsg belongs to
// check mode even when the user cycled away before it landed.
func TestLateAssertionVerdictLandsInCheckMode(t *testing.T) {
	var m tea.Model = twoAssertionModel()
	m, _ = m.Update(key("7"))
	m, _ = m.Update(key("enter"))
	m, _ = m.Update(key("w"))
	mm := m.(Model)
	mm.cycleQueryMode(1)
	m = mm
	m, _ = m.Update(assertOneMsg{gen: m.(Model).assertGen, idx: 0, result: assertResult{ran: true, expected: true, got: true, pass: true}})
	got := m.(Model)
	if got.qmode != 1 || got.hasResult || strings.Contains(ansi.Strip(got.queryBody()), "ALLOWED") {
		t.Fatalf("list-objects shows the check verdict: qmode %d has %v %+v", got.qmode, got.hasResult, got.result)
	}
	got.cycleQueryMode(-1)
	if !got.hasResult || !got.result.badge || !got.result.ok || got.result.mode != "check" ||
		got.result.vals != [3]string{"user:anne", "viewer", "document:roadmap"} {
		t.Fatalf("check mode lost its verdict: %v %+v", got.hasResult, got.result)
	}
}

// A resolution tree that lands after a mode switch must not open over the
// other mode; it is waiting in check mode on return.
func TestLateResolutionTreeLandsInCheckMode(t *testing.T) {
	m := queryModeModel(t)
	vals := [3]string{"user:anne", "viewer", "document:r"}
	m.qform.SetValues(vals[:])
	nm, _ := m.Update(queryResultMsg{badge: true, ok: true, mode: "check", vals: vals})
	nm, _ = nm.Update(key("enter")) // descend into the panel
	nm, _ = nm.Update(key("esc"))   // leave the form, back to browsing
	nm, _ = nm.Update(key("w"))
	m = nm.(Model)
	if m.resGen == 0 || !m.loading {
		t.Fatalf("setup: w should have requested a tree (loading %v)", m.loading)
	}
	m.cycleQueryMode(1)
	nm, _ = m.Update(resolutionMsg{gen: m.resGen, root: &fga.ResNode{Name: "tree"}})
	m = nm.(Model)
	if m.showRes || m.resTree != nil {
		t.Fatal("the tree opened over list-objects")
	}
	m.cycleQueryMode(-1)
	if !m.hasResult || m.result.mode != "check" || m.resTree == nil || !m.showRes {
		t.Fatalf("check mode lost its tree: has %v mode %q tree %v show %v", m.hasResult, m.result.mode, m.resTree != nil, m.showRes)
	}
}
