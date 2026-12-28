package shell

import (
	"fmt"
	"github.com/sergiught/openfga-cli/internal/ui/hit"
	"github.com/stretchr/testify/assert"
	"image/color"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/style/styletest"
	"github.com/sergiught/openfga-cli/internal/theme"
	"github.com/sergiught/openfga-cli/internal/ui/icons"
	"github.com/sergiught/openfga-cli/internal/ui/logo"
)

func TestSizingWideHasSidebar(t *testing.T) {
	s := New()
	s.SetSize(140, 32)
	if s.Collapsed() {
		t.Fatal("140 cols should not collapse the sidebar")
	}
	w, h := s.MainSize()
	if w <= 0 || h <= 0 {
		t.Fatalf("MainSize = (%d,%d), want positive", w, h)
	}
	if w >= 140 {
		t.Errorf("main width %d should be less than total when sidebar is shown", w)
	}
}

func TestSizingNarrowCollapses(t *testing.T) {
	s := New()
	s.SetSize(60, 20)
	if !s.Collapsed() {
		t.Fatal("60 cols should collapse the sidebar")
	}
	w, _ := s.MainSize()
	if w < 50 {
		t.Errorf("collapsed main width %d should use most of the 60 cols", w)
	}
}

func TestViewFitsWidth(t *testing.T) {
	s := New()
	s.SetSize(100, 24)
	s.SetSidebar([]NavItem{{Label: "Model", Active: true}, {Label: "Tuples", Badge: "42"}})
	s.SetMain("Authorization Model", "type document")
	s.SetStatus(Status{Left: "ready", Keys: []string{"q"}})
	view := s.View()
	if strings.TrimSpace(view) == "" {
		t.Fatal("empty view")
	}
	for i, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > 100 {
			t.Fatalf("line %d width %d exceeds 100", i, w)
		}
	}
	if !strings.Contains(stripAnsi(view), "Model") || !strings.Contains(stripAnsi(view), "ready") {
		t.Error("view should contain nav label and status text")
	}
}

func TestColumnsFillFullWidth(t *testing.T) {
	for _, total := range []int{140, 120, 90, 60} {
		s := New()
		s.SetSize(total, 24)
		s.SetSidebar([]NavItem{{Label: "Model", Active: true}})
		s.SetMain("Title", "body")
		side := s.sideColumn(s.SidebarShown() == SidebarOpen, s.bodyHeight())
		main := s.renderMain(s.bodyHeight())
		if got := lipgloss.Width(side) + lipgloss.Width(main); got != total {
			t.Errorf("total=%d: side(%d)+main(%d)=%d, want no gap",
				total, lipgloss.Width(side), lipgloss.Width(main), got)
		}
	}
}

func TestMainSizeIsInterior(t *testing.T) {
	s := New()
	s.SetSize(100, 24)
	w, _ := s.MainSize()
	// The pane has no border: the window less the rail (there is no nav here)
	// and a margin of two columns on each side.
	want := 100 - 4
	if w != want {
		t.Errorf("MainSize().w = %d, want interior %d", w, want)
	}
}

func TestActiveNavShowsBadge(t *testing.T) {
	s := New()
	s.SetSize(140, 24)
	s.SetSidebar([]NavItem{{Label: "Tuples", Badge: "42", Active: true}})
	if !strings.Contains(stripAnsi(s.View()), "42") {
		t.Error("active nav item should still show its badge count")
	}
}

func TestSetDialogKeepsBaseDimensions(t *testing.T) {
	s := New()
	s.SetSize(80, 24)
	s.SetSidebar([]NavItem{{Label: "Model", Active: true}})
	s.SetMain("Title", "body")
	s.SetStatus(Status{Left: "ready", Keys: []string{"q"}})
	s.SetDialog("Pick", "one\ntwo")

	view := s.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 24 {
		t.Fatalf("dialog view line count = %d, want 24 (must match shell height)", len(lines))
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > 80 {
			t.Fatalf("dialog view line %d width %d exceeds shell width 80", i, w)
		}
	}
	if !strings.Contains(stripAnsi(view), "Pick") {
		t.Error("dialog title should appear in the view")
	}

	s.SetDialog("", "")
	if strings.Contains(stripAnsi(s.View()), "Pick") {
		t.Error("clearing the dialog (empty title+body) should remove it from the view")
	}
}

func TestStatusSegments(t *testing.T) {
	s := New()
	s.SetSize(100, 30)
	s.SetStatus(Status{Position: "4 types · 12 relations", Keys: []string{"q"}})
	out := stripAnsi(s.View())
	for _, want := range []string{"4 types · 12 relations", "q"} {
		if !strings.Contains(out, want) {
			t.Fatalf("status bar missing %q", want)
		}
	}
}

func TestFlatMainPaneWithHeadingRow(t *testing.T) {
	icons.Apply(icons.ModeNerdFont)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	s := New()
	s.SetSize(140, 30)
	s.SetSidebar([]NavItem{{Label: "Query", Active: true}})
	s.SetMain("Query", "body")
	s.SetStatus(Status{Keys: []string{"q"}})
	out := s.View()
	for _, glyph := range []string{"╭", "╰"} {
		if strings.Contains(out, glyph) {
			t.Fatalf("flat base frame must not contain box corner %q", glyph)
		}
	}
	// The sidebar is set apart by its surface, not by a line.
	if got := strings.Count(stripAnsi(out), "│"); got != 0 {
		t.Fatalf("frame has %d vertical lines, want none", got)
	}
	plain := stripAnsi(out)
	if !strings.Contains(plain, " Query") || strings.Contains(plain, "Query ─") {
		t.Fatal("main pane must carry a bold heading row, not a ruled section header")
	}
	s.SetDialog("Modal", "body")
	if dlg := s.View(); !strings.Contains(dlg, "╭") {
		t.Fatal("dialogs remain the boxed exception")
	}
}

func TestTopBarCarriesTheBrandButNotTheVersion(t *testing.T) {
	s := New()
	s.SetSize(120, 30)
	s.SetBrand("v1.2.3", "v1.23.1")
	s.SetMain("Query", "body")
	plain := stripAnsi(s.View())
	if top := strings.SplitN(plain, "\n", 2)[0]; strings.Contains(top, "v1.2.3") {
		t.Fatalf("the top bar must not carry the version: %q", top)
	}
	if strings.Contains(plain, "authorization playground") {
		t.Fatal("sidebar must not carry the tagline")
	}
	if !strings.Contains(plain, "◆ ofga") || !strings.Contains(plain, "╱╱╱") {
		t.Fatalf("the header carries the badge and its filler:\n%s", plain)
	}
}

// TestFocusOnlyRecoloursTheMainHeading verifies the focus tint lives on the main
// header only and never alters either region's layout.
func TestFocusOnlyRecoloursTheMainHeading(t *testing.T) {
	s := New()
	s.SetSize(120, 32)
	s.SetMain("Stores", "body")
	s.SetBrand("v1", "v1.23.1")

	s.SetFocus(FocusSidebar)
	sbSidebar := s.sideColumn(true, s.bodyHeight())
	mainSidebar := s.renderMain(s.bodyHeight())

	s.SetFocus(FocusPanel)
	sbPanel := s.sideColumn(true, s.bodyHeight())
	mainPanel := s.renderMain(s.bodyHeight())

	// Focus only recolours the main pane's heading.
	if sbSidebar != sbPanel {
		t.Fatal("sidebar must look the same whichever pane has focus")
	}
	if mainSidebar == mainPanel {
		t.Fatal("main header tint must change with focus")
	}
	// Only the color changes — the stripped layout must be identical.
	if stripAnsi(sbSidebar) != stripAnsi(sbPanel) {
		t.Fatal("focus must not change sidebar layout, only color")
	}
	if stripAnsi(mainSidebar) != stripAnsi(mainPanel) {
		t.Fatal("focus must not change main layout, only color")
	}
}

func TestEntranceSlidesAndSettles(t *testing.T) {
	s := New()
	s.SetSize(100, 30)
	s.SetMain("Query", "body")
	settled := s.View()
	s.SetEntrance(0.5, true)
	moving := s.View()
	if moving == settled {
		t.Fatal("mid-entrance frame must differ from the settled frame")
	}
	s.SetEntrance(0, false)
	if s.View() != settled {
		t.Fatal("frac 0 + ghost false must render identically to steady state")
	}
}

func TestBadgeRendersInTheTopBarAtAnyWidth(t *testing.T) {
	s := New()
	s.SetSize(120, 35)
	s.SetBrand("v1", "v1.23.1")
	s.SetMain("Query", "body")
	out := stripAnsi(s.View())
	if !strings.Contains(out, "◆ ofga") || strings.Contains(out, "▟███▙") {
		t.Fatal("wide sidebar must render the slim logo, not the block art")
	}
	if strings.Contains(out, "authorization playground") {
		t.Fatal("brand line must not show tagline")
	}
}

func TestWordmarkFallsBackOnShortTerminal(t *testing.T) {
	s := New()
	s.SetSize(120, 20) // bodyHeight 19 < 26
	s.SetBrand("v1", "v1.23.1")
	s.SetMain("Query", "body")
	out := stripAnsi(s.View())
	if strings.Contains(out, "▟███▙") {
		t.Fatal("short terminal must fall back to the text wordmark")
	}
	if !strings.Contains(out, "◆ ofga") {
		t.Fatal("short terminal must still render the slim wordmark")
	}
}

func TestNavItemsCarryNoBracketPrefix(t *testing.T) {
	s := New()
	s.SetSize(140, 32)
	s.SetSidebar([]NavItem{
		{Label: "Profiles", Icon: "◉", Key: "1"},
		{Label: "Stores", Icon: "▣", Key: "2", Badge: "12", Active: true},
	})
	out := ansi.Strip(s.View())

	if strings.Contains(out, "[1]") || strings.Contains(out, "[2]") {
		t.Fatalf("the notebook sidebar has no [n] numbering:\n%s", out)
	}
	// The selected item is marked by the bar; the digits are the rail's.
	if !strings.Contains(out, "▎ ▣  Stores  ") {
		t.Fatalf("active row should read '▎ ▣  Stores':\n%s", out)
	}
	if !strings.Contains(out, "  ◉  Profiles  ") {
		t.Fatalf("inactive row should carry no bar:\n%s", out)
	}
}

func TestNavItemWithoutKeyIsUnchanged(t *testing.T) {
	s := New()
	s.SetSize(110, 32)
	s.SetSidebar([]NavItem{{Label: "Profiles", Icon: "◉"}})
	if out := ansi.Strip(s.View()); strings.Contains(out, "[") {
		t.Fatalf("an empty Key must render no bracket:\n%s", out)
	}
}

// The current row keeps its bar and is filled.
func TestActiveNavRowHasBarAndFill(t *testing.T) {
	s := New()
	s.SetSize(140, 32)
	s.SetSidebar([]NavItem{
		{Label: "Stores", Icon: "▣", Key: "2", Active: true},
		{Label: "Model", Key: "3"},
	})
	view := s.View()
	row := func(label string) string {
		for _, ln := range strings.Split(view, "\n") {
			if strings.Contains(ansi.Strip(ln), label) {
				return ansi.Cut(ln, 0, SidebarWidth-1)
			}
		}
		return ""
	}
	fill := strings.TrimSuffix(lipgloss.NewStyle().Background(style.SelectionTint(true)).Render(" "), " \x1b[m")
	assert.Contains(t, row("Stores"), fill)
	assert.NotContains(t, row("Model"), fill)
	assert.Contains(t, ansi.Strip(row("Stores")), "▎")
}

// The rail of a narrow window is icons alone; an item with no icon (the "off"
// glyph set) falls back to its digit.
func TestNarrowRailShowsIconsOrDigits(t *testing.T) {
	s := New()
	s.SetSize(60, 20)
	s.SetSidebar([]NavItem{
		{Label: "Stores", Icon: "▣", Key: "2", Active: true},
		{Label: "Profiles", Icon: "◉", Key: "1"},
		{Label: "Assertions", Icon: "✓"},
		{Label: "Tests", Key: "9"},
	})
	s.SetMain("Stores", "body")
	s.View()
	rows := strings.Split(ansi.Strip(s.View()), "\n")
	for i, want := range []string{"▎▣  ", " ◉  ", " ✓  ", " 9  "} {
		if got := ansi.Cut(rows[region(t, s, "nav:"+strconv.Itoa(i)).Y], 0, RailNarrow); got != want {
			t.Errorf("rail row %d = %q, want %q", i, got, want)
		}
	}
}

// stripAnsi drops the styling and the marks.
func stripAnsi(s string) string { return ansi.Strip(s) }

func TestShell_WideDialogSize(t *testing.T) {
	s := New()
	s.SetSize(120, 40)
	if w, _ := s.WideDialogSize(); w != 86 {
		t.Errorf("width 120: interior %d, want 86", w)
	}
	if w, _ := s.DialogSize(); w != 54 {
		t.Errorf("DialogSize must stay half-width, got %d", w)
	}
	s.SetSize(40, 20)
	if w, _ := s.WideDialogSize(); w != 30 {
		t.Errorf("width 40: interior %d, want 30", w)
	}
	s.SetSize(200, 50)
	if w, _ := s.WideDialogSize(); w != 94 {
		t.Errorf("width 200: interior %d, want 94, as a dialog that is not wide", w)
	}
}

func TestADialogTitleIsFollowedBySlashesInItsAccent(t *testing.T) {
	s := New()
	s.SetSize(100, 40)
	s.SetDialog("Confirm", "Delete it?", style.Red)
	s.dialogP = 1
	row := strings.Split(s.renderDialog(), "\n")[1]
	if plain := stripAnsi(row); !strings.Contains(plain, "Confirm ╱╱╱") || !strings.HasSuffix(strings.TrimRight(plain, " │"), "╱") {
		t.Errorf("title row %q has no slashes", plain)
	}
	r, g, b, _ := style.Blend(style.Red, style.BgPanel, 0.45).RGBA()
	if want := fmt.Sprintf("38;2;%d;%d;%d", r>>8, g>>8, b>>8); !strings.Contains(row, want) {
		t.Errorf("the slashes do not start in the dialog's colour: %q", row)
	}

	// A title that fills the row, or takes more than one, stands alone.
	for _, title := range []string{strings.Repeat("a", 54), strings.Repeat("a", 60)} {
		s.SetDialog(title, "body")
		if strings.Contains(stripAnsi(s.renderDialog()), "╱") {
			t.Errorf("slashes after a title of %d cells", len(title))
		}
	}
}

