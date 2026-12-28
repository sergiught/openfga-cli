package list

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

// TUI-14: a bare quit key (q/esc) from a list-backed section must not hard-quit
// the whole TUI. The list's built-in quit keybindings must be disabled so the
// app's own key router owns quitting.
func TestQuitKeybindingsDisabled(t *testing.T) {
	l := New()
	if l.Model.KeyMap.Quit.Enabled() {
		t.Fatal("list quit keybinding should be disabled (app owns quitting)")
	}
	if l.Model.KeyMap.ForceQuit.Enabled() {
		t.Fatal("list force-quit keybinding should be disabled")
	}
	// A 'q' keypress must not produce a tea.Quit command.
	l.SetItems([]Item{{TitleText: "alpha"}, {TitleText: "beta"}})
	l.SetSize(40, 10)
	cmd := l.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if cmd != nil {
		if _, isQuit := cmd().(tea.QuitMsg); isQuit {
			t.Fatal("pressing q in a list must not quit the program")
		}
	}
}

// TUI-13: filtering must actually narrow the visible rows and move the selection
// onto the matching row, so that a delete keyed off SelectedItem hits the
// filtered match rather than the first (unfiltered) row. The bubbles list filter
// is asynchronous — SetFilterText applies it synchronously for the test.
func TestFilterNarrowsAndSelectsMatch(t *testing.T) {
	l := New()
	l.SetItems([]Item{
		{TitleText: "alpha", ID: "a", Index: 0},
		{TitleText: "beta", ID: "b", Index: 1},
		{TitleText: "gamma", ID: "g", Index: 2},
	})
	l.SetSize(40, 10)

	l.Model.SetFilterText("beta")

	sel, ok := l.Selected()
	if !ok {
		t.Fatal("expected a selected item after filtering")
	}
	if sel.ID != "b" || sel.Index != 1 {
		t.Fatalf("filter should select the matching row (beta, index 1), got ID=%q Index=%d", sel.ID, sel.Index)
	}
	view := ansi.Strip(l.View())
	if !strings.Contains(view, "beta") {
		t.Fatalf("filtered view should show the match, got:\n%s", view)
	}
	if strings.Contains(view, "alpha") || strings.Contains(view, "gamma") {
		t.Fatalf("filtered view should hide non-matching rows, got:\n%s", view)
	}
}

func TestSelectIDUsesFilteredIndex(t *testing.T) {
	l := New()
	l.SetSize(50, 12)
	l.SetItems([]Item{
		{TitleText: "dev", Filter: "dev", ID: "dev"},
		{TitleText: "prod", Filter: "prod", ID: "prod"},
		{TitleText: "prod2", Filter: "prod2", ID: "prod2"},
	})
	// Two rows survive the filter, so landing on the right one takes an actual
	// move — with a single match the cursor is already there either way.
	l.Model.SetFilterText("prod")
	if got := len(l.Model.VisibleItems()); got != 2 {
		t.Fatalf("the filter should leave two rows, got %d", got)
	}
	if !l.SelectID("prod2") {
		t.Fatal("visible prod2 row was not found")
	}
	selected, ok := l.Selected()
	if !ok || selected.ID != "prod2" {
		t.Fatalf("selected = %+v, %t; want prod2", selected, ok)
	}
}

// While filtering with nothing typed, the title bar's input shows what can be
// matched.
func TestFilterPlaceholder(t *testing.T) {
	l := New()
	l.SetSize(40, 10)
	l.SetFilterPlaceholder("match any field")
	l.SetItems([]Item{{TitleText: "alpha"}, {TitleText: "beta"}})
	l.Model.KeyMap.Filter.SetEnabled(true)
	l.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	if !l.SettingFilter() {
		t.Fatal("'/' should start filtering")
	}
	got := ansi.Strip(l.View())
	if !strings.Contains(got, "match any field") {
		t.Fatalf("filter input should show the placeholder before any input, got:\n%s", got)
	}
}

func TestSetCompactHidesDescriptionsButKeepsTitles(t *testing.T) {
	l := New()
	l.SetItems([]Item{
		{TitleText: "alpha", DescText: "first"},
		{TitleText: "beta", DescText: "second"},
	})
	l.SetSize(40, 10)

	normal := l.View()
	if !strings.Contains(normal, "first") || !strings.Contains(normal, "second") {
		t.Fatalf("normal view should show descriptions, got:\n%s", normal)
	}

	l.SetCompact(true)
	compact := l.View()
	if strings.Contains(compact, "first") || strings.Contains(compact, "second") {
		t.Fatalf("compact view should hide descriptions, got:\n%s", compact)
	}
	if !strings.Contains(compact, "alpha") || !strings.Contains(compact, "beta") {
		t.Fatalf("compact view should still show titles, got:\n%s", compact)
	}

	// Rows must actually collapse to one line each, not just have their
	// description text hidden while still occupying a blank second line.
	lines := strings.Split(compact, "\n")
	alphaLine := -1
	for i, ln := range lines {
		if strings.Contains(ln, "alpha") {
			alphaLine = i
			break
		}
	}

	if alphaLine == -1 || alphaLine+1 >= len(lines) || !strings.Contains(lines[alphaLine+1], "beta") {
		t.Fatalf("compact view should render beta on the line immediately after alpha with no blank line between rows, got:\n%s", compact)
	}

	l.SetCompact(false)
	restored := l.View()
	if !strings.Contains(restored, "first") {
		t.Fatalf("toggling compact off should restore descriptions, got:\n%s", restored)
	}
}

