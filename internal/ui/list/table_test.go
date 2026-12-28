package list

import (
	"image/color"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
)

func tupleTable(t *testing.T, w int) *List {
	t.Helper()
	l := New()
	l.SetName("t")
	l.SetColumns([]Column{
		{Title: "User", Min: 10, Weight: 2},
		{Title: "Relation", Min: 8, Weight: 1, Drop: 2},
		{Title: "Object", Min: 10, Weight: 2},
		{Title: "Written", Min: 8, Drop: 1},
	})
	l.SetSize(w, 8)
	l.SetItems([]Item{
		{TitleText: "user:anne", DescText: "reader repo:cli", ID: "a", Cells: []string{"user:anne", "reader", "repo:cli", "just now"}},
		{TitleText: "user:beth", DescText: "writer repo:docs", ID: "b", Cells: []string{"user:beth", "writer", "repo:docs", "3m ago"}},
	})
	return l
}

func plainLines(t *testing.T, l *List) []string {
	t.Helper()
	return strings.Split(ansi.Strip(hit.Strip(l.View())), "\n")
}

func TestTableHeaderAndRows(t *testing.T) {
	lines := plainLines(t, tupleTable(t, 60))
	if len(lines) != 8 {
		t.Fatalf("%d lines, want 8", len(lines))
	}
	head, row := lines[1], lines[2]
	for i, want := range []string{"User", "Relation", "Object", "Written"} {
		cell := []string{"user:anne", "reader", "repo:cli", "just now"}[i]
		at := strings.Index(head, want)
		if at < 0 || lipgloss.Width(head[:at]) != lipgloss.Width(row[:strings.Index(row, cell)]) {
			t.Fatalf("%s is not over %s:\n%s\n%s", want, cell, head, row)
		}
	}
	if !strings.Contains(lines[3], "user:beth") {
		t.Fatalf("rows are one line each:\n%s", strings.Join(lines, "\n"))
	}
}

func TestTableDropsColumnsInOrder(t *testing.T) {
	for _, tc := range []struct {
		w    int
		want string
	}{
		{44, "User Relation Object Written"},
		{40, "User Relation Object"},
		{30, "User Object"},
	} {
		got := strings.Join(strings.Fields(plainLines(t, tupleTable(t, tc.w))[1]), " ")
		if got != tc.want {
			t.Errorf("width %d: header %q, want %q", tc.w, got, tc.want)
		}
	}
}

func TestTableNeverWiderThanItsPane(t *testing.T) {
	l := tupleTable(t, 40)
	l.SetItems([]Item{
		{Cells: []string{"user:日本語日本語日本語日本語", "閲覧者閲覧者閲覧者", "document:a-very-long-roadmap-2026", "just now"}},
		{Cells: []string{"the quick brown fox jumps", "r", "o", "w"}},
	})
	for _, w := range []int{60, 40, 23, 12, 5, 2, 1} {
		l.SetSize(w, 8)
		for _, line := range plainLines(t, l) {
			if got := lipgloss.Width(line); got > max(w, 2) {
				t.Fatalf("width %d: %d cells: %q", w, got, line)
			}
		}
	}
}

// An ID keeps both ends, which tell it from its neighbours; words keep their start.
func TestTableCutsLongCells(t *testing.T) {
	l := tupleTable(t, 40)
	l.SetItems([]Item{{Cells: []string{"document:a-very-long-roadmap-2026", "the quick brown fox", "o", ""}}})
	row := plainLines(t, l)[2]
	if !strings.Contains(row, "docu") || !strings.Contains(row, "2026") || !strings.Contains(row, "…") {
		t.Errorf("the ID should lose its middle: %q", row)
	}
	if !strings.Contains(row, "the q") || strings.Contains(row, "fox") {
		t.Errorf("words should lose their end: %q", row)
	}
}