func TestShell_SetDialogResetsWide(t *testing.T) {
	s := New()
	s.SetSize(120, 40)
	s.SetWideDialog("t", "body")
	s.SetWideDialog("t", strings.Repeat("a", 200))
	wide := s.renderDialog()
	s.SetDialog("t", strings.Repeat("a", 200))
	if narrow := s.renderDialog(); lipgloss.Width(narrow) >= lipgloss.Width(wide) {
		t.Errorf("SetDialog kept the wide flag: %d vs %d", lipgloss.Width(narrow), lipgloss.Width(wide))
	}
	// Either is as narrow as what it holds, down to the same least width.
	s.SetWideDialog("t", strings.Repeat("a", 200))
	if got := lipgloss.Width(s.renderDialog()); got != 92 {
		t.Errorf("wide dialog outer width %d, want 92", got)
	}
}

func newSidebarShell(w int) *Shell {
	s := New()
	s.SetSize(w, 30)
	s.SetBrand("v0.272.0", "v1.23.1")
	s.SetTop("", "", "")
	nav := make([]NavItem, 8)
	for i := range nav {
		nav[i] = NavItem{Label: "Item", Icon: "•"}
	}
	nav[2].Active = true
	nav[2].Badge = "12"
	nav[5].Badge = "7"
	nav[6].Badge = "1234"
	s.SetSidebar(nav)
	return s
}

// The brand lives in the header: the sidebar starts with the first item, under a
// blank row.
func TestSidebarStartsWithTheNav(t *testing.T) {
	s := newSidebarShell(140)
	sb := strings.Split(stripAnsi(s.sideColumn(true, s.bodyHeight())), "\n")
	if strings.TrimSpace(sb[0]) != "" || !strings.HasPrefix(sb[1], "  •  Item ") || strings.Contains(strings.Join(sb, "\n"), "openfga") {
		t.Errorf("sidebar starts %q, want a blank row, the first nav item and no wordmark", sb[:2])
	}
	for i, ln := range sb {
		if lipgloss.Width(ln) != SidebarWidth {
			t.Fatalf("sidebar row %d width = %d, want %d", i, lipgloss.Width(ln), SidebarWidth)
		}
	}
}

func TestBadgesRightAligned(t *testing.T) {
	s := newSidebarShell(140)
	s.View()
	sb := strings.Split(stripAnsi(s.sideColumn(true, s.bodyHeight())), "\n")
	end := -1
	for i, n := range []int{2, 5, 6} {
		ln := strings.TrimRight(sb[n+1], " ") // the first row is blank
		if end == -1 {
			end = lipgloss.Width(ln)
		} else if lipgloss.Width(ln) != end {
			t.Errorf("row %d (%d) badge ends at %d, want %d: %q", i, n, lipgloss.Width(ln), end, ln)
		}
	}
}

func TestRailDoesNotRepeatTheSectionNames(t *testing.T) {
	s := newSidebarShell(110)
	s.nav[2].Label = "Tuples"
	rail := stripAnsi(s.sideColumn(false, s.bodyHeight()))
	if strings.Contains(rail, "Tuples") || strings.Contains(rail, "Item") {
		t.Errorf("the rail names sections the heading row already shows: %q", rail)
	}
	if !strings.Contains(rail, "▎ •") {
		t.Errorf("the rail should mark the active icon with the bar: %q", rail)
	}
}

func TestMonoNavPillKeepsLabel(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("charm") })
	style.SetTheme("mono")
	s := newSidebarShell(140)
	s.nav[2].Label = "Tuples"
	sb := s.sideColumn(true, s.bodyHeight())
	if !strings.Contains(stripAnsi(sb), "Tuples") {
		t.Error("active mono nav row must render its label")
	}
}

func motionShell(w, h int) *Shell {
	s := New()
	s.SetSize(w, h)
	var nav []NavItem
	for i, l := range []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo", "Foxtrot", "Golf"} {
		nav = append(nav, NavItem{Label: l, Active: i == 5})
	}
	s.SetSidebar(nav)
	s.SetMain("Title", "body")
	s.SetStatus(Status{Left: "ready", Keys: []string{"q"}})
	return s
}

func lineWith(view, needle string) string {
	for _, ln := range strings.Split(view, "\n") {
		if strings.Contains(stripAnsi(ln), needle) {
			return stripAnsi(ln)
		}
	}
	return ""
}

func TestNavGlideDrawsPillMidway(t *testing.T) {
	s := motionShell(140, 32)
	s.SetNavGlide(2.4)
	v := s.View()
	if !strings.Contains(lineWith(v, "Charlie"), "▎") {
		t.Error("row 2 should carry the pill")
	}
	if strings.Contains(lineWith(v, "Foxtrot"), "▎") {
		t.Error("the active row should render inactive while the pill is elsewhere")
	}
	s.SetNavGlide(99)
	if !strings.Contains(lineWith(s.View(), "Golf"), "▎") {
		t.Error("glide past the end clamps to the last row")
	}
}

func TestDialogProgressGeometryStable(t *testing.T) {
	s := motionShell(100, 30)
	s.SetDialog("Pick", "one\ntwo")
	s.SetDialogProgress(1)
	var a []bool
	for y := 0; y < 30; y++ {
		for x := 0; x < 100; x++ {
			a = append(a, s.InDialog(x, y))
		}
	}
	s.SetDialogProgress(0.2)
	i := 0
	for y := 0; y < 30; y++ {
		for x := 0; x < 100; x++ {
			if s.InDialog(x, y) != a[i] {
				t.Fatalf("InDialog(%d,%d) changed with progress", x, y)
			}
			i++
		}
	}
}

func TestViewSizeStableMidAnimation(t *testing.T) {
	ps := []float64{0, 0.3, 1}
	for _, sz := range [][2]int{{40, 15}, {76, 24}, {200, 60}} {
		w, h := sz[0], sz[1]
		for _, dp := range ps {
			for _, ti := range ps {
				{
					for _, g := range ps {
						s := motionShell(w, h)
						s.SetDialog("Pick", "one\ntwo")
						s.SetToast(" saved ok ")
						s.SetDialogProgress(dp)
						s.SetToastMotion(ti)
						s.SetNavGlide(g * 6)
						lines := strings.Split(s.View(), "\n")
						if len(lines) != h {
							t.Fatalf("%dx%d dp=%v in=%v g=%v: %d lines", w, h, dp, ti, g, len(lines))
						}
						for i, ln := range lines {
							// What is layered over a frame loses its trailing blanks.
							if lw := lipgloss.Width(ln); lw > w || lw < w-2 {
								t.Fatalf("%dx%d dp=%v in=%v g=%v: line %d width %d", w, h, dp, ti, g, i, lw)
							}
						}
					}
				}
			}
		}
	}
}

func TestToastSlideStartsOffscreen(t *testing.T) {
	s := motionShell(110, 32)
	s.SetToast(" saved ok ")
	s.SetToastMotion(0)
	if strings.Contains(stripAnsi(s.View()), "saved ok") {
		t.Error("toast at in=0 should be off-screen")
	}
	s.SetToastMotion(1)
	if !strings.Contains(stripAnsi(s.View()), "saved ok") {
		t.Error("toast at in=1 should be visible")
	}
}

func titleRow(view, title string) int {
	for y, ln := range strings.Split(view, "\n") {
		if strings.Contains(ansi.Strip(ln), title) {
			return y
		}
	}
	return -1
}

func TestDialogRiseNeverAboveTop(t *testing.T) {
	s := motionShell(60, 12)
	s.SetDialog("RiseTitle", strings.TrimSuffix(strings.Repeat("line\n", 8), "\n"))
	s.SetDialogProgress(0.2)
	v := s.View()
	if n := len(strings.Split(v, "\n")); n != 12 {
		t.Fatalf("frame has %d lines, want 12", n)
	}
	if titleRow(v, "RiseTitle") < 0 {
		t.Error("dialog title clipped off the top")
	}
	if row := ansi.Strip(strings.Split(v, "\n")[topRows]); !strings.Contains(row, "╭") {
		t.Errorf("dialog top border not on the first body row: %q", row)
	}
}

func TestDialogRisesOneRowEarly(t *testing.T) {
	s := motionShell(100, 30)
	s.SetDialog("RiseTitle", "one\ntwo")
	s.SetDialogProgress(1)
	settled := titleRow(s.View(), "RiseTitle")
	s.SetDialogProgress(0.2)
	if got := titleRow(s.View(), "RiseTitle"); settled < 0 || got != settled-1 {
		t.Errorf("title row at p=0.2 = %d, want %d", got, settled-1)
	}
}

// pressable is the text of each footer hint that can be pressed in the last View.
func pressable(t *testing.T, s *Shell, view string) []string {
	t.Helper()
	rows := strings.Split(ansi.Strip(view), "\n")
	var got []string
	for _, id := range s.Regions().IDs() {
		if strings.HasPrefix(id, "key:") || strings.HasPrefix(id, "type:") {
			r, _ := s.Regions().Find(id)
			got = append(got, ansi.Cut(rows[r.Y], r.X, r.X+r.W))
		}
	}
	return got
}

// pressed is the region on a screen cell, "" for none.
func pressed(s *Shell, x, y int) string {
	h, _ := s.Regions().Press(x, y)
	return h.ID
}

// keyHit is the text of the footer hint on a screen cell, "" for none.
func keyHit(s *Shell, x, y int) string {
	id := pressed(s, x, y)
	if !strings.HasPrefix(id, "key:") && !strings.HasPrefix(id, "type:") {
		return ""
	}
	r, _ := s.Regions().Find(id)
	return ansi.Cut(ansi.Strip(strings.Split(s.View(), "\n")[r.Y]), r.X, r.X+r.W)
}

// navHit is the sidebar item on a screen cell, -1 for none.
func navHit(s *Shell, x, y int) int {
	if rest, ok := strings.CutPrefix(pressed(s, x, y), "nav:"); ok {
		if i, err := strconv.Atoi(rest); err == nil {
			return i
		}
	}
	return -1
}

// The row names every key it has room for, three columns apart, or two on a
// short one, and each answers where it is drawn.
func TestTheStatusRowShowsAllTheHintsThatFit(t *testing.T) {
	keys := []string{"a one", "b two", "c three", "d four", "e five", "? help"}
	for _, tc := range []struct {
		w     int
		row   string
		shown []string
	}{
		{120, "  a one   b two   c three   d four   e five   ? help", keys},
		{48, " a one  b two  c three  d four  e five  ? help", keys},
		{36, " a one  b two  c three  ? more", []string{"a one", "b two", "c three", "? more"}},
	} {
		s := New()
		s.SetSize(tc.w, 30)
		s.SetStatus(Status{Keys: keys})
		view := s.View()
		assert.Equal(t, tc.row, strings.TrimRight(lastLine(stripAnsi(view)), " "))
		assert.ElementsMatchf(t, tc.shown, pressable(t, s, view), "%d columns", tc.w)
	}
}

func TestStatusFewHintsAreKept(t *testing.T) {
	s := New()
	s.SetSize(100, 24)
	s.SetStatus(Status{Keys: []string{"a", "b", "? help"}})
	assert.ElementsMatch(t, []string{"a", "b", "? help"}, pressable(t, s, s.View()))
}

func TestTopBarProfilePillNeverTruncated(t *testing.T) {
	s := New()
	s.SetSize(60, 24)
	s.SetBrand("v0.271.1", "v1.23.1")
	s.SetTopBar(TopBar{
		Profile: "production-eu",
		Store:   "a-store-with-a-rather-long-name",
		Model:   "01MA2P4SA6QC75SHWY988978BH",
		Conn:    ConnOnline, ConnLabel: "connected",
	})
	bar := stripAnsi(s.renderTopBar())
	if !strings.Contains(bar, "production-eu") {
		t.Errorf("profile pill truncated: %q", bar)
	}
	if lipgloss.Width(bar) != 60 {
		t.Errorf("top bar width %d, want 60: %q", lipgloss.Width(bar), bar)
	}
}

func TestTopBarIsABreadcrumb(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("aurora")
	bar := TopBar{
		Profile: "default",
		Store:   "my-store",
		Model:   "01ARZ3NDEK",
		Conn:    ConnOnline, ConnLabel: "connected",
	}
	s := New()
	s.SetSize(120, 30)
	s.SetTopBar(bar)
	right := s.topBarRightFor(topFit{})
	crumbs, _, _ := strings.Cut(right, "●")
	if got := strings.Count(ansi.Strip(crumbs), "›"); got != 2 {
		t.Errorf("want 2 separators between 3 segments, got %d: %q", got, ansi.Strip(right))
	}
	for _, sgr := range []string{"48;2;", "\x1b[7m"} {
		if strings.Contains(crumbs, sgr) {
			t.Errorf("breadcrumb must have no background (%q): %q", sgr, crumbs)
		}
	}
	// A dropped segment takes its separator with it.
	for _, f := range []topFit{{noStore: true}, {noFirst: true}, {noModel: true}} {
		rt := s.topBarRightFor(f)
		plain := ansi.Strip(rt)
		if strings.Count(plain, "›") != 1 || strings.HasPrefix(strings.TrimSpace(plain), "›") {
			t.Errorf("fit %+v: stray separator: %q", f, plain)
		}
	}
	for _, w := range []int{50, 100} {
		s := New()
		s.SetSize(w, 30)
		s.SetTopBar(bar)
		s.SetMain("Query", "body")
		assertFrame(t, s, w, 30)
	}
}

func lastLine(s string) string {
	l := strings.Split(s, "\n")
	return l[len(l)-1]
}

// bodyRows are the frame rows between the chrome above and the status line.
func bodyRows(s *Shell) []string {
	lines := strings.Split(s.View(), "\n")
	return lines[topRows : topRows+s.bodyHeight()]
}

// The sidebar's counts end clear of its edge, and the main pane starts one
// column after it.
func TestGapIsKeptEitherSideOfTheSidebarEdge(t *testing.T) {
	s := newSidebarShell(140)
	s.SetMain("Stores", "body")
	rows := bodyRows(s)
	if got := ansi.Cut(stripAnsi(rows[3]), SidebarWidth-3, SidebarWidth+1); got != "2   " { // the active "12" badge
		t.Errorf("around the edge = %q", got)
	}
	if got := ansi.Cut(stripAnsi(rows[s.headRows()]), SidebarWidth+1, SidebarWidth+5); got != "body" {
		t.Errorf("main content must start one column after the sidebar, got %q", got)
	}
}