func TestIndexAtAccountsForPersistentTitleRow(t *testing.T) {
	l := New()
	l.SetCompact(true)
	l.SetSize(40, 10)
	l.SetItems([]Item{{TitleText: "alpha"}, {TitleText: "beta"}})
	if got := l.IndexAt(0); got != -1 {
		t.Fatalf("title/filter row mapped to item %d", got)
	}
	if got := l.IndexAt(1); got != 0 {
		t.Fatalf("first compact item row mapped to %d, want 0", got)
	}
	if got := l.IndexAt(2); got != 1 {
		t.Fatalf("second compact item row mapped to %d, want 1", got)
	}
}

// A click on empty space below the last match must not select anything. The
// index IndexAt returns is fed to SelectIndex, which addresses the filtered
// rows, so bounding it by the unfiltered item count let a click past the end
// move the cursor to a row that is not rendered — leaving the pane with
// nothing highlighted.
func TestIndexAtIgnoresRowsBelowTheLastVisibleMatch(t *testing.T) {
	l := New()
	l.SetCompact(true)
	l.SetSize(40, 12)
	l.SetItems([]Item{
		{TitleText: "alpha"}, {TitleText: "beta"}, {TitleText: "gamma"},
		{TitleText: "delta"}, {TitleText: "epsilon"},
	})
	l.Model.SetFilterText("alpha")

	visible := len(l.Model.VisibleItems())
	if visible != 1 {
		t.Fatalf("filter matched %d items, want 1", visible)
	}
	// Row 0 is the title/filter bar, so row 1 is the only match.
	if got := l.IndexAt(1); got != 0 {
		t.Fatalf("the matching row mapped to %d, want 0", got)
	}
	for _, row := range []int{2, 3, 4} {
		if got := l.IndexAt(row); got != -1 {
			t.Errorf("row %d is below the last match but mapped to item %d", row, got)
		}
	}
}

// SetItems re-runs an applied filter over the new items itself. bubbles hands
// that back as a command, and a caller that routes messages by "the list on
// screen" would deliver it to the wrong list or drop it — leaving a filtered
// list rendering nothing.
func TestSetItemsReappliesFilter(t *testing.T) {
	l := New()
	l.SetSize(40, 10)
	l.SetItems([]Item{{TitleText: "alpha", Filter: "alpha"}, {TitleText: "beta", Filter: "beta"}})
	l.Model.SetFilterText("alpha") // applies the filter synchronously
	if got := len(l.Model.VisibleItems()); got != 1 {
		t.Fatalf("the filter should narrow two items to one, got %d", got)
	}

	l.SetItems([]Item{
		{TitleText: "alpha", Filter: "alpha"},
		{TitleText: "beta", Filter: "beta"},
		{TitleText: "gamma", Filter: "gamma"},
	})
	if got := len(l.Model.VisibleItems()); got != 1 {
		t.Fatalf("replacing the items must re-run the applied filter, got %d visible", got)
	}
}

// The matches have to be in before the paginator is sized, or everything past
// the first page of a filtered list is unreachable.
func TestSetItemsRepaginatesAfterReapplyingFilter(t *testing.T) {
	l := New()
	l.SetSize(40, 20)
	items := func(n int) []Item {
		out := make([]Item, n)
		for i := range out {
			out[i] = Item{TitleText: "match", Filter: "match"}
		}
		return out
	}
	l.SetItems(items(60))
	l.Model.SetFilterText("match")
	want := l.Model.Paginator.TotalPages
	if want < 2 {
		t.Fatalf("test needs a multi-page list, got %d pages", want)
	}

	l.SetItems(items(60))
	if got := len(l.Model.VisibleItems()); got != 60 {
		t.Fatalf("every item still matches, got %d visible", got)
	}
	if got := l.Model.Paginator.TotalPages; got != want {
		t.Fatalf("pages = %d after replacing the items, want %d — rows past the first page are unreachable", got, want)
	}
}

// Replacing the items while the user is still typing must keep the matches in
// step too; the "/" input is drawn from the same model.
func TestSetItemsReappliesFilterWhileTyping(t *testing.T) {
	l := New()
	l.SetSize(40, 10)
	l.SetItems([]Item{{TitleText: "alpha", Filter: "alpha"}, {TitleText: "beta", Filter: "beta"}})
	l.Model.KeyMap.Filter.SetEnabled(true)
	l.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	l.Model.FilterInput.SetValue("alpha")
	if !l.SettingFilter() {
		t.Fatal("expected to be mid-typing a filter")
	}

	l.SetItems([]Item{
		{TitleText: "alpha", Filter: "alpha"},
		{TitleText: "beta", Filter: "beta"},
		{TitleText: "gamma", Filter: "gamma"},
	})
	if got := len(l.Model.VisibleItems()); got != 1 {
		t.Fatalf("mid-typing, the matches must be recomputed too, got %d visible", got)
	}
}

