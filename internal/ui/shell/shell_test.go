package shell

import (
	"image/color"
	"regexp"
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
	s.SetSize(110, 32)
	if s.Collapsed() {
		t.Fatal("110 cols should not collapse the sidebar")
	}
	w, h := s.MainSize()
	if w <= 0 || h <= 0 {
		t.Fatalf("MainSize = (%d,%d), want positive", w, h)
	}
	if w >= 110 {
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

func TestRegionsFillFullWidth(t *testing.T) {
	for _, total := range []int{100, 120, 90} { // wide (sidebar shown)
		s := New()
		s.SetSize(total, 24)
		s.SetSidebar([]NavItem{{Label: "Model", Active: true}})
		s.SetMain("Title", "body")
		sb := s.renderSidebar(s.bodyHeight())
		main := s.renderMain(s.bodyHeight())
		if got := lipgloss.Width(sb) + lipgloss.Width(main); got != total {
			t.Errorf("total=%d: sidebar(%d)+main(%d)=%d, want %d (no gap)",
				total, lipgloss.Width(sb), lipgloss.Width(main), got, total)
		}
	}
	// collapsed: main fills the whole width
	s := New()
	s.SetSize(60, 20)
	s.SetMain("T", "b")
	if got := lipgloss.Width(s.renderMain(s.bodyHeight())); got != 60 {
		t.Errorf("collapsed main width = %d, want 60", got)
	}
}

func TestMainSizeIsInterior(t *testing.T) {
	s := New()
	s.SetSize(100, 24)
	w, _ := s.MainSize()
	// interior = total - sidebarOccupied - divider - left pad - right margin;
	// the notebook pane has no border.
	want := 100 - s.sidebarOccupied() - 3
	if w != want {
		t.Errorf("MainSize().w = %d, want interior %d", w, want)
	}
}

func TestActiveNavShowsBadge(t *testing.T) {
	s := New()
	s.SetSize(100, 24)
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
	s.SetStatus(Status{Mode: "CHECK", Position: "4 types · 12 relations", Keys: []string{"q"}})
	out := stripAnsi(s.View())
	for _, want := range []string{"CHECK", "4 types · 12 relations", "q"} {
		if !strings.Contains(out, want) {
			t.Fatalf("status bar missing %q", want)
		}
	}
}

func TestFlatMainPaneWithHeadingRow(t *testing.T) {
	icons.Apply(icons.ModeNerdFont)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	s := New()
	s.SetSize(100, 30)
	s.SetSidebar([]NavItem{{Label: "Query", Active: true}})
	s.SetMain("Query", "body")
	s.SetStatus(Status{Mode: "CHECK", Keys: []string{"q"}})
	out := s.View()
	for _, glyph := range []string{"╭", "╰"} {
		if strings.Contains(out, glyph) {
			t.Fatalf("flat base frame must not contain box corner %q", glyph)
		}
	}
	// The one vertical line is the sidebar divider, on every body row.
	if got, want := strings.Count(stripAnsi(out), "│"), s.bodyHeight(); got != want {
		t.Fatalf("frame has %d vertical lines, want the divider on each of %d body rows", got, want)
	}
	if strings.Contains(out, "48;2;6;8;12") {
		t.Fatal("base frame must not paint BgPanel (48;2;6;8;12)")
	}
	plain := stripAnsi(out)
	if !strings.Contains(plain, "│ Query") || strings.Contains(plain, "Query ─") {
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
	if !strings.Contains(plain, "◆ ofga") || strings.Contains(plain, "╱╱╱") {
		t.Fatal("sidebar must carry the slim logo and no hatch bands")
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
	sbSidebar := s.renderSidebar(s.bodyHeight())
	mainSidebar := s.renderMain(s.bodyHeight())

	s.SetFocus(FocusPanel)
	sbPanel := s.renderSidebar(s.bodyHeight())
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
	s.SetSize(110, 32)
	s.SetSidebar([]NavItem{
		{Label: "Profiles", Icon: "◉", Key: "1"},
		{Label: "Stores", Icon: "▣", Key: "2", Badge: "12", Active: true},
	})
	out := ansi.Strip(s.View())

	if strings.Contains(out, "[1]") || strings.Contains(out, "[2]") {
		t.Fatalf("the notebook sidebar has no [n] numbering:\n%s", out)
	}
	// The selected item is marked by the bar glued to its number, which leads
	// the icon.
	if !strings.Contains(out, "▎2 ▣ Stores") {
		t.Fatalf("active row should read '▎2 ▣ Stores':\n%s", out)
	}
	if !strings.Contains(out, "1 ◉ Profiles") || strings.Contains(out, "▎1") {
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

// TestActiveNavRowIsNotPillPainted pins the flat look: the selected row is a
// cyan bar plus bold cyan text, with no background anywhere on the row.
func TestActiveNavRowIsNotPillPainted(t *testing.T) {
	s := New()
	s.SetSize(110, 32)
	s.SetSidebar([]NavItem{
		{Label: "Stores", Icon: "▣", Key: "2", Active: true},
	})
	var row string
	for _, ln := range strings.Split(s.View(), "\n") {
		if strings.Contains(ansi.Strip(ln), "Stores") {
			row = ln
		}
	}
	if row == "" || strings.Contains(row, "\x1b[48;") {
		t.Fatalf("the active nav row must carry no background: %q", row)
	}
	bar := strings.TrimSuffix(lipgloss.NewStyle().Foreground(style.Primary).Render("▎"), "\x1b[m")
	if !strings.Contains(row, bar) {
		t.Fatalf("the active row's bar must be a cyan foreground-only run %q: %q", bar, row)
	}
}

// TestNavStripKeyFallback covers criterion 6: in the collapsed one-line tab
// strip, an inactive item shows its icon whether or not it has a Key, an
// icon-less item falls back to "[k]" so the segment isn't blank, and the
// active item is its icon alone, marked by the bar.
func TestNavStripKeyFallback(t *testing.T) {
	s := New()
	s.SetSize(60, 20) // below collapseBelow (76 cols)
	if !s.Collapsed() {
		t.Fatal("60 cols should collapse the sidebar; the collapse threshold must have moved")
	}
	s.SetSidebar([]NavItem{
		// The active item carries a Key so the strip's treatment of it is pinned:
		// it is dropped, unlike the expanded rows where it renders as a prefix.
		{Label: "Stores", Icon: "▣", Key: "2", Active: true},
		{Label: "Profiles", Icon: "◉", Key: "1"},
		{Label: "Assertions", Icon: "✓"},
		// No icon: what the "off" glyph set produces, where "[k]" beats blank.
		{Label: "Tests", Key: "9"},
	})
	s.SetMain("Stores", "body")
	out := ansi.Strip(s.View())

	if !strings.Contains(out, "▎▣ ") || strings.Contains(strings.Split(out, "\n")[topRows], "▣ Stores") {
		t.Fatalf("collapsed strip should mark the active icon with a bar and leave the name to the heading row:\n%s", out)
	}
	if strings.Contains(out, "[2]") {
		t.Fatalf("collapsed strip should drop the active item's key; its labeled pill already says where you are:\n%s", out)
	}
	if !strings.Contains(out, "◉") {
		t.Fatalf("a keyed inactive item should still show its icon; the icon is what makes the strip fit:\n%s", out)
	}
	if strings.Contains(out, "[1]") {
		t.Fatalf("a keyed inactive item's key must not displace its icon in the strip:\n%s", out)
	}
	if !strings.Contains(out, "✓") {
		t.Fatalf("collapsed strip should show the icon for a keyless inactive item:\n%s", out)
	}
	if !strings.Contains(out, "[9]") {
		t.Fatalf("collapsed strip should fall back to the key when there is no icon to show:\n%s", out)
	}
}

func stripAnsi(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func TestShell_WideDialogSize(t *testing.T) {
	s := New()
	s.SetSize(120, 40)
	if w, _ := s.WideDialogSize(); w != 106 {
		t.Errorf("width 120: interior %d, want 106", w)
	}
	if w, _ := s.DialogSize(); w != 54 {
		t.Errorf("DialogSize must stay half-width, got %d", w)
	}
	s.SetSize(40, 20)
	if w, _ := s.WideDialogSize(); w != 30 {
		t.Errorf("width 40: interior %d, want 30", w)
	}
}

func TestShell_SetDialogResetsWide(t *testing.T) {
	s := New()
	s.SetSize(120, 40)
	s.SetWideDialog("t", "body")
	wide := s.renderDialog()
	s.SetDialog("t", "body")
	if narrow := s.renderDialog(); lipgloss.Width(narrow) >= lipgloss.Width(wide) {
		t.Errorf("SetDialog kept the wide flag: %d vs %d", lipgloss.Width(narrow), lipgloss.Width(wide))
	}
	if lipgloss.Width(wide) != 112 {
		t.Errorf("wide dialog outer width %d, want 112", lipgloss.Width(wide))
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

// The brand lives in the top bar; the notebook sidebar is the nav and nothing
// else, so its first row is the first item.
func TestSidebarIsNavOnly(t *testing.T) {
	s := newSidebarShell(110)
	sb := strings.Split(stripAnsi(s.renderSidebar(s.bodyHeight())), "\n")
	if !strings.Contains(sb[0], "• Item") || strings.Contains(strings.Join(sb, "\n"), "openfga") {
		t.Errorf("first sidebar row = %q, want the first nav item and no wordmark", sb[0])
	}
	if strings.Contains(strings.Join(sb, "\n"), "╱") {
		t.Error("sidebar should have no hatch bands")
	}
	for i, ln := range sb {
		if lipgloss.Width(ln) != s.sidebarWidth() {
			t.Fatalf("sidebar row %d width = %d, want %d", i, lipgloss.Width(ln), s.sidebarWidth())
		}
	}
}

func TestBadgesRightAligned(t *testing.T) {
	s := newSidebarShell(110)
	s.View()
	sb := strings.Split(stripAnsi(s.renderSidebar(s.bodyHeight())), "\n")
	end := -1
	for i, n := range []int{2, 5, 6} {
		ln := strings.TrimRight(sb[n], " ")
		if end == -1 {
			end = lipgloss.Width(ln)
		} else if lipgloss.Width(ln) != end {
			t.Errorf("row %d (%d) badge ends at %d, want %d: %q", i, n, lipgloss.Width(ln), end, ln)
		}
	}
}

func TestCollapsedStripIsIconsOnly(t *testing.T) {
	s := newSidebarShell(60)
	s.nav[2].Label = "Tuples"
	strip := stripAnsi(s.navStrip(56))
	if strings.Contains(strip, "Tuples") || strings.Contains(strip, "Item") {
		t.Errorf("collapsed strip repeats the section name the heading row shows: %q", strip)
	}
	if !strings.Contains(strip, "▎•") {
		t.Errorf("collapsed strip should mark the active icon with the bar: %q", strip)
	}
	if strings.Contains(stripAnsi(s.navStrip(56)), "openfga") {
		t.Error("collapsed strip must not render the wordmark")
	}
	s.SetMain("T", "b")
	sidebarless := stripAnsi(s.renderMain(s.bodyHeight()))
	if strings.Contains(sidebarless, "openfga") {
		t.Error("collapsed mode must not render the wordmark")
	}
}

func TestMonoNavPillKeepsLabel(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("charm") })
	style.SetTheme("mono")
	s := newSidebarShell(110)
	s.nav[2].Label = "Tuples"
	sb := s.renderSidebar(s.bodyHeight())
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
	s := motionShell(110, 32)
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
							if lw := lipgloss.Width(ln); lw != w {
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

func TestStatusHintsCapAtThreeAndHitTestMatches(t *testing.T) {
	s := New()
	s.SetSize(120, 30)
	s.SetStatus(Status{Keys: []string{"a one", "b two", "c three", "d four", "e five", "? help"}})
	view := s.View()
	plain := stripAnsi(view)
	foot := strings.Split(plain, "\n")[len(strings.Split(plain, "\n"))-1]
	for _, want := range []string{"a one", "b two", "? help"} {
		if !strings.Contains(foot, want) {
			t.Errorf("footer missing %q: %q", want, foot)
		}
	}
	for _, dropped := range []string{"c three", "d four", "e five"} {
		if strings.Contains(foot, dropped) {
			t.Errorf("footer should have dropped %q: %q", dropped, foot)
		}
	}
	if len(s.keySpans) != 3 {
		t.Fatalf("keySpans = %d, want 3", len(s.keySpans))
	}
	for _, sp := range s.keySpans {
		if got := s.KeyHit(sp.start+1, s.statusRow); got != sp.hint {
			t.Errorf("KeyHit(%d) = %q, want %q", sp.start+1, got, sp.hint)
		}
		if !strings.Contains(ansi.Strip(ansi.Cut(strings.Split(view, "\n")[s.statusRow], sp.start, sp.end)), sp.hint) {
			t.Errorf("span [%d,%d) does not cover %q", sp.start, sp.end, sp.hint)
		}
	}
	if len(s.keySpans) == 3 && s.keySpans[2].hint != "? help" {
		t.Errorf("last hint = %q, want ? help", s.keySpans[2].hint)
	}
}

func TestStatusFewHintsAreKept(t *testing.T) {
	s := New()
	s.SetSize(100, 24)
	s.SetStatus(Status{Keys: []string{"a", "b", "? help"}})
	s.View()
	if len(s.keySpans) != 3 {
		t.Errorf("keySpans = %d, want 3", len(s.keySpans))
	}
}

func TestTopBarProfilePillNeverTruncated(t *testing.T) {
	s := New()
	s.SetSize(60, 24)
	s.SetBrand("v0.271.1", "v1.23.1")
	s.SetTopBar(TopBar{
		Profile: TopSeg{"P", "production-eu"},
		Store:   TopSeg{"S", "a-store-with-a-rather-long-name"},
		Model:   TopSeg{"M", "01MA2P4SA6QC75SHWY988978BH"},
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
		Profile: TopSeg{"P", "default"},
		Store:   TopSeg{"S", "my-store"},
		Model:   TopSeg{"M", "01ARZ3NDEK"},
		Conn:    ConnOnline, ConnLabel: "connected",
	}
	s := New()
	s.SetSize(120, 30)
	s.SetTopBar(bar)
	right, _ := s.topBarRightFor(topFit{})
	crumbs := right[:strings.Index(right, "\x1b[1;")] // up to the bold connection pill
	if got := strings.Count(ansi.Strip(crumbs), "›"); got != 2 {
		t.Errorf("want 2 separators between 3 segments, got %d: %q", got, ansi.Strip(right))
	}
	for _, sgr := range []string{"48;", "\x1b[7m"} {
		if strings.Contains(crumbs, sgr) {
			t.Errorf("breadcrumb must have no background (%q): %q", sgr, crumbs)
		}
	}
	// A dropped segment takes its separator with it.
	for _, f := range []topFit{{noStore: true}, {noProfile: true}, {noModel: true}} {
		rt, _ := s.topBarRightFor(f)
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

func TestDividerIsOneDimLineOnEveryBodyRow(t *testing.T) {
	s := newSidebarShell(110)
	s.SetMain("Stores", "body")
	s.SetStatus(Status{Keys: []string{"q"}})
	col := s.sidebarOccupied()
	rows := bodyRows(s)
	// One line in one dim colour (style.Subtle), not a fade.
	dim := lipgloss.NewStyle().Foreground(style.Subtle).Render("│")
	for i, ln := range rows {
		if w := lipgloss.Width(ln); w != 110 {
			t.Fatalf("body row %d width = %d, want 110", i, w)
		}
		if got := ansi.Strip(ansi.Cut(ln, col, col+1)); got != "│" {
			t.Fatalf("body row %d divider cell = %q, want │", i, got)
		}
		if !strings.Contains(ln, dim) {
			t.Fatalf("body row %d divider is not the dim colour %q: %q", i, dim, ln)
		}
	}
	if !strings.Contains(stripAnsi(lineWith(s.View(), "body")), "│ body") {
		t.Errorf("main body must follow the divider and one spacer: %q", lineWith(s.View(), "body"))
	}
	// Nothing on the top rows or the status line carries the divider.
	lines := strings.Split(s.View(), "\n")
	for _, i := range []int{0, 1, len(lines) - 1} {
		if strings.Contains(stripAnsi(lines[i]), "│") {
			t.Errorf("row %d must not carry the divider: %q", i, stripAnsi(lines[i]))
		}
	}
}

// The gap to the divider is one column on each side: the sidebar's counts end
// one blank cell before it, and the main pane starts one blank cell after it.
func TestDividerGapIsOneColumnEitherSide(t *testing.T) {
	s := newSidebarShell(110)
	s.SetMain("Stores", "body")
	col := s.sidebarOccupied()
	for i, ln := range bodyRows(s) {
		plain := []rune(stripAnsi(ln))
		if plain[col-1] != ' ' || plain[col+1] != ' ' {
			t.Fatalf("body row %d: gap cells around the divider = %q %q, want blanks", i, plain[col-1], plain[col+1])
		}
	}
	rows := bodyRows(s)
	if got := []rune(stripAnsi(rows[2]))[col-2]; got != '2' { // the active "12" badge
		t.Errorf("the count must end exactly one blank before the divider, got %q at col %d", got, col-2)
	}
	if got := []rune(stripAnsi(rows[s.headRows()]))[col+2]; got != 'b' { // "body" starts one blank after
		t.Errorf("main content must start one blank after the divider, got %q", got)
	}
}

func TestDividerAbsentWhenCollapsed(t *testing.T) {
	s := newSidebarShell(60)
	s.SetMain("Stores", "body")
	if !s.Collapsed() {
		t.Fatal("60 columns must collapse")
	}
	for i, ln := range bodyRows(s) {
		if strings.Contains(stripAnsi(ln), "│") {
			t.Fatalf("collapsed body row %d carries a divider: %q", i, stripAnsi(ln))
		}
		if w := lipgloss.Width(ln); w != 60 {
			t.Fatalf("collapsed body row %d width = %d, want 60", i, w)
		}
	}
}

// The main pane's heading row sits level with the first sidebar item.
func TestHeadingRowIsTheFirstSidebarItemRow(t *testing.T) {
	s := newSidebarShell(110)
	s.SetMain("Stores", "body")
	row := stripAnsi(strings.Split(s.View(), "\n")[s.navTop])
	if !strings.Contains(row, "• Item") || !strings.Contains(row, "│ Stores") {
		t.Fatalf("row %d = %q, want the first item beside the main heading", s.navTop, row)
	}
}

func TestMainHeadingRowCarriesMetaRightAligned(t *testing.T) {
	s := newSidebarShell(110)
	s.SetTop("", "", "4 types · 12 relations")
	s.SetMain("Stores", "body")
	main := s.renderMain(s.bodyHeight())
	hdr := strings.Split(main, "\n")[0]
	plain := ansi.Strip(hdr)
	if !strings.Contains(plain, "│ Stores") || !strings.HasSuffix(strings.TrimRight(plain, " "), "4 types · 12 relations") {
		t.Errorf("heading row = %q, want title then the counter at the right", plain)
	}
	if w := lipgloss.Width(hdr); w != s.width-s.sidebarOccupied() {
		t.Errorf("heading width = %d, want %d", w, s.width-s.sidebarOccupied())
	}
	if strings.Contains(hdr, "48;2;") {
		t.Error("the heading row is flat: no tint")
	}
	if strings.Contains(plain, "─") {
		t.Errorf("no rule under or inside the heading row: %q", plain)
	}
}

func TestNavRowSpansSidebarAndHoldsBadge(t *testing.T) {
	s := newSidebarShell(110)
	sb := strings.Split(s.renderSidebar(s.bodyHeight()), "\n")
	active := ansi.Strip(sb[2])
	if !strings.Contains(active, "▎") || !strings.Contains(active, "12") {
		t.Fatalf("active row = %q", active)
	}
	// Every row is the sidebar width, and every count ends one blank cell
	// before the divider, on active and inactive rows alike.
	for i, n := range []int{2, 5, 6} {
		row := ansi.Strip(sb[n])
		if lipgloss.Width(row) != s.sidebarWidth() {
			t.Errorf("row %d width = %d, want %d", n, lipgloss.Width(row), s.sidebarWidth())
		}
		if got := lipgloss.Width(strings.TrimRight(row, " ")); got != s.sidebarWidth()-1 {
			t.Errorf("badge %d ends at %d, want %d", i, got, s.sidebarWidth()-1)
		}
	}
}

// The top rule is constant: one dim line across the whole frame, joined by the
// sidebar's (TestTheSidebarLineMeetsTheTopRule), and the first
// nav item sits straight under the top rows rather than under a sidebar rule.
func TestTopRuleIsConstantAndFullWidth(t *testing.T) {
	s := newSidebarShell(110)
	s.SetFocus(FocusSidebar)
	a := strings.Split(s.View(), "\n")[1]
	s.SetFocus(FocusPanel)
	b := strings.Split(s.View(), "\n")[1]
	if a != b {
		t.Error("the rule under the top bar must not depend on focus")
	}
	if rule := ansi.Strip(a); strings.Trim(rule, "─") != "┬" || lipgloss.Width(rule) != 110 {
		t.Errorf("row 1 should be the full-width rule, got %q", rule)
	}
	if strings.TrimSpace(ansi.Strip(s.renderSidebar(s.bodyHeight()))) == "" {
		t.Error("the sidebar must start with the nav items")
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
	s := newSidebarShell(110)
	s.SetMain("Stores", "body")
	s.SetStatus(Status{Keys: []string{"q"}})
	col := s.sidebarOccupied()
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

// The heading is cyan only while the main pane owns focus; otherwise it is the
// plain foreground, so the eye follows the focus.
func TestMainHeadingIsCyanOnlyWithPanelFocus(t *testing.T) {
	heading := func(f Focus) string {
		s := newSidebarShell(110)
		s.SetMain("Stores", "body")
		s.SetFocus(f)
		return strings.Split(s.renderMain(s.bodyHeight()), "\n")[0]
	}
	cyan := lipgloss.NewStyle().Bold(true).Foreground(style.Primary).Render("Stores")
	plain := lipgloss.NewStyle().Bold(true).Foreground(style.Fg).Render("Stores")
	if got := heading(FocusPanel); !strings.Contains(got, cyan) {
		t.Errorf("focused heading must be bold primary cyan: %q", got)
	}
	if got := heading(FocusSidebar); !strings.Contains(got, plain) || strings.Contains(got, cyan) {
		t.Errorf("unfocused heading must be the plain bold foreground: %q", got)
	}
}

// The model pill takes the theme's orange; mono renders it as plain text.
func TestModelPillUsesThePaletteOrange(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	bar := func(theme string) (string, string) {
		style.SetTheme(theme)
		s := New()
		s.SetSize(120, 24)
		s.SetTopBar(TopBar{Model: TopSeg{"M", "01MA2P4SA6"}, Conn: ConnOnline, ConnLabel: "connected"})
		return s.renderTopBar(), lipgloss.NewStyle().Foreground(style.Orange).Render("M 01MA2P4SA6")
	}
	var pills []string
	for _, theme := range []string{"aurora", "dracula"} {
		got, want := bar(theme)
		if !strings.Contains(got, want) {
			t.Errorf("%s: model must be coloured text on style.Orange: %q", theme, got)
		}
		pills = append(pills, want)
	}
	if pills[0] == pills[1] {
		t.Error("the orange must come from the theme, not a constant")
	}
	got, _ := bar("mono")
	if strings.Contains(got, "48;") || styletest.ColourSGR.MatchString(got) {
		t.Errorf("mono model pill must carry no colour or background: %q", got)
	}
	if !strings.Contains(stripAnsi(got), "M 01MA2P4SA6") {
		t.Errorf("mono model pill text missing: %q", stripAnsi(got))
	}
}

func TestTopBarShrinksModelBeforeStoreAndKeepsItsSuffix(t *testing.T) {
	bar := func(w int) string {
		s := New()
		s.SetSize(w, 24)
		s.SetBrand("v0.271.1", "v1.23.1")
		s.SetTopBar(TopBar{
			Profile: TopSeg{"P", "playground"}, Store: TopSeg{"S", "github"},
			Model: TopSeg{"M", "01MA2P4SA6QC75SHWY988978BH"}, Suffix: " (latest)", Conn: ConnOnline, ConnLabel: "connected",
		})
		return stripAnsi(s.renderTopBar())
	}
	if got := bar(200); !strings.Contains(got, "01MA2P4SA6QC75SHWY988978BH (latest)") {
		t.Errorf("model pill should show whole when there is room: %q", got)
	}
	got := bar(77)
	if strings.Contains(got, "01MA2P4SA6QC75SHWY988978BH") || !strings.Contains(got, "(latest)") || !strings.Contains(got, "github") {
		t.Errorf("tight bar must truncate the model ID, keep its suffix and the store: %q", got)
	}
	if lipgloss.Width(got) != 77 {
		t.Errorf("top bar width = %d, want 77", lipgloss.Width(got))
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

func TestStatusHintsKeepTheExitHint(t *testing.T) {
	cases := []struct {
		name string
		keys []string
		want []string
	}{
		{"exit in the middle", []string{"a one", "b two", "esc cancel", "d four", "? help"}, []string{"a one", "b two", "esc cancel", "? help"}},
		{"exit already kept", []string{"esc back to graph", "b two", "c three", "? help"}, []string{"esc back to graph", "b two", "? help"}},
		{"q quit", []string{"a", "b", "c", "q quit", "? help"}, []string{"a", "b", "q quit", "? help"}},
		{"no help, exit kept over last", []string{"a", "b", "esc cancel", "d", "e"}, []string{"a", "b", "esc cancel"}},
		{"no help, exit already first", []string{"esc cancel", "b", "c", "d"}, []string{"esc cancel", "b", "d"}},
		{"no help, no exit keeps last", []string{"a", "b", "c", "d"}, []string{"a", "b", "d"}},
	}
	for _, c := range cases {
		got := StatusHints(c.keys)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: StatusHints = %q, want %q", c.name, got, c.want)
		}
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
	for _, sp := range s.keySpans {
		if got := s.KeyHit(sp.start+1, s.statusRow); got != sp.hint {
			t.Errorf("KeyHit = %q, want %q", got, sp.hint)
		}
	}
}

// The top bar and its rule sit above the sidebar, so the first nav item is on
// screen row 2 and a click one row higher misses.
// The sidebar is unboxed: clicks map to the item under them from column 1 to
// the spacer before the divider, and the margin column selects nothing.
func TestNavHitSpansTheUnboxedSidebar(t *testing.T) {
	s := newSidebarShell(110)
	s.View()
	for i := range s.nav {
		if got := s.NavHit(1, s.navTop+i); got != i {
			t.Errorf("NavHit(1, navTop+%d) = %d, want %d", i, got, i)
		}
	}
	last := s.sidebarOccupied() - 1
	for _, x := range []int{0, last, last + 1} {
		if got := s.NavHit(x, s.navTop); got != -1 {
			t.Errorf("NavHit(%d, navTop) = %d, want -1 (margin/spacer/divider column)", x, got)
		}
	}
	if got := s.NavHit(3, topRows-1); got != -1 {
		t.Errorf("row above the sidebar hit %d, want -1", got)
	}
}

// The main pane has no frame: the title heading sits on the first body row,
// content starts under its rule, one column after the divider and its spacer.
// (MainBodyOrigin itself is pinned by TestMainBodyOriginMatchesWhereContentStarts.)
func TestMainPaneIsFramelessBesideTheDivider(t *testing.T) {
	s := newSidebarShell(110)
	s.SetMain("Model", "BODYCELL")
	s.View()
	rows := strings.Split(ansi.Strip(s.renderMain(s.bodyHeight())), "\n")
	if !strings.HasPrefix(rows[0], "│ Model") {
		t.Errorf("heading row = %q, want divider then title", rows[0])
	}
	if row := rows[s.headRows()]; !strings.HasPrefix(row[len("│"):], " BODYCELL") {
		t.Errorf("body row = %q, want content right after the divider and a spacer", row)
	}
	if got := strings.Count(strings.Join(rows, ""), "│"); got != len(rows) {
		t.Errorf("divider on %d of %d rows, want every body row", got, len(rows))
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

// A click lands on the item exactly where the item is drawn: the first and the
// last rendered nav columns hit it, the blank cells around them do not.
func TestNavHitMatchesTheRenderedItemColumns(t *testing.T) {
	s := newSidebarShell(110)
	s.View()
	rows := bodyRows(s)
	for i := range s.nav {
		plain := []rune(stripAnsi(rows[i]))
		first, last := -1, -1
		for x := 0; x < s.sidebarOccupied(); x++ {
			if plain[x] != ' ' {
				if first < 0 {
					first = x
				}
				last = x
			}
		}
		if first < 0 {
			t.Fatalf("nav row %d is blank: %q", i, string(plain))
		}
		if first < 1 || last > s.sidebarOccupied()-2 {
			t.Errorf("nav row %d draws columns %d..%d, outside the clickable 1..%d", i, first, last, s.sidebarOccupied()-2)
		}
		for _, x := range []int{1, s.sidebarOccupied() - 2} {
			if got := s.NavHit(x, s.navTop+i); got != i {
				t.Errorf("NavHit(%d, row of item %d) = %d, want %d", x, i, got, i)
			}
		}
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

// On a short terminal the rule under the heading is dropped so the body keeps
// the rows and hit-testing follows; either way the heading and the first nav
// item sit right under the top rows.
func TestShortTerminalDropsTheHeadingRule(t *testing.T) {
	for name, tc := range map[string]struct{ h, head int }{"short": {16, 1}, "tall": {30, 2}} {
		t.Run(name, func(t *testing.T) {
			s := newSidebarShell(80)
			s.SetSize(80, tc.h)
			s.SetTop("", "", "")
			s.SetMain("Model", "BODYCELL")
			lines := strings.Split(stripAnsi(s.View()), "\n")
			if len(lines) != tc.h {
				t.Fatalf("frame is %d rows, want %d", len(lines), tc.h)
			}
			if s.navTop != topRows {
				t.Fatalf("navTop=%d, want %d", s.navTop, topRows)
			}
			if !strings.Contains(lines[topRows], "Model") {
				t.Errorf("the heading must sit right under the top rows: %q", lines[topRows])
			}
			bx, by := s.MainBodyOrigin()
			if by != topRows+tc.head || !strings.HasPrefix(lines[by][len(string([]rune(lines[by])[:bx])):], "BODYCELL") {
				t.Errorf("origin (%d,%d) does not land on the body: %q", bx, by, lines[by])
			}
			if got := s.NavHit(2, topRows); got != 0 {
				t.Errorf("NavHit(2, %d) = %d, want 0", topRows, got)
			}
			_, mh := s.MainSize()
			if mh != s.bodyHeight()-tc.head {
				t.Errorf("MainSize height %d, want %d", mh, s.bodyHeight()-tc.head)
			}
		})
	}
}

// While the sidebar slides in, only its rows move: the heading row and the
// divider column stay exactly where the settled frame has them.
func TestEntranceKeepsDividerAndHeadingStill(t *testing.T) {
	s := newSidebarShell(110)
	s.SetMain("Query", "body")
	settled := strings.Split(stripAnsi(s.View()), "\n")
	s.SetEntrance(0.5, false)
	moving := strings.Split(stripAnsi(s.View()), "\n")
	dx := s.sidebarOccupied()
	top := topRows
	for y := top; y < top+s.bodyHeight(); y++ {
		sr, mr := []rune(settled[y]), []rune(moving[y])
		if sr[dx] != mr[dx] {
			t.Errorf("row %d: divider column changed %q -> %q", y, string(sr[dx]), string(mr[dx]))
		}
	}
	if strings.TrimRight(string([]rune(settled[top])[dx:]), " ") != strings.TrimRight(string([]rune(moving[top])[dx:]), " ") {
		t.Errorf("heading row moved: %q vs %q", settled[top], moving[top])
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
	for _, w := range []int{110, 60} {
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
		if bx != 2 || !strings.HasPrefix(string([]rune(lines[by])[bx:]), "BODYCELL") {
			t.Errorf("w=%d: origin (%d,%d) does not land on the body: %q", w, bx, by, lines[by])
		}
		if mw, _ := s.MainSize(); mw != w-3 {
			t.Errorf("w=%d: MainSize width = %d, want %d", w, mw, w-3)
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

// The dialog's solid surface stays inside its box: no row outside the box
// carries a background colour, so there is no shadow rectangle around it.
func TestDialogPaintsNoShadowRectangle(t *testing.T) {
	s := New()
	s.SetSize(100, 30)
	s.SetSidebar([]NavItem{{Label: "Model", Active: true}})
	s.SetMain("Title", "body")
	s.SetDialog("Pick", "one\ntwo")
	for y, ln := range strings.Split(s.View(), "\n") {
		inBox := false
		for x := 0; x < 100 && !inBox; x++ {
			inBox = s.InDialog(x, y)
		}
		if !inBox && (strings.Contains(ln, "\x1b[48;") || strings.Contains(ln, ";48;")) {
			t.Fatalf("row %d outside the dialog paints a background (shadow) block", y)
		}
	}
}

// When the keys crowd the position counter, the hints give way first: at least
// three columns always separate the last hint from the counter.
func TestStatusKeepsAGapBeforeThePosition(t *testing.T) {
	s := New()
	s.SetSize(87, 30)
	s.SetStatus(Status{Mode: "MODEL", Position: "2 types · 2 relations",
		Keys: []string{"space accept", "a all", "w write new model", "B benchmark selection", "esc back to graph"}})
	lines := strings.Split(stripAnsi(s.View()), "\n")
	row := strings.TrimRight(lines[len(lines)-1], " ")
	i := strings.Index(row, "2 types")
	if i < 0 {
		t.Fatalf("position missing: %q", row)
	}
	if gap := len(row[:i]) - len(strings.TrimRight(row[:i], " ")); gap < 3 {
		t.Errorf("gap before the position = %d, want >= 3: %q", gap, row)
	}
}

func TestTopBarShrinksWithoutCuttingAPill(t *testing.T) {
	for _, tc := range []struct {
		name string
		bar  TopBar
		dot  bool
	}{
		{"playground", TopBar{
			Profile:   TopSeg{"P", "default"},
			Store:     TopSeg{"S", "a-rather-long-store-name"},
			Model:     TopSeg{"M", "01ARZ3NDEKTSV4RRFFQ69G5FAV"},
			Suffix:    " (latest)",
			Conn:      ConnOnline,
			ConnLabel: "connected",
		}, true},
		{"mappings", TopBar{
			Profile: TopSeg{"F", "internal/mappings/auth0.yaml"},
			Model:   TopSeg{"M", "01ARZ3NDEKTSV4RRFFQ69G5FAV"},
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

// The connection status is a pill: dark text on the theme's green when online
// and on its red when disconnected or lost; mono keeps plain text.
func TestConnPillColoursPerState(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("aurora")
	bgOf := func(c color.Color) string {
		sgr := strings.Split(lipgloss.NewStyle().Background(c).Render("x"), "x")[0]
		return strings.TrimSuffix(strings.TrimPrefix(sgr, "\x1b["), "m")
	}
	bar := func(st ConnState, label string) string {
		s := New()
		s.SetSize(120, 24)
		s.SetTopBar(TopBar{Profile: TopSeg{"P", "default"}, Conn: st, ConnLabel: label})
		return s.renderTopBar()
	}
	for _, tc := range []struct {
		st    ConnState
		label string
		bg    color.Color
	}{
		{ConnOnline, "connected", style.Connected},
		{ConnOffline, "disconnected", style.Red},
		{ConnLost, "connection lost", style.Red},
	} {
		got := bar(tc.st, tc.label)
		i := strings.Index(got, "●")
		if i < 0 || !strings.Contains(got[:i], bgOf(tc.bg)) || !strings.Contains(stripAnsi(got), "● "+tc.label+" ") {
			t.Errorf("%s: want a pill on %v: %q", tc.label, tc.bg, got)
		}
	}
	style.SetTheme("mono")
	got := bar(ConnOnline, "connected")
	if strings.Contains(got, "48;") || styletest.ColourSGR.MatchString(got) || !strings.Contains(stripAnsi(got), "● connected") {
		t.Errorf("mono connection pill must be plain text: %q", got)
	}
}

// The online dot breathes inside the pill but never vanishes into it.
func TestConnPillDotBreathesAndStaysVisible(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("aurora")
	tb := &TopBar{Conn: ConnOnline, ConnLabel: "connected"}
	a := connPill(tb, false)
	tb.ConnPhase = 0.5
	b := connPill(tb, false)
	if a == b {
		t.Error("the dot must change over the breathe phase")
	}
	if got := ansi.Strip(connPill(tb, true)); got != " ● " {
		t.Errorf("short pill = %q", got)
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
	return strings.Split(stripAnsi(s.renderSidebar(s.bodyHeight())), "\n")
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

func TestSidebarFooterCentresTheMarkOverBothVersions(t *testing.T) {
	for _, w := range []int{140, 120, 100, 80} {
		s := footerShell(w, 40, "v1.2.3")
		rows := sidebarRows(s)
		first := markRow(rows)
		if first < len(logoNav())+1 {
			t.Fatalf("%d columns: mark must sit under the nav with a blank row between, first row = %d", w, first)
		}
		for _, r := range rows[len(logoNav()):first] {
			if strings.TrimSpace(r) != "" {
				t.Fatalf("%d columns: rows between nav and mark must be blank: %q", w, r)
			}
		}
		side := s.sidebarWidth()
		if got, want := leftPad(rows[first+4]), (side-logo.MarkWidth)/2; got != want && got != want+1 {
			t.Errorf("%d columns: mark left pad = %d, want %d of a %d-column sidebar", w, got, want, side)
		}
		if r := rows[first+logo.MarkHeight]; strings.TrimSpace(r) != "" {
			t.Errorf("%d columns: want a blank row under the mark: %q", w, r)
		}
		label := rows[first+logo.MarkHeight+1 : len(rows)-1]
		for _, r := range label {
			left := leftPad(r)
			right := side - left - lipgloss.Width(strings.TrimSpace(r))
			if left-right > 1 || right-left > 1 || left < 1 || right < 1 {
				t.Errorf("%d columns: %q has %d cells to its left and %d to its right", w, r, left, right)
			}
		}
		if got := strings.Join(strings.Fields(strings.Join(label, " ")), " "); got != "ofga v1.2.3 embedded OpenFGA server v1.23.1" {
			t.Errorf("%d columns: versions = %q", w, got)
		}
		if strings.TrimSpace(rows[len(rows)-1]) != "" {
			t.Errorf("%d columns: want a blank row at the bottom", w)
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

func TestSidebarFooterWrapsALongVersion(t *testing.T) {
	s := footerShell(80, 40, "v1.2.3-41-gdeef5e81-dirty")
	got := strings.Join(strings.Fields(strings.Join(sidebarRows(s), "")), "")
	if !strings.Contains(got, "ofgav1.2.3-41-gdeef5e81-dirtyembeddedOpenFGAserverv1.23.1") {
		t.Errorf("a long version must wrap whole, not be cut or dropped:\n%s", strings.Join(sidebarRows(s), "\n"))
	}
	assertFrame(t, s, 80, 40)
}

func TestSidebarFooterOmitsTheMarkWhenItCannotFit(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"too short", 120, 9},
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
	s := footerShell(120, 40, "v1")
	s.View()
	for y := s.navTop + len(logoNav()); y < 40; y++ {
		if got := s.NavHit(5, y); got != -1 {
			t.Fatalf("row %d hit nav %d", y, got)
		}
	}
}

func TestSidebarFooterIsPlainUnderMono(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("mono")
	s := footerShell(120, 40, "v1")
	sb := s.renderSidebar(s.bodyHeight())
	if markRow(strings.Split(stripAnsi(sb), "\n")) < 0 || styletest.ColourSGR.MatchString(sb) {
		t.Errorf("mono mark must be present and uncoloured: %q", sb)
	}
}

func TestSidebarFooterFollowsTheLogoProgress(t *testing.T) {
	s := footerShell(120, 40, "v1")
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
	s.SetStatus(Status{Mode: "CHECK", Position: "4 types", Keys: []string{"a one", "b two", "c three", "esc back", "? help"}})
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
	if !strings.Contains(foot, "r run  n new  d delete") {
		t.Errorf("pairs must be two spaces apart: %q", foot)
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
		if got := s.KeyHit(x+dx, s.statusRow); got != "n new" {
			t.Errorf("KeyHit(+%d) = %q, want %q", dx, got, "n new")
		}
	}
	if got := s.KeyHit(x-1, s.statusRow); got == "n new" {
		t.Errorf("the gap before must not hit n new")
	}
}

// A click on an action or on "? help" still lands while status text sits
// before the actions (the spans shift by the text's width).
func TestFooterKeyHitWithStatusText(t *testing.T) {
	s := actionsShell(62, []Action{{"r", "run"}, {"n", "new"}})
	s.SetStatus(Status{Mode: "CHECK", Position: "4 types", Left: "saving", Keys: []string{"esc back", "? help"}})
	row := lastLine(stripAnsi(s.View()))
	if !strings.Contains(row, "saving") || !strings.Contains(row, "n new") {
		t.Fatalf("footer = %q, want status text and the action", row)
	}
	at := func(sub string) int { return lipgloss.Width(row[:strings.Index(row, sub)]) }
	for _, tc := range []struct{ sub, want string }{{"n new", "n new"}, {"? help", "? help"}} {
		x := at(tc.sub)
		for _, dx := range []int{0, 2} {
			if got := s.KeyHit(x+dx, s.statusRow); got != tc.want {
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
		s.SetStatus(Status{Mode: "CHECK", Position: "4 types", Spinner: "*", Left: "saving", Keys: []string{"esc back", "? help"}})
		assertFrame(t, s, w, 24)
		foot := lastLine(stripAnsi(s.View()))
		if !strings.Contains(foot, "esc back") || (!strings.Contains(foot, "? help") && !strings.Contains(foot, "? more")) {
			t.Fatalf("width %d lost exit/help: %q", w, foot)
		}
		if strings.Contains(foot, "d delete") && !strings.Contains(foot, "* saving") {
			t.Fatalf("width %d dropped the status text before an action: %q", w, foot)
		}
	}
	s := actionsShell(62, acts)
	s.SetStatus(Status{Mode: "CHECK", Position: "4 types", Spinner: "*", Left: "saving", Keys: []string{"esc back", "? help"}})
	foot := lastLine(stripAnsi(s.View()))
	if !strings.Contains(foot, "* saving") || strings.Contains(foot, "d delete") || !strings.Contains(foot, "r run") {
		t.Errorf("want status text, first action, no last action: %q", foot)
	}
	if strings.Index(foot, "* saving") > strings.Index(foot, "r run") {
		t.Errorf("status text must precede the actions: %q", foot)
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
			first := strings.Split(s.renderDialog(), "\n")[0]
			want := lipgloss.NewStyle().Foreground(tc.want).Render("╭")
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
		for y, ln := range strings.Split(s.renderDialog(), "\n") {
			if bad := unpaintedCells(ln); len(bad) > 0 {
				t.Errorf("p=%v dialog row %d has %d cells without a background: %q", p, y, len(bad), ln)
			}
		}
	}
}

// A nav row reads "<n> <icon> label" with the count right-aligned, and the two
// numbers use different styles.
func TestNavShowsKeyNumberLeft(t *testing.T) {
	s := New()
	s.SetSize(110, 24)
	s.SetSidebar([]NavItem{{Label: "Stores", Icon: "S", Key: "2", Badge: "42"}})
	row := s.renderNav(s.nav[0], false, 30, 4)
	plain := ansi.Strip(row)
	k, ic, lab, bd := strings.Index(plain, "2"), strings.Index(plain, "S"), strings.Index(plain, "Stores"), strings.Index(plain, "42")
	if k < 0 || k >= ic || ic >= lab || lab >= bd {
		t.Fatalf("want number, icon, label, count in order: %q", plain)
	}
	if !strings.HasSuffix(plain, "42") {
		t.Errorf("count should be right-aligned: %q", plain)
	}
	if lipgloss.Width(row) != 30 {
		t.Errorf("row width = %d, want 30", lipgloss.Width(row))
	}
	faintKey := style.Faint.Render("2")
	mutedBadge := lipgloss.NewStyle().Foreground(style.Muted).Render("42")
	if !strings.Contains(row, faintKey) || !strings.Contains(row, mutedBadge) {
		t.Errorf("number should be faint and count muted: %q", row)
	}
	if faintKey[:strings.Index(faintKey, "2")] == mutedBadge[:strings.Index(mutedBadge, "42")] {
		t.Error("number and count must use different styles")
	}
}

func TestFooterKeepsSpinnerWhenNarrow(t *testing.T) {
	acts := []Action{{"↵", "expand"}, {"a", "edges"}, {"v", "cost view"}, {"e", "edit DSL"}, {"o", "optimize"}, {"m", "switch model"}, {"r", "reload"}}
	s := New()
	s.SetSize(70, 24)
	s.SetStatus(Status{Mode: "MODEL", Spinner: "⠋", Left: "loading model", Position: "4 types", Keys: []string{"esc back", "? help"}})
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

func TestSidebarGroupHeaders(t *testing.T) {
	s := New()
	s.SetSize(110, 40)
	s.SetSidebar(groupedNav())
	sb := strings.Split(ansi.Strip(s.renderSidebar(s.bodyHeight())), "\n")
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
		if got := s.NavHit(3, s.navTop+r); got != -1 {
			t.Errorf("header %s row hit item %d, want -1", h, got)
		}
	}
	for i, n := range s.nav {
		r := rowOf(n.Label)
		if r < 0 {
			t.Fatalf("item %s not drawn", n.Label)
		}
		if got := s.NavHit(3, s.navTop+r); got != i {
			t.Errorf("NavHit on %s row = %d, want %d", n.Label, got, i)
		}
	}
	if rowOf("SETUP") != 0 {
		t.Errorf("first header should take the first sidebar row")
	}
}

func TestSidebarGroupHeadersDropWhenShort(t *testing.T) {
	s := New()
	s.SetSize(110, 40)
	s.SetSidebar(groupedNav())
	h := len(s.nav) + 3 // 4 headers would not fit
	sb := strings.Split(ansi.Strip(s.renderSidebar(h)), "\n")
	for _, ln := range sb {
		for _, hd := range []string{"SETUP", "DATA", "VERIFY", "LOGS"} {
			if strings.Contains(ln, hd) {
				t.Fatalf("header %s drawn when it does not fit", hd)
			}
		}
	}
	for i := range s.nav {
		if got := s.NavHit(3, s.navTop+i); got != i {
			t.Errorf("NavHit row %d = %d, want %d", i, got, i)
		}
	}
}

func TestSidebarGroupsGetARowOfAirWhenThereIsRoom(t *testing.T) {
	items := len(groupedNav())      // 9 items under 4 headers
	foot := 1 + logo.MarkHeight + 2 // a blank row, the mark, a blank row and the CLI's name
	for _, tc := range []struct {
		name   string
		height int
		air    int
	}{{"room for the air", items + 7 + foot, 3}, {"one row short of it", items + 6 + foot, 0}, {"tight", items + 4 + 2, 0}} {
		s := New()
		s.SetSize(110, 40)
		s.SetSidebar(groupedNav())
		sb := strings.Split(ansi.Strip(s.renderSidebar(tc.height)), "\n")
		row, air := 0, 0
		for _, group := range []string{"SETUP", "DATA", "VERIFY", "LOGS"} {
			if tc.air > 0 && group != "SETUP" {
				if strings.TrimSpace(sb[row]) != "" || s.NavHit(3, s.navTop+row) != -1 {
					t.Errorf("%s: row %d above %s should be empty and hit nothing: %q", tc.name, row, group, sb[row])
				}
				row, air = row+1, air+1
			}
			if !strings.Contains(sb[row], group) || s.NavHit(3, s.navTop+row) != -1 {
				t.Fatalf("%s: row %d = %q, want the %s header", tc.name, row, sb[row], group)
			}
			row++
			for i, n := range s.nav {
				if n.Group != "" && strings.ToUpper(n.Group) == group {
					if !strings.Contains(sb[row], n.Label) || s.NavHit(3, s.navTop+row) != i {
						t.Fatalf("%s: row %d = %q hits %d, want item %d", tc.name, row, sb[row], s.NavHit(3, s.navTop+row), i)
					}
					row++
				}
			}
		}
		if air != tc.air {
			t.Errorf("%s: blank rows = %d, want %d", tc.name, air, tc.air)
		}
	}
}

// As the sidebar gets shorter it gives up the blank rows, then the mark, then
// the group headers, and only then the versions.
func TestSidebarGivesUpTheVersionsLast(t *testing.T) {
	items, headers := len(groupedNav()), 4
	const versions = 3 // "embedded OpenFGA server v1.23.1" takes two rows here
	air := false
	for h := 1; h <= 70; h++ {
		s := New()
		s.SetSize(110, 40)
		s.SetSidebar(groupedNav())
		s.SetBrand("v1.2.3", "v1.23.1")
		rendered := ansi.Strip(s.renderSidebar(h))
		rows := strings.Split(rendered, "\n")
		if fits := items+1+versions <= h; fits != strings.Contains(rendered, "ofga v1.2.3") || fits != strings.Contains(rendered, "v1.23.1") {
			t.Errorf("height %d: versions drawn = %v, want %v", h, !fits, fits)
		}
		if fits := items+headers+1+versions <= h; fits != strings.Contains(rendered, "DATA") {
			t.Errorf("height %d: headers drawn = %v, want %v", h, !fits, fits)
		}
		if fits := items+headers+1+logo.MarkHeight+1+versions <= h; fits != (markRow(rows) >= 0) {
			t.Errorf("height %d: mark drawn = %v, want %v", h, !fits, fits)
		}
		if len(rows) > 4 && strings.TrimSpace(rows[4]) == "" && strings.Contains(rendered, "DATA") { // the gap above DATA
			air = true
			if markRow(rows) < 0 {
				t.Errorf("height %d: blank rows cost the mark", h)
			}
		}
	}
	if !air {
		t.Error("no height drew the blank rows")
	}
}

func TestDialogScrimRecedesPastTheFaintColour(t *testing.T) {
	s := New()
	s.SetSize(100, 30)
	s.SetMain("Title", "underneath")
	s.SetDialog("Dialog", "body")
	dim := lipgloss.NewStyle().Foreground(style.Blend(style.Faintc, style.BgBase, 0.55)).Render("x")
	pre, _, _ := strings.Cut(dim, "x")
	if !strings.Contains(s.View(), pre) {
		t.Error("the screen behind a dialog should be drawn darker than faint text")
	}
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
			Profile: TopSeg{"P", "default"}, Store: TopSeg{"S", "my-store"}, Model: TopSeg{"M", "01ARZ3NDEK"},
			Conn: ConnOnline, ConnLabel: "connected",
		})
		right, spans := s.topBarRightFor(topFit{})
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
		if len(spans) == 3 && spans[1].start != spans[0].end+3 {
			t.Errorf("mode %v: span offsets disagree with the separator width", mode)
		}
	}
}

func TestSidebarNoIconGapWhenOff(t *testing.T) {
	s := New()
	n := NavItem{Label: "Model", Key: "3"}
	row := ansi.Strip(s.renderNav(n, false, 30, 4))
	if !strings.HasPrefix(row, " 3 Model") {
		t.Errorf("with no icon the label should follow the key column directly: %q", row)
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
	s.SetSize(44, 30)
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
		return ansi.Strip(connPill(&TopBar{Conn: st, ConnLabel: "x"}, true))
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

func TestMonoConnectedPillReverse(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("mono")
	has7 := func(s string) bool {
		return strings.Contains(s, "\x1b[7m") || strings.Contains(s, ";7m") || strings.Contains(s, "[7;") || strings.Contains(s, ";7;")
	}
	if on := connPill(&TopBar{Conn: ConnOnline, ConnLabel: "connected"}, false); !has7(on) {
		t.Errorf("mono connected pill lacks reverse: %q", on)
	}
	if off := connPill(&TopBar{Conn: ConnOffline, ConnLabel: "offline"}, false); has7(off) {
		t.Errorf("mono offline pill must not be reverse: %q", off)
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
		if got := s.KeyHit(x+1, s.statusRow); got != "? more" {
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
		if got := s.KeyHit(x+dx, s.statusRow); got != "↵ open" {
			t.Errorf("KeyHit(+%d) = %q, want the original hint %q", dx, got, "↵ open")
		}
	}
}

// Under a modal the footer's mode pill keeps its filled badge, dimmed: still a
// background fill, but not the full-strength accent it has with no dialog.
func TestDialogKeepsDimmedModePill(t *testing.T) {
	prev := style.Active.Name
	t.Cleanup(func() { style.SetTheme(prev) })
	style.SetTheme("aurora")
	s := New()
	s.SetSize(100, 30)
	s.SetSidebar([]NavItem{{Label: "Model", Active: true}})
	s.SetMain("Title", "body")
	s.SetStatus(Status{Mode: "TUPLES", Keys: []string{"ctrl+s save"}})
	open := strings.Split(s.View(), "\n")
	s.SetDialog("Pick", "one\ntwo")
	rows := strings.Split(s.View(), "\n")
	row := rows[len(rows)-1]
	if !strings.Contains(ansi.Strip(row), "TUPLES") {
		t.Fatalf("the footer should still name the mode: %q", ansi.Strip(row))
	}
	if !strings.Contains(row, "48;") {
		t.Errorf("the mode pill lost its fill under the dialog: %q", row)
	}
	if row == open[len(open)-1] {
		t.Error("the pill should be dimmed under the dialog, not drawn at full strength")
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
			s.SetTopBar(TopBar{Store: TopSeg{"S", "my-store"}, Conn: ConnOnline, ConnLabel: "connected", Busy: true})
		}, "my-store *"},
		{"status hints", func(s *Shell) { s.SetStatus(Status{Mode: "M", Keys: []string{"↑↓ move", "↵ open"}}) }, "up/down move"},
		{"action keycaps", func(s *Shell) {
			s.SetActions([]Action{{"↵", "open"}, {"↑↓", "move"}})
			s.SetStatus(Status{Mode: "M", Keys: []string{"? help"}})
		}, "enter open"},
		{"action right block", func(s *Shell) {
			s.SetActions([]Action{{"d", "delete"}})
			s.SetStatus(Status{Mode: "M", Keys: []string{"esc/↵ back", "? help"}})
		}, "esc/enter back"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			s.SetSize(100, 30)
			s.SetTopBar(TopBar{Store: TopSeg{"S", "st"}, Conn: ConnOnline, ConnLabel: "connected"})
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
	s.SetStatus(Status{Mode: "TUPLES", Keys: []string{"↑↓ move", "↵ open", "←→ pan", "d delete", "? help"}})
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
	s.SetStatus(Status{Mode: "M", Keys: []string{"↑↓ move", "↵ open"}})
	foot := lastLine(stripAnsi(s.View()))
	i := strings.Index(foot, "enter open")
	if i < 0 {
		t.Fatalf("folded hint missing: %q", foot)
	}
	x := lipgloss.Width(foot[:i]) + len("enter open") - 1
	if got := s.KeyHit(x, s.statusRow); got != "↵ open" {
		t.Errorf("KeyHit on the last cell = %q, want %q", got, "↵ open")
	}
}

// Under a dialog the sidebar and the pane stay visible, dimmed, around the box.
func TestDialogDimsTheScreenBehindIt(t *testing.T) {
	s := New()
	s.SetSize(100, 30)
	s.SetTop("top", "", "")
	s.SetSidebar([]NavItem{{Label: "Sidebarlabel", Active: true}, {Label: "Other"}})
	s.SetMain("Title", strings.TrimRight(strings.Repeat(strings.Repeat("X", 60)+"\n", 30), "\n"))
	s.SetStatus(Status{Mode: "M", Keys: []string{"q quit"}})
	s.SetDialog("Pick", "small")
	rows := strings.Split(ansi.Strip(s.View()), "\n")
	if len(rows) != 30 {
		t.Fatalf("view has %d rows, want 30", len(rows))
	}
	dlg := s.renderDialog()
	dw, dh := lipgloss.Width(dlg), lipgloss.Height(dlg)
	dx, dy := s.dialogOrigin(dw, dh)
	behind := ""
	for y := topRows; y < s.height-statusHeight; y++ {
		row := rows[y]
		if y >= dy && y < dy+dh {
			row = ansi.Cut(row, 0, dx) + ansi.Cut(row, dx+dw, 100)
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
	s.SetStatus(Status{Mode: "M", Keys: []string{"q quit"}})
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
	if bottom < 0 || bottom >= len(rows)-statusHeight {
		t.Errorf("dialog bottom border on row %d, want above the status row %d", bottom, len(rows)-statusHeight)
	}
	for y := bottom + 1; y < len(rows)-statusHeight; y++ {
		if strings.Contains(rows[y], "...") || strings.Contains(rows[y], "…") {
			t.Errorf("row %d below the box is a clipped remainder: %q", y, rows[y])
		}
	}
}

// Mono has no colour, so the active nav label carries bold and underline
// whichever region has focus; inactive labels carry neither.
func TestMonoActiveSidebarItemIsBoldUnderlined(t *testing.T) {
	prev := style.Active.Name
	t.Cleanup(func() { style.SetTheme(prev) })
	style.SetTheme("mono")
	s := New()
	s.SetSize(100, 30)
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
	if !has(act, "1") || !has(act, "4") {
		t.Errorf("active label lacks bold/underline: %q", act)
	}
	idle := cells("Idlelabel")
	if has(idle, "1") || has(idle, "4") {
		t.Errorf("inactive label carries bold/underline: %q", idle)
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
			s.SetStatus(Status{Mode: "TUPLES", Keys: []string{"q quit"}})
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
			if bottom < 0 || bottom >= len(rows)-statusHeight {
				t.Errorf("bottom border on row %d, want above the status row %d", bottom, len(rows)-statusHeight)
			}
			if !strings.Contains(rows[0], "topbartext") || !strings.Contains(rows[len(rows)-1], "TUPLES") {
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
				s.SetStatus(Status{Mode: "M"})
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
	// 40x10: body area 7 rows = border 2 + title 1 + footer 1 + 3 left.
	rows := rowsOf(10, "aa\nbb\ncc")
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
	for h, want := range map[int]int{10: 3, 11: 3, 12: 3, 13: 4, 14: 5, 24: 15} {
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
	rows := rowsOf(10) // bodyHeight 7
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

func TestTopBarModelIDHasOneEllipsis(t *testing.T) {
	for w := 40; w <= 60; w++ {
		s := New()
		s.SetSize(w, 24)
		s.SetTopBar(TopBar{
			Profile: TopSeg{Text: "p"}, Store: TopSeg{Text: "s"},
			Model: TopSeg{Text: "01MAA1…0123"}, Suffix: " (latest)",
		})
		line, _, _ := s.layoutTopBar()
		for _, f := range strings.Fields(ansi.Strip(line)) {
			if strings.Count(f, "…") > 1 {
				t.Fatalf("w=%d: two ellipses in %q (%q)", w, f, ansi.Strip(line))
			}
		}
	}
}
