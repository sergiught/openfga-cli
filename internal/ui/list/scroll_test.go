package list

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

func numbered(n int) []Item {
	items := make([]Item, n)
	for i := range items {
		id := fmt.Sprintf("item%02d", i)
		items[i] = Item{TitleText: id, ID: id, Index: i}
	}
	return items
}

// oneLine is a named list of one-line rows, under its title bar.
func oneLine(t *testing.T, n, w, h int) *List {
	t.Helper()
	l := New()
	l.SetName("t")
	l.SetCompact(true)
	l.SetSize(w, h)
	l.SetItems(numbered(n))
	return l
}

// shown is the item numbers on screen, in order.
func shown(t *testing.T, l *List) []string {
	t.Helper()
	var ids []string
	for _, line := range strings.Split(ansi.Strip(hit.Strip(l.View())), "\n") {
		if i := strings.Index(line, "item"); i >= 0 {
			ids = append(ids, line[i+4:i+6])
		}
	}
	return ids
}

// press is what the screen reports for a click on the first cell of the n-th
// row of the view.
func press(t *testing.T, view string, n int) hit.Hit {
	t.Helper()
	_, m := hit.Scan(view, "", nil)
	r, ok := m.Find(fmt.Sprintf("row:t:%d", n))
	if !ok {
		t.Fatalf("no row %d in:\n%s", n, ansi.Strip(hit.Strip(view)))
	}
	h, _ := m.Press(r.X, r.Y)
	return h
}

func selectedID(t *testing.T, l *List) string {
	t.Helper()
	it, ok := l.Selected()
	if !ok {
		t.Fatal("nothing selected")
	}
	return it.ID
}