func TestNoDividerOutsideMono(t *testing.T) {
	for _, w := range []int{60, 110, 140} {
		s := newSidebarShell(w)
		s.SetMain("Stores", "body")
		for i, ln := range bodyRows(s) {
			if strings.Contains(stripAnsi(ln), "│") {
				t.Fatalf("w=%d: body row %d carries a divider: %q", w, i, stripAnsi(ln))
			}
			if got := lipgloss.Width(ln); got != w {
				t.Fatalf("w=%d: body row %d width = %d", w, i, got)
			}
		}
	}
}

func TestMainHeadingRowCarriesMetaRightAligned(t *testing.T) {
	s := newSidebarShell(110)
	s.SetTop("", "", "4 types · 12 relations")
	s.SetMain("Stores", "body")
	main := s.renderMain(s.bodyHeight())
	hdr := strings.Split(main, "\n")[1]
	plain := ansi.Strip(hdr)
	if !strings.HasPrefix(plain, " Stores") || !strings.HasSuffix(strings.TrimRight(plain, " "), "4 types · 12 relations") {
		t.Errorf("heading row = %q, want title then the counter at the right", plain)
	}
	if w := lipgloss.Width(hdr); w != s.width-s.sideWidth() {
		t.Errorf("heading width = %d, want %d", w, s.width-s.sideWidth())
	}
	if strings.Contains(hdr, "48;2;") {
		t.Error("the heading row is flat: no tint")
	}
	if strings.Contains(plain, "─") {
		t.Errorf("no rule under or inside the heading row: %q", plain)
	}
}

func TestNavRowSpansSidebarAndHoldsBadge(t *testing.T) {
	s := newSidebarShell(140)
	sb := strings.Split(s.sideColumn(true, s.bodyHeight()), "\n")
	active := ansi.Strip(sb[3])
	if !strings.Contains(active, "▎") || !strings.Contains(active, "12") {
		t.Fatalf("active row = %q", active)
	}
	// Every row is the sidebar width, and every count ends in the same column,
	// on active and inactive rows alike.
	for i, n := range []int{3, 6, 7} {
		row := ansi.Strip(sb[n])
		if lipgloss.Width(row) != SidebarWidth {
			t.Errorf("row %d width = %d, want %d", n, lipgloss.Width(row), SidebarWidth)
		}
		if got := lipgloss.Width(strings.TrimRight(row, " ")); got != SidebarWidth-2 {
			t.Errorf("badge %d ends at %d, want %d", i, got, SidebarWidth-2)
		}
	}
}

func TestMonoSurfacesCarryNoColour(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("mono")
	for _, size := range [][2]int{{80, 24}, {100, 30}, {220, 60}} {
		s := New()
		s.SetSize(size[0], size[1])
		nav := []NavItem{{Label: "Stores", Icon: "•", Key: "2", Badge: "3", Active: true}, {Label: "Model", Key: "3", Badge: "1"}}
		s.SetSidebar(nav)
		s.SetBrand("v1.2.3-rc.1", "v1.23.1")
		s.SetMain("Stores", "body")
		s.SetStatus(Status{Keys: []string{"a", "b", "c", "? help"}})
		view := s.View()
		if loc := styletest.ColourSGR.FindStringIndex(view); loc != nil {
			t.Errorf("%v: mono view carries colour %q", size, view[loc[0]:loc[1]])
		}
		for i, ln := range strings.Split(view, "\n") {
			if w := lipgloss.Width(ln); w > size[0] {
				t.Errorf("%v: row %d width %d", size, i, w)
			}
		}
	}
}

func TestViewFitsAtRealSizes(t *testing.T) {
	style.SetTheme("aurora")
	for _, size := range [][2]int{{80, 24}, {100, 30}, {188, 50}} {
		s := newSidebarShell(size[0])
		s.SetSize(size[0], size[1])
		s.SetMain("Stores", strings.Repeat("a very long body line ", 30))
		s.SetStatus(Status{Left: "ready", Keys: []string{"a", "b", "c", "? help"}})
		lines := strings.Split(s.View(), "\n")
		if len(lines) != size[1] {
			t.Errorf("%v: %d rows", size, len(lines))
		}
		for i, ln := range lines {
			if w := lipgloss.Width(ln); w != size[0] {
				t.Errorf("%v: row %d width %d", size, i, w)
			}
		}
	}
}

func TestMonoDividerAndNavEdge(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("mono")
	s := newSidebarShell(140)
	s.SetMain("Stores", "body")
	s.SetStatus(Status{Keys: []string{"q"}})
	col := s.sideWidth() - 1
	for i, ln := range bodyRows(s) {
		if got := ansi.Strip(ansi.Cut(ln, col, col+1)); got != "│" {
			t.Fatalf("row %d divider cell = %q, want │", i, got)
		}
	}
	// Mono draws neither caps nor tint, so the active nav row needs its edge.
	if row := lineWith(s.View(), "12"); !strings.Contains(row, "▎") {
		t.Errorf("active nav row has no edge in mono: %q", row)
	}
}

// The heading has the theme's gradient only while the main pane owns focus;
// otherwise it is the plain foreground, so the eye follows the focus.
func TestMainHeadingHasTheGradientOnlyWithPanelFocus(t *testing.T) {
	heading := func(f Focus) string {
		s := newSidebarShell(110)
		s.SetMain("Stores", "body")
		s.SetFocus(f)
		return strings.Split(s.renderMain(s.bodyHeight()), "\n")[1]
	}
	lit := style.Gradient("Stores")
	plain := lipgloss.NewStyle().Bold(true).Foreground(style.Fg).Render("Stores")
	if got := heading(FocusPanel); !strings.Contains(got, lit) {
		t.Errorf("focused heading must have the gradient: %q", got)
	}
	if got := heading(FocusSidebar); !strings.Contains(got, plain) || strings.Contains(got, lit) {
		t.Errorf("unfocused heading must be the plain bold foreground: %q", got)
	}
}

// The model takes the theme's orange; mono renders it as plain text.
func TestTheModelInTheTopBarUsesThePaletteOrange(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	bar := func(theme string) (string, string) {
		style.SetTheme(theme)
		s := New()
		s.SetSize(120, 24)
		s.SetTopBar(TopBar{Model: "01MA2P4SA6", Conn: ConnOnline, ConnLabel: "connected"})
		return s.renderTopBar(), lipgloss.NewStyle().Foreground(style.Orange).Render(icons.I().Model + " 01MA2P4SA6")
	}
	var models []string
	for _, theme := range []string{"aurora", "dracula"} {
		got, want := bar(theme)
		if !strings.Contains(got, want) {
			t.Errorf("%s: model must be text in style.Orange: %q", theme, got)
		}
		models = append(models, want)
	}
	if models[0] == models[1] {
		t.Error("the orange must come from the theme, not a constant")
	}
	got, _ := bar("mono")
	if styletest.ColourSGR.MatchString(got) {
		t.Errorf("mono model must carry no colour or background: %q", got)
	}
	if !strings.Contains(stripAnsi(got), "01MA2P4SA6") {
		t.Errorf("mono model text missing: %q", stripAnsi(got))
	}
}

func TestTopBarShrinksModelBeforeStoreAndKeepsItsSuffix(t *testing.T) {
	bar := func(w int) string {
		s := New()
		s.SetSize(w, 24)
		s.SetBrand("v0.271.1", "v1.23.1")
		s.SetTopBar(TopBar{
			Profile: "playground", Store: "github",
			Model: "01MA2P4SA6QC75SHWY988978BH", Suffix: " (latest)", Conn: ConnOnline, ConnLabel: "connected",
		})
		return stripAnsi(s.renderTopBar())
	}
	if got := bar(200); !strings.Contains(got, "01MA2P4SA6QC75SHWY988978BH (latest)") {
		t.Errorf("the model should show whole when there is room: %q", got)
	}
	got := bar(64)
	if strings.Contains(got, "01MA2P4SA6QC75SHWY988978BH") || !strings.Contains(got, "(latest)") || !strings.Contains(got, "github") {
		t.Errorf("tight bar must truncate the model ID, keep its suffix and the store: %q", got)
	}
	if lipgloss.Width(got) != 64 {
		t.Errorf("top bar width = %d, want 64", lipgloss.Width(got))
	}
}

func TestStatusKeepsOneColumnRightMargin(t *testing.T) {
	s := New()
	s.SetSize(100, 24)
	s.SetStatus(Status{Keys: []string{"a", "? help"}})
	foot := stripAnsi(lastLine(s.View()))
	if !strings.HasSuffix(foot, " ") || lipgloss.Width(foot) != 100 {
		t.Errorf("footer must end in a blank margin cell and fill the width: %q", foot)
	}
}

func TestStatusHintsExitSurvivesNarrowWidthAndHitTestMatches(t *testing.T) {
	s := New()
	s.SetSize(80, 24)
	s.SetStatus(Status{Keys: []string{"tab next field", "enter submit now", "ctrl+s save everything", "esc cancel", "? help"}})
	view := s.View()
	foot := lastLine(stripAnsi(view))
	if lipgloss.Width(foot) > 80 {
		t.Fatalf("footer width %d > 80: %q", lipgloss.Width(foot), foot)
	}
	for _, want := range []string{"esc cancel", "? help"} {
		if !strings.Contains(foot, want) {
			t.Errorf("footer missing %q: %q", want, foot)
		}
	}
	assert.Subset(t, pressable(t, s, view), []string{"esc cancel", "? help"})
}

// A nav row answers across its whole width; the sidebar's edge and what lies
// beyond it select nothing.
func TestNavHitSpansTheUnboxedSidebar(t *testing.T) {
	s := newSidebarShell(140)
	s.View()
	for i := range s.nav {
		for _, x := range []int{0, SidebarWidth - 2} {
			if got := navHit(s, x, topRows+1+i); got != i { // the first row is blank
				t.Errorf("NavHit(%d, row of item %d) = %d", x, i, got)
			}
		}
	}
	for _, x := range []int{SidebarWidth - 1, SidebarWidth} {
		if got := navHit(s, x, topRows+1); got != -1 {
			t.Errorf("NavHit(%d, first item) = %d, want -1", x, got)
		}
	}
	if got := navHit(s, 3, topRows); got != -1 {
		t.Errorf("row above the items hit %d, want -1", got)
	}
}

// The main pane has no frame: its rows are a margin and what is in them.
func TestMainPaneIsFrameless(t *testing.T) {
	s := newSidebarShell(110)
	s.SetMain("Model", "BODYCELL")
	rows := strings.Split(ansi.Strip(s.renderMain(s.bodyHeight())), "\n")
	if !strings.HasPrefix(rows[1], " Model") || !strings.HasPrefix(rows[s.headRows()], " BODYCELL") {
		t.Errorf("heading %q, body %q", rows[1], rows[s.headRows()])
	}
	if strings.Contains(strings.Join(rows, ""), "│") {
		t.Error("no line down the pane")
	}
}

func TestTopBarNeverShowsTheVersion(t *testing.T) {
	for _, tc := range []struct{ w int }{{100}, {50}} {
		s := New()
		s.SetSize(tc.w, 24)
		s.SetBrand("v0.271.1", "v1.23.1")
		s.SetTop("demo-store-name", "profile · model", "")
		bar := stripAnsi(s.renderTopBar())
		if lipgloss.Width(bar) > tc.w {
			t.Errorf("w=%d: top bar is %d wide: %q", tc.w, lipgloss.Width(bar), bar)
		}
		if strings.Contains(bar, "v0.271.1") {
			t.Errorf("w=%d: the version must not be in the top bar: %q", tc.w, bar)
		}
		if !strings.Contains(bar, "demo-store-name") {
			t.Errorf("w=%d: store name missing: %q", tc.w, bar)
		}
	}
}

// A click lands on the item exactly where the item is drawn.
func TestNavHitMatchesTheRenderedItemColumns(t *testing.T) {
	for _, w := range []int{140, 110, 60} {
		s := newSidebarShell(w)
		s.View()
		rows, seen := bodyRows(s), 0
		for y, row := range rows {
			plain := []rune(stripAnsi(row))[:s.sideWidth()]
			if !strings.Contains(string(plain), "•") {
				continue
			}
			for x, r := range plain {
				if r != ' ' && navHit(s, x, topRows+y) != seen {
					t.Errorf("w=%d: cell %d of item %d is drawn and not the item's: %q", w, x, seen, string(plain))
				}
			}
			seen++
		}
		assert.Equal(t, len(s.nav), seen)
	}
}

// Collapsed, the tab strip adds a row above the heading, so content starts one
// row lower and at the left margin plus the pad.
func TestMainBodyOriginMatchesWhereContentStarts(t *testing.T) {
	for _, w := range []int{110, 60} {
		s := newSidebarShell(w)
		s.SetMain("Model", "BODYCELL")
		lines := strings.Split(stripAnsi(s.View()), "\n")
		bx, by := s.MainBodyOrigin()
		got := strings.Index(lines[by], "BODYCELL")
		got = len([]rune(lines[by][:max(got, 0)]))
		if got != bx {
			t.Errorf("w=%d: content starts at column %d of row %d, MainBodyOrigin = (%d,%d)", w, got, by, bx, by)
		}
	}
}

// A short terminal drops the air and the rule around the heading so the body
// keeps the rows, and hit-testing follows.
func TestShortTerminalDropsTheHeadingRule(t *testing.T) {
	for name, tc := range map[string]struct{ h, head int }{"short": {16, 1}, "tall": {30, 3}} {
		t.Run(name, func(t *testing.T) {
			s := newSidebarShell(80)
			s.SetSize(80, tc.h)
			s.SetTop("", "", "")
			s.SetMain("Model", "BODYCELL")
			lines := strings.Split(stripAnsi(s.View()), "\n")
			if len(lines) != tc.h {
				t.Fatalf("frame is %d rows, want %d", len(lines), tc.h)
			}
			if title := lines[topRows+tc.head/3]; !strings.Contains(title, "Model") {
				t.Errorf("heading row = %q", title)
			}
			bx, by := s.MainBodyOrigin()
			if by != topRows+tc.head || !strings.HasPrefix(lines[by][len(string([]rune(lines[by])[:bx])):], "BODYCELL") {
				t.Errorf("origin (%d,%d) does not land on the body: %q", bx, by, lines[by])
			}
			_, mh := s.MainSize()
			if mh != s.bodyHeight()-tc.head {
				t.Errorf("MainSize height %d, want %d", mh, s.bodyHeight()-tc.head)
			}
		})
	}
}