// Re-running the pagination must land on a fixed point. In compact view a
// multi-page pager is a line taller than a single-page one, so sizing the rows
// while the page count still reads 1 leaves the list a line too tall — enough
// to push the app's footer off screen.
func TestSetItemsKeepsFilteredListWithinItsHeight(t *testing.T) {
	for _, compact := range []bool{false, true} {
		l := New()
		l.SetCompact(compact)
		l.SetSize(40, 20)
		items := make([]Item, 60)
		for i := range items {
			items[i] = Item{TitleText: "match", DescText: "d", Filter: "match"}
		}
		l.SetItems(items)
		l.Model.SetFilterText("match")
		want := l.Model.Paginator.PerPage

		l.SetItems(items)
		if got := l.Model.Paginator.PerPage; got != want {
			t.Errorf("compact=%v: rows per page = %d after replacing the items, want %d", compact, got, want)
		}
		if got := lipgloss.Height(l.View()); got > 20 {
			t.Errorf("compact=%v: list renders %d lines, more than the %d it was given", compact, got, 20)
		}
	}
}

// An applied filter hides its own input, so the title bar has to name the term
// or the narrowing is invisible — and it has to stay inside the pane, since an
// overflowing title wraps and pushes the app's footer off screen.
func TestTitleBarNamesTheAppliedTerm(t *testing.T) {
	l := New()
	l.SetSize(24, 10)
	l.SetItems([]Item{{TitleText: "alpha", Filter: "alpha"}, {TitleText: "beta", Filter: "beta"}})
	// The title has to track the filter state, not the last SetItems: applying a
	// filter runs no SetItems, so driving it from there alone left the title a
	// reload behind in both directions.
	l.Model.SetFilterText("alpha")
	l.Model.KeyMap.Filter.SetEnabled(true)
	l.Update(tea.KeyPressMsg{Code: tea.KeyDown}) // any key through the app's path
	if got := ansi.Strip(l.View()); !strings.Contains(got, "/ alpha") {
		t.Fatalf("an applied filter should name its term, got:\n%s", got)
	}

	// And stop naming it the moment it is cleared.
	l.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	l.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if l.Model.FilterState() != list.Unfiltered {
		t.Fatalf("expected the filter cleared, got %v", l.Model.FilterState())
	}
	if got := ansi.Strip(l.View()); strings.Contains(got, "/ alpha") {
		t.Fatalf("a cleared filter must stop being named, got:\n%s", got)
	}

	l.Model.SetFilterText(strings.Repeat("x", 80))
	l.nameFilter()
	for _, line := range strings.Split(ansi.Strip(l.View()), "\n") {
		if got := lipgloss.Width(line); got > 24 {
			t.Fatalf("a long term must be truncated, got a %d-column line: %q", got, line)
		}
	}
}

// titleWidth's budget is measured rather than derived, so pin the measurement:
// bubbles truncates the title against the pane width but renders it in a padded
// bar, and an overflowing title wraps — which costs the app a row and pushes its
// footer off screen.
func TestTitleBarBudget(t *testing.T) {
	for _, w := range []int{21, 24, 40, 80} {
		l := New()
		l.SetSize(w, 10)
		l.SetItems([]Item{{TitleText: "alpha", Filter: "alpha"}})
		l.Model.Title = strings.Repeat("t", l.titleWidth())
		if got := lipgloss.Width(ansi.Strip(l.View())); got > w {
			t.Errorf("w=%d: a title of titleWidth()=%d renders %d columns", w, l.titleWidth(), got)
		}
	}
}

func TestTruncateHint(t *testing.T) {
	for _, tc := range []struct {
		in   string
		w    int
		want string
	}{
		{"abcdefghij", 10, "abcdefghij"}, // exact fit
		{"abcdefghij", 20, "abcdefghij"},
		{"abcdefghij", 9, "abcdefgh…"},
		{"abcdefghij", 3, "ab…"},
		{"abcdefghij", 1, "…"},
	} {
		if got := truncateTitle(tc.in, tc.w); got != tc.want {
			t.Errorf("truncateTitle(%q, %d) = %q, want %q", tc.in, tc.w, got, tc.want)
		}
	}
}

// titleWidth is a measured budget, so pin it from below as well: one column more
// must actually overflow, or the number has drifted and nothing would notice.
func TestTitleBarBudgetIsTight(t *testing.T) {
	for _, w := range []int{21, 24, 40, 80} {
		l := New()
		l.SetSize(w, 10)
		l.SetItems([]Item{{TitleText: "alpha", Filter: "alpha"}})
		l.Model.Title = strings.Repeat("t", l.titleWidth()+1)
		if got := lipgloss.Width(ansi.Strip(l.titleBar())); got <= w {
			t.Errorf("w=%d: titleWidth()=%d leaves room to spare — the budget has drifted", w, l.titleWidth())
		}
	}
}

// An applied filter names itself even when it matches nothing: that is the
// state in which the user most needs to know what is hiding the rows.
func TestTitleBarNamesTheTermOverAnEmptyResult(t *testing.T) {
	l := New()
	l.SetSize(40, 10)
	l.SetItems([]Item{{TitleText: "alpha", Filter: "alpha"}})
	l.Model.SetFilterText("zzzz")
	l.nameFilter()
	if got := ansi.Strip(l.View()); !strings.Contains(got, "/ zzzz") {
		t.Fatalf("an applied filter matching nothing should still name itself, got:\n%s", got)
	}
}

// An applied term outranks the empty-list case: a filter that matches nothing
// is exactly when the user most needs to see what is hiding the rows.
func TestAppliedTermSurvivesAnEmptiedList(t *testing.T) {
	l := New()
	l.SetSize(40, 10)
	l.SetItems([]Item{{TitleText: "alpha", Filter: "alpha"}})
	l.Model.SetFilterText("alpha")
	l.SetItems(nil)
	if got := ansi.Strip(l.View()); !strings.Contains(got, "/ alpha") {
		t.Fatalf("the applied term should outlive an emptied list, got:\n%s", got)
	}
}

