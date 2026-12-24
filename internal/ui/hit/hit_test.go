package hit

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func scan(t *testing.T, s string) (string, Map) {
	t.Helper()
	clean, m := Scan(s, "", nil)
	require.NotContains(t, clean, lead)
	return clean, m
}

func wantPress(t *testing.T, m Map, x, y int, want Hit) {
	t.Helper()
	got, ok := m.Press(x, y)
	require.Truef(t, ok, "nothing at %d,%d", x, y)
	assert.Equal(t, want, got)
}

func wantNothing(t *testing.T, m Map, x, y int) {
	t.Helper()
	got, ok := m.Press(x, y)
	assert.Falsef(t, ok, "%v at %d,%d", got, x, y)
}

func TestMarkHasNoWidthAndLeavesNoTrace(t *testing.T) {
	s := "a " + Mark("one", "b\nc") + " d"
	assert.Equal(t, 3, lipgloss.Width(s))
	clean, m := scan(t, s)
	assert.Equal(t, "a b\nc d", clean)
	wantNothing(t, m, 0, 0)
	wantPress(t, m, 2, 0, Hit{ID: "one"})
	wantPress(t, m, 0, 1, Hit{ID: "one"})
	wantNothing(t, m, 1, 1)
	wantNothing(t, m, 2, 1)
	wantNothing(t, m, 2, 9)
	wantNothing(t, m, -1, -1)
}

func TestMarksSurviveLayout(t *testing.T) {
	button := Mark("go", lipgloss.NewStyle().Bold(true).Render("Go")+"\n"+"on")
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(1, 2).Render(button)
	s := lipgloss.JoinHorizontal(lipgloss.Top, "left\nside", box)
	s = lipgloss.Place(40, 10, lipgloss.Right, lipgloss.Bottom, s)
	clean, m := scan(t, s)
	r, ok := m.Find("go")
	require.True(t, ok)
	assert.Equal(t, 2, r.W)
	assert.Equal(t, 2, r.H)
	rows := strings.Split(ansi.Strip(clean), "\n")
	assert.Equal(t, "Go", ansi.Cut(rows[r.Y], r.X, r.X+r.W))
	assert.Equal(t, "on", ansi.Cut(rows[r.Y+1], r.X, r.X+r.W))
	wantPress(t, m, r.X+1, r.Y+1, Hit{ID: "go", X: 1, Y: 1})
}

func TestCutTextIsOnlyPressableWhereItShows(t *testing.T) {
	s := "ab" + Mark("long", "cdefgh") + Mark("gone", "ij")
	_, m := scan(t, ansi.Truncate(s, 5, "…"))
	wantPress(t, m, 3, 0, Hit{ID: "long", X: 1})
	assert.Equal(t, []string{"long"}, m.IDs())
	_, ok := m.Find("gone")
	assert.False(t, ok)

	_, m = scan(t, ansi.Cut(s, 4, 9))
	r, ok := m.Find("long")
	require.True(t, ok)
	assert.Equal(t, Rect{W: 4, H: 1}, r)
	wantPress(t, m, 4, 0, Hit{ID: "gone"})
}

func TestScrolledAwayRowsHaveNoCells(t *testing.T) {
	var rows []string
	for i := range 9 {
		rows = append(rows, Mark(fmt.Sprintf("row:%d", i), "text"))
	}
	v := viewport.New(viewport.WithWidth(10), viewport.WithHeight(3))
	v.SetContent(strings.Join(rows, "\n"))
	v.SetYOffset(4)
	_, m := scan(t, v.View())
	assert.Equal(t, []string{"row:4", "row:5", "row:6"}, m.IDs())
}

func TestInnermostRegionAnswers(t *testing.T) {
	_, m := scan(t, Area("list", "  "+Mark("row", "ab"+Mark("x", "c")+"d")+"  "))
	wantPress(t, m, 2, 0, Hit{ID: "row"})
	wantPress(t, m, 4, 0, Hit{ID: "x"})
	wantPress(t, m, 5, 0, Hit{ID: "row", X: 3})
	wantNothing(t, m, 0, 0)
	for x := range 8 {
		a, ok := m.Area(x, 0)
		require.True(t, ok)
		assert.Equal(t, Hit{ID: "list", X: x}, a)
	}
	assert.Equal(t, []string{"row", "x"}, m.IDs())
}