// While the sidebar slides in, only its rows move: the main pane stays
// exactly where the settled frame has it.
func TestEntranceKeepsThePaneStill(t *testing.T) {
	s := newSidebarShell(110)
	s.SetMain("Query", "body")
	settled := strings.Split(stripAnsi(s.View()), "\n")
	s.SetEntrance(0.5, false)
	moving := strings.Split(stripAnsi(s.View()), "\n")
	dx := s.sideWidth()
	top := topRows
	for y := top; y < top+s.bodyHeight(); y++ {
		if a, b := ansi.Cut(settled[y], dx, 110), ansi.Cut(moving[y], dx, 110); strings.TrimRight(a, " ") != strings.TrimRight(b, " ") {
			t.Errorf("row %d of the pane moved: %q vs %q", y, a, b)
		}
	}
	changed := false
	for y := top; y < top+len(s.nav); y++ {
		if settled[y] != moving[y] {
			changed = true
		}
	}
	if !changed {
		t.Error("the sidebar rows must slide mid-entrance")
	}
}

// A shell without nav items (the mappings start screen) has no sidebar
// column, divider or tab strip: the main pane takes the full width.
func TestNoNavItemsMeansNoSidebarColumn(t *testing.T) {
	for w, margin := range map[int]int{110: 2, 60: 1} {
		s := New()
		s.SetSize(w, 30)
		s.SetTop("", "", "")
		s.SetMain("Pick a file", "BODYCELL")
		lines := strings.Split(stripAnsi(s.View()), "\n")
		if len(lines) != 30 {
			t.Fatalf("w=%d: %d rows", w, len(lines))
		}
		if strings.Contains(strings.Join(lines[topRows:29], "\n"), "│") {
			t.Errorf("w=%d: a divider is drawn with no sidebar", w)
		}
		bx, by := s.MainBodyOrigin()
		if bx != margin || !strings.HasPrefix(string([]rune(lines[by])[bx:]), "BODYCELL") {
			t.Errorf("w=%d: origin (%d,%d) does not land on the body: %q", w, bx, by, lines[by])
		}
		if mw, _ := s.MainSize(); mw != w-2*margin {
			t.Errorf("w=%d: MainSize width = %d, want %d", w, mw, w-2*margin)
		}
	}
}

// A dialog taller than the terminal keeps its whole border on screen and
// scrolls its content inside, so the last line stays reachable.
func TestTallDialogIsCappedAndScrollsInsideItsBorder(t *testing.T) {
	var body []string
	for i := 0; i < 60; i++ {
		body = append(body, "line "+strconv.Itoa(i))
	}
	s := New()
	s.SetSize(100, 20)
	s.SetSidebar([]NavItem{{Label: "Model", Active: true}})
	s.SetMain("Title", "body")
	s.SetDialog("Keys", strings.Join(body, "\n"))

	frame := stripAnsi(s.View())
	lines := strings.Split(frame, "\n")
	if len(lines) != 20 {
		t.Fatalf("frame is %d rows, want 20", len(lines))
	}
	if !strings.Contains(frame, "╭") || !strings.Contains(frame, "╰") {
		t.Fatalf("the dialog lost its top or bottom border:\n%s", frame)
	}
	if strings.Contains(frame, "line 59") || !strings.Contains(frame, "line 0") {
		t.Fatalf("unscrolled, the dialog should open on its first lines:\n%s", frame)
	}

	maxOff := s.DialogMaxScroll(strings.Join(body, "\n"))
	if maxOff <= 0 {
		t.Fatalf("DialogMaxScroll = %d, want a positive range", maxOff)
	}
	s.SetDialogScroll(maxOff + 100) // over-scroll is clamped
	frame = stripAnsi(s.View())
	if !strings.Contains(frame, "line 59") || strings.Contains(frame, "line 0\n") {
		t.Fatalf("scrolled to the end, the dialog should show the last line:\n%s", frame)
	}
	if !strings.Contains(frame, "╭") || !strings.Contains(frame, "╰") {
		t.Fatalf("the border moved when scrolling:\n%s", frame)
	}
	s.SetDialog("Keys", "short")
	if strings.Contains(stripAnsi(s.View()), "more") {
		t.Error("a dialog that fits shows no scroll hint")
	}
}

// The dialog's solid surface stays inside its box: a row outside the box has a
// background colour only where the screen itself has one, so there is no shadow
// rectangle around it.
func TestDialogPaintsNoShadowRectangle(t *testing.T) {
	s := New()
	s.SetSize(100, 30)
	s.SetSidebar([]NavItem{{Label: "Model", Active: true}})
	s.SetMain("Title", "body")
	painted := func(row string) int { return ansi.StringWidth(row) - len(unpaintedCells(row)) }
	bare := strings.Split(s.View(), "\n")
	s.SetDialog("Pick", "one\ntwo")
	for y, ln := range strings.Split(s.View(), "\n") {
		inBox := false
		for x := 0; x < 100 && !inBox; x++ {
			inBox = s.InDialog(x, y)
		}
		if !inBox && painted(ln) != painted(bare[y]) {
			t.Fatalf("row %d outside the dialog has %d painted cells, %d without it", y, painted(ln), painted(bare[y]))
		}
	}
}

// When the keys crowd the position counter, the hints give way first: at least
// two columns always separate the last hint from the counter.
func TestStatusKeepsAGapBeforeThePosition(t *testing.T) {
	s := New()
	s.SetSize(87, 30)
	s.SetStatus(Status{Position: "2 types · 2 relations",
		Keys: []string{"space accept", "a all", "w write new model", "B benchmark selection", "esc back to graph"}})
	lines := strings.Split(stripAnsi(s.View()), "\n")
	row := lines[len(lines)-1]
	before, after, ok := strings.Cut(row, "2 types · 2 relations")
	if !ok {
		t.Fatalf("position missing: %q", row)
	}
	if gap := len(before) - len(strings.TrimRight(before, " ")); gap < 2 {
		t.Errorf("gap before the position = %d, want >= 2: %q", gap, row)
	}
	if after != "  " {
		t.Errorf("the position ends %q from the edge, want 2 columns", after)
	}
}

func TestTopBarShrinksWithoutCuttingAPill(t *testing.T) {
	for _, tc := range []struct {
		name string
		bar  TopBar
		dot  bool
	}{
		{"playground", TopBar{
			Profile:   "default",
			Store:     "a-rather-long-store-name",
			Model:     "01ARZ3NDEKTSV4RRFFQ69G5FAV",
			Suffix:    " (latest)",
			Conn:      ConnOnline,
			ConnLabel: "connected",
		}, true},
		{"mappings", TopBar{
			Profile: "internal/mappings/auth0.yaml",
			Model:   "01ARZ3NDEKTSV4RRFFQ69G5FAV",
		}, false},
	} {
		for w := 50; w <= 120; w++ {
			s := New()
			s.SetSize(w, 30)
			s.SetBrand("v1.2.3", "v1.23.1")
			s.SetTopBar(tc.bar)
			s.SetMain("Query", "body")
			row := strings.Split(s.View(), "\n")[0]
			if got := lipgloss.Width(row); got != w {
				t.Fatalf("%s w=%d: top row is %d cells", tc.name, w, got)
			}
			plain := ansi.Strip(row)
			if tc.dot && !strings.Contains(plain, "●") {
				t.Fatalf("%s w=%d: connection dot missing: %q", tc.name, w, plain)
			}
			// Every pill keeps both edges: the icon opens it with a space
			// before, and what ends it is followed by a space.
			if strings.Contains(plain, " M ") && !strings.Contains(plain, " M 0") {
				t.Fatalf("%s w=%d: model pill cut: %q", tc.name, w, plain)
			}
			if strings.Contains(plain, " M ") {
				if tc.dot && !strings.Contains(plain, "(latest) ") {
					t.Fatalf("%s w=%d: model pill lost its closing edge: %q", tc.name, w, plain)
				}
				if !tc.dot && !strings.HasSuffix(plain, "AV ") && !strings.HasSuffix(plain, "… ") {
					t.Fatalf("%s w=%d: model pill lost its closing edge: %q", tc.name, w, plain)
				}
			}
			if strings.Contains(plain, " P ") && !strings.Contains(plain, " P default") {
				t.Fatalf("%s w=%d: profile pill cut: %q", tc.name, w, plain)
			}
			if tc.dot && w >= 120 && !strings.Contains(plain, "connected") {
				t.Fatalf("w=%d: wide bar should keep the word: %q", w, plain)
			}
		}
	}
}

// The connection is a dot in the theme's green when online and a cross in its
// red when disconnected or lost, with quiet words; mono keeps plain text.
func TestTheConnectionColoursItsMarkPerState(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("aurora")
	bar := func(st ConnState, label string) string {
		s := New()
		s.SetSize(120, 24)
		s.SetTopBar(TopBar{Profile: "default", Conn: st, ConnLabel: label})
		return s.renderTopBar()
	}
	for _, tc := range []struct {
		st    ConnState
		mark  string
		label string
		fg    color.Color
	}{
		{ConnOnline, "●", "connected", style.Blend(style.Green, style.BgPanel, style.BreatheMix(0))},
		{ConnOffline, "✕", "disconnected", style.Red},
		{ConnLost, "✕", "connection lost", style.Red},
	} {
		got := bar(tc.st, tc.label)
		sgr, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(tc.fg).Render("x"), "mx")
		if !strings.Contains(got, sgr) || !strings.Contains(stripAnsi(got), tc.mark+" "+tc.label+" ") {
			t.Errorf("%s: want %s in %v: %q", tc.label, tc.mark, tc.fg, got)
		}
	}
	style.SetTheme("mono")
	got := bar(ConnOnline, "connected")
	if styletest.ColourSGR.MatchString(got) || !strings.Contains(stripAnsi(got), "● connected") {
		t.Errorf("mono connection must be plain text: %q", got)
	}
	// Without colour or words, the mark alone tells the states apart.
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	for _, mode := range []icons.Mode{icons.ModeUnicode, icons.ModeOff} {
		icons.Apply(mode)
		seen := map[string]bool{}
		for _, st := range []ConnState{ConnOnline, ConnPending, ConnOffline} {
			seen[connStatus(&TopBar{Conn: st}, true)] = true
		}
		if len(seen) != 3 {
			t.Errorf("mono marks = %v, want one for each state", seen)
		}
	}
}

// The online dot breathes and never goes out.
func TestTheConnectionDotBreathesAndStaysVisible(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("aurora")
	tb := &TopBar{Conn: ConnOnline, ConnLabel: "connected"}
	a := connStatus(tb, false)
	tb.ConnPhase = 0.5
	b := connStatus(tb, false)
	if a == b {
		t.Error("the dot must change over the breathe phase")
	}
	if got := ansi.Strip(connStatus(tb, true)); got != "●" {
		t.Errorf("without its words = %q", got)
	}
}

func logoNav() []NavItem {
	return []NavItem{{Label: "Profiles", Active: true}, {Label: "Stores"}, {Label: "Model"}}
}

func footerShell(w, h int, version string) *Shell {
	s := New()
	s.SetSize(w, h)
	s.SetSidebar(logoNav())
	s.SetBrand(version, "v1.23.1")
	s.SetMain("Title", "body")
	return s
}

func sidebarRows(s *Shell) []string {
	return strings.Split(stripAnsi(s.sideColumn(s.SidebarShown() == SidebarOpen, s.bodyHeight())), "\n")
}

func markRow(rows []string) int {
	for i, r := range rows {
		if strings.Contains(r, "\ue0b4━") {
			return i
		}
	}
	return -1
}

// leftPad is how many blank cells row starts with.
func leftPad(row string) int { return lipgloss.Width(row) - lipgloss.Width(strings.TrimLeft(row, " ")) }

func TestSidebarCentresTheMarkAtItsFoot(t *testing.T) {
	for _, w := range []int{200, 140, 126} {
		s := footerShell(w, 40, "v1.2.3")
		rows := sidebarRows(s)
		first := markRow(rows)
		nav := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "Model") }) + 1
		if first < nav+1 {
			t.Fatalf("%d columns: mark must sit under the nav with a blank row between, first row = %d", w, first)
		}
		for _, r := range rows[nav:first] {
			if strings.TrimSpace(r) != "" {
				t.Fatalf("%d columns: rows between nav and mark must be blank: %q", w, r)
			}
		}
		if got, want := leftPad(rows[first+4]), (SidebarWidth-1-logo.MarkWidth)/2; got != want && got != want+1 {
			t.Errorf("%d columns: mark left pad = %d, want %d", w, got, want)
		}
		tail := rows[first+logo.MarkHeight:]
		if got := strings.Join(strings.Fields(strings.Join(tail, " ")), " "); got != "ofga v1.2.3 with OpenFGA v1.23.1 « hide" {
			t.Errorf("%d columns: under the mark = %q, want the versions and the hide row", w, got)
		}
		assertFrame(t, s, w, 40)
	}
}

func assertFrame(t *testing.T, s *Shell, w, h int) {
	t.Helper()
	frame := strings.Split(s.View(), "\n")
	if len(frame) != h {
		t.Fatalf("frame must stay %d rows, got %d", h, len(frame))
	}
	for i, ln := range frame {
		if lipgloss.Width(ln) != w {
			t.Fatalf("row %d is %d wide, want %d", i, lipgloss.Width(ln), w)
		}
	}
}

// The logo is kept between frames, and still follows all it is drawn from.
func TestTheKeptMarkFollowsThemeGlyphsAndProgress(t *testing.T) {
	glyphs := icons.Current()
	t.Cleanup(func() { icons.Apply(glyphs); style.SetTheme("aurora") })
	kept := New()
	for _, step := range []func(){
		func() { style.SetTheme("aurora") },
		func() { style.SetTheme("nord") },
		func() { style.SetTheme("mono") },
		func() { icons.Apply(icons.ModeOff) },
		func() { kept.SetLogoProgress(0.5) },
		func() { kept.SetLogoProgress(1) },
	} {
		step()
		fresh := New()
		fresh.SetLogoProgress(kept.logoP)
		for _, w := range []int{SidebarWidth - 1, SidebarWidth + 3} {
			assert.Equal(t, fresh.mark(w), kept.mark(w))
			assert.Equal(t, fresh.mark(w), kept.mark(w), "the second time")
		}
	}
}

