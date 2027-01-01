package list

import (
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Rows of two lines stand on each other: a blank one between them took a third
// of a short window.
func TestTwoLineRowsHaveNoBlankRowBetweenThem(t *testing.T) {
	items := []Item{{ID: "1", TitleText: "anne", DescText: "owner doc:1"}, {ID: "2", TitleText: "bob", DescText: "viewer doc:2"}}
	table := New()
	table.SetColumns([]Column{{Title: "User"}})
	table.SetTwoLine(true)
	for name, l := range map[string]*List{"plain": New(), "table drawn as two lines": table} {
		l.HideTitleBar()
		l.SetSize(40, 10)
		l.SetItems(items)
		rows := strings.Split(ansi.Strip(l.View()), "\n")
		if !strings.Contains(rows[2], "bob") {
			t.Errorf("%s: the second row does not follow the first:\n%s", name, strings.Join(rows, "\n"))
		}
		if got := l.IndexAt(2); got != 1 {
			t.Errorf("%s: line 2 is row %d, want 1", name, got)
		}
	}
}

// Three lines a row still want a gap, or one runs into the next.
func TestTallerRowsKeepTheirGap(t *testing.T) {
	l := New()
	l.HideTitleBar()
	l.SetRowLines(3)
	l.SetSize(40, 10)
	l.SetItems([]Item{{ID: "1", TitleText: "anne", DescText: "a\nb"}, {ID: "2", TitleText: "bob", DescText: "c\nd"}})
	if rows := strings.Split(ansi.Strip(l.View()), "\n"); !strings.Contains(rows[4], "bob") {
		t.Errorf("rows:\n%s", strings.Join(rows, "\n"))
	}
}

func TestNoMatchSaysWhatAndHowToGetBack(t *testing.T) {
	l := headless(60, 10, 3)
	typeInto(l, "/zzzz")
	want := `  Nothing matches "zzzz". esc clears the filter.`
	if got := strings.TrimRight(strings.Split(ansi.Strip(l.View()), "\n")[0], " "); got != want {
		t.Errorf("first row = %q, want %q", got, want)
	}
}

// A long term, or a narrow pane, never costs the way out.
func TestNoMatchKeepsTheWayOut(t *testing.T) {
	for _, w := range []int{24, 40, 60} {
		l := headless(w, 10, 3)
		typeInto(l, "/"+strings.Repeat("z", 80))
		view := ansi.Strip(l.View())
		if !strings.Contains(strings.Join(strings.Fields(view), " "), "esc clears the filter.") {
			t.Errorf("w=%d:\n%s", w, view)
		}
		if lipgloss.Width(view) > w {
			t.Errorf("w=%d: too wide:\n%s", w, view)
		}
	}
}

func TestEmptyListKeepsItsOwnWords(t *testing.T) {
	l := headless(60, 10, 0)
	if view := ansi.Strip(l.View()); !strings.Contains(view, "No items.") {
		t.Errorf("view = %q", view)
	}
}
