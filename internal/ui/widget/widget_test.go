package widget

import (
	"regexp"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
)

func plain(s string) string { return ansi.Strip(hit.Strip(s)) }

func useMono(t *testing.T) {
	t.Helper()
	was := style.Active
	t.Cleanup(func() { style.Apply(was) })
	require.True(t, style.SetTheme("mono"))
}

func useASCII(t *testing.T) {
	t.Helper()
	was := icons.Current()
	t.Cleanup(func() { icons.Apply(was) })
	icons.Apply(icons.ModeOff)
}

func TestButtonShowsItsKey(t *testing.T) {
	underline := regexp.MustCompile(`\x1b\[(?:1;)?4;[^m]*m(.)`)
	underlined := func(b Button) string {
		if m := underline.FindStringSubmatch(b.View()); m != nil {
			return m[1]
		}
		return ""
	}
	for _, c := range []struct{ label, key, text, letter string }{
		{"Check", "c", "  Check  ", "C"},
		{"Accept all", "a", "  Accept all  ", "A"},
		{"Save as assertion", "a", "  Save as assertion  ", "a"},
		{"Run", "ctrl+s", "  Run  ", ""},
		{"Open", "enter", "  Open  ", ""},
		{"Clear filter", "F", "  Clear filter  ", ""},
		{"Coverage", "", "  Coverage  ", ""},
	} {
		b := Button{Label: c.label, Key: c.key, Main: true}
		assert.Equal(t, c.text, plain(b.View()))
		assert.Equal(t, c.letter, underlined(b), c.label)
	}
}

func TestButtonIsPressableUnlessDisabled(t *testing.T) {
	ids := func(b Button) []string {
		_, m := hit.Scan(b.View(), "", nil)
		return m.IDs()
	}
	assert.Equal(t, []string{"key:c"}, ids(Button{Label: "Check", Key: "c"}))
	assert.Equal(t, []string{"do:close"}, ids(Button{ID: "do:close", Label: "Close", Key: "esc"}))
	assert.Empty(t, ids(Button{Label: "Delete", Key: "d", Disabled: true}))
}

func TestButtonStatesShowWithoutColourAndKeepTheWidth(t *testing.T) {
	useMono(t)
	b := Button{Label: "Run", Key: "ctrl+s"}
	assert.Equal(t, "[ Run ]", plain(b.View()))
	w := lipgloss.Width(b.View())
	b.Focused = true
	assert.Equal(t, "❯ Run ]", plain(b.View()))
	assert.Equal(t, w, lipgloss.Width(b.View()))
}

func TestTheCaretIsPlainWithoutGlyphs(t *testing.T) {
	was := icons.Current()
	t.Cleanup(func() { icons.Apply(was) })
	icons.Apply(icons.ModeOff)
	got := ansi.Strip(hit.Strip(Button{Label: "Cancel", Key: "c", Focused: true}.View()))
	assert.True(t, strings.HasPrefix(got, "> Cancel"), got)
}

// Tabs touch, so the one shown has to stand out by itself, without colour too.
func TestTabShowsWhichIsOn(t *testing.T) {
	assert.Equal(t, "  Check  ", plain(Tab("Check", true)))
	assert.Equal(t, "  Check  ", plain(Tab("Check", false)))
	assert.NotEqual(t, Tab("Check", true), Tab("Check", false))
	useMono(t)
	assert.NotEqual(t, Tab("Check", true), Tab("Check", false))
}

func TestButtonRowWraps(t *testing.T) {
	bs := []Button{{Label: "Check", Key: "c"}, {Label: "Copy", Key: "y"}, {Label: "Delete", Key: "d"}}
	assert.Equal(t, "  Check      Copy      Delete  ", plain(ButtonRow(bs, 40, 2)))
	assert.Equal(t, "  Check     Copy  \n  Delete  ", plain(ButtonRow(bs, 22, 1)))
	assert.Len(t, strings.Split(ButtonRow(bs, 3, 1), "\n"), 3)
	assert.Empty(t, ButtonRow(nil, 40, 1))
}

func TestScrollbar(t *testing.T) {
	assert.Empty(t, Scrollbar(5, 5, 0))
	assert.Empty(t, Scrollbar(0, 5, 0))
	bar := func(h, total, off int) string { return strings.ReplaceAll(plain(Scrollbar(h, total, off)), "\n", "") }
	assert.Equal(t, "┃┃│││", bar(5, 10, 0))
	assert.Equal(t, "│││┃┃", bar(5, 10, 5))
	assert.Equal(t, "│││┃┃", bar(5, 10, 99))
	assert.Equal(t, "┃│││", bar(4, 1000, 0))
	useASCII(t)
	assert.Equal(t, "##|||", bar(5, 10, -1))
}

func TestScrollAtReachesBothEnds(t *testing.T) {
	assert.Equal(t, 0, ScrollAt(0, 10, 500))
	assert.Equal(t, 490, ScrollAt(9, 10, 500))
	assert.Equal(t, 490, ScrollAt(50, 10, 500))
	assert.Equal(t, 0, ScrollAt(3, 10, 8))
	assert.Equal(t, 0, ScrollAt(0, 1, 8))
}

func TestFillerHasTheAskedWidth(t *testing.T) {
	for _, w := range []int{-1, 0, 1, 7, 12, 90} {
		assert.Equal(t, max(w, 0), lipgloss.Width(BrandFiller(w)))
	}
	useASCII(t)
	assert.Equal(t, "////", plain(BrandFiller(4)))
}