// A narrower pane makes an already-rendered title too long. Nothing else
// recomputes it, so a resize has to — an overflowing title wraps, and the row
// it costs is the one the app's footer sits on.
func TestSetSizeRetruncatesTheTitle(t *testing.T) {
	l := New()
	l.SetSize(120, 20)
	l.SetItems([]Item{{TitleText: "alpha", Filter: "alpha"}})
	l.Model.SetFilterText(strings.Repeat("a", 60))
	l.nameFilter()

	l.SetSize(30, 20)
	if got := lipgloss.Width(l.Model.Title); got > l.titleWidth() {
		t.Fatalf("title is %d columns after shrinking to a %d-column budget", got, l.titleWidth())
	}
	for _, line := range strings.Split(ansi.Strip(l.View()), "\n") {
		if got := lipgloss.Width(line); got > 30 {
			t.Fatalf("line overflows the pane after a resize: %d columns, %q", got, line)
		}
	}
}

// ResetFilter has to put the title bar back too: reaching through to
// Model.ResetFilter leaves it naming a filter that is no longer applied.
func TestResetFilterClearsTheTitle(t *testing.T) {
	l := New()
	l.SetSize(40, 10)
	l.SetItems([]Item{{TitleText: "alpha", Filter: "alpha"}, {TitleText: "beta", Filter: "beta"}})
	l.Model.SetFilterText("alpha")
	l.nameFilter()
	if got := ansi.Strip(l.View()); !strings.Contains(got, "/ alpha") {
		t.Fatalf("expected an applied filter to start with, got:\n%s", got)
	}

	l.ResetFilter()
	if got := ansi.Strip(l.View()); strings.Contains(got, "/ alpha") {
		t.Fatalf("a cleared filter must stop being named, got:\n%s", got)
	}
	if got := len(l.Model.VisibleItems()); got != 2 {
		t.Fatalf("every row should be back, got %d", got)
	}
}

// A reload can return fewer rows than the cursor was sitting on. bubbles clamps
// against the unfiltered set, so under an applied filter the cursor can end up
// past the last visible row and the pane renders with nothing highlighted.
func TestSetItemsClampsTheCursorToTheVisibleRows(t *testing.T) {
	l := New()
	l.SetSize(40, 20)
	rows := func(n int) []Item {
		out := make([]Item, n)
		for i := range out {
			out[i] = Item{TitleText: "match", Filter: "match", ID: strconv.Itoa(i)}
		}
		return out
	}
	l.SetItems(rows(120))
	l.Model.SetFilterText("match")
	for i := 0; i < 40; i++ {
		l.Model.CursorDown()
	}
	if l.Model.Index() < 5 {
		t.Fatalf("expected the cursor well down the list, got %d", l.Model.Index())
	}

	l.SetItems(rows(2))
	if got, n := l.Model.Index(), len(l.Model.VisibleItems()); got >= n {
		t.Fatalf("cursor at %d with %d visible rows — nothing would be highlighted", got, n)
	}
	// It lands on the last visible row, not back at the top: the user was near
	// the end of the list and that is the nearest valid row.
	if got := l.Model.Index(); got != 1 {
		t.Fatalf("cursor = %d, want the last visible row (1)", got)
	}
	if _, ok := l.Selected(); !ok {
		t.Fatal("a non-empty list must have a selected row")
	}
}

// The clamp measures the rows on screen, not the rows held: under a filter
// those differ, which is the whole reason it exists.
func TestSetItemsClampMeasuresTheVisibleRows(t *testing.T) {
	l := New()
	l.SetSize(40, 20)
	items := make([]Item, 120)
	for i := range items {
		items[i] = Item{TitleText: "row", Filter: "keep", ID: strconv.Itoa(i)}
	}
	l.SetItems(items)
	l.Model.SetFilterText("keep")
	for i := 0; i < 40; i++ {
		l.Model.CursorDown()
	}

	// Same 120 items, but only two still match.
	for i := range items {
		items[i].Filter = "gone"
	}
	items[0].Filter, items[1].Filter = "keep", "keep"
	l.SetItems(items)
	if n := len(l.Model.VisibleItems()); n != 2 {
		t.Fatalf("expected two matches, got %d", n)
	}
	if got := l.Model.Index(); got >= 2 {
		t.Fatalf("cursor at %d with 2 visible rows — measured the held rows, not the shown ones", got)
	}
}

// The boundary is inclusive: an index equal to the visible count is already one
// past the last row, so ">" instead of ">=" leaves it orphaned.
func TestSetItemsClampBoundaryIsInclusive(t *testing.T) {
	l := New()
	l.SetSize(40, 20)
	items := make([]Item, 12)
	for i := range items {
		items[i] = Item{TitleText: "row", Filter: "keep", ID: strconv.Itoa(i)}
	}
	l.SetItems(items)
	l.Model.SetFilterText("keep")
	l.Model.Select(3)

	l.SetItems(items[:3]) // exactly one fewer row than the cursor's index
	if got := len(l.Model.VisibleItems()); got != 3 {
		t.Fatalf("expected three rows, got %d", got)
	}
	if got := l.Model.Index(); got != 2 {
		t.Fatalf("cursor = %d with 3 rows, want the last one (2)", got)
	}
	if _, ok := l.Selected(); !ok {
		t.Fatal("a non-empty list must have a selected row")
	}
}