func TestTableSelectedRow(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	tinted := func(line string) bool { return strings.Contains(line, "48;2;") }

	style.Apply(theme.Default())
	l := tupleTable(t, 60)
	on := strings.Split(l.View(), "\n")
	if !strings.HasPrefix(ansi.Strip(hit.Strip(on[2])), "▎ user:anne") || !tinted(on[2]) || tinted(on[3]) {
		t.Errorf("focused: bar and tint on the selected row only: %q / %q", on[2], on[3])
	}
	l.SetFocused(false)
	off := strings.Split(l.View(), "\n")
	if !strings.HasPrefix(ansi.Strip(hit.Strip(off[2])), "  user:anne") || !tinted(off[2]) {
		t.Errorf("unfocused: the tint alone: %q", off[2])
	}

	style.Apply(theme.Mono())
	l.Restyle()
	mono := plainLines(t, l)
	if !strings.HasPrefix(mono[2], "▎ user:anne") || !strings.HasPrefix(mono[3], "  user:beth") {
		t.Errorf("mono keeps the marker: %q / %q", mono[2], mono[3])
	}
}

// A column has its own colour, another one on the selected row, or neither: then
// it is the row's name, which is bold in the accent when selected.
func TestTableCellColours(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	style.Apply(theme.Default())
	l := New()
	l.SetColumns([]Column{{Title: "Name", Min: 6}, {Title: "Kind", Min: 6, Tint: style.Muted, Lit: style.Green, Bold: true}, {Title: "Age", Min: 6, Tint: style.Muted}})
	l.SetItems([]Item{{Cells: []string{"n0", "k0", "a0"}}, {Cells: []string{"n1", "k1", "a1"}}})
	l.SetSize(40, 8)
	cell := func(text string) (fg string, bold bool) {
		t.Helper()
		before, _, ok := strings.Cut(hit.Strip(l.View()), text)
		if !ok {
			t.Fatalf("no cell %q", text)
		}
		sgr := before[strings.LastIndex(before, "\x1b["):]
		return colourOf(sgr), hasBold(sgr)
	}
	for _, c := range []struct {
		text string
		fg   color.Color
		bold bool
	}{
		{"n0", style.Primary, true}, {"k0", style.Green, true}, {"a0", style.Muted, false},
		{"n1", style.Fg, false}, {"k1", style.Muted, false}, {"a1", style.Muted, false},
	} {
		want := colourOf(lipgloss.NewStyle().Foreground(c.fg).Render("x"))
		if fg, bold := cell(c.text); fg != want || bold != c.bold {
			t.Errorf("%s: colour %s bold %t, want %s %t", c.text, fg, bold, want, c.bold)
		}
	}
}

// colourOf is the text colour the escape sequences of s set.
func colourOf(s string) string {
	_, rest, _ := strings.Cut(s, "38;2;")
	parts := strings.FieldsFunc(rest, func(r rune) bool { return r == ';' || r == 'm' })
	return strings.Join(parts[:min(3, len(parts))], ";")
}

func TestTableRowsAreRegionsOverTheWholeWidth(t *testing.T) {
	l := tupleTable(t, 60)
	view := l.View()
	_, m := hit.Scan(view, "", nil)
	for _, x := range []int{0, 30, 59} {
		if h, ok := m.Press(x, 3); !ok || h.ID != "row:t:1" {
			t.Errorf("x=%d: %+v, %t", x, h, ok)
		}
	}
	if _, ok := m.Press(3, 1); ok {
		t.Error("the header is not a row")
	}
	if l.IndexAt(1) != -1 || l.IndexAt(3) != 1 {
		t.Errorf("IndexAt: header %d, second row %d", l.IndexAt(1), l.IndexAt(3))
	}
}

func TestTableFiltersByItsFilterText(t *testing.T) {
	l := tupleTable(t, 60)
	l.SetItems([]Item{
		{TitleText: "a", Filter: "user:anne reader", Cells: []string{"user:anne", "reader"}},
		{TitleText: "b", Filter: "user:beth writer", Cells: []string{"user:beth", "writer"}},
	})
	l.Model.SetFilterText("beth")
	got := strings.Join(plainLines(t, l), "\n")
	if strings.Contains(got, "anne") || !strings.Contains(got, "user:beth") {
		t.Fatalf("filtered table:\n%s", got)
	}
}