func TestKeysScrollByRow(t *testing.T) {
	l := oneLine(t, 30, 30, 6) // a title bar and five rows
	if got := shown(t, l); !slices.Equal(got, []string{"00", "01", "02", "03", "04"}) {
		t.Fatalf("first view shows %v", got)
	}
	for range 5 {
		l.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if got := shown(t, l); !slices.Equal(got, []string{"01", "02", "03", "04", "05"}) {
		t.Fatalf("one past the bottom shows %v", got)
	}
	l.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	if got := shown(t, l); got[len(got)-1] != "29" || selectedID(t, l) != "item29" {
		t.Fatalf("G shows %v", got)
	}
	l.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	if got := shown(t, l); got[0] != "00" {
		t.Fatalf("g shows %v", got)
	}
	l.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	if got := selectedID(t, l); got != "item05" || !slices.Contains(shown(t, l), "05") {
		t.Fatalf("pgdown selects %s and shows %v", got, shown(t, l))
	}
}

func TestWheelMovesTheViewOnly(t *testing.T) {
	l := oneLine(t, 30, 30, 6)
	l.View()
	l.Wheel(3)
	if got := shown(t, l); got[0] != "03" || selectedID(t, l) != "item00" {
		t.Fatalf("after the wheel: %v, selected %s", got, selectedID(t, l))
	}
	l.SetItems(numbered(30)) // a reload keeps the place
	if got := shown(t, l); got[0] != "03" {
		t.Fatalf("after a reload: %v", got)
	}
	// A key brings the selection back, even one that cannot move it.
	l.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if got := shown(t, l); got[0] != "00" {
		t.Fatalf("after up: %v", got)
	}
	l.Wheel(100)
	if got := shown(t, l); !slices.Equal(got, []string{"25", "26", "27", "28", "29"}) {
		t.Fatalf("wheel past the end: %v", got)
	}
	l.Wheel(-100)
	if got := shown(t, l); got[0] != "00" {
		t.Fatalf("wheel past the start: %v", got)
	}
}

func TestSelectIDScrollsIntoView(t *testing.T) {
	l := oneLine(t, 30, 30, 6)
	l.View()
	l.SelectID("item20")
	if got := shown(t, l); !slices.Contains(got, "20") {
		t.Fatalf("selected row not shown: %v", got)
	}
}

func TestScrollbarOnlyWhenRowsDoNotFit(t *testing.T) {
	fits := oneLine(t, 5, 30, 6)
	_, m := hit.Scan(fits.View(), "", nil)
	if _, ok := m.Find("scrollbar:t"); ok || strings.ContainsAny(ansi.Strip(fits.View()), "┃│") {
		t.Fatalf("five rows fit:\n%s", ansi.Strip(hit.Strip(fits.View())))
	}

	l := oneLine(t, 30, 30, 6)
	view, m := hit.Scan(l.View(), "", nil)
	lines := strings.Split(ansi.Strip(view), "\n")
	if len(lines) != 6 {
		t.Fatalf("%d lines, want 6:\n%s", len(lines), ansi.Strip(view))
	}
	for i, line := range lines[1:] {
		if w := lipgloss.Width(line); w != 30 || !strings.HasSuffix(line, "┃") && !strings.HasSuffix(line, "│") {
			t.Fatalf("line %d has no scrollbar in the last column: %q", i+1, line)
		}
	}
	bar, ok := m.Area(29, 5)
	if !ok || bar.ID != "scrollbar:t" || bar.Y != 4 {
		t.Fatalf("bottom of the scrollbar = %+v, %t", bar, ok)
	}
	if area, ok := m.Area(3, 3); !ok || area.ID != "list:t" {
		t.Fatalf("over the rows = %+v, %t", area, ok)
	}
	l.ScrollTo(bar.Y)
	if got := shown(t, l); got[len(got)-1] != "29" || selectedID(t, l) != "item00" {
		t.Fatalf("press on the bottom: %v, selected %s", got, selectedID(t, l))
	}
	l.ScrollTo(0)
	if got := shown(t, l); got[0] != "00" {
		t.Fatalf("press on the top: %v", got)
	}
}

func TestNoPageLineAndNoNameNoRegions(t *testing.T) {
	l := New()
	l.SetSize(30, 9)
	l.SetItems(numbered(30))
	view := l.View()
	if view != hit.Strip(view) {
		t.Fatal("a list without a name must draw no regions")
	}
	if plain := ansi.Strip(view); strings.Contains(plain, "•") || lipgloss.Height(view) != 9 {
		t.Fatalf("want 9 lines and no page line:\n%s", plain)
	}
}

func TestPress(t *testing.T) {
	l := oneLine(t, 30, 30, 6)
	view := l.View()
	_, m := hit.Scan(view, "", nil)
	// The whole row answers, up to the gap before the scrollbar.
	if h, ok := m.Press(27, 3); !ok || h.ID != "row:t:2" {
		t.Fatalf("end of the third row = %+v, %t", h, ok)
	}
	if got := l.Press(press(t, view, 2)); got != PressMoved || selectedID(t, l) != "item02" {
		t.Fatalf("first press: %v, selected %s", got, selectedID(t, l))
	}
	if got := l.Press(press(t, view, 2)); got != PressAgain {
		t.Fatalf("second press: %v", got)
	}
	for _, id := range []string{"row:t:9", "row:other:1", "key:a"} {
		if got := l.Press(hit.Hit{ID: id}); got != PressNone {
			t.Errorf("press on %s: %v", id, got)
		}
	}
}

func TestPressFollowsTheItemAfterAReload(t *testing.T) {
	l := oneLine(t, 5, 30, 8)
	view := l.View()
	items := numbered(5)
	l.SetItems(append([]Item{{TitleText: "new", ID: "new"}}, items...))
	if got := l.Press(press(t, view, 2)); got != PressMoved || selectedID(t, l) != "item02" {
		t.Fatalf("press: %v, selected %s", got, selectedID(t, l))
	}
	l.SetItems(items[3:])
	if got := l.Press(press(t, view, 1)); got != PressNone {
		t.Fatalf("press on a row that is gone: %v", got)
	}
}

func TestPressFollowsTheItemAfterAFilterChange(t *testing.T) {
	l := oneLine(t, 15, 30, 16)
	view := l.View()
	l.Model.SetFilterText("item1")
	if got := l.Press(press(t, view, 12)); got != PressMoved || selectedID(t, l) != "item12" {
		t.Fatalf("press: %v, selected %s", got, selectedID(t, l))
	}
	if got := l.Press(press(t, view, 2)); got != PressNone {
		t.Fatalf("press on a row the filter hid: %v", got)
	}
}

// Rows without an ID are told apart by what they show.
func TestPressWithoutIDs(t *testing.T) {
	l := oneLine(t, 0, 30, 8)
	l.SetItems([]Item{{TitleText: "alpha"}, {TitleText: "beta"}})
	view := l.View()
	l.SetItems([]Item{{TitleText: "new"}, {TitleText: "alpha"}, {TitleText: "beta"}})
	if got := l.Press(press(t, view, 1)); got != PressMoved || l.Model.Index() != 2 {
		t.Fatalf("press: %v, index %d", got, l.Model.Index())
	}
}

// While the filter is typed, enter would accept it, so a second press must not
// ask for one.
func TestPressWhileTypingAFilter(t *testing.T) {
	l := oneLine(t, 5, 30, 8)
	l.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	view := l.View()
	if got := l.Press(press(t, view, 0)); got != PressMoved {
		t.Fatalf("press: %v", got)
	}
}

func TestCounts(t *testing.T) {
	l := oneLine(t, 15, 30, 8)
	l.Model.SetFilterText("item1")
	if s, total := l.Counts(); s != 5 || total != 15 {
		t.Fatalf("counts = %d of %d", s, total)
	}
}

// Title over description, with a blank row between items.
func TestTwoLineRowsScrollAndPress(t *testing.T) {
	l := New()
	l.SetName("t")
	l.SetSize(30, 9) // a title bar, then three items of two lines and two gaps
	l.SetItems(numbered(10))
	if got := shown(t, l); !slices.Equal(got, []string{"00", "01", "02"}) {
		t.Fatalf("first view shows %v", got)
	}
	for range 3 {
		l.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	view, m := hit.Scan(l.View(), "", nil)
	if got := shown(t, l); !slices.Equal(got, []string{"01", "02", "03"}) || lipgloss.Height(view) != 9 {
		t.Fatalf("one past the bottom shows %v:\n%s", got, ansi.Strip(view))
	}
	for y, want := range map[int]string{1: "row:t:0", 2: "row:t:0", 4: "row:t:1", 8: "row:t:2"} {
		if h, ok := m.Press(5, y); !ok || h.ID != want {
			t.Errorf("line %d = %+v, %t; want %s", y, h, ok, want)
		}
	}
	if _, ok := m.Press(5, 3); ok {
		t.Error("the blank line between items is not a row")
	}
	if got := l.Press(hit.Hit{ID: "row:t:1"}); got != PressMoved || selectedID(t, l) != "item02" {
		t.Fatalf("press: %v, selected %s", got, selectedID(t, l))
	}
}

func TestPressTakesTheNearestOfEquals(t *testing.T) {
	l := oneLine(t, 0, 30, 8)
	same := Item{TitleText: "same"}
	l.SetItems([]Item{same, {TitleText: "other"}, same})
	view := l.View()
	// The pressed row was third; the twin now fourth is nearer to that than
	// the one still first.
	l.SetItems([]Item{same, {TitleText: "new"}, {TitleText: "other"}, same})
	if got := l.Press(press(t, view, 2)); got != PressMoved || l.Model.Index() != 3 {
		t.Fatalf("press: %v, index %d", got, l.Model.Index())
	}
}

func TestHeadingsShowWithTheRowUnderThem(t *testing.T) {
	l := oneLine(t, 0, 30, 6) // five rows
	items := numbered(12)
	items[0].Heading, items[1].Heading = true, true
	l.SetItems(items)
	l.SelectIndex(11)
	l.View()
	l.SelectIndex(2)
	if got := shown(t, l); got[0] != "00" {
		t.Fatalf("the headings above the row should show: %v", got)
	}
}

// Selecting the row that is already selected brings it back.
func TestSelectIndexShowsTheRow(t *testing.T) {
	l := oneLine(t, 30, 30, 6)
	l.View()
	l.Wheel(10)
	l.SelectIndex(0)
	if got := shown(t, l); got[0] != "00" {
		t.Fatalf("view shows %v", got)
	}
}

func TestReloadKeepsAWheeledView(t *testing.T) {
	items := numbered(30)
	for name, tc := range map[string]struct {
		reload   []Item
		reselect bool
	}{
		"inserted above":           {append([]Item{{TitleText: "new", ID: "new"}}, items...), false},
		"inserted above, selected": {append([]Item{{TitleText: "new", ID: "new"}}, items...), true},
		"removed above":            {items[2:], false},
		"removed above, selected":  {items[2:], true},
		"top row gone":             {slices.Concat(items[:10], items[11:]), true},
	} {
		l := oneLine(t, 30, 30, 6)
		l.SelectIndex(4)
		l.View()
		l.Wheel(10) // rows 10 to 14, the selection far above
		l.View()
		l.SetItems(tc.reload)
		if tc.reselect {
			l.SelectID("item04")
		}
		want := []string{"10", "11", "12", "13", "14"}
		if name == "top row gone" {
			want = []string{"11", "12", "13", "14", "15"}
		}
		if got := shown(t, l); !slices.Equal(got, want) {
			t.Errorf("%s: view shows %v, want %v", name, got, want)
		}
	}
}

// A row the caller picks after a reload is shown, wheeled or not.
func TestSelectingAnotherRowEndsAWheeledView(t *testing.T) {
	l := oneLine(t, 30, 30, 6)
	l.View()
	l.Wheel(10)
	l.SetItems(numbered(30))
	l.SelectID("item25")
	if got := shown(t, l); !slices.Contains(got, "25") {
		t.Fatalf("view shows %v", got)
	}
}

// With nothing typed the filter narrows nothing and draws no selection, so a
// press or enter closes it.
func TestBlankFilterClosesOnAPressOrEnter(t *testing.T) {
	for _, n := range []int{0, 2} {
		l := oneLine(t, 5, 30, 8)
		l.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
		require.True(t, l.SettingFilter())
		assert.Equal(t, PressMoved, l.Press(press(t, l.View(), n)), "row %d does not open on the press that closes the filter", n)
		assert.False(t, l.SettingFilter())
		assert.Equal(t, fmt.Sprintf("item%02d", n), selectedID(t, l))
	}

	l := oneLine(t, 5, 30, 8)
	l.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	l.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.False(t, l.SettingFilter())
	assert.Equal(t, "item00", selectedID(t, l))
}
