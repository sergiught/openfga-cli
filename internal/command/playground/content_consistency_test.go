package playground

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/go-openfga/openfga"
	"github.com/sergiught/openfga-cli/internal/apilog"
	"github.com/sergiught/openfga-cli/internal/fga"
	"github.com/sergiught/openfga-cli/internal/modeltest"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	uilist "github.com/sergiught/openfga-cli/internal/ui/list"
	"github.com/sergiught/openfga-cli/internal/ui/shell"
)

// One instant renders as the same wall-clock time in the change
// card, the change row and the API log row, in local time.
func TestOneInstantRendersTheSameInEveryView(t *testing.T) {
	// time.Local is pinned to CET (UTC+1) in TestMain.
	at := time.Date(2026, 12, 19, 12, 18, 19, 0, time.UTC) // 13:18:19 local
	const want = "13:18:19"

	m := newTestModel().(Model)
	// The store overview gives an age, which no zone can shift.
	m.stores = []openfga.Store{{ID: "01ARZ3NDEKTSV4RRFFQ69G5FAV", Name: "demo", CreatedAt: at}}
	m.populateStores()
	m.clock.SetNow(func() time.Time { return at.Add(2 * time.Hour) })
	if _, store := m.storePreview(); !strings.Contains(stripANSIView(store), "created 2h ago") {
		t.Errorf("store card should show the age, got:\n%s", stripANSIView(store))
	}
	m.changes = []openfga.TupleChange{{Operation: "TUPLE_OPERATION_WRITE", Timestamp: at, TupleKey: openfga.TupleKey{User: "user:anne", Relation: "reader", Object: "doc:1"}}}
	m.populateChanges()

	_, change := m.changePreview()
	row := apiLogRow(apilog.Entry{Time: at, Method: "GET", URL: "http://x/stores", Status: 200}, 80, 0)
	for name, got := range map[string]string{"change card": change, "log row": row} {
		plain := stripANSIView(got)
		if !strings.Contains(plain, want) {
			t.Errorf("%s should show local %s, got:\n%s", name, want, plain)
		}
		if strings.Contains(plain, "12:18:19") {
			t.Errorf("%s shows UTC, got:\n%s", name, plain)
		}
	}
	// The two-line rows give an age; the one-line rows spell the time out.
	if items := m.changesList.Model.Items(); len(items) == 0 {
		t.Fatal("no change rows")
	} else if it := items[0].(uilist.Item); !strings.Contains(stripANSIView(it.DescText), "2h ago") {
		t.Errorf("change row should show the age: %+v", it)
	}
	m.compact = true
	m.populateChanges()
	if it := m.changesList.Model.Items()[0].(uilist.Item); !strings.Contains(it.TitleText, want) {
		t.Errorf("compact change row should show local %s: %+v", want, it)
	}
}

// Recent and the history picker use the same "user relation object" notation as
// the result line.
func TestHistoryUsesTheResultTupleNotation(t *testing.T) {
	h := histEntry{mode: "check", vals: [3]string{"user:anne", "reader", "repo:openfga/openfga"}}
	if got, want := histNotation(h), "user:anne reader repo:openfga/openfga"; got != want {
		t.Errorf("histNotation = %q, want %q", got, want)
	}
	if got := histNotation(histEntry{mode: "list-objects", vals: [3]string{"repo", "reader", "user:anne"}}); got != "user:anne reader repo" {
		t.Errorf("list-objects notation = %q", got)
	}
}

// Every filterable list names its filter the same way.
func TestFilterHintReadsTheSameInEveryList(t *testing.T) {
	m := newTestModel().(Model)
	for name, l := range map[string]string{
		"profiles":   stripANSIView(m.profilesList.View()),
		"stores":     stripANSIView(m.storesList.View()),
		"changes":    stripANSIView(m.changesList.View()),
		"assertions": stripANSIView(m.assertionsList.View()),
		"tuples":     stripANSIView(m.tuplesList.View()),
	} {
		if !strings.Contains(l, "/ filter") {
			t.Errorf("%s list lacks the \"/ filter\" hint:\n%s", name, l)
		}
		if strings.Contains(l, "press / to filter") {
			t.Errorf("%s list still uses the old wording:\n%s", name, l)
		}
	}
	if !strings.Contains(stripANSIView(m.tuplesList.View()), "f server filter") {
		t.Error("tuples should also name the server filter")
	}
}