func TestTwoLineFallback(t *testing.T) {
	l := tupleTable(t, 40)
	l.SetTwoLine(true)
	lines := plainLines(t, l)
	if len(lines) != 8 || !strings.Contains(lines[1], "user:anne") || !strings.Contains(lines[2], "reader repo:cli") {
		t.Fatalf("title over description:\n%s", strings.Join(lines, "\n"))
	}
	if strings.Contains(strings.Join(lines, "\n"), "Relation") {
		t.Fatal("no header in the two-line form")
	}
	l.SetTwoLine(false)
	if !strings.Contains(plainLines(t, l)[1], "Relation") {
		t.Fatal("the table should be back")
	}
}

func TestTablePagesByTheRowsOnScreen(t *testing.T) {
	l := tupleTable(t, 60)
	l.SetItems(numbered(30)) // 8 lines: title bar, header, six rows
	l.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	if got := l.Model.Index(); got != 6 {
		t.Fatalf("pgdown moved to %d, want 6", got)
	}
}

// The rows stop a column short of the scrollbar.
func TestScrollbarStandsClear(t *testing.T) {
	long := strings.Repeat("x", 80)
	table := tupleTable(t, 40)
	table.SetItems([]Item{{Cells: []string{long, long, long, long}}})
	plain := New()
	plain.SetSize(40, 8)
	for name, l := range map[string]*List{"table": table, "list": plain} {
		items := make([]Item, 20)
		for i := range items {
			items[i] = Item{TitleText: long, DescText: long, Cells: []string{long, long, long, long}}
		}
		l.SetItems(items)
		for _, line := range plainLines(t, l) {
			if r := []rune(line); r[len(r)-2] != ' ' {
				t.Errorf("%s: no blank column before the bar: %q", name, line)
			}
		}
	}
}

func TestTableUnderlinesOnlyTheCellsFiltered(t *testing.T) {
	l := tupleTable(t, 60)
	l.SetItems([]Item{
		{Filter: "user:mia reader repo:cli", Cells: []string{"user:mia", "reader", "repo:cli", "3m ago"}},
	})
	l.Model.SetFilterText("m")
	row := strings.Split(hit.Strip(l.View()), "\n")[2]
	var underlined strings.Builder
	for _, part := range regexp.MustCompile(`\x1b\[([0-9;:]*)m([^\x1b]*)`).FindAllStringSubmatch(row, -1) {
		if slices.Contains(strings.Split(part[1], ";"), "4") {
			underlined.WriteString(part[2])
		}
	}
	if got := underlined.String(); got != "m" || !strings.Contains(ansi.Strip(row), "3m ago") {
		t.Errorf("underlined %q in %q", got, ansi.Strip(row))
	}
}

func TestTableHeaderLosesItsEnd(t *testing.T) {
	l := tupleTable(t, 12) // too narrow for "Relation" or "Written"
	l.SetColumns([]Column{{Title: "Relation", Min: 6}})
	if head := strings.TrimSpace(plainLines(t, l)[1]); head != "Relat…" {
		t.Errorf("header = %q", head)
	}
}

func TestFilterLineNeverWiderThanItsPane(t *testing.T) {
	l := New()
	l.SetFilterPlaceholder("match any field of the tuple")
	l.SetItems(numbered(3))
	l.SetSize(12, 8)
	l.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, line := range plainLines(t, l) {
		if w := lipgloss.Width(line); w > 12 {
			t.Errorf("%d cells: %q", w, line)
		}
	}
}

// A row's last word keeps clear of the end of its fill, unless the two cells
// would cost a column.
func TestTableRowsHaveRoomAtTheEnd(t *testing.T) {
	for w, pad := range map[int]int{60: 2, 120: 2} {
		for _, line := range plainLines(t, tupleTable(t, w))[1:4] {
			if got := len(line) - len(strings.TrimRight(line, " ")); got < pad {
				t.Errorf("width %d: %d cells after the row, want %d: %q", w, got, pad, line)
			}
		}
	}
}