func TestSidebarFooterOmitsTheMarkWhenItCannotFit(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"too short", 140, 16},
		{"collapsed", 70, 40},
	} {
		s := footerShell(tc.w, tc.h, "v1")
		if markRow(sidebarRows(s)) >= 0 {
			t.Errorf("%s: no mark expected in the sidebar", tc.name)
		}
		if strings.Contains(stripAnsi(s.View()), "\ue0b6") {
			t.Errorf("%s: no mark expected in the frame", tc.name)
		}
	}
}

func TestSidebarFooterRowsAreNotNavHits(t *testing.T) {
	s := footerShell(140, 40, "v1")
	s.View()
	last := region(t, s, "nav:"+strconv.Itoa(len(logoNav())-1))
	for y := last.Y + 1; y < 40; y++ {
		if got := navHit(s, 5, y); got != -1 {
			t.Fatalf("row %d hit nav %d", y, got)
		}
	}
}

func TestSidebarFooterIsPlainUnderMono(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("mono")
	s := footerShell(140, 40, "v1")
	sb := s.sideColumn(true, s.bodyHeight())
	if markRow(strings.Split(stripAnsi(sb), "\n")) < 0 || styletest.ColourSGR.MatchString(sb) {
		t.Errorf("mono mark must be present and uncoloured: %q", sb)
	}
}

func TestSidebarFooterFollowsTheLogoProgress(t *testing.T) {
	s := footerShell(140, 40, "v1")
	s.SetLogoProgress(0)
	rows := sidebarRows(s)
	if markRow(rows) >= 0 || strings.Contains(strings.Join(rows, ""), "\ue0b6") {
		t.Error("progress 0 must draw no dots")
	}
	s.SetLogoProgress(1)
	if markRow(sidebarRows(s)) < 0 {
		t.Error("progress 1 must draw the finished mark")
	}
}

func TestEmptyStateGeometry(t *testing.T) {
	for _, sz := range [][2]int{{80, 20}, {40, 8}, {24, 5}, {23, 20}, {80, 4}, {30, 1}} {
		for _, icon := range []string{"◈", ""} {
			out := EmptyState(icon, "No tuples yet", "[a] add a tuple", sz[0], sz[1])
			lines := strings.Split(out, "\n")
			if len(lines) != sz[1] {
				t.Fatalf("%v icon=%q: %d lines, want %d", sz, icon, len(lines), sz[1])
			}
			for i, l := range lines {
				if w := lipgloss.Width(l); w != sz[0] {
					t.Fatalf("%v line %d width %d", sz, i, w)
				}
			}
		}
	}
}

func TestEmptyStateContentAndFallback(t *testing.T) {
	big := stripAnsi(EmptyState("◈", "No tuples yet", "[a] add a tuple", 60, 20))
	if !strings.Contains(big, "No tuples yet") || !strings.Contains(big, "add a tuple") || !strings.Contains(big, "◈") {
		t.Errorf("missing content:\n%s", big)
	}
	noIcon := stripAnsi(EmptyState("", "No tuples yet", "hint", 60, 20))
	if strings.Contains(noIcon, "◈") || !strings.Contains(noIcon, "hint") {
		t.Errorf("icon-off render wrong:\n%s", noIcon)
	}
	small := stripAnsi(EmptyState("◈", "No tuples yet", "[a] add a tuple", 20, 20))
	if !strings.Contains(small, "No tuples yet") || strings.Contains(small, "add a tuple") || strings.Contains(small, "◈") {
		t.Errorf("small fallback should be title only:\n%s", small)
	}
}

func TestEmptyStateCentresEachHintLine(t *testing.T) {
	const hint = "A much longer line that explains\n[a] add one"
	lines := strings.Split(stripAnsi(EmptyState("◈", "Nothing", hint, 40, 5)), "\n")
	for i, want := range []string{"◈", "", "Nothing", "A much longer line that explains", "a  add one"} {
		if got := strings.TrimSpace(lines[i]); got != want {
			t.Errorf("line %d = %q, want %q", i, got, want)
		}
		left := len([]rune(lines[i])) - len([]rune(strings.TrimLeft(lines[i], " ")))
		right := len([]rune(lines[i])) - len([]rune(strings.TrimRight(lines[i], " ")))
		if want != "" && right-left > 2 { // a keycap carries its own padding
			t.Errorf("line %d not centred: %q", i, lines[i])
		}
	}

	cut := strings.Split(stripAnsi(EmptyState("", "Nothing", hint, 24, 5)), "\n")
	if got := strings.Join(cut, "\n"); !strings.Contains(got, "…") || !strings.Contains(got, "add one") {
		t.Errorf("each line is cut on its own:\n%s", got)
	}

	// Too many lines for the pane: the title alone, still exactly h rows.
	tall := strings.Split(stripAnsi(EmptyState("◈", "Nothing", "one\ntwo\nthree", 40, 5)), "\n")
	if got := strings.Join(tall, "\n"); len(tall) != 5 || !strings.Contains(got, "Nothing") || strings.Contains(got, "one") {
		t.Errorf("want the title alone on 5 rows:\n%s", got)
	}
}

func actionsShell(w int, acts []Action) *Shell {
	s := New()
	s.SetSize(w, 24)
	s.SetStatus(Status{Position: "4 types", Keys: []string{"a one", "b two", "c three", "esc back", "? help"}})
	s.SetActions(acts)
	return s
}

func TestFooterActionsRenderInOrder(t *testing.T) {
	s := actionsShell(120, []Action{{"r", "run"}, {"n", "new"}, {"d", "delete"}})
	foot := lastLine(stripAnsi(s.View()))
	i, j, k := strings.Index(foot, "r run"), strings.Index(foot, "n new"), strings.Index(foot, "d delete")
	if i < 0 || j <= i || k <= j {
		t.Fatalf("actions out of order or missing: %q", foot)
	}
	if !strings.Contains(foot, "r run   n new   d delete") {
		t.Errorf("pairs must be three spaces apart: %q", foot)
	}
	for _, want := range []string{"esc back", "? help", "4 types"} {
		if !strings.Contains(foot, want) {
			t.Errorf("footer missing %q: %q", want, foot)
		}
	}
	if strings.Contains(foot, "a one") {
		t.Errorf("actions replace the screen's own hints: %q", foot)
	}
	assertFrame(t, s, 120, 24)
}

func TestFooterActionsDropFromTheRightAndKeepHelp(t *testing.T) {
	acts := []Action{{"r", "run"}, {"n", "new"}, {"d", "delete"}, {"x", "export everything"}}
	prev := 5
	for w := 120; w >= 40; w-- {
		s := actionsShell(w, acts)
		foot := lastLine(stripAnsi(s.View()))
		assertFrame(t, s, w, 24)
		if !strings.Contains(foot, "esc back") || (!strings.Contains(foot, "? help") && !strings.Contains(foot, "? more")) {
			t.Fatalf("width %d lost exit/help: %q", w, foot)
		}
		n := 0
		for _, a := range acts {
			if strings.Contains(foot, a.Key+" "+a.Label) {
				if n >= 0 && strings.Contains(foot, acts[n].Key+" "+acts[n].Label) {
					n++
				} else {
					t.Fatalf("width %d shows a non-prefix set: %q", w, foot)
				}
			}
		}
		if n > prev {
			t.Fatalf("width %d shows more actions (%d) than a wider one (%d)", w, n, prev)
		}
		prev = n
	}
	if prev == len(acts) {
		t.Error("expected some action to drop by width 40")
	}
}

func TestFooterActionsKeyHit(t *testing.T) {
	s := actionsShell(120, []Action{{"r", "run"}, {"n", "new"}})
	s.View()
	row := lastLine(stripAnsi(s.View()))
	x := strings.Index(row, "n new")
	x = lipgloss.Width(row[:x])
	for _, dx := range []int{0, 2, 4} {
		if got := keyHit(s, x+dx, s.height-1); got != "n new" {
			t.Errorf("KeyHit(+%d) = %q, want %q", dx, got, "n new")
		}
	}
	if got := keyHit(s, x-1, s.height-1); got == "n new" {
		t.Errorf("the gap before must not hit n new")
	}
}

// A click on an action or on "? help" still lands while status text sits
// before the actions (the spans shift by the text's width).
func TestFooterKeyHitWithStatusText(t *testing.T) {
	s := actionsShell(62, []Action{{"r", "run"}, {"n", "new"}})
	s.SetStatus(Status{Position: "4 types", Left: "saving", Keys: []string{"esc back", "? help"}})
	row := lastLine(stripAnsi(s.View()))
	if !strings.Contains(row, "saving") || !strings.Contains(row, "n new") {
		t.Fatalf("footer = %q, want status text and the action", row)
	}
	at := func(sub string) int { return lipgloss.Width(row[:strings.Index(row, sub)]) }
	for _, tc := range []struct{ sub, want string }{{"n new", "n new"}, {"? help", "? help"}} {
		x := at(tc.sub)
		for _, dx := range []int{0, 2} {
			if got := keyHit(s, x+dx, s.height-1); got != tc.want {
				t.Errorf("KeyHit on %q (+%d) = %q, want %q", tc.sub, dx, got, tc.want)
			}
		}
	}
}

func TestSplitKeysKeepsOnlyExitAndHelpInTheTail(t *testing.T) {
	acts, tail := SplitKeys([]string{"↑↓ move", "a add", "esc back", "q quit", "? help"})
	if len(acts) != 3 || acts[0] != (Action{"↑↓", "move"}) || acts[2] != (Action{"q", "quit"}) {
		t.Errorf("actions = %v", acts)
	}
	if len(tail) != 2 || tail[0] != "esc back" || tail[1] != "? help" {
		t.Errorf("tail = %v", tail)
	}
}

func TestFooterActionsKeepStatusTextAndDropActionsFirst(t *testing.T) {
	acts := []Action{{"r", "run"}, {"n", "new"}, {"d", "delete"}}
	for w := 120; w >= 40; w-- {
		s := actionsShell(w, acts)
		s.SetStatus(Status{Position: "4 types", Spinner: "*", Left: "saving", Keys: []string{"esc back", "? help"}})
		assertFrame(t, s, w, 24)
		foot := lastLine(stripAnsi(s.View()))
		if !strings.Contains(foot, "esc back") || (!strings.Contains(foot, "? help") && !strings.Contains(foot, "? more")) {
			t.Fatalf("width %d lost exit/help: %q", w, foot)
		}
		if strings.Contains(foot, "d delete") && !strings.Contains(foot, "* saving") {
			t.Fatalf("width %d dropped the status text before an action: %q", w, foot)
		}
	}
	s := actionsShell(56, acts)
	s.SetStatus(Status{Position: "4 types", Spinner: "*", Left: "saving", Keys: []string{"esc back", "? help"}})
	foot := lastLine(stripAnsi(s.View()))
	if !strings.Contains(foot, "* saving") || strings.Contains(foot, "d delete") || !strings.Contains(foot, "r run") {
		t.Errorf("want status text, first action, no last action: %q", foot)
	}
	if strings.Index(foot, "* saving") < strings.Index(foot, "? more") {
		t.Errorf("status text must stand after the keys: %q", foot)
	}
}

func TestDialogBorderUsesTheDialogAccent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		accent []color.Color
		want   color.Color
	}{
		{"default is the theme primary", nil, style.Primary},
		{"explicit accent wins", []color.Color{style.Red}, style.Red},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			s.SetSize(100, 30)
			s.SetDialog("Pick", "one\ntwo", tc.accent...)
			first := strings.Split(hit.Strip(s.renderDialog()), "\n")[0]
			// Toned down, so the frame does not outshine what is in it.
			want := lipgloss.NewStyle().Foreground(style.Blend(tc.want, style.BgPanel, 0.25)).Render("╭")
			want = strings.TrimSuffix(want[:strings.Index(want, "╭")], "m") // the box may append a background
			if want == "" || !strings.HasPrefix(first, want) {
				t.Fatalf("dialog border should use the accent: want prefix %q, got %q", want, first)
			}
		})
	}
}

func dialogShell(w, h int) *Shell {
	s := New()
	s.SetSize(w, h)
	s.SetSidebar([]NavItem{{Label: "Model", Active: true}})
	s.SetMain("Title", strings.TrimSuffix(strings.Repeat(strings.Repeat("XYZXYZ", 40)+"\n", 40), "\n"))
	s.SetStatus(Status{Left: "ready", Keys: []string{"q"}})
	s.SetDialog("Pick", "one\ntwo")
	s.SetDialogProgress(1)
	return s
}

