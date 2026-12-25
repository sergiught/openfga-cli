package picker

import (
	"strconv"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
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
	if !strings.HasPrefix(got[0], "Go to or run ╱") || lipgloss.Width(got[0]) != 30 || got[1] != "" {
		t.Fatalf("title rows: %q %q", got[0], got[1])
	}
	if got[2] != "DO" {
		t.Errorf("heading %q", got[2])
	}
	for i, key := range map[int]string{3: "a", 4: "ctrl+b"} {
		if !strings.HasSuffix(got[i], " "+key+" ") || lipgloss.Width(got[i]) != 30 {
			t.Errorf("row %d: %q, want %q at the right edge", i, got[i], key)
		}
	}
	if !strings.Contains(got[4], "…") {
		t.Errorf("the name is cut, not the key: %q", got[4])
	}
	if !strings.HasPrefix(got[3], "▌ short") {
		t.Errorf("the highlight keeps its marker: %q", got[3])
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
	if len(got) != 21 || got[19] != "one note" || got[20] != "another" {
		t.Errorf("%d lines ending %q", len(got), got[len(got)-2:])
	}
	got = drawn(New(nil), "nothing matches", 30, 21, 37)
	if got[len(got)-1] != "nothing matches" {
		t.Errorf("empty: %q", got)
	}
}