// An empty visible set has no row to land on; the cursor must not go negative,
// which nothing later would repair.
func TestSetItemsClampLeavesAnEmptyListAlone(t *testing.T) {
	l := New()
	l.SetSize(40, 20)
	l.SetItems([]Item{{TitleText: "alpha", Filter: "alpha"}})
	l.Model.SetFilterText("alpha")
	l.SetItems(nil)
	if got := l.Model.Index(); got < 0 {
		t.Fatalf("cursor = %d, want a valid index", got)
	}
}

func motionList() *List {
	l := New()
	items := make([]Item, 8)
	for i := range items {
		items[i] = Item{TitleText: "row" + strconv.Itoa(i), ID: strconv.Itoa(i), Index: i}
	}
	l.SetItems(items)
	l.SetSize(40, 30)
	return l
}

func TestTakeMoveReportsOnce(t *testing.T) {
	l := motionList()
	if _, ok := l.TakeMove(); ok {
		t.Fatal("no move yet")
	}
	l.SelectIndex(3)
	from, ok := l.TakeMove()
	if !ok || from != 0 {
		t.Fatalf("TakeMove = (%d,%v), want (0,true)", from, ok)
	}
	if _, ok := l.TakeMove(); ok {
		t.Fatal("TakeMove must clear the record")
	}
	l.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if from, ok := l.TakeMove(); !ok || from != 3 {
		t.Fatalf("Update move = (%d,%v), want (3,true)", from, ok)
	}
}

func TestSettledMotionMatchesStatic(t *testing.T) {
	l := motionList()
	l.SelectIndex(2)
	before := l.View()
	l.SetMotion(1, -1)
	if got := l.View(); got != before {
		t.Fatal("settled motion must render byte-identical output")
	}
}

func TestTrailMarksFromRow(t *testing.T) {
	l := motionList()
	l.SelectIndex(2)
	l.SetMotion(0.2, 0)
	view := ansi.Strip(l.View())
	if !strings.Contains(view, "▏") {
		t.Fatalf("trail mark missing:\n%s", view)
	}
}

func TestSelectedRowIsMarkedByTheAccentBarAcrossTheWidth(t *testing.T) {
	style.Apply(theme.Default())
	l := motionList()
	l.SetSize(40, 12)
	l.SelectIndex(2)
	view := l.View()
	// Only the selected rows carry the tint.
	tint, _, _ := strings.Cut(lipgloss.NewStyle().Background(style.SelectionTint(true)).Render("x"), "x")
	var marked []string
	for _, r := range strings.Split(view, "\n") {
		bar := strings.Contains(ansi.Strip(r), "▎")
		if bar {
			marked = append(marked, r)
		}
		if bar != strings.HasPrefix(r, tint) || (!bar && strings.Contains(r, "\x1b[48;")) {
			t.Errorf("the tint belongs to the selected rows alone: %q", r)
		}
	}
	if len(marked) == 0 {
		t.Fatal("selected row must carry the accent bar")
	}
	for _, r := range marked {
		if w := lipgloss.Width(r); w != 40 {
			t.Errorf("marked row width = %d, want the list width 40: %q", w, ansi.Strip(r))
		}
	}
	// Moving the selection moves the bar.
	l.SelectIndex(0)
	if first := l.View(); !strings.Contains(ansi.Strip(first), "▎") {
		t.Fatal("the new selection must carry the bar")
	}
}

func TestMonoSelectedRowHasNoTint(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	style.Apply(theme.Mono())
	l := motionList()
	l.SetSize(40, 12)
	l.SelectIndex(1)
	if strings.Contains(l.View(), "\x1b[48;") {
		t.Fatal("mono selection must not paint a background")
	}
}

// The scrollbar belongs to a list that overflows its height; a list whose rows
// all fit shows none.
func TestScrollbarOnlyWhenTheListOverflows(t *testing.T) {
	l := motionList() // 8 rows in 30 lines: all fit
	if v := ansi.Strip(l.View()); strings.Contains(v, "┃") {
		t.Fatalf("a list that fits shows a scrollbar:\n%s", v)
	}
	l.SetSize(40, 8) // too short for 8 rows
	if v := ansi.Strip(l.View()); !strings.Contains(v, "┃") {
		t.Fatalf("an overflowing list should show a scrollbar:\n%s", v)
	}
}

// hasBold reports whether any SGR sequence in s turns on bold (parameter 1).
func hasBold(s string) bool {
	for _, m := range regexp.MustCompile(`\x1b\[([0-9;:]*)m`).FindAllStringSubmatch(s, -1) {
		for _, p := range strings.Split(m[1], ";") {
			if p == "1" {
				return true
			}
		}
	}
	return false
}

// selectedLine returns the rendered line carrying the selection bar.
func selectedLine(t *testing.T, view string) string {
	t.Helper()
	for _, ln := range strings.Split(view, "\n") {
		if strings.Contains(ansi.Strip(ln), "▎") {
			return ln
		}
	}
	t.Fatalf("no selected row in:\n%s", ansi.Strip(view))
	return ""
}