func testsPanel(t *testing.T) Model {
	t.Helper()
	m := newTestModel().(Model)
	m.wb.workspace = nil
	m.wb.files = []*modeltest.TestFile{{Path: "/w/tests/a.test.yaml", Tests: []modeltest.Test{{Name: "one"}, {Name: "two"}}}}
	m.section = secTestResults
	m.focus = shell.FocusPanel
	return m
}

// The heading counts files as well as tests.
func TestTestsHeadingCountsFiles(t *testing.T) {
	m := testsPanel(t)
	if got, want := m.sectionStatus(), "2 tests in 1 file"; got != want {
		t.Errorf("heading = %q, want %q", got, want)
	}
}

// Before a run a file lists its tests greyed and not selectable; a file with
// nothing to list keeps the collapsed marker.
func TestTestsBeforeARunListNamesAndMarkers(t *testing.T) {
	m := testsPanel(t)
	lines, _, nodeIdx := m.wbTreeRowNodes()
	body := stripANSIView(strings.Join(lines, "\n"))
	for _, want := range []string{"one", "two"} {
		if !strings.Contains(body, want) {
			t.Errorf("test name %q should show before a run:\n%s", want, body)
		}
	}
	if !strings.Contains(body, "▾ a.test.yaml") && !strings.Contains(body, "v a.test.yaml") {
		t.Errorf("a file with tests to show should be marked expanded:\n%s", body)
	}
	selectable := 0
	for _, n := range nodeIdx {
		if n >= 0 {
			selectable++
		}
	}
	if selectable != 1 {
		t.Errorf("only the file row is selectable before a run, got %d selectable rows", selectable)
	}

	m.wb.files[0].Tests = nil
	lines, _, _ = m.wbTreeRowNodes()
	if body := stripANSIView(strings.Join(lines, "\n")); !strings.Contains(body, "▸ a.test.yaml") && !strings.Contains(body, "> a.test.yaml") {
		t.Errorf("a file with no tests to show keeps the ▸ marker:\n%s", body)
	}
}

// A tree wider than the pane opens with its root in view, not scrolled off to
// the right of the left-aligned branches.
func TestWideResolutionTreeOpensAtItsRoot(t *testing.T) {
	var kids []*fga.ResNode
	for i := 0; i < 8; i++ {
		kids = append(kids, &fga.ResNode{Name: "document:roadmap#branch" + string(rune('a'+i)), Users: []string{"team:engineering#member"}})
	}
	root := &fga.ResNode{Name: "document:roadmap#viewer", Op: fga.ResUnion, Children: kids}
	m := newTestModel().(Model)
	m.result.vals = [3]string{"user:anne", "viewer", "document:roadmap"}
	m.resTree = root
	m.resVP.SetWidth(60)
	m.refreshResVP()
	if !strings.Contains(stripANSIView(m.resVP.View()), "document:roadmap") {
		t.Errorf("the root box must be visible when the tree opens (x offset %d):\n%s", m.resVP.XOffset(), stripANSIView(m.resVP.View()))
	}
}

// Direct-user boxes are named after their relation.
func TestDirectUsersBoxNamesItsRelation(t *testing.T) {
	root := &fga.ResNode{Name: "doc:1#reader", Users: []string{"user:anne"}}
	out := stripANSIView(fga.RenderResolution(root, "user:anne", "doc:1", "reader"))
	if !strings.Contains(out, "reader: direct users") {
		t.Errorf("direct users box should name its relation:\n%s", out)
	}
}

// The open tree cues that it runs off the right edge, like the model graph.
func TestResolutionTreeShowsMoreCue(t *testing.T) {
	var kids []*fga.ResNode
	for i := 0; i < 8; i++ {
		kids = append(kids, &fga.ResNode{Name: "document:roadmap#branch" + string(rune('a'+i)), Users: []string{"team:engineering#member"}})
	}
	m := newTestModel().(Model)
	m.section = secQuery
	m.storeID = "s"
	m.result.vals = [3]string{"user:anne", "viewer", "document:roadmap"}
	m.resTree = &fga.ResNode{Name: "document:roadmap#viewer", Op: fga.ResUnion, Children: kids}
	m.showRes = true
	m.resVP.SetWidth(60)
	m.refreshResVP()
	if got := m.positionText(); !strings.Contains(got, icons.Arrow()+" scroll") {
		t.Errorf("a wide tree needs the scroll cue, got %q", got)
	}
	m.resVP.SetWidth(500)
	m.refreshResVP()
	if got := m.positionText(); strings.Contains(got, "scroll") {
		t.Errorf("a tree that fits needs no cue, got %q", got)
	}
}