func TestDialogIsCentred(t *testing.T) {
	s := dialogShell(150, 40)
	dw := lipgloss.Width(s.renderDialog())
	want := (150 - dw) / 2
	found := false
	for _, ln := range strings.Split(stripAnsi(s.View()), "\n") {
		if i := strings.Index(ln, "╭"); i >= 0 {
			col := lipgloss.Width(ln[:i])
			if col < want-1 || col > want+1 {
				t.Fatalf("dialog left edge at column %d, want %d±1", col, want)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("dialog top border not found")
	}
}

// unpaintedCells returns the printable cells of an ANSI string drawn without
// an active background (SGR 48 or a 40-47/100-107 colour).
func unpaintedCells(out string) []rune {
	var bad []rune
	bg := false
	rs := []rune(out)
	for i := 0; i < len(rs); i++ {
		if rs[i] != 0x1b {
			if !bg {
				bad = append(bad, rs[i])
			}
			continue
		}
		j := i + 2
		for j < len(rs) && rs[j] != 'm' {
			j++
		}
		params := strings.Split(string(rs[i+2:j]), ";")
		if len(params) == 1 && params[0] == "" {
			params = []string{"0"}
		}
		for k := 0; k < len(params); k++ {
			switch p := params[k]; {
			case p == "0":
				bg = false
			case p == "49":
				bg = false
			case p == "38" || p == "58" || p == "48":
				if p == "48" {
					bg = true
				}
				if k+1 < len(params) && params[k+1] == "5" {
					k += 2
				} else {
					k += 4
				}
			case len(p) == 2 && p[0] == '4' && p[1] >= '0' && p[1] <= '7':
				bg = true
			}
		}
		i = j
	}
	return bad
}

func TestDialogHasSolidSurface(t *testing.T) {
	s := dialogShell(150, 40)
	// Stripped view: no underlying text inside the box.
	lines := strings.Split(stripAnsi(s.View()), "\n")
	for y, ln := range lines {
		r := []rune(ln)
		for x := 0; x < len(r); x++ {
			if s.InDialog(x, y) && strings.ContainsRune("XYZ", r[x]) {
				t.Fatalf("row %d col %d: underlying text bleeds through the dialog: %q", y, x, ln)
			}
		}
	}
	// Every cell of the box (border, padding, title, body) carries a background,
	// settled and mid-animation.
	for _, p := range []float64{1, 0.2} {
		s.SetDialogProgress(p)
		for y, ln := range strings.Split(hit.Strip(s.renderDialog()), "\n") {
			if bad := unpaintedCells(ln); len(bad) > 0 {
				t.Errorf("p=%v dialog row %d has %d cells without a background: %q", p, y, len(bad), ln)
			}
		}
	}
}

// A row of the open sidebar reads "<icon>  label" with a faint count at the far
// end; the digit is the rail's.
func TestNavShowsIconLabelAndCount(t *testing.T) {
	s := New()
	s.SetSize(110, 24)
	s.SetSidebar([]NavItem{{Label: "Stores", Icon: "S", Key: "2", Badge: "42"}})
	row := s.renderNav(s.nav[0], false, 30)
	plain := ansi.Strip(row)
	if want := "  S  Stores                42 "; plain != want {
		t.Fatalf("row = %q, want %q", plain, want)
	}
	if lipgloss.Width(row) != 30 {
		t.Errorf("row width = %d, want 30", lipgloss.Width(row))
	}
	if !strings.Contains(row, style.Faint.Render("42")) {
		t.Errorf("count should be faint: %q", row)
	}
}

func TestFooterKeepsSpinnerWhenNarrow(t *testing.T) {
	acts := []Action{{"↵", "expand"}, {"a", "edges"}, {"v", "cost view"}, {"e", "edit DSL"}, {"o", "optimize"}, {"m", "switch model"}, {"r", "reload"}}
	s := New()
	s.SetSize(70, 24)
	s.SetStatus(Status{Spinner: "⠋", Left: "loading model", Position: "4 types", Keys: []string{"esc back", "? help"}})
	s.SetActions(acts)
	foot := lastLine(stripAnsi(s.View()))
	for _, want := range []string{"⠋ loading model", "esc back", "? more"} {
		if !strings.Contains(foot, want) {
			t.Errorf("footer lost %q at width 70: %q", want, foot)
		}
	}
	if strings.Contains(foot, "r reload") {
		t.Errorf("actions should drop before the status: %q", foot)
	}
	assertFrame(t, s, 70, 24)
}

func groupedNav() []NavItem {
	g := func(group string, labels ...string) []NavItem {
		var out []NavItem
		for _, l := range labels {
			out = append(out, NavItem{Label: l, Group: group})
		}
		return out
	}
	var nav []NavItem
	nav = append(nav, g("Setup", "A1", "A2", "A3")...)
	nav = append(nav, g("Data", "B1", "B2")...)
	nav = append(nav, g("Verify", "C1", "C2", "C3")...)
	nav = append(nav, g("Logs", "D1")...)
	nav[0].Active = true
	return nav
}

// column draws the open sidebar in h rows and reads what can be pressed in it.
func column(s *Shell, h int) ([]string, hit.Map) {
	view, m := hit.Scan(s.sideColumn(true, h), "", nil)
	return strings.Split(ansi.Strip(view), "\n"), m
}

// pressedNav is the nav item on row y of a column, -1 for none.
func pressedNav(m hit.Map, y int) int {
	h, _ := m.Press(3, y)
	if rest, ok := strings.CutPrefix(h.ID, "nav:"); ok {
		i, _ := strconv.Atoi(rest)
		return i
	}
	return -1
}

func TestSidebarGroupHeaders(t *testing.T) {
	s := New()
	s.SetSize(140, 40)
	s.SetSidebar(groupedNav())
	sb, m := column(s, s.bodyHeight())
	rowOf := func(want string) int {
		for i, ln := range sb {
			if strings.Contains(ln, want) {
				return i
			}
		}
		return -1
	}
	prev := -1
	for _, h := range []string{"SETUP", "DATA", "VERIFY", "LOGS"} {
		r := rowOf(h)
		if r <= prev {
			t.Fatalf("header %s at row %d, want after %d", h, r, prev)
		}
		prev = r
		if got := pressedNav(m, r); got != -1 {
			t.Errorf("header %s row hit item %d, want -1", h, got)
		}
	}
	for i, n := range s.nav {
		r := rowOf(n.Label)
		if r < 0 {
			t.Fatalf("item %s not drawn", n.Label)
		}
		if got := pressedNav(m, r); got != i {
			t.Errorf("press on %s row = %d, want %d", n.Label, got, i)
		}
	}
	if rowOf("SETUP") != 1 {
		t.Errorf("first header should stand under one blank row")
	}
	for y := 1; y <= rowOf("D1"); y++ {
		if strings.TrimSpace(sb[y]) == "" {
			t.Errorf("row %d is blank, want each group right under the one before", y)
		}
	}
}

func TestSidebarGroupHeadersDropWhenShort(t *testing.T) {
	s := New()
	s.SetSize(140, 40)
	s.SetSidebar(groupedNav())
	sb, m := column(s, len(s.nav)+3) // 4 headers would not fit
	for _, ln := range sb {
		for _, hd := range []string{"SETUP", "DATA", "VERIFY", "LOGS"} {
			if strings.Contains(ln, hd) {
				t.Fatalf("header %s drawn when it does not fit", hd)
			}
		}
	}
	for i := range s.nav {
		if got := pressedNav(m, i); got != i {
			t.Errorf("press on row %d = %d, want %d", i, got, i)
		}
	}
}

// As the sidebar gets shorter it gives up the mark, then the versions with the
// blank row over the toggle, then the blank row on top, then the headers. No
// height puts blank rows between the groups or their items.
func TestSidebarGivesUpTheMarkThenTheVersionsThenTheHeaders(t *testing.T) {
	items, headers, versions := len(groupedNav()), 4, 3
	for h := 1; h <= 60; h++ {
		s := New()
		s.SetSize(140, 40)
		s.SetSidebar(groupedNav())
		s.SetBrand("v1.2.3", "v1.23.0")
		rows, _ := column(s, h)
		out := strings.Join(rows, "\n")
		assert.Len(t, rows, h)
		assert.Containsf(t, rows[h-1], "« hide", "height %d: the last row", h)
		assert.Equalf(t, items+headers+1 <= h, strings.Contains(out, "DATA"), "height %d: headers", h)
		assert.Equalf(t, items+headers+2 <= h, strings.TrimSpace(rows[0]) == "", "height %d: row on top", h)
		if first, last := strings.Index(out, "A1"), strings.Index(out, "D1"); first >= 0 && last >= 0 {
			for _, row := range strings.Split(out[first:last], "\n") {
				assert.NotEmptyf(t, strings.TrimSpace(row), "height %d: a blank row between the items", h)
			}
		}
		// The toggle, a row on top and one over the versions or the mark.
		assert.Equalf(t, items+headers+versions+3 <= h, strings.Contains(out, "v1.23.0"), "height %d: versions", h)
		if strings.Contains(out, "v1.23.0") {
			assert.Emptyf(t, strings.TrimSpace(rows[h-2]), "height %d: a blank row over the toggle", h)
		}
		assert.Equalf(t, items+headers+versions+logo.MarkHeight+3 <= h, markRow(rows) >= 0, "height %d: mark", h)
		if m := markRow(rows); m >= 0 {
			assert.Emptyf(t, strings.TrimSpace(rows[m-1]), "height %d: a blank row over the mark", h)
		}
	}
}

// Items of no group stand apart where there is room for that and the mark.
func TestItemsOfNoGroupStandApart(t *testing.T) {
	for h := 1; h <= 40; h++ {
		s := New()
		s.SetSize(140, 40)
		s.SetSidebar(logoNav())
		s.SetBrand("v1.2.3", "v1.23.0")
		rows, _ := column(s, h)
		second := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "Stores") })
		apart := second > 1 && strings.TrimSpace(rows[second-1]) == ""
		// The mark and the versions with their three blank rows, one on top and the toggle.
		assert.Equalf(t, 2*len(s.nav)-1+logo.MarkHeight+2+3+2 <= h, apart, "height %d", h)
	}
}

func TestDialogScrimRecedesPastTheFaintColour(t *testing.T) {
	s := New()
	s.SetSize(100, 30)
	s.SetMain("Title", "underneath")
	s.SetDialog("Dialog", "body")
	for _, row := range strings.Split(s.View(), "\n") {
		if !strings.Contains(ansi.Strip(row), "underneath") {
			continue
		}
		lum := func(c color.Color) uint32 { r, g, b, _ := c.RGBA(); return r + g + b }
		m := regexp.MustCompile(`38;2;(\d+);(\d+);(\d+)`).FindStringSubmatch(row)
		if m == nil {
			t.Fatalf("the screen behind a dialog keeps its colour: %q", row)
		}
		sum := 0
		for _, part := range m[1:] {
			n, _ := strconv.Atoi(part)
			sum += n
		}
		if got := style.Faintc; sum >= int(lum(got)>>8) {
			t.Errorf("the screen behind a dialog should be darker than faint text: %v", got)
		}
		return
	}
	t.Fatal("the screen behind the dialog is gone")
}

// overlayMargins returns the blank columns left and right of the widest row of
// the dialog box in a rendered frame, found by its border corners.
func overlayMargins(t *testing.T, view string) (int, int) {
	t.Helper()
	for _, ln := range strings.Split(ansi.Strip(view), "\n") {
		if l := strings.Index(ln, "╭"); l >= 0 {
			r := strings.LastIndex(ln, "╮")
			return lipgloss.Width(ln[:l]), lipgloss.Width(ln) - lipgloss.Width(ln[:r+len("╮")])
		}
	}
	t.Fatalf("no dialog border in view:\n%s", ansi.Strip(view))
	return 0, 0
}

func TestOverlaysCentredInWindow(t *testing.T) {
	for _, wide := range []bool{false, true} {
		s := New()
		s.SetSize(150, 40)
		s.SetSidebar([]NavItem{{Label: "Model", Active: true}})
		s.SetMain("Title", "body")
		if wide {
			s.SetWideDialog("Keys", "one\ntwo")
		} else {
			s.SetDialog("Pick", "one\ntwo")
		}
		l, r := overlayMargins(t, s.View())
		if d := l - r; d < -1 || d > 1 {
			t.Errorf("wide=%v: margins %d/%d differ by more than 1", wide, l, r)
		}
		x0, _ := s.OverlayOrigin(lipgloss.Width(s.renderDialog()), 5)
		if x0 < 0 {
			t.Errorf("negative offset %d", x0)
		}
	}
	s := New()
	s.SetSize(40, 20)
	if x, y := s.OverlayOrigin(60, 30); x != 0 || y != 0 {
		t.Errorf("an overlay larger than the window must sit at the origin, got %d,%d", x, y)
	}
}

func TestBreadcrumbSeparatorEvenSpacing(t *testing.T) {
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	for _, mode := range []icons.Mode{icons.ModeNerdFont, icons.ModeUnicode, icons.ModeOff} {
		icons.Apply(mode)
		s := New()
		s.SetSize(140, 30)
		s.SetTopBar(TopBar{
			Profile: "default", Store: "my-store", Model: "01ARZ3NDEK",
			Conn: ConnOnline, ConnLabel: "connected",
		})
		right := s.topBarRightFor(topFit{})
		plain := ansi.Strip(right)
		sep := "›"
		if mode == icons.ModeOff {
			sep = ">"
		}
		if got := strings.Count(plain, " "+sep+" "); got != 2 {
			t.Errorf("mode %v: want 2 separators with one space each side, got %d: %q", mode, got, plain)
		}
		if got := strings.Count(plain, sep); got != 2 {
			t.Errorf("mode %v: want exactly 2 %q, got %d: %q", mode, sep, got, plain)
		}
	}
}

func TestSidebarNoIconGapWhenOff(t *testing.T) {
	s := New()
	n := NavItem{Label: "Model", Key: "3"}
	row := ansi.Strip(s.renderNav(n, false, 30))
	if !strings.HasPrefix(row, "  3  Model") {
		t.Errorf("with no icon the digit stands in for it: %q", row)
	}
}

func stagedTitleRow(s *Shell) string {
	for _, ln := range strings.Split(ansi.Strip(s.View()), "\n") {
		if strings.Contains(ln, "Stores") {
			return ln
		}
	}
	return ""
}

func TestSubtitleShownWhenItFits(t *testing.T) {
	const sub = "isolated sets of models and tuples"
	s := New()
	s.SetSize(150, 30)
	s.SetMain("Stores", "body")
	s.SetMainSubtitle(sub)
	if row := stagedTitleRow(s); !strings.Contains(row, "Stores  "+sub) {
		t.Errorf("wide: subtitle missing after the title: %q", row)
	}
	s.SetTop("", "", "0 recent queries")
	if row := stagedTitleRow(s); !strings.Contains(row, sub) || !strings.Contains(row, "0 recent queries") {
		t.Errorf("wide with meta: %q", row)
	}
	s = New()
	s.SetSize(43, 30)
	s.SetMain("Stores", "body")
	s.SetMainSubtitle(sub)
	row := stagedTitleRow(s)
	if !strings.Contains(row, "Stores") || strings.Contains(row, "isolated") {
		t.Errorf("narrow: title whole, subtitle absent, got %q", row)
	}
}