// The pane without focus dims its selection: the bar leaves the accent and the
// title drops its bold, so only the focused pane reads as "live".
func TestListUnfocusedSelectionDims(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	style.Apply(theme.Default())
	l := New()
	l.SetItems([]Item{{TitleText: "alpha"}, {TitleText: "beta"}})
	l.SetSize(40, 10)

	focused := selectedLine(t, l.View())
	if !hasBold(focused) {
		t.Fatalf("focused selection should be bold: %q", focused)
	}
	l.SetFocused(false)
	dim := selectedLine(t, l.View())
	if hasBold(dim) {
		t.Fatalf("unfocused selection must not be bold: %q", dim)
	}
	if dim == focused {
		t.Fatal("unfocused selection must render differently")
	}
	l.SetFocused(true)
	if got := selectedLine(t, l.View()); got != focused {
		t.Fatalf("refocusing must restore the selection: %q vs %q", got, focused)
	}
}

// Mono cannot dim with colour: the bar stays so the selection is still visible.
func TestListUnfocusedSelectionStaysVisibleInMono(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	style.Apply(theme.Mono())
	l := New()
	l.SetItems([]Item{{TitleText: "alpha"}, {TitleText: "beta"}})
	l.SetSize(40, 10)
	l.SetFocused(false)
	if hasBold(selectedLine(t, l.View())) {
		t.Fatal("unfocused mono selection must not be bold")
	}
}

// Glyphs off: the fading selection trail's mark is ASCII.
func TestTrailMarkFoldsWithGlyphsOff(t *testing.T) {
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	icons.Apply(icons.ModeOff)
	l := New()
	l.SetItems([]Item{{TitleText: "alpha"}, {TitleText: "beta"}, {TitleText: "gamma"}})
	l.SetSize(40, 10)
	l.SetMotion(0.5, 0)
	l.Model.Select(1)
	got := ansi.Strip(l.View())
	if strings.Contains(got, "▏") || !strings.Contains(got, "| alpha") {
		t.Errorf("trail mark not folded to |:\n%s", got)
	}
}

// Rows can carry more than one description line; a click still lands on the
// row under it, and compact rows stay one line.
func TestRowLines(t *testing.T) {
	l := New()
	l.SetRowLines(3)
	l.SetSize(40, 20)
	l.SetItems([]Item{{TitleText: "a", DescText: "a1\na2"}, {TitleText: "b", DescText: "b1\nb2"}})
	lines := strings.Split(ansi.Strip(l.View()), "\n")
	var got []string
	for _, ln := range lines {
		got = append(got, strings.Trim(ln, " ▎"))
	}
	if want := []string{"a", "a1", "a2", "", "b", "b1", "b2"}; !slices.Equal(got[1:8], want) {
		t.Errorf("rows = %q, want %q", got[1:8], want)
	}
	for row, want := range map[int]int{1: 0, 3: 0, 5: 1, 7: 1} {
		if at := l.IndexAt(row); at != want {
			t.Errorf("IndexAt(%d) = %d, want %d", row, at, want)
		}
	}
	l.SetCompact(true)
	if got := l.IndexAt(2); got != 1 {
		t.Errorf("compact IndexAt(2) = %d, want 1", got)
	}
}

// headless is a list whose filter somebody else shows.
func headless(w, h, n int) *List {
	l := New()
	l.HideTitleBar()
	l.SetFilterPlaceholder("match any part of the row")
	l.SetCompact(true)
	l.SetSize(w, h)
	rows := make([]Item, n)
	for i := range rows {
		rows[i] = Item{ID: strconv.Itoa(i), TitleText: "row" + strconv.Itoa(i), Filter: "row" + strconv.Itoa(i)}
	}
	l.SetItems(rows)
	return l
}