// The tree cue names the side with hidden content, like the model graph's.
func TestWhyTreeScrollCueNamesBothSides(t *testing.T) {
	var kids []*fga.ResNode
	for i := 0; i < 8; i++ {
		kids = append(kids, &fga.ResNode{Name: "document:roadmap#branch" + string(rune('a'+i)), Users: []string{"team:engineering#member"}})
	}
	m := newTestModel().(Model)
	m.section = secQuery
	m.storeID = "s"
	m.result.vals = [3]string{"user:anne", "viewer", "document:roadmap"}
	m.resTree = &fga.ResNode{Name: "document:roadmap#viewer", Op: fga.ResUnion, Children: kids}
	m.showRes = true
	m.resVP.SetWidth(60)
	m.refreshResVP()
	m.resVP.SetXOffset(0)
	if got := m.positionText(); !strings.HasPrefix(got, "→ scroll") {
		t.Errorf("hidden on the right only: %q", got)
	}
	m.resVP.SetXOffset(5)
	if got := m.positionText(); !strings.HasPrefix(got, "← → scroll") {
		t.Errorf("hidden on both sides: %q", got)
	}
	m.resVP.SetXOffset(1 << 20)
	if got := m.positionText(); !strings.HasPrefix(got, "← scroll") {
		t.Errorf("hidden on the left only: %q", got)
	}
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	m.resVP.SetXOffset(5)
	if got := m.positionText(); !strings.HasPrefix(got, "<- -> scroll") {
		t.Errorf("glyphs off: %q", got)
	}
}

// A tree wider than the pane opens with its whole root box in view.
func TestWhyTreeOpensWithRootVisible(t *testing.T) {
	var kids []*fga.ResNode
	for i := 0; i < 8; i++ {
		kids = append(kids, &fga.ResNode{Name: "document:roadmap#branch" + string(rune('a'+i)), Users: []string{"team:engineering#member"}})
	}
	m := newTestModel().(Model)
	m.section = secQuery
	m.storeID = "s"
	m.result.vals = [3]string{"user:anne", "viewer", "document:roadmap"}
	m.resTree = &fga.ResNode{Name: "document:roadmap#viewer", Op: fga.ResUnion, Children: kids}
	m.showRes = true
	m.resVP.SetWidth(60)
	m.refreshResVP()
	first := ""
	for _, l := range strings.Split(stripANSIView(m.resVP.View()), "\n") {
		if strings.TrimSpace(l) != "" {
			first = l
			break
		}
	}
	if !strings.Contains(first, "╭") || !strings.Contains(first, "╮") {
		t.Errorf("the root box should be whole in the opening view: %q", first)
	}
}

// The Changes card draws its tuple in the order of the result line and history:
// user, relation, object, not object#relation@user.
func TestChangeCardUsesTheResultTupleNotation(t *testing.T) {
	m := newTestModel().(Model)
	m.changes = []openfga.TupleChange{{Operation: "TUPLE_OPERATION_WRITE", TupleKey: openfga.TupleKey{User: "user:anne", Relation: "reader", Object: "doc:1"}}}
	m.populateChanges()
	_, change := m.changePreview()
	plain := strings.Join(strings.Fields(stripANSIView(change)), " ") // the card may wrap
	user, rel, object := strings.Index(plain, "user:anne"), strings.Index(plain, "reader"), strings.Index(plain, "doc:1")
	if user < 0 || rel < user || object < rel || strings.Contains(plain, "doc:1#reader@user:anne") {
		t.Errorf("change card tuple notation:\n%s", plain)
	}
}