func TestCollapsedPillOfflineGlyph(t *testing.T) {
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	pill := func(st ConnState) string {
		return ansi.Strip(connStatus(&TopBar{Conn: st, ConnLabel: "x"}, true))
	}
	if got := pill(ConnOnline); !strings.Contains(got, "●") {
		t.Errorf("connected collapsed pill: %q", got)
	}
	if got := pill(ConnOffline); !strings.Contains(got, "✕") || strings.Contains(got, "●") {
		t.Errorf("offline collapsed pill: %q", got)
	}
	icons.Apply(icons.ModeOff)
	if got := pill(ConnOnline); !strings.Contains(got, "*") {
		t.Errorf("glyphs off connected: %q", got)
	}
	if got := pill(ConnOffline); !strings.Contains(got, "x") || strings.Contains(got, "✕") {
		t.Errorf("glyphs off offline: %q", got)
	}
}

func TestEmptyStateIconIsReadableOnLight(t *testing.T) {
	t.Cleanup(func() { style.Apply(theme.Default()) })
	th, _ := theme.GetVariant("dracula", true)
	style.Apply(th)
	out := EmptyState("✦", "Nothing", "", 60, 12)
	want, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(style.Muted).Render("✦"), "✦")
	if !strings.Contains(out, want+"✦") {
		t.Errorf("empty-state icon not drawn in the muted foreground %q:\n%q", want, out)
	}
}

// When the footer cannot fit every action it says so: "? help" reads "? more".
// With room for all of them it stays "? help".
func TestFooterSaysMoreWhenActionsAreHidden(t *testing.T) {
	acts := []Action{{"r", "run"}, {"n", "new"}, {"d", "delete"}, {"x", "export everything"}}
	wide := lastLine(stripAnsi(actionsShell(140, acts).View()))
	if !strings.Contains(wide, "? help") || strings.Contains(wide, "? more") {
		t.Errorf("everything fits, want ? help: %q", wide)
	}
	for _, w := range []int{50, 60, 70} {
		s := actionsShell(w, acts)
		foot := lastLine(stripAnsi(s.View()))
		shown := 0
		for _, a := range acts {
			if strings.Contains(foot, a.Key+" "+a.Label) {
				shown++
			}
		}
		if shown == len(acts) {
			t.Fatalf("width %d: test needs a narrower footer: %q", w, foot)
		}
		if !strings.Contains(foot, "? more") || strings.Contains(foot, "? help") {
			t.Errorf("width %d hides actions but says %q", w, foot)
			continue
		}
		x := lipgloss.Width(foot[:strings.Index(foot, "? more")])
		if got := keyHit(s, x+1, s.height-1); got != "? more" {
			t.Errorf("width %d: click on ? more = %q", w, got)
		}
	}
}

// Glyphs off folds the keycaps to ASCII; a click on any keycap, including one
// beside a "? more", still lands on its own key.
func TestFooterKeycapClicksSurviveOverflowWithGlyphsOff(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeUnicode) })
	acts := []Action{{"↵", "open"}, {"↑↓", "move"}, {"d", "delete"}, {"x", "export everything"}}
	s := actionsShell(60, acts)
	foot := lastLine(stripAnsi(s.View()))
	if !strings.Contains(foot, "? more") {
		t.Fatalf("need an overflowing footer: %q", foot)
	}
	i := strings.Index(foot, "enter open")
	if i < 0 {
		t.Fatalf("folded keycap missing: %q", foot)
	}
	x := lipgloss.Width(foot[:i])
	for _, dx := range []int{0, 3, 9} {
		if got := keyHit(s, x+dx, s.height-1); got != "enter open" {
			t.Errorf("KeyHit(+%d) = %q, want the drawn hint %q", dx, got, "enter open")
		}
	}
}

// With glyphs off a dialog's body is the caller's: the shell folds its own
// chrome (title, footer, scroll cue) but never rewrites server data inside it.
func TestDialogBodyKeepsServerGlyphsWithGlyphsOff(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeUnicode) })
	s := New()
	s.SetSize(100, 30)
	s.SetDialog("Delete", "store a→b")
	if got := stripAnsi(s.View()); !strings.Contains(got, "a→b") {
		t.Errorf("server glyphs in the body were rewritten:\n%s", got)
	}
}

// Every shell-built surface folds its chrome when glyphs are off.
func TestShellChromeFoldsWithGlyphsOff(t *testing.T) {
	const folded = "↑↓←→↵⏎●▸▾▏›"
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeUnicode) })
	tall := strings.TrimRight(strings.Repeat("row\n", 60), "\n")
	cases := []struct {
		name  string
		setup func(s *Shell)
		want  string
	}{
		{"dialog title", func(s *Shell) { s.SetDialog("Pick ↑↓ ↵", "body") }, "Pick up/down enter"},
		{"dialog footer", func(s *Shell) { s.SetDialog("T", "body"); s.SetDialogFooter("↑↓ move · ↵ pick") }, "up/down move"},
		{"dialog scroll cue", func(s *Shell) { s.SetDialog("T", tall) }, "up/down pgup/pgdn scroll"},
		{"store busy marker", func(s *Shell) {
			s.SetTopBar(TopBar{Store: "my-store", Conn: ConnOnline, ConnLabel: "connected", Busy: true})
		}, "my-store *"},
		{"status hints", func(s *Shell) { s.SetStatus(Status{Keys: []string{"↑↓ move", "↵ open"}}) }, "up/down move"},
		{"action keycaps", func(s *Shell) {
			s.SetActions([]Action{{"↵", "open"}, {"↑↓", "move"}})
			s.SetStatus(Status{Keys: []string{"? help"}})
		}, "enter open"},
		{"action right block", func(s *Shell) {
			s.SetActions([]Action{{"d", "delete"}})
			s.SetStatus(Status{Keys: []string{"esc/↵ back", "? help"}})
		}, "esc/enter back"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			s.SetSize(100, 30)
			s.SetTopBar(TopBar{Store: "st", Conn: ConnOnline, ConnLabel: "connected"})
			tc.setup(s)
			got := stripAnsi(s.View())
			if i := strings.IndexAny(got, folded); i >= 0 {
				t.Errorf("chrome glyph %q survived:\n%s", got[i:i+3], got)
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("want %q in:\n%s", tc.want, got)
			}
		})
	}
}

// The footer's width budget is measured on the folded hints, which are wider
// than their glyphs: the row never outgrows the shell.
func TestStatusFooterFitsFoldedHintWidth(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeUnicode) })
	s := New()
	s.SetSize(50, 20)
	s.SetStatus(Status{Keys: []string{"↑↓ move", "↵ open", "←→ pan", "d delete", "? help"}})
	for _, l := range strings.Split(stripAnsi(s.View()), "\n") {
		if w := lipgloss.Width(l); w > 50 {
			t.Errorf("row is %d wide, shell is 50: %q", w, l)
		}
	}
}

// A click on the last cell of a folded hint still lands on it: the hit spans
// are measured on the folded text.
func TestStatusHintSpanCoversFoldedWidth(t *testing.T) {
	icons.Apply(icons.ModeOff)
	t.Cleanup(func() { icons.Apply(icons.ModeUnicode) })
	s := New()
	s.SetSize(100, 20)
	s.SetStatus(Status{Keys: []string{"↑↓ move", "↵ open"}})
	foot := lastLine(stripAnsi(s.View()))
	i := strings.Index(foot, "enter open")
	if i < 0 {
		t.Fatalf("folded hint missing: %q", foot)
	}
	x := lipgloss.Width(foot[:i]) + len("enter open") - 1
	if got := keyHit(s, x, s.height-1); got != "enter open" {
		t.Errorf("KeyHit on the last cell = %q, want %q", got, "enter open")
	}
}

// Under a dialog the sidebar and the pane stay visible, dimmed, around the box.
func TestDialogDimsTheScreenBehindIt(t *testing.T) {
	s := New()
	s.SetSize(140, 30)
	s.SetTop("top", "", "")
	s.SetSidebar([]NavItem{{Label: "Sidebarlabel", Active: true}, {Label: "Other"}})
	s.SetMain("Title", strings.TrimRight(strings.Repeat(strings.Repeat("X", 60)+"\n", 30), "\n"))
	s.SetStatus(Status{Keys: []string{"q quit"}})
	s.SetDialog("Pick", "small")
	rows := strings.Split(ansi.Strip(s.View()), "\n")
	if len(rows) != 30 {
		t.Fatalf("view has %d rows, want 30", len(rows))
	}
	dlg := s.renderDialog()
	dw, dh := lipgloss.Width(dlg), lipgloss.Height(dlg)
	dx, dy := s.dialogOrigin(dw, dh)
	behind := ""
	for y := topRows; y < s.height-bottomRows; y++ {
		row := rows[y]
		if y >= dy && y < dy+dh {
			row = ansi.Cut(row, 0, dx) + ansi.Cut(row, dx+dw, 140)
		}
		behind += row + "\n"
	}
	if !strings.Contains(behind, "Sidebarlabel") || !strings.Contains(behind, "XXXX") {
		t.Errorf("the sidebar and the pane should show around the box:\n%s", behind)
	}
	if !strings.Contains(rows[0], "top") || !strings.Contains(rows[29], "q quit") {
		t.Errorf("top bar and status row must stay:\n%q\n%q", rows[0], rows[29])
	}
}

// On a short terminal a tall dialog stays between the top bar and the status
// row and leaves no clipped remainder under it.
func TestDialogNeverCoversTopBarAtShortHeight(t *testing.T) {
	s := New()
	s.SetSize(70, 20)
	s.SetTop("topbartext", "", "")
	s.SetSidebar([]NavItem{{Label: "Nav", Active: true}})
	s.SetMain("Title", "body")
	s.SetStatus(Status{Keys: []string{"q quit"}})
	tall := strings.TrimRight(strings.Repeat("line\n", 60), "\n")
	s.SetDialog("Tall", tall)
	rows := strings.Split(ansi.Strip(s.View()), "\n")
	if len(rows) != 20 {
		t.Fatalf("view has %d rows, want 20", len(rows))
	}
	if !strings.Contains(rows[0], "topbartext") {
		t.Errorf("row 0 lost the top bar: %q", rows[0])
	}
	top, bottom := -1, -1
	for y, r := range rows {
		if strings.Contains(r, "╭") && top < 0 {
			top = y
		}
		if strings.Contains(r, "╰") {
			bottom = y
		}
	}
	if top < topRows {
		t.Errorf("dialog top border on row %d, want >= %d", top, topRows)
	}
	if bottom < 0 || bottom >= len(rows)-1 {
		t.Errorf("dialog bottom border on row %d, want above the status row %d", bottom, len(rows)-1)
	}
	for y := bottom + 1; y < len(rows)-1; y++ {
		if strings.Contains(rows[y], "...") || strings.Contains(rows[y], "…") {
			t.Errorf("row %d below the box is a clipped remainder: %q", y, rows[y])
		}
	}
}

// Mono has no colour, so the active nav label is underlined, and bold while the
// sidebar has the focus; inactive labels are neither.
func TestMonoActiveSidebarItemIsBoldUnderlined(t *testing.T) {
	prev := style.Active.Name
	t.Cleanup(func() { style.SetTheme(prev) })
	style.SetTheme("mono")
	s := New()
	s.SetSize(140, 30)
	s.SetSidebar([]NavItem{{Label: "Activelabel", Active: true}, {Label: "Idlelabel"}})
	s.SetMain("T", "body")
	s.SetStatus(Status{Keys: []string{"q"}})
	s.SetFocus(FocusPanel)
	// The label is styled rune by rune, so look at the sidebar cells of its row.
	cells := func(label string) string {
		for _, ln := range strings.Split(s.View(), "\n") {
			if strings.Contains(ansi.Strip(ln), label) {
				return ansi.Cut(ln, 0, 24)
			}
		}
		t.Fatalf("label %q not drawn", label)
		return ""
	}
	has := func(row, code string) bool {
		return strings.Contains(row, "\x1b["+code+"m") || strings.Contains(row, ";"+code+"m") ||
			strings.Contains(row, "["+code+";") || strings.Contains(row, ";"+code+";")
	}
	act := cells("Activelabel")
	// What follows the label belongs to the heading beside it.
	if act = act[:strings.LastIndex(act, "l")+1]; !has(act, "4") || has(act, "1") {
		t.Errorf("panel focus: active label should be underlined only: %q", act)
	}
	idle := cells("Idlelabel")
	if has(idle, "4") {
		t.Errorf("inactive label carries underline: %q", idle)
	}
	s.SetFocus(FocusSidebar)
	if act = cells("Activelabel"); !strings.Contains(act, "\x1b[1;4") {
		t.Errorf("sidebar focus: active label lacks bold: %q", act)
	}
}

// At the smallest supported size a titled dialog with a two-line footer still
// sits between the top bar block and the status row, both borders drawn.
func TestDialogFitsBodyAtMinimumSize(t *testing.T) {
	const footer = "tab/↑↓ move · enter next · ctrl+s save · esc cancel"
	long := strings.TrimRight(strings.Repeat("line\n", 40), "\n")
	for _, tc := range []struct{ name, body string }{{"short body", "one\ntwo"}, {"scrolling body", long}} {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			s.SetSize(40, 10)
			s.SetTop("topbartext", "", "")
			s.SetMain("Title", "body")
			s.SetStatus(Status{Keys: []string{"q quit"}})
			s.SetDialog("Write Tuple", tc.body)
			s.SetDialogFooter(footer)
			rows := strings.Split(ansi.Strip(s.View()), "\n")
			if len(rows) != 10 {
				t.Fatalf("view has %d rows, want 10", len(rows))
			}
			top, bottom := -1, -1
			for y, r := range rows {
				if strings.Contains(r, "╭") && top < 0 {
					top = y
				}
				if strings.Contains(r, "╰") {
					bottom = y
				}
			}
			if top < topRows {
				t.Errorf("top border on row %d, want >= %d", top, topRows)
			}
			if bottom < 0 || bottom >= len(rows)-1 {
				t.Errorf("bottom border on row %d, want above the status row %d", bottom, len(rows)-1)
			}
			if !strings.Contains(rows[0], "topbartext") || !strings.Contains(rows[len(rows)-1], "q quit") {
				t.Errorf("top bar or status row lost:\n%s", strings.Join(rows, "\n"))
			}
			if tc.name == "scrolling body" {
				// The scroll cue rides on the footer line, so the one body row
				// the box has left shows content.
				found := false
				for _, r := range rows[top : bottom+1] {
					found = found || (strings.Contains(r, "│") && strings.Contains(r, "line"))
				}
				if !found {
					t.Errorf("the one-row body shows no content:\n%s", strings.Join(rows, "\n"))
				}
			}
		})
	}
}

