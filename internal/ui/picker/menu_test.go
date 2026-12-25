package picker

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/theme"
)

func menuOf(n int) *Picker {
	items := make([]Item, n)
	for i := range items {
		items[i] = Item{Group: "Do", Title: "action " + strconv.Itoa(i), Key: "k"}
	}
	return New(items)
}

// drawn is the menu's lines as they read.
func drawn(p *Picker, note string, width, half, room int) []string {
	return strings.Split(ansi.Strip(Menu(&View{}, p, "Go to or run", note, width, half, room)), "\n")
}

func TestAMenuHasATitleAndARightColumn(t *testing.T) {
	p := New([]Item{
		{Group: "Do", Title: "short", Key: "a"},
		{Group: "Do", Title: strings.Repeat("long ", 20), Key: "ctrl+b"},
	})
	got := drawn(p, "", 30, 20, 30)
	if !strings.HasPrefix(got[0], " Go to or run ╱") || !strings.HasSuffix(got[0], "╱ ") || lipgloss.Width(got[0]) != 30 || got[1] != "" {
		t.Fatalf("title rows: %q %q", got[0], got[1])
	}
	if got[2] != "  DO" {
		t.Errorf("heading %q", got[2])
	}
	for i, key := range map[int]string{3: "a", 4: "ctrl+b"} {
		if !strings.HasSuffix(got[i], " "+key+"   ") || lipgloss.Width(got[i]) != 30 {
			t.Errorf("row %d: %q, want %q three columns from the right edge", i, got[i], key)
		}
	}
	if !strings.Contains(got[4], "…") {
		t.Errorf("the name is cut, not the key: %q", got[4])
	}
	if !strings.HasPrefix(got[3], "   short") {
		t.Errorf("the name starts under the heading: %q", got[3])
	}
}

func TestAMenuKeepsToHalfTheWindowWithEightChoices(t *testing.T) {
	for _, c := range []struct{ half, room, lines, choices int }{
		{21, 37, 21, 17}, // half the window
		{8, 30, 12, 8},   // half is too little for eight
		{8, 8, 8, 4},     // all the room there is
		{3, 3, 3, 1},     // no room for a title
	} {
		got := drawn(menuOf(40), "", 30, c.half, c.room)
		choices := 0
		for _, l := range got {
			if strings.Contains(l, "action") {
				choices++
			}
		}
		if len(got) != c.lines || choices < c.choices {
			t.Errorf("half %d room %d: %d lines, %d choices, want %d and %d:\n%s",
				c.half, c.room, len(got), choices, c.lines, c.choices, strings.Join(got, "\n"))
		}
	}
}

func TestAMenuPinsItsNoteUnderTheRows(t *testing.T) {
	got := drawn(menuOf(40), "one note\nanother", 30, 21, 37)
	if len(got) != 21 || got[19] != "  one note" || got[20] != "  another" {
		t.Errorf("%d lines ending %q", len(got), got[len(got)-2:])
	}
	got = drawn(New(nil), "nothing matches", 30, 21, 37)
	if got[len(got)-1] != "  nothing matches" {
		t.Errorf("empty: %q", got)
	}
}

// The chosen row is a bar filled from edge to edge, and in "mono", which has no
// fill, a reversed one.
func TestAMenusChosenRowIsASolidBar(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	for _, name := range []string{"aurora", "mono"} {
		th, _ := theme.Get(name)
		style.Apply(th)
		bar := lipgloss.NewStyle().Foreground(style.OnAccent).Background(style.Primary)
		if name == "mono" {
			bar = lipgloss.NewStyle().Reverse(true)
		}
		open, _, _ := strings.Cut(bar.Render("x"), "x")
		rows := strings.Split(Menu(&View{}, menuOf(2), "Go to or run", "", 30, 20, 30), "\n")
		if !strings.HasPrefix(rows[3], open+"   ") || lipgloss.Width(rows[3]) != 30 {
			t.Errorf("%s: chosen row %q", name, rows[3])
		}
		if strings.Contains(rows[4], open) {
			t.Errorf("%s: the other row is filled: %q", name, rows[4])
		}
	}
}

// The words searched for are underlined where they are found, in any case.
func TestAMenuUnderlinesWhatWasSearchedFor(t *testing.T) {
	p := New([]Item{{Title: "Write a Tuple"}, {Title: "Écrire un tuple"}, {Title: "Delete"}})
	p.Find = []string{"tup", "é"}
	rows := strings.Split(Menu(&View{}, p, "Go to or run", "", 40, 20, 30), "\n")
	for i, want := range []string{"Tup", "Étup", ""} {
		if got := underlined(rows[2+i]); got != want {
			t.Errorf("row %q: underlined %q, want %q", ansi.Strip(rows[2+i]), got, want)
		}
	}
}

// underlined is the text of a painted line that is underlined.
func underlined(line string) string {
	var out strings.Builder
	on := false
	for line != "" {
		if end := strings.IndexByte(line, 'm'); strings.HasPrefix(line, "\x1b[") && end > 0 {
			codes := strings.Split(line[2:end], ";")
			on = slices.Contains(codes, "4")
			line = line[end+1:]
			continue
		}
		r, n := utf8.DecodeRuneInString(line)
		if on {
			out.WriteRune(r)
		}
		line = line[n:]
	}
	return out.String()
}

// Descriptions stand beside the names in a column of their own, and under them
// where that leaves too little room.
func TestDescriptionsInAColumn(t *testing.T) {
	p := New([]Item{{Title: "user", Desc: "who the tuple is for"}, {Title: "relation", Desc: strings.Repeat("long ", 20)}})
	p.Columns = true
	rows := strings.Split(ansi.Strip(p.View(40)), "\n")
	if len(rows) != 2 || rows[0] != "▎ user       who the tuple is for       " || !strings.HasPrefix(rows[1], "  relation   long long") || !strings.HasSuffix(rows[1], "…") {
		t.Errorf("columns: %q", rows)
	}
	for w := 10; w < 60; w++ {
		for _, r := range strings.Split(p.View(w), "\n") {
			if lipgloss.Width(r) > w {
				t.Fatalf("%d columns: row %q", w, ansi.Strip(r))
			}
		}
	}
	if narrow := strings.Split(p.View(36), "\n"); len(narrow) != 4 {
		t.Errorf("36 columns: %d rows, want the descriptions under the names", len(narrow))
	}
	p.Columns = false
	if under := strings.Split(p.View(40), "\n"); len(under) != 4 {
		t.Errorf("without columns: %d rows, want 4", len(under))
	}
}