// The "<relation> from" label under the root is wider than the root box; the
// opening view must show it whole, not cut by the pane edge.
func TestWhyTreeEdgeLabelComplete(t *testing.T) {
	var kids []*fga.ResNode
	for i := 0; i < 6; i++ {
		kids = append(kids, &fga.ResNode{Name: "repo:x#branch" + string(rune('a'+i)), Users: []string{"team:engineering#member"}})
	}
	m := newTestModel().(Model)
	m.section = secQuery
	m.storeID = "s"
	m.result.vals = [3]string{"user:anne", "reader", "repo:x"}
	m.resTree = &fga.ResNode{Name: "repo:x#reader", Op: fga.ResUnion, Children: kids}
	m.showRes = true
	m.resVP.SetWidth(60)
	m.resVP.SetHeight(20)
	m.refreshResVP()
	if v := stripANSIView(m.resVP.View()); !strings.Contains(v, "reader from") {
		t.Errorf("the edge label should be whole in the opening view:\n%s", v)
	}
}

// A root box wider than the pane aligns its left edge with the pane's; one that
// fits is centred in it.
func TestRootScrollXAlignsOrFits(t *testing.T) {
	body := "  " + strings.Repeat("x", 30) + "\n"
	if got := rootScrollX(body, 20); got != 2 {
		t.Errorf("a root wider than the pane aligns its left edge: got %d, want 2", got)
	}
	if got := rootScrollX(body, 32); got != 1 {
		t.Errorf("a root that fits is centred: got %d, want 1", got)
	}
	body = strings.Repeat(" ", 40) + strings.Repeat("x", 10) + "\n"
	got := rootScrollX(body, 30)
	if got != 30 {
		t.Errorf("a root past the pane edge opens centred: got %d, want 30", got)
	}
	if mid := 45 - got; mid < 14 || mid > 16 {
		t.Errorf("the root's centre sits at column %d of a 30-column pane, want within one cell of 15", mid)
	}
	if got := rootScrollX("  "+strings.Repeat("x", 6)+"\n", 30); got != 0 {
		t.Errorf("a tree that fits at the left stays at 0: got %d", got)
	}
}

// A test name too long for the pane wraps onto rows that start under the
// name's first character, not at column 0, and stays one clickable node.
func TestLongTestNameWrapsUnderItsFirstCharacter(t *testing.T) {
	long := "owner-of-a-document-can-always-view-it-through-the-parent-folder-chain"
	check := func(t *testing.T, rows []string, nodeIdx []int, firstCol int, selectable bool) {
		t.Helper()
		var rowsWithName []int
		for i, r := range rows {
			if strings.Contains(stripANSIView(r), "owner") || (len(rowsWithName) > 0 && i == rowsWithName[len(rowsWithName)-1]+1 && strings.TrimSpace(stripANSIView(r)) != "") {
				rowsWithName = append(rowsWithName, i)
			}
		}
		if len(rowsWithName) < 2 {
			t.Fatalf("the name did not wrap:\n%s", stripANSIView(strings.Join(rows, "\n")))
		}
		for _, i := range rowsWithName[1:] {
			plain := stripANSIView(rows[i])
			if got := len(plain) - len(strings.TrimLeft(plain, " ")); got != firstCol {
				t.Errorf("continuation row %q starts at column %d, want %d", plain, got, firstCol)
			}
			if selectable && nodeIdx[i] != nodeIdx[rowsWithName[0]] {
				t.Errorf("continuation row %d belongs to node %d, want %d", i, nodeIdx[i], nodeIdx[rowsWithName[0]])
			}
		}
	}
	base := sizedModel(t, 60, 24)
	w, _ := base.contentSize()
	t.Run("before a run", func(t *testing.T) {
		m := testsPanel(t)
		m = resizedTo(m, 60, 24)
		m.wb.files[0].Tests = []modeltest.Test{{Name: long}}
		lines, _, nodeIdx := m.wbTreeRowNodes()
		check(t, lines, nodeIdx, 8, false)
		for _, l := range lines {
			if lipgloss.Width(l) > w {
				t.Errorf("row wider than the %d-column pane: %q", w, stripANSIView(l))
			}
		}
	})
	t.Run("after a run", func(t *testing.T) {
		m := seedTreeModel(t)
		m = resizedTo(m, 60, 24)
		m.wb.results = []modeltest.TestResult{{Name: "documents/" + long, Passed: true}}
		lines, _, nodeIdx := m.wbTreeRowNodes()
		check(t, lines, nodeIdx, 8, true)
	})
}

func resizedTo(m Model, w, h int) Model {
	nm, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return nm.(Model)
}