func TestARegionEndsWithItsLine(t *testing.T) {
	// The end marker of the first line is lost, as when a layout cuts it off.
	s := strings.TrimSuffix(Mark("one", "ab"), end) + "\ncd"
	_, m := scan(t, s)
	wantPress(t, m, 1, 0, Hit{ID: "one", X: 1})
	wantNothing(t, m, 0, 1)
}

func TestWideCharactersCountAsDrawn(t *testing.T) {
	_, m := scan(t, "日本"+Mark("name", "é😀x")+Mark("next", "y"))
	r, ok := m.Find("name")
	require.True(t, ok)
	assert.Equal(t, Rect{X: 4, W: 4, H: 1}, r)
	wantPress(t, m, 8, 0, Hit{ID: "next"})
}

func TestTextFromElsewhereMakesNoRegion(t *testing.T) {
	Mark("known", "x") // so that small numbers mean something
	hostile := "\x1b[0;0z\x1b[1z\x1b[z" + "name\x1b[0z"
	clean, m := scan(t, Mark("row", hostile+"!"))
	assert.Equal(t, hostile+"!", clean)
	assert.Equal(t, []string{"row"}, m.IDs())
	wantPress(t, m, 4, 0, Hit{ID: "row", X: 4})
	assert.Equal(t, hostile, Strip(hostile))
}

func TestALayerHidesWhatIsUnderIt(t *testing.T) {
	_, m := scan(t, Mark("a", "aaaaaa")+"\n"+Mark("b", "bbbbbb"))
	_, dialog := scan(t, " "+Mark("ok", "OK")+" ")
	m = m.Over(dialog, 1, 1, 4, 1)
	wantPress(t, m, 3, 0, Hit{ID: "a", X: 3})
	wantPress(t, m, 0, 1, Hit{ID: "b"})
	wantNothing(t, m, 1, 1) // the dialog's own edge
	wantPress(t, m, 3, 1, Hit{ID: "ok", X: 1})
	wantPress(t, m, 5, 1, Hit{ID: "b", X: 5})
	assert.Equal(t, []string{"a", "b", "ok"}, m.IDs())

	m = m.Over(Cover("outside", 6, 2), 0, 0, 6, 2).Over(dialog, 1, 1, 4, 1)
	assert.ElementsMatch(t, []string{"outside", "ok"}, m.IDs())
	wantNothing(t, m, 1, 1)
	wantPress(t, m, 3, 0, Hit{ID: "outside", X: 3})
}

func TestHoverPaintsOnlyItsRegion(t *testing.T) {
	s := "x" + Mark("row", "ab"+Mark("btn", "cd")+"e") + "f\n" + Mark("row", "gh") + "i"
	paint := func(before, part string) string { return "<" + before + "|" + part + ">" }
	clean, _ := Scan(s, "row", paint)
	assert.Equal(t, "x<x|abcde>f\n<|gh>i", clean)
	clean, _ = Scan(s, "btn", paint)
	assert.Equal(t, "xab<xab|cd>ef\nghi", clean)
	clean, _ = Scan(Area("row", "ab"), "row", paint)
	assert.Equal(t, "ab", clean)
}

type program struct {
	tea.Model
	at, lit string
}

func (p program) HoverAt(int, int) string { return p.at }
func (p program) Hovered() string         { return p.lit }

func TestFilterDropsMovesOnTheSameThing(t *testing.T) {
	move := tea.MouseMotionMsg{X: 1, Button: tea.MouseNone}
	assert.Nil(t, Filter(program{at: "row", lit: "row"}, move))
	assert.Nil(t, Filter(program{}, move))
	assert.Equal(t, tea.Msg(move), Filter(program{at: "row"}, move))
	assert.Equal(t, tea.Msg(move), Filter(program{lit: "row"}, move))
	drag := tea.MouseMotionMsg{X: 1, Button: tea.MouseLeft}
	assert.Equal(t, tea.Msg(drag), Filter(program{}, drag))
	click := tea.MouseClickMsg{X: 1}
	assert.Equal(t, tea.Msg(click), Filter(program{}, click))
}

func BenchmarkScan(b *testing.B) {
	line := strings.Repeat(lipgloss.NewStyle().Foreground(lipgloss.Color("#ff8800")).Render("some text "), 20)
	s := strings.TrimSuffix(strings.Repeat(Mark("row", line)+"\n", 60), "\n")
	b.SetBytes(int64(len(s)))
	for b.Loop() {
		Scan(s, "", nil)
	}
}
