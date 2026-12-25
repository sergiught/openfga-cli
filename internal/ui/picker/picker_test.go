package picker

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func testPicker() *Picker {
	return New([]Item{
		{Title: "alpha", Desc: "first", Value: "a"},
		{Title: "beta", Desc: "second", Value: "b"},
		{Title: "gamma", Value: "c"},
	})
}

func TestMoveWraps(t *testing.T) {
	p := testPicker()
	if got := p.Cursor(); got != 0 {
		t.Fatalf("expected initial cursor 0, got %d", got)
	}

	p.Move(-1)
	if got := p.Cursor(); got != 2 {
		t.Fatalf("expected Move(-1) to wrap to last row, got %d", got)
	}

	p.Move(1)
	if got := p.Cursor(); got != 0 {
		t.Fatalf("expected Move(1) to wrap back to first row, got %d", got)
	}

	p.Move(1)
	if got := p.Cursor(); got != 1 {
		t.Fatalf("expected cursor 1, got %d", got)
	}
}

func TestMoveOnEmptyPickerIsSafe(t *testing.T) {
	p := New(nil)

	p.Move(1)
	p.Move(-1)

	if got := p.Cursor(); got != 0 {
		t.Fatalf("expected cursor to stay 0 on an empty picker, got %d", got)
	}
	if got := p.Selected(); got != (Item{}) {
		t.Fatalf("expected Selected() to be the zero Item, got %+v", got)
	}
}

func TestSetCursorClamps(t *testing.T) {
	p := testPicker()

	p.SetCursor(-5)
	if got := p.Cursor(); got != 0 {
		t.Fatalf("expected a negative index clamped to 0, got %d", got)
	}

	p.SetCursor(99)
	if got := p.Cursor(); got != p.Len()-1 {
		t.Fatalf("expected an out-of-range index clamped to the last row, got %d", got)
	}

	p.SetCursor(1)
	if got := p.Cursor(); got != 1 {
		t.Fatalf("expected cursor 1, got %d", got)
	}
}

func TestViewMarksSelectionAndShowsDescriptions(t *testing.T) {
	p := testPicker()
	p.SetCursor(1)

	view := ansi.Strip(p.View(40))
	for _, want := range []string{"alpha", "beta", "gamma", "first", "second"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected view to contain %q, got %q", want, view)
		}
	}

	lines := strings.Split(view, "\n")
	if !strings.Contains(lines[2], "beta") {
		t.Fatalf("expected the selected row to be marked, got %q", view)
	}
}

func TestClampTruncatesWithEllipsis(t *testing.T) {
	if got := Clamp("hello", 0); got != "hello" {
		t.Fatalf("expected a non-positive width to leave the string alone, got %q", got)
	}
	if got := Clamp("hello", 10); got != "hello" {
		t.Fatalf("expected a string shorter than the width to be untouched, got %q", got)
	}
	if got := Clamp("hello world", 5); got != "hell…" {
		t.Fatalf("expected truncation with an ellipsis, got %q", got)
	}
	if got := Clamp("路路路路", 5); got != "路路…" {
		t.Fatalf("a wide rune takes two cells, got %q", got)
	}
}

func TestViewRowsWindowsAroundCursor(t *testing.T) {
	items := []Item{{Title: "a", Desc: "da"}, {Title: "b", Desc: "db"}, {Title: "c", Desc: "dc"}, {Title: "d", Desc: "dd"}}
	p := New(items)
	p.SetCursor(3)
	out := strings.Split(ansi.Strip(p.ViewRows(20, 3)), "\n")
	if len(out) != 3 || !strings.Contains(strings.Join(out, "\n"), "▎ d") {
		t.Fatalf("window = %q", out)
	}
	if all := strings.Count(p.ViewRows(20, 0), "\n") + 1; all != 8 {
		t.Fatalf("unbounded view has %d rows, want 8", all)
	}
}

// A wheel or a press leaves nothing behind once every row shows again.
func TestAWindowThatFitsForgetsWhereItWasHeld(t *testing.T) {
	p := New([]Item{{Title: "one"}, {Title: "two"}, {Title: "three"}, {Title: "four"}, {Title: "five"}})
	p.ViewRows(20, 2)
	p.Wheel(3)
	p.ViewRows(20, 10)
	if got := ansi.Strip(p.ViewRows(20, 2)); !strings.Contains(got, "one") {
		t.Errorf("the highlighted row is off screen: %q", got)
	}
}

func TestKeyMovesAlongTheList(t *testing.T) {
	items := make([]Item, 25)
	p := New(items)
	for _, step := range []struct {
		key  string
		want int
	}{
		{"down", 1}, {"j", 2}, {"up", 1}, {"k", 0},
		{"pgdown", 10}, {"pgdown", 20}, {"pgdown", 24}, {"pgup", 14},
		{"home", 0}, {"end", 24}, {"g", 0}, {"G", 24},
		{"down", 0}, // past the end, as Move
	} {
		if !p.Key(step.key) || p.Cursor() != step.want {
			t.Fatalf("%s: cursor = %d, want %d", step.key, p.Cursor(), step.want)
		}
	}
	for _, key := range []string{"enter", "space", "esc", "x", ""} {
		if p.Key(key) || p.Cursor() != 0 {
			t.Fatalf("%q was taken for a movement key", key)
		}
	}
}

func TestKeyOnAnEmptyPickerIsSafe(t *testing.T) {
	p := New(nil)
	for _, key := range []string{"up", "down", "pgup", "pgdown", "home", "end"} {
		if !p.Key(key) || p.Cursor() != 0 {
			t.Fatalf("%s: cursor = %d", key, p.Cursor())
		}
	}
}
