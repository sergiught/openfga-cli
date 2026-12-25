package shell

import (
	"fmt"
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

// framed is a shell with everything the frame draws.
func framed(w, h int) *Shell {
	s := New()
	s.SetSize(w, h)
	s.SetSidebar([]NavItem{
		{Label: "Profiles", Icon: "◉", Key: "1", Group: "Setup"},
		{Label: "Stores", Icon: "▣", Key: "2", Group: "Setup", Badge: "3"},
		{Label: "Tuples", Icon: "⊞", Key: "4", Group: "Data", Badge: "64", Active: true},
		{Label: "Query", Icon: "?", Key: "6", Group: "Verify"},
		{Label: "API log", Icon: "≡", Key: "9", Group: "Logs"},
	})
	s.SetTopBar(TopBar{
		Profile: "playground", Store: "github", Model: "01MA",
		Conn: ConnOnline, ConnLabel: "connected",
	})
	s.SetMain("Tuples", "BODYCELL")
	s.SetCommandBar(CommandBar{Prompt: "Go to or run", Key: "ctrl+k"})
	s.SetStatus(Status{Position: "tuple 1/64", Keys: []string{"↵ close", "a add", "? help"}})
	return s
}

func view(s *Shell) []string { return strings.Split(ansi.Strip(s.View()), "\n") }

func TestSizes(t *testing.T) {
	for _, tc := range []struct {
		w, h, side, head int
	}{
		{150, 42, SidebarWidth, 3},
		{126, 30, SidebarWidth, 3},
		{125, 30, RailWidth, 3},
		{108, 29, RailWidth, 1},
		{80, 24, RailWidth, 1},
		{76, 24, RailWidth, 1},
		{75, 24, RailNarrow, 1},
		{80, 23, RailWidth, 1},
		{40, 10, RailNarrow, 1},
	} {
		s := framed(tc.w, tc.h)
		rows := view(s)
		w, h := s.MainSize()
		margins := 3
		if tc.w < RailNarrowBelow {
			margins = 2
		}
		assert.Equalf(t, tc.w-tc.side-margins, w, "%dx%d width", tc.w, tc.h)
		assert.Equalf(t, tc.h-1-1-tc.head, h, "%dx%d height", tc.w, tc.h)
		assert.Containsf(t, rows[0], "ofga", "%dx%d: the header is row 0", tc.w, tc.h)
		x, y := s.MainBodyOrigin()
		assert.Equalf(t, "BODYCELL", ansi.Cut(rows[y], x, x+8), "%dx%d body", tc.w, tc.h)

		bar, ok := s.Regions().Find("bar")
		require.Truef(t, ok, "%dx%d: no command bar", tc.w, tc.h)
		text := " › ctrl+k "
		if tc.w >= OpenFrom {
			text = "  ›  Go to or run ctrl+k "
			assert.Equalf(t, SidebarWidth-1, lipgloss.Width(text), "%dx%d: in the sidebar's columns", tc.w, tc.h)
		}
		assert.Equalf(t, hit.Rect{X: 0, Y: tc.h - 1, W: lipgloss.Width(text), H: 1}, bar, "%dx%d", tc.w, tc.h)
		assert.Truef(t, strings.HasPrefix(rows[tc.h-1], text), "%dx%d: starts the status row: %q", tc.w, tc.h, rows[tc.h-1])
	}
}

func TestEverythingPressableIsARegion(t *testing.T) {
	s := framed(150, 42)
	rows := view(s)
	assert.Subset(t, s.Regions().IDs(), []string{
		"nav:0", "nav:1", "nav:2", "nav:3", "nav:4", "crumb:profile", "crumb:store", "crumb:model",
		"sidebar", "bar", "key:enter", "key:a", "key:?",
	})
	all := strings.Join(rows, "\n")
	for _, want := range []string{"Setup", "Data", "Verify", "Logs", "« hide"} {
		assert.Contains(t, all, want)
	}
	assert.GreaterOrEqual(t, markRow(rows), 0, "the logo")
	r, _ := s.Regions().Find("crumb:store")
	assert.Equal(t, "crumb:store", pressed(s, r.X, r.Y))
}

func TestRail(t *testing.T) {
	s := framed(110, 40)
	rows := view(s)
	all := strings.Join(rows, "\n")
	for _, want := range []string{"1 ◉", "2 ▣", "4 ⊞", "»"} {
		assert.Contains(t, all, want)
	}
	for _, no := range []string{"Setup", "Verify", "Profiles"} {
		assert.NotContains(t, all, no, "a rail has a gap for a heading")
	}
	last := -1
	var gaps []int
	for _, id := range []string{"nav:0", "nav:1", "nav:2", "nav:3", "nav:4"} {
		r := region(t, s, id)
		if last >= 0 {
			gaps = append(gaps, r.Y-last)
		}
		last = r.Y
	}
	assert.Equal(t, []int{2, 3, 3, 3}, gaps, "a wider gap where a group begins")
	r, _ := s.Regions().Find("sidebar")
	assert.Equal(t, "»", strings.TrimSpace(ansi.Cut(rows[r.Y], r.X, r.X+r.W)))

	s = framed(70, 30)
	rows = view(s)
	for i, id := range []string{"nav:0", "nav:1", "nav:2", "nav:3", "nav:4"} {
		r, ok := s.Regions().Find(id)
		require.True(t, ok, id)
		assert.Equal(t, RailNarrow-1, r.W)
		assert.Equal(t, i, navHit(s, r.X+1, r.Y))
	}
	assert.NotContains(t, strings.Join(rows, "\n"), "Setup")
}

func TestAShortRailScrollsToTheCurrentSection(t *testing.T) {
	s := framed(80, 24)
	nav := make([]NavItem, 30)
	for i := range nav {
		nav[i] = NavItem{Label: "n", Icon: "•", Active: i == 29}
	}
	s.SetSidebar(nav)
	s.View()
	ids := s.Regions().IDs()
	assert.Contains(t, ids, "nav:29")
	assert.NotContains(t, ids, "nav:0")
	assert.Contains(t, ids, "sidebar")
}

func TestSidebarModes(t *testing.T) {
	for _, tc := range []struct {
		w          int
		mode, want SidebarMode
	}{
		{126, SidebarAuto, SidebarOpen},
		{125, SidebarAuto, SidebarClosed},
		{150, SidebarClosed, SidebarClosed},
		{150, SidebarOver, SidebarOpen},
		{100, SidebarOpen, SidebarClosed},
		{100, SidebarOver, SidebarOver},
		{60, SidebarOver, SidebarOver},
	} {
		s := framed(tc.w, 30)
		s.SetSidebarMode(tc.mode)
		assert.Equalf(t, tc.want, s.SidebarShown(), "%d columns, mode %d", tc.w, tc.mode)
	}
}

func TestSidebarOverTheContent(t *testing.T) {
	s := framed(100, 30)
	s.SetMain("Tuples", hit.Mark("do:hidden", "BODYCELL"))
	w, _ := s.MainSize()
	require.Contains(t, strings.Join(view(s), "\n"), "BODYCELL")
	x, y := s.MainBodyOrigin()
	require.Less(t, x, SidebarWidth, "the sidebar lies over the start of the content")
	s.SetSidebarMode(SidebarOver)
	rows := view(s)
	assert.Contains(t, strings.Join(rows, "\n"), "Profiles")
	assert.NotContains(t, strings.Join(rows, "\n"), "BODYCELL")
	assert.NotContains(t, s.Regions().IDs(), "do:hidden")
	under, _ := s.Regions().Press(x, y) // the sidebar's own blank cells answer nothing
	assert.NotEqual(t, "do:hidden", under.ID)
	over, _ := s.MainSize()
	assert.Equal(t, w, over, "the content does not move")

	assert.Equal(t, 0, navHit(s, SidebarWidth-2, 3))
	h, ok := s.Regions().Press(60, 10)
	require.True(t, ok)
	assert.Equal(t, "do:sidebar-outside", h.ID)
	h, _ = s.Regions().Press(60, 29)
	assert.Equal(t, "do:sidebar-outside", h.ID, "outside is all of the rest")
	assert.True(t, s.InSidebar(SidebarWidth-1, 5))
}

func TestADialogBlocksWhatIsUnderIt(t *testing.T) {
	s := framed(150, 42)
	s.SetDialog("Delete", hit.Mark("do:yes", "yes"))
	s.SetSidebarMode(SidebarOver)
	view(s)
	for _, at := range []string{"nav:0", "crumb:store", "bar"} {
		assert.NotContains(t, s.Regions().IDs(), at)
	}
	h, _ := s.Regions().Press(2, 2)
	assert.Equal(t, "do:dialog-outside", h.ID)
	_, ok := s.Regions().Find("do:yes")
	assert.True(t, ok, "the dialog's own regions answer")
	// The hints in the status row work in a dialog too.
	r, ok := s.Regions().Find("key:a")
	require.True(t, ok)
	assert.Equal(t, "a add", keyHit(s, r.X, r.Y))
}

func TestCommandBar(t *testing.T) {
	s := framed(150, 42)
	hints := strings.Index(view(s)[41], "↵ close")
	s.SetCommandBar(CommandBar{Prompt: "Go", Key: "ctrl+k", Dim: true})
	row := view(s)[41]
	assert.Contains(t, row, "›  Go")
	assert.NotContains(t, row, "ctrl+k", "a key that does nothing")
	assert.Equal(t, hints, strings.Index(row, "↵ close"), "the hints stay where they are")
	assert.NotContains(t, s.Regions().IDs(), "bar")

	s.SetCommandBar(CommandBar{})
	assert.True(t, strings.HasPrefix(view(s)[41], "  ↵ close"), "without a palette the hints have the row")
	assert.Equal(t, 150, s.StatusWidth())

	s = framed(80, 20)
	s.SetCommandBar(CommandBar{Prompt: "Go", Key: "ctrl+k", Dim: true})
	assert.True(t, strings.HasPrefix(view(s)[19], "  ↵ close"), "a small window has no room for a bar that does nothing")
	assert.Equal(t, 80, s.StatusWidth())
}

// While it is typed into, the bar has the whole last row: what is typed, and the
// menu's keys at the far end, "esc close" before the others.
func TestTheCommandBarHasTheRowWhileTyping(t *testing.T) {
	for _, tc := range []struct {
		w, h int
		keys string
	}{{150, 42, "↵ run   ↑↓ choose   esc close"}, {80, 20, "esc close"}, {40, 10, "esc close"}} {
		s := framed(tc.w, tc.h)
		s.SetStatus(Status{Keys: []string{"↵ run", "↑↓ choose", "esc close"}})
		s.SetCommandBar(CommandBar{Input: "typed", Typing: true})
		s.SetMenu("MENUROW")
		row := view(s)[tc.h-1]
		assert.Equal(t, tc.w, lipgloss.Width(row))
		assert.Containsf(t, row, "› typed", "%d columns", tc.w)
		assert.Truef(t, strings.HasSuffix(row, "  "+tc.keys+"  "), "%d columns: %q", tc.w, row)
		assert.Containsf(t, s.Regions().IDs(), "key:esc", "%d columns", tc.w)

		s.SetMessage("nothing to save")
		row = view(s)[tc.h-1]
		assert.Truef(t, strings.HasSuffix(row, " nothing to save  "), "%d columns: a short message shows: %q", tc.w, row)
		assert.Containsf(t, row, "› typed", "%d columns", tc.w)
	}
}

func TestTypingHints(t *testing.T) {
	s := framed(150, 42)
	s.SetStatus(Status{Keys: []string{"↵ run", "↑↓ move", "esc back"}, Typing: []string{"↵ run"}})
	view(s)
	ids := s.Regions().IDs()
	assert.Contains(t, ids, "type:enter")
	assert.Contains(t, ids, "key:esc")
	assert.NotContains(t, ids, "key:enter")
	assert.Len(t, filter(ids, "key:"), 1, "a hint with several keys is not pressable")
}

func filter(ids []string, prefix string) []string {
	var out []string
	for _, id := range ids {
		if strings.HasPrefix(id, prefix) {
			out = append(out, id)
		}
	}
	return out
}

func TestHoverPaints(t *testing.T) {
	s := framed(150, 42)
	plain := s.View()
	for _, id := range []string{"nav:0", "key:a", "bar"} {
		s.SetHover(id)
		assert.NotEqual(t, plain, s.View(), id)
		assert.Equal(t, ansi.Strip(plain), ansi.Strip(s.View()), "hover changes colours only")
	}
	s.SetDialog("Delete", "body")
	s.SetHover("")
	under := s.View()
	s.SetHover("key:a")
	assert.NotEqual(t, under, s.View(), "a status hint lights up under a dialog too")
}

// The sidebar's surface, and the marked row on it, end a column before the
// content's margin.
func TestTheMarkedRowIsAsWideAsTheSidebarsSurface(t *testing.T) {
	for w, side := range map[int]int{150: SidebarWidth, 100: RailWidth, 60: RailNarrow} {
		s := framed(w, 30)
		row := strings.Split(s.View(), "\n")[region(t, s, "nav:0").Y]
		assert.Equalf(t, side-1, region(t, s, "nav:0").W, "%d columns", w)
		assert.Equalf(t, side-1, ansi.StringWidth(row)-len(unpaintedCells(row)), "%d columns: the column after it is the page's", w)
	}
}

// A list stands further from the panel beside it once it has the room.
func TestTheListStandsClearOfThePanel(t *testing.T) {
	for w, gap := range map[int]int{126: 1, 150: 1, 200: 3} {
		s := framed(w, 42)
		s.SetPanel(&Panel{Title: "Selected", Body: "body"})
		list, _ := s.ListSize()
		assert.Equalf(t, w-SidebarWidth-1-s.panelWidth()-gap, list, "%d columns", w)
		s.SetMain("Tuples", strings.Repeat("x", w))
		x, y := s.MainBodyOrigin()
		row := view(s)[y+1]
		assert.Equalf(t, strings.Repeat(" ", gap), ansi.Cut(row, x+list, x+list+gap), "%d columns", w)
		assert.Equalf(t, w, ansi.StringWidth(row), "%d columns", w)
	}
}

// A dialog dims the command bar with the page and leaves the row that says what
// its keys do.
func TestADialogDimsTheCommandBar(t *testing.T) {
	s := framed(150, 42)
	corner := func() (text string, accent bool) {
		view := s.View()
		cv := drawn(view)
		for x := range SidebarWidth - 1 {
			accent = accent || fmt.Sprint(cv.CellAt(x, 41).Style.Fg) == fmt.Sprint(style.Primary)
		}
		return ansi.Cut(strings.Split(ansi.Strip(view), "\n")[41], 0, SidebarWidth-1), accent
	}
	before, accent := corner()
	assert.True(t, accent)
	s.SetDialog("Delete", "body")
	after, accent := corner()
	assert.False(t, accent)
	assert.Equal(t, strings.Replace(before, "ctrl+k", "      ", 1), after)
}

func TestMonoDividesWithALine(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("mono")
	for w, col := range map[int]int{150: SidebarWidth - 1, 100: RailWidth - 1, 60: RailNarrow - 1} {
		for _, row := range view(framed(w, 30))[1:25] {
			assert.Equalf(t, "│", ansi.Cut(row, col, col+1), "%d columns", w)
		}
	}
}

func TestGlyphsOffFrame(t *testing.T) {
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	icons.Apply(icons.ModeOff)
	open := strings.Join(view(framed(150, 42)), "\n")
	assert.Contains(t, open, "<< hide")
	closed := strings.Join(view(framed(100, 30)), "\n")
	assert.Contains(t, closed, ">>")
	for _, glyph := range []string{"«", "»", "▌", "›", "╱"} {
		assert.NotContains(t, open+closed, glyph)
	}
}

// Every layer is read before it is composed, so no mark reaches the terminal,
// and the frame fills the window exactly.
func TestFrameFitsEveryWindow(t *testing.T) {
	heights := []int{10, 15, 20, 23, 24, 29, 30, 42, 55, 60}
	for _, w := range []int{40, 47, 60, 75, 76, 100, 125, 126, 150, 200} {
		for _, h := range heights {
			for _, extra := range []func(*Shell){
				func(*Shell) {},
				func(s *Shell) { s.SetSidebarMode(SidebarOver); s.SetToast("saved") },
				func(s *Shell) { s.SetDialog("Delete", "body"); s.SetEntrance(0.5, false) },
				func(s *Shell) { s.SetEntrance(0.5, false) },
			} {
				s := framed(w, h)
				extra(s)
				out := s.View()
				require.Equalf(t, hit.Strip(out), out, "%dx%d: a mark is left in the frame", w, h)
				rows := strings.Split(out, "\n")
				require.Lenf(t, rows, h, "%dx%d", w, h)
				for i, row := range rows {
					require.LessOrEqualf(t, lipgloss.Width(row), w, "%dx%d row %d", w, h, i)
				}
			}
		}
	}
}

// Every hint the playground, Mappings and the shell put in the status row, by
// the key it sends.
func TestKeyToken(t *testing.T) {
	for want, hints := range map[string][]string{
		"enter": {"↵ accept filter", "↵ add", "↵ apply", "↵ close details", "↵ confirm", "↵ create", "↵ dismiss",
			"↵ edit", "↵ insert", "↵ load", "↵ next", "↵ open", "↵ rerun", "↵ run", "↵ save", "↵ select", "↵ switch",
			"↵ use this", "↵ write your own rule"},
		"alt+enter": {"alt+↵ new line"},
		"esc":       {"esc", "esc back", "esc back to graph", "esc back to list", "esc cancel", "esc clear filter", "esc close", "esc done", "esc keep current", "esc list", "esc normal mode", "esc quit", "esc sidebar", "esc / q close"},
		"tab":       {"tab complete", "tab mode", "tab next", "tab next field", "tab next pane", "tab section", "tab select", "tab / shift+tab move"},
		"shift+tab": {"shift+tab previous"},
		"space":     {"space accept", "space select"},
		"ctrl+c":    {"ctrl+c quit", "ctrl+c/q stop"},
		"ctrl+d":    {"ctrl+d accept", "ctrl+d add"},
		"ctrl+e":    {"ctrl+e pick event"},
		"ctrl+k":    {"ctrl+k palette"},
		"ctrl+o":    {"ctrl+o pick from model"},
		"ctrl+p":    {"ctrl+p insert path", "ctrl+p type a path"},
		"ctrl+s":    {"ctrl+s apply", "ctrl+s run", "ctrl+s save"},
		"ctrl+t":    {"ctrl+t input payload"},
		"ctrl+w":    {"ctrl+w why"},
		"?":         {"? close", "? help", "? more", "? why this mapping", "? / esc / q / ↵ close"},
		"/":         {"/ filter"},
		"1":         {"1 one"},
		"B":         {"B benchmark selection", "B benchmark · o optimize", "B re-run"},
		"H":         {"H recent"},
		"J":         {"J / K"},
		"T":         {"T run file"},
		"a":         {"a add", "a add tuple", "a all", "a apply", "a assert", "a edges", "a new"},
		"c":         {"c change", "c check", "c coverage", "c hide cov"},
		"d":         {"d del", "d delete", "d discard", "d remove"},
		"e":         {"e edit", "e edit DSL", "e editor", "e rule"},
		"f":         {"f server filter"},
		"i":         {"i insert"},
		"m":         {"m change model", "m model", "m switch"},
		"n":         {"n cancel", "n expect nothing", "n / esc cancel"},
		"o":         {"o browse", "o load", "o optimize", "o save over it"},
		"p":         {"p ACL path", "p full tree", "p plan"},
		"q":         {"q quit"},
		"r":         {"r reload", "r reset", "r resume", "r run"},
		"s":         {"s save"},
		"t":         {"t run", "t run all", "t tests"},
		"u":         {"u undo"},
		"v":         {"v hide panel", "v cost view", "v show panel", "v diagram", "v show explanation", "v hide explanation", "v paste", "v raw/pretty"},
		"w":         {"w close", "w why", "w write new model"},
		"x":         {"x clear"},
		"y":         {"y confirm", "y copy", "y delete", "y write", "y yank"},
		// Two keys, a range or none: a press could not say which.
		"": {"", "↑↓ move", "↑↓ choose", "↑↓ scroll", "↑↓ select", "↑↓←→ scroll", "↑↓/jk list", "←→ pan", "←→ url",
			"← scroll", "→ scroll", "← → scroll", "j/k scroll", "J/K scroll", "i/↵ edit", "1-4 panes", "hjkl pan",
			"esc/q back", "ctrl+u/d page", "pgup/pgdn page", "pgup/pgdn 1-23/34"},
	} {
		for _, hint := range hints {
			assert.Equalf(t, want, KeyToken(hint), "%q", hint)
		}
	}
}

// A hint with a modifier or a second name for its key is still a button.
func TestModifiedHintsArePressable(t *testing.T) {
	s := framed(150, 42)
	s.SetStatus(Status{Keys: []string{"ctrl+c/q stop", "alt+↵ new line", "? help"}})
	view(s)
	for id, hint := range map[string]string{"key:ctrl+c": "ctrl+c/q stop", "key:alt+enter": "alt+↵ new line"} {
		r, ok := s.Regions().Find(id)
		require.Truef(t, ok, "no %s", id)
		assert.Equal(t, hint, keyHit(s, r.X, r.Y))
	}
}

func TestAToastStaysAboveTheBarAndStatus(t *testing.T) {
	for _, size := range [][2]int{{150, 42}, {100, 26}, {80, 20}} {
		s := framed(size[0], size[1])
		plain := view(s)
		s.SetToast("saved")
		rows := view(s)
		bar, ok := s.Regions().Find("bar")
		require.True(t, ok)
		// The bar shares the status row on a short window.
		for y := bar.Y; y < size[1]; y++ {
			assert.Equalf(t, strings.TrimRight(plain[y], " "), strings.TrimRight(rows[y], " "), "%v row %d", size, y)
		}
		assert.Containsf(t, rows[bar.Y-1], "saved", "%v", size)
	}
}