func typeInto(l *List, s string) {
	for _, r := range s {
		l.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// Without its title bar the first item is on the first row, before, while and
// after filtering, and the list never outgrows the height it was given.
func TestHiddenTitleBarGivesItsRowToTheItems(t *testing.T) {
	l := headless(40, 10, 30)
	check := func(when string) {
		t.Helper()
		rows := strings.Split(ansi.Strip(l.View()), "\n")
		if !strings.Contains(rows[0], "row") || len(rows) > 10 {
			t.Errorf("%s: first of %d rows = %q", when, len(rows), rows[0])
		}
		if l.IndexAt(0) != l.Model.Paginator.Page*l.Model.Paginator.PerPage {
			t.Errorf("%s: the first row is item %d", when, l.IndexAt(0))
		}
	}
	check("unfiltered")
	typeInto(l, "/")
	if !l.SettingFilter() {
		t.Fatal("/ must still start the filter")
	}
	check("filtering, nothing typed")
	typeInto(l, "row1")
	check("filtering")
	if got := len(l.Model.VisibleItems()); got != 11 { // 1 and 10-19, not 21
		t.Errorf("%d rows match, want 11", got)
	}
	l.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !l.FilterApplied() {
		t.Fatal("enter must apply the filter")
	}
	check("applied")
}

// A filter that matches nothing says so on the first row.
func TestHiddenTitleBarSaysNoMatchOnTheFirstRow(t *testing.T) {
	l := headless(40, 10, 3)
	typeInto(l, "/zzz")
	if row := strings.Split(ansi.Strip(l.View()), "\n")[0]; !strings.Contains(row, "Nothing matches") {
		t.Errorf("first row = %q", row)
	}
}

// FilterView is the filter for whoever shows it: the input while typing, the
// term once applied, nothing otherwise. It is as wide as what it says, and cut
// to the room it has.
func TestFilterView(t *testing.T) {
	l := headless(60, 10, 30)
	view := func(w int) string { return ansi.Strip(l.FilterView(w)) }
	if got := view(60); got != "" {
		t.Errorf("no filter: %q", got)
	}
	typeInto(l, "/")
	if got := strings.TrimRight(view(60), " "); got != "/ match any part of the row" {
		t.Errorf("nothing typed: %q", got)
	}
	if got := view(20); lipgloss.Width(got) > 20 || !strings.HasPrefix(got, "/ match") {
		t.Errorf("nothing typed, 20 cells: %q", got)
	}
	typeInto(l, "row1")
	if got := strings.TrimRight(view(60), " "); got != "/ row1" || lipgloss.Width(view(60)) > len("/ row1")+1 {
		t.Errorf("typing: %q", view(60))
	}
	l.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := view(60); got != "/ row1" {
		t.Errorf("applied: %q", got)
	}
	if got := view(5); got != "/ ro…" {
		t.Errorf("applied, 5 cells: %q", got)
	}
	l.ResetFilter()
	if got := view(60); got != "" {
		t.Errorf("cleared: %q", got)
	}
}

// However little room there is, the end being typed at stays in sight.
func TestFilterViewKeepsTheCursorInSight(t *testing.T) {
	l := headless(60, 10, 30)
	typeInto(l, "/abcdefghijklmnopqrstuvwxyz")
	got := ansi.Strip(l.FilterView(20))
	if !strings.HasPrefix(got, "/ ") || !strings.Contains(got, "xyz") || strings.Contains(got, "abc") || lipgloss.Width(got) > 20 {
		t.Errorf("20 cells: %q, want the end of the term", got)
	}
	l.Model.FilterInput.CursorStart()
	if got := ansi.Strip(l.FilterView(20)); !strings.Contains(got, "abc") {
		t.Errorf("cursor at the start: %q, want the start of the term", got)
	}
	if got := ansi.Strip(l.FilterView(60)); !strings.Contains(got, "abcdefghijklmnopqrstuvwxyz") {
		t.Errorf("60 cells: %q, want the whole term", got)
	}
}

// The filter reads a row's Filter text but marks its title, and the two often
// differ: the marks must sit on the letters that matched, or nowhere.
func TestFilterMarksTheMatchInTheTitle(t *testing.T) {
	for _, tc := range []struct {
		name        string
		item        Item
		term, marks string
	}{
		{"same text", Item{TitleText: "user:anne"}, "anne", "anne"},
		{"a mark before the name", Item{TitleText: "✓ organization.member.added", Filter: "organization.member.added member added"}, "member", "member"},
		{"columns", Item{TitleText: "user:anne    reader → repo:cli", Filter: "user:anne reader repo:cli"}, "repo:cli", "repo:cli"},
		{"text the title leaves out", Item{TitleText: "user:anne", Filter: "check user:anne"}, "check", ""},
		{"wide letters", Item{TitleText: "→ zoë é", Filter: "zoë é"}, "é", "é"},
		{"across two words", Item{TitleText: "user:anne    reader", Filter: "user:anne reader"}, "anne reader", "annereader"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := New()
			l.SetItems([]Item{tc.item})
			l.SetSize(60, 10)
			l.Model.SetFilterText(tc.term)
			if got := underlined(l.View()); got != tc.marks {
				t.Errorf("underlined %q, want %q", got, tc.marks)
			}
		})
	}
}

// underlined returns the letters of a rendered view drawn underlined, without
// spaces.
func underlined(view string) string {
	var b strings.Builder
	on := false
	for _, part := range regexp.MustCompile(`\x1b\[[0-9;:]*m|[^\x1b]+`).FindAllString(view, -1) {
		if codes, ok := strings.CutPrefix(part, "\x1b["); ok {
			codes = strings.TrimSuffix(codes, "m")
			on = codes != "" && codes != "0" && (on || slices.Contains(strings.Split(codes, ";"), "4"))
			continue
		}
		if on {
			b.WriteString(strings.Join(strings.Fields(part), ""))
		}
	}
	return b.String()
}

// A cut row says so with an ellipsis, the selected one like the others.
func TestCutRowsEndInAnEllipsis(t *testing.T) {
	long := strings.Repeat("abcdefghij", 6)
	for _, width := range []int{12, 30} {
		l := New()
		l.SetItems([]Item{{TitleText: long, DescText: long}, {TitleText: long, DescText: long}})
		l.SetSize(width, 12)
		rows := 0
		for _, row := range strings.Split(ansi.Strip(l.View()), "\n") {
			if !strings.Contains(row, "abc") {
				continue
			}
			rows++
			if w := lipgloss.Width(row); !strings.HasSuffix(row, "…") || w != width {
				t.Errorf("width %d: row %q is %d wide, want an ellipsis in the last column", width, row, w)
			}
		}
		if rows != 4 {
			t.Errorf("width %d: %d rows show the text, want 4", width, rows)
		}
	}
}

func TestMatchWords(t *testing.T) {
	rows := []string{"user:anne reader repo:one", "team:planning owner repo:two", "user:ANNE admin repo:one"}
	for _, c := range []struct {
		term string
		want []int // rows, in list order
	}{
		{"ann", []int{0, 1, 2}},   // pl-ann-ing contains it
		{"anne", []int{0, 2}},     // not the letters scattered over a row
		{"one anne", []int{0, 2}}, // every word, any order
		{"anne two", nil},
		{"  ", []int{0, 1, 2}}, // blanks alone filter nothing
	} {
		var got []int
		for _, r := range matchWords(c.term, rows) {
			got = append(got, r.Index)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("matchWords(%q) rows = %v, want %v", c.term, got, c.want)
		}
	}
}

// Matched indexes are rune positions in the row's own text, sorted and unique.
func TestMatchWordsMarks(t *testing.T) {
	for _, c := range []struct {
		term, row string
		want      []int
	}{
		{"anne", "user:anne reader repo:one", []int{5, 6, 7, 8}},
		{"an ann", "user:anne reader repo:one", []int{5, 6, 7}},
		// Lower-casing changes the byte length of İ, not the rune positions.
		{"str", "İstanbul straße", []int{9, 10, 11}},
		{"ist", "İstanbul straße", []int{0, 1, 2}},
		{"STRASSE straße", "İstanbul straße", nil},
	} {
		ranks := matchWords(c.term, []string{c.row})
		if c.want == nil {
			if len(ranks) != 0 {
				t.Errorf("matchWords(%q, %q) = %v, want no match", c.term, c.row, ranks)
			}
			continue
		}
		if len(ranks) != 1 || !slices.Equal(ranks[0].MatchedIndexes, c.want) {
			t.Errorf("matchWords(%q, %q) = %v, want marks %v", c.term, c.row, ranks, c.want)
		}
	}
}

// Typing a filter hides the rows that only hold the letters apart, and leaves
// the rest in their original order.
func TestFilterKeepsRowOrder(t *testing.T) {
	l := New()
	l.SetSize(60, 20)
	l.SetItems([]Item{
		{TitleText: "team reads all"},
		{TitleText: "r-e-a-d-e-r"},
		{TitleText: "repo:cli viewer and admin"},
		{TitleText: "reader"},
	})
	typeInto(l, "/read")
	var got []string
	for _, it := range l.Model.VisibleItems() {
		got = append(got, it.(Item).TitleText)
	}
	if want := []string{"team reads all", "reader"}; !slices.Equal(got, want) {
		t.Fatalf("visible = %q, want %q", got, want)
	}
}

// A pasted filter is one line: its words are joined by single spaces.
func TestAPastedFilterIsOneLine(t *testing.T) {
	for paste, want := range map[string]string{
		" user:anne\r\n\towner\n": "check user:anne owner",
		" POST":                   "check POST",
		"a  b ":                   "checka  b ",
		"\r\nPOST \n":             "checkPOST ",
		"a \n b":                  "checka b",
	} {
		l := New()
		l.SetSize(40, 10)
		l.SetItems([]Item{{TitleText: "user:anne owner doc:1"}})
		l.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
		l.Update(tea.PasteMsg{Content: "check"})
		l.Update(tea.PasteMsg{Content: paste})
		if got := l.Model.FilterValue(); got != want {
			t.Errorf("%q: filter = %q, want %q", paste, got, want)
		}
	}
}

// A find with no hit stays as it was typed when the keys that move to a row
// are pressed: there is none to move to. Enter leaves it.
func TestAFindWithNoHitIsKept(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{{Code: tea.KeyDown}, {Code: tea.KeyUp}, {Code: tea.KeyTab}, {Code: tea.KeyTab, Mod: tea.ModShift}} {
		l := New()
		l.SetSize(40, 10)
		l.SetItems([]Item{{TitleText: "user:anne owner doc:1"}})
		l.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
		l.Update(tea.PasteMsg{Content: "zzz"})
		l.Update(k)
		if got := l.Model.FilterValue(); got != "zzz" || !l.SettingFilter() {
			t.Errorf("%s: filter = %q, typing %v", k.String(), got, l.SettingFilter())
		}
		l.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		if l.Model.FilterValue() != "" || l.SettingFilter() {
			t.Errorf("esc did not clear it")
		}
	}
	l := New()
	l.SetSize(40, 10)
	l.SetItems([]Item{{TitleText: "user:anne owner doc:1"}})
	l.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	l.Update(tea.PasteMsg{Content: "zzz"})
	l.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if l.SettingFilter() {
		t.Error("enter did not leave the find")
	}
}

// The rows are those of the text as it stands as soon as it is typed, so that
// the next key can't act on a row the find has left out.
func TestAFindIsAppliedAsItIsTyped(t *testing.T) {
	l := New()
	l.SetSize(40, 10)
	l.SetItems([]Item{{ID: "anne", TitleText: "user:anne"}, {ID: "antoinette", TitleText: "user:antoinette"}})
	l.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	var later []tea.Cmd
	for _, r := range "ant" {
		later = append(later, l.Update(tea.KeyPressMsg{Code: r, Text: string(r)}))
	}
	check := func(when string) {
		t.Helper()
		if it, ok := l.Selected(); !ok || it.ID != "antoinette" || len(l.Model.VisibleItems()) != 1 {
			t.Errorf("%s: %q selected of %d rows, want antoinette alone", when, it.ID, len(l.Model.VisibleItems()))
		}
	}
	check("typed")
	// What bubbles matches in the background lands in any order.
	var deliver func(tea.Cmd)
	deliver = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		done := make(chan tea.Msg, 1)
		go func() { done <- cmd() }()
		select {
		case msg := <-done:
			if batch, ok := msg.(tea.BatchMsg); ok {
				for _, c := range batch {
					deliver(c)
				}
			} else if matches, ok := msg.(list.FilterMatchesMsg); ok {
				l.Update(matches)
			}
		case <-time.After(100 * time.Millisecond): // a cursor blink
		}
	}
	for i := len(later) - 1; i >= 0; i-- {
		deliver(later[i])
	}
	check("after the late matches")
}