// A scrolling dialog shows one hint line: its footer, then " · N more" only
// while lines remain below. The box keeps its height at every offset and every
// width, and the last offset DialogMaxScroll allows shows the last body line.
var zeroMore = regexp.MustCompile(`(^|\D)0 more`)

func TestScrollingDialogFooterIsOneLine(t *testing.T) {
	var lines []string
	for i := range 40 {
		lines = append(lines, "row "+strconv.Itoa(i))
	}
	body := strings.Join(lines, "\n")
	boxRows := func(frame string) int {
		n, in := 0, false
		for _, r := range strings.Split(frame, "\n") {
			if strings.Contains(r, "╭") {
				in = true
			}
			if in {
				n++
			}
			if strings.Contains(r, "╰") {
				break
			}
		}
		return n
	}
	for _, tc := range []struct {
		name, footer, want string
	}{
		{"with footer", "↑↓ pgup/pgdn scroll · ? / esc / q / ↵ close", "↑↓ pgup/pgdn scroll · ? / esc / q / ↵ close"},
		{"without footer", "", "↑↓ pgup/pgdn scroll"},
	} {
		for _, w := range []int{40, 60, 100} {
			t.Run(tc.name+"/"+strconv.Itoa(w), func(t *testing.T) {
				s := New()
				s.SetSize(w, 20)
				s.SetStatus(Status{})
				s.SetDialog("Keys", body)
				if tc.footer != "" {
					s.SetDialogFooter(tc.footer)
				}
				maxOff := s.DialogMaxScroll(body)
				if maxOff <= 0 {
					t.Fatalf("DialogMaxScroll = %d, want a positive range", maxOff)
				}
				height := -1
				for off := 0; off <= maxOff+2; off++ {
					s.SetDialogScroll(off)
					frame := stripAnsi(s.View())
					if h := boxRows(frame); height < 0 {
						height = h
					} else if h != height {
						t.Fatalf("offset %d: box is %d rows, want %d:\n%s", off, h, height, frame)
					}
					flat := strings.Join(strings.Fields(frame), " ")
					if zeroMore.MatchString(flat) {
						t.Fatalf("offset %d shows \"0 more\":\n%s", off, frame)
					}
					if n := strings.Count(flat, "pgup/pgdn"); tc.footer != "" && n != 1 || n > 1 {
						t.Fatalf("offset %d: %d scroll hints, want one:\n%s", off, n, frame)
					}
					more := strings.Contains(flat, " more")
					if off < maxOff != more {
						t.Fatalf("offset %d of %d: more cue = %v:\n%s", off, maxOff, more, frame)
					}
					if off >= maxOff && !strings.Contains(flat, "row 39") {
						t.Fatalf("offset %d: last row not shown:\n%s", off, frame)
					}
					if off == 0 && !strings.Contains(flat, tc.want) && w >= 100 {
						t.Fatalf("offset 0 lacks %q:\n%s", tc.want, frame)
					}
				}
			})
		}
	}
}

// A body that fits only once the gaps are given up is drawn without them and
// without a scroll cue; one that fits with the gaps keeps them.
func TestDialogGivesUpItsGapsBeforeScrolling(t *testing.T) {
	const footer = "enter ok"
	rowsOf := func(h int, body string) []string {
		s := New()
		s.SetSize(40, h)
		s.SetTop("top", "", "")
		s.SetMain("Title", "body")
		s.SetDialog("Dlg", body)
		s.SetDialogFooter(footer)
		return strings.Split(ansi.Strip(s.View()), "\n")
	}
	index := func(rows []string, sub string) int {
		for y, r := range rows {
			if strings.Contains(r, sub) {
				return y
			}
		}
		return -1
	}
	// 40x9: body area 7 rows = border 2 + title 1 + footer 1 + 3 left.
	rows := rowsOf(9, "aa\nbb\ncc")
	v := strings.Join(rows, "\n")
	if strings.Contains(v, "more") || strings.Contains(v, "pgup") {
		t.Fatalf("a body that fits without the gaps scrolls:\n%s", v)
	}
	if index(rows, "Dlg")+1 != index(rows, "aa") || index(rows, "cc")+1 != index(rows, "enter ok") {
		t.Fatalf("the gaps should be given up:\n%s", v)
	}
	// 40x16: the same body fits with both gaps, and keeps them.
	rows = rowsOf(16, "aa\nbb\ncc")
	if index(rows, "aa")-index(rows, "Dlg") != 2 || index(rows, "enter ok")-index(rows, "cc") != 2 {
		t.Fatalf("a body that fits with the gaps lost them:\n%s", strings.Join(rows, "\n"))
	}
}

func TestDialogSizeUsesTheGapRowsAtTheSmallestSizes(t *testing.T) {
	for h, want := range map[int]int{10: 3, 11: 3, 12: 4, 13: 5, 14: 6, 24: 16} {
		s := New()
		s.SetSize(40, h)
		if _, got := s.DialogSize(); got != want {
			t.Errorf("height %d: DialogSize rows = %d, want %d", h, got, want)
		}
	}
}

// A scrolling dialog gives up its gap rows until it shows 3 body rows; where
// it already has 3 or more with the gaps, they stay.
func TestScrollingDialogGivesUpGapsToShowThreeRows(t *testing.T) {
	var body []string
	for i := 0; i < 40; i++ {
		body = append(body, "line"+strconv.Itoa(i))
	}
	rowsOf := func(h int) []string {
		s := New()
		s.SetSize(40, h)
		s.SetTop("top", "", "")
		s.SetMain("Title", "body")
		s.SetDialog("Dlg", strings.Join(body, "\n"))
		return strings.Split(ansi.Strip(s.View()), "\n")
	}
	index := func(rows []string, sub string) int {
		for y, r := range rows {
			if strings.Contains(r, sub) {
				return y
			}
		}
		return -1
	}
	rows := rowsOf(9) // bodyHeight 7
	v := strings.Join(rows, "\n")
	if index(rows, "line0")-index(rows, "Dlg") != 1 || index(rows, "line2") < 0 || index(rows, "scroll")-index(rows, "line2") != 1 {
		t.Fatalf("want 3 body rows with no gap rows:\n%s", v)
	}
	rows = rowsOf(16) // plenty: both gaps stay
	if index(rows, "line0")-index(rows, "Dlg") != 2 || index(rows, "scroll")-index(rows, "line"+strconv.Itoa(0))-1 < 3 {
		t.Fatalf("a dialog with 3+ rows lost its gaps:\n%s", strings.Join(rows, "\n"))
	}
	last := -1
	for y, r := range rows {
		if strings.Contains(r, "line") {
			last = y
		}
	}
	if index(rows, "scroll")-last != 2 {
		t.Fatalf("footer gap lost:\n%s", strings.Join(rows, "\n"))
	}
}

// With glyphs off a scrolling dialog's cue shortens at 40 columns so it stays
// on one row; glyph mode and wider terminals keep the full cue.
func TestScrollCueStaysOneRowWithGlyphsOff(t *testing.T) {
	var lines []string
	for i := range 40 {
		lines = append(lines, "row "+strconv.Itoa(i))
	}
	body := strings.Join(lines, "\n")
	view := func(mode icons.Mode, w, h int) []string {
		icons.Apply(mode)
		t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
		s := New()
		s.SetSize(w, h)
		s.SetMain("Main", "main")
		s.SetDialog("Dlg", body)
		return strings.Split(ansi.Strip(s.View()), "\n")
	}
	rows := view(icons.ModeOff, 40, 10)
	first, last, cue := -1, -1, -1
	for y, r := range rows {
		switch {
		case strings.Contains(r, "row 0"):
			first = y
		case strings.Contains(r, "scroll"):
			cue = y
		}
		if strings.Contains(r, "row ") {
			last = y
		}
	}
	if cue < 0 || !strings.Contains(rows[cue], "up/down scroll") || !strings.Contains(rows[cue], " more") ||
		last-first != 2 || cue-last != 1 || !strings.Contains(rows[cue+1], "╰") {
		t.Fatalf("want a one-row short cue under 3 body rows:\n%s", strings.Join(rows, "\n"))
	}
	for _, c := range []struct {
		mode icons.Mode
		w, h int
	}{{icons.ModeNerdFont, 40, 10}, {icons.ModeNerdFont, 80, 24}, {icons.ModeOff, 80, 24}} {
		if got := strings.Join(view(c.mode, c.w, c.h), "\n"); !strings.Contains(got, "pgup/pgdn") {
			t.Errorf("mode %v %dx%d lost the full cue:\n%s", c.mode, c.w, c.h, got)
		}
	}
}

func TestDialogHintNeverSplitsKeyFromVerb(t *testing.T) {
	hint := "←→ auth method · ctrl+s save · esc cancel · tab next field"
	actions := strings.Split(hint, " · ")
	for w := 30; w <= 80; w++ {
		out := WrapHint(hint, w)
		if strings.ContainsRune(out, '\u00a0') {
			t.Fatalf("w=%d: a non-breaking space leaked into the output: %q", w, out)
		}
		lines := strings.Split(out, "\n")
		for _, a := range actions {
			if ansi.StringWidth(a) > w {
				continue
			}
			found := false
			for _, l := range lines {
				if strings.Contains(l, a) {
					found = true
				}
			}
			if !found {
				t.Fatalf("w=%d: action %q split across lines:\n%s", w, a, out)
			}
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > w {
				t.Fatalf("w=%d: line %q too wide", w, l)
			}
		}
	}
}

func TestDialogErrorWrapsAtWords(t *testing.T) {
	s := New()
	s.SetSize(80, 24)
	body := "✗ relation not found: 'repo:openfga/openfga#nosuchrel@user:anne'"
	for w := 60; w <= 100; w++ {
		s.SetSize(w, 24)
		for _, l := range s.DialogBodyLines(body) {
			if strings.HasSuffix(l, "user:") || strings.HasSuffix(l, "user") || strings.HasPrefix(l, ":anne") {
				t.Fatalf("w=%d: break inside user:anne: %q", w, s.DialogBodyLines(body))
			}
		}
	}
}

// Each row of a wrapped line has its own colour, as each is drawn on its own.
func TestDialogLinesKeepTheirColourWhenWrapped(t *testing.T) {
	s := New()
	s.SetSize(60, 24)
	line := style.Failure.Render(strings.Repeat("could not write ", 12))
	sgr, _, _ := strings.Cut(style.Failure.Render("x"), "x")
	rows := s.DialogBodyLines(line)
	if len(rows) < 2 {
		t.Fatalf("the line did not wrap: %q", rows)
	}
	for i, r := range rows {
		if !strings.Contains(r, sgr) {
			t.Errorf("row %d lost its colour: %q", i, r)
		}
	}
}

func TestTopBarModelIDHasOneEllipsis(t *testing.T) {
	for w := 40; w <= 60; w++ {
		s := New()
		s.SetSize(w, 24)
		s.SetTopBar(TopBar{
			Profile: "p", Store: "s",
			Model: "01MAA1…0123", Suffix: " (latest)",
		})
		line := s.renderTopBar()
		for _, f := range strings.Fields(ansi.Strip(line)) {
			if strings.Count(f, "…") > 1 {
				t.Fatalf("w=%d: two ellipses in %q (%q)", w, f, ansi.Strip(line))
			}
		}
	}
}

// A message has the right end of the last row, two columns from the edge; the
// hints in its way go whole.
func TestTheMessageStandsAtTheEndOfTheLastRow(t *testing.T) {
	keys := []string{"↵ open/close details", "a add", "d delete", "c check", "/ filter", "? help"}
	for _, w := range []int{60, 80, 110, 150} {
		s := New()
		s.SetSize(w, 30)
		s.SetStatus(Status{Keys: keys, Position: "1/9"})
		s.SetMessage("✓ Deleted. Undo")
		row := lastLine(stripAnsi(s.View()))
		assert.Truef(t, strings.HasSuffix(row, "  ✓ Deleted. Undo  "), "%d columns: %q", w, row)
		assert.NotContains(t, row, "1/9")
		assert.Equal(t, w, lipgloss.Width(row))
		shown := strings.TrimSpace(strings.TrimSuffix(row, "✓ Deleted. Undo  "))
		for _, hint := range regexp.MustCompile(` {2,}`).Split(shown, -1) {
			assert.Containsf(t, append(keys, "? more"), hint, "%d columns", w)
		}
	}
}

// Every row of the rail is as wide as the rail, in the narrowest window too.
func TestEveryRailRowIsAsWideAsTheRail(t *testing.T) {
	for w, want := range map[int]int{40: RailNarrow, 75: RailNarrow, 76: RailWidth, 125: RailWidth} {
		s := New()
		s.SetSize(w, 30)
		s.SetSidebar(groupedNav())
		for y, row := range strings.Split(stripAnsi(s.sideColumn(false, 28)), "\n") {
			assert.Equalf(t, want, lipgloss.Width(row), "%d columns, row %d: %q", w, y, row)
		}
	}
}

// A name comes from the server or a file: it must not act on the terminal, nor
// look like another one.
func TestTheFrameCleansNames(t *testing.T) {
	const name = "a\u200bb\x1b]0;x\ac"
	frame := func(set func(s *Shell)) string {
		s := New()
		s.SetSize(160, 40)
		set(s)
		return s.View()
	}
	for what, view := range map[string]string{
		"path":    frame(func(s *Shell) { s.SetTopBar(TopBar{Profile: name, Store: name, Model: name}) }),
		"file":    frame(func(s *Shell) { s.SetTopBar(TopBar{File: name}) }),
		"heading": frame(func(s *Shell) { s.SetMain(name, ""); s.SetMainCrumb(name, "x") }),
		"dialog":  frame(func(s *Shell) { s.SetDialog(name, "body") }),
		"wide":    frame(func(s *Shell) { s.SetWideDialog(name, "body") }),
	} {
		want := 1
		if what == "path" {
			want = 3
		}
		if got := strings.Count(ansi.Strip(view), "a<U+200B>bc"); got != want {
			t.Errorf("%s: %d clean names, want %d", what, got, want)
		}
		if strings.Contains(view, "\x1b]0;") || strings.Contains(view, "\u200b") {
			t.Errorf("%s: the name reaches the terminal as it is", what)
		}
	}
}
