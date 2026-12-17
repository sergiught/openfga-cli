package shell

import (
	"regexp"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sergiught/openfga-cli/internal/style"
	"github.com/sergiught/openfga-cli/internal/style/styletest"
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
	s.SetSidebar([]string{"store: demo"}, []NavItem{{Label: "Model", Active: true}, {Label: "Tuples", Badge: "42"}}, "online")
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
		s.SetSidebar([]string{"store: demo"}, []NavItem{{Label: "Model", Active: true}}, "online")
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
	// interior = (total - sidebarOccupied) - margins(2); the flat pane has no
	// border, just a 1-col margin on each side.
	want := 100 - s.sidebarOccupied() - 2
	if w != want {
		t.Errorf("MainSize().w = %d, want interior %d", w, want)
	}
}

func TestActiveNavShowsBadge(t *testing.T) {
	s := New()
	s.SetSize(100, 24)
	s.SetSidebar(nil, []NavItem{{Label: "Tuples", Badge: "42", Active: true}}, "")
	if !strings.Contains(stripAnsi(s.View()), "42") {
		t.Error("active nav item should still show its badge count")
	}
}

func TestSetDialogKeepsBaseDimensions(t *testing.T) {
	s := New()
	s.SetSize(80, 24)
	s.SetSidebar([]string{"store: demo"}, []NavItem{{Label: "Model", Active: true}}, "online")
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
	s.SetStatus(Status{Mode: "CHECK", Store: "demo", Keys: []string{"q"}})
	out := stripAnsi(s.View())
	for _, want := range []string{"CHECK", "demo", "q"} {
		if !strings.Contains(out, want) {
			t.Fatalf("status bar missing %q", want)
		}
	}
}

func TestFlatMainPaneWithHeaderRule(t *testing.T) {
	icons.Apply(icons.ModeNerdFont)
	t.Cleanup(func() { icons.Apply(icons.ModeNerdFont) })
	s := New()
	s.SetSize(100, 30)
	s.SetMain("Query", "body")
	s.SetStatus(Status{Mode: "CHECK", Keys: []string{"q"}})
	out := s.View()
	for _, glyph := range []string{"╭", "╰", "│"} {
		if strings.Contains(out, glyph) {
			t.Fatalf("flat base frame must not contain border glyph %q", glyph)
		}
	}
	if strings.Contains(out, "48;2;6;8;12") {
		t.Fatal("base frame must not paint BgPanel (48;2;6;8;12)")
	}
	if !strings.Contains(stripAnsi(out), "Query ─") {
		t.Fatal("main pane must carry a section-header rule")
	}
	if !strings.Contains(out, "") {
		t.Fatal("status chips keep powerline caps")
	}
	s.SetDialog("Modal", "body")
	if dlg := s.View(); !strings.Contains(dlg, "╭") {
		t.Fatal("dialogs remain the boxed exception")
	}

	icons.Apply(icons.ModeUnicode)
	if out := s.View(); strings.Contains(out, "") {
		t.Fatal("unicode icon rung must drop powerline caps")
	}
}

func TestBrandLineInSidebar(t *testing.T) {
	s := New()
	s.SetSize(120, 30)
	s.SetBrand("", "v1")
	s.SetMain("Query", "body")
	plain := stripAnsi(s.View())
	if !strings.Contains(plain, "v1") {
		t.Fatal("sidebar must carry version")
	}
	if strings.Contains(plain, "authorization playground") {
		t.Fatal("sidebar must not carry the tagline")
	}
	if !strings.Contains(plain, "◆ openfga") || strings.Contains(plain, "╱╱╱") {
		t.Fatal("sidebar must carry the slim wordmark and no hatch bands")
	}
}

// TestFocusHighlightIsReciprocal verifies the focus tint lives on the main
// header only and never alters either region's layout.
func TestFocusHighlightIsReciprocal(t *testing.T) {
	s := New()
	s.SetSize(120, 32)
	s.SetMain("Stores", "body")
	s.SetBrand("", "v1")

	s.SetFocus(FocusSidebar)
	sbSidebar := s.renderSidebar(s.bodyHeight())
	mainSidebar := s.renderMain(s.bodyHeight())

	s.SetFocus(FocusPanel)
	sbPanel := s.renderSidebar(s.bodyHeight())
	mainPanel := s.renderMain(s.bodyHeight())

	// The sidebar's rule under the wordmark is a constant dim gradient now, so
	// focus only moves the main pane's title strip.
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

func TestWordmarkRendersInWideSidebar(t *testing.T) {
	s := New()
	s.SetSize(120, 35)
	s.SetBrand("", "v1")
	s.SetMain("Query", "body")
	out := stripAnsi(s.View())
	if !strings.Contains(out, "◆ openfga") || strings.Contains(out, "▟███▙") {
		t.Fatal("wide sidebar must render the slim wordmark, not the block art")
	}
	if !strings.Contains(out, "v1") {
		t.Fatal("brand line must show version")
	}
	if strings.Contains(out, "authorization playground") {
		t.Fatal("brand line must not show tagline")
	}
}

func TestWordmarkFallsBackOnShortTerminal(t *testing.T) {
	s := New()
	s.SetSize(120, 20) // bodyHeight 19 < 26
	s.SetBrand("", "v1")
	s.SetMain("Query", "body")
	out := stripAnsi(s.View())
	if strings.Contains(out, "▟███▙") {
		t.Fatal("short terminal must fall back to the text wordmark")
	}
	if !strings.Contains(out, "◆ openfga") {
		t.Fatal("short terminal must still render the slim wordmark")
	}
}

func TestNavItemKeyPrefix(t *testing.T) {
	s := New()
	s.SetSize(110, 32)
	s.SetSidebar(nil, []NavItem{
		{Label: "Profiles", Icon: "◉", Key: "1"},
		{Label: "Stores", Icon: "▣", Key: "2", Badge: "12", Active: true},
	}, "")
	out := ansi.Strip(s.View())

	if !strings.Contains(out, "[1]") || !strings.Contains(out, "[2]") {
		t.Fatalf("nav rows must advertise their digit key:\n%s", out)
	}
	// The digit sits outside the active pill so the digit column is uniformly
	// styled down every row.
	if !strings.Contains(out, "[2]▎▣ Stores") {
		t.Fatalf("active row should read '[2]▎▣ Stores':\n%s", out)
	}
	if !strings.Contains(out, "[1] ◉ Profiles") {
		t.Fatalf("inactive row should read '[1] ◉ Profiles':\n%s", out)
	}
}

func TestNavItemWithoutKeyIsUnchanged(t *testing.T) {
	s := New()
	s.SetSize(110, 32)
	s.SetSidebar(nil, []NavItem{{Label: "Profiles", Icon: "◉"}}, "")
	if out := ansi.Strip(s.View()); strings.Contains(out, "[") {
		t.Fatalf("an empty Key must render no bracket:\n%s", out)
	}
}

// TestNavItemKeyPrefixIsFaintNotPillPainted pins criterion 3: the "[k]"
// prefix sits outside the gradient pill, not inside it. ansi.Strip alone
// can't tell the two apart (the stripped text is identical either way), so
// this asserts against the raw, un-stripped view.
//
// style.Faint.Render("[2]") is NOT a literal substring of the raw view: the
// sidebar's final assembly re-wraps the whole block through another
// lipgloss Style().Render() (for Width/Height/Padding), which re-serializes
// the ANSI stream and drops the prefix's own trailing reset in favor of
// flowing straight into the pill's opening escape. So the outer reset
// ("\x1b[m") is stripped from the expected bytes before the substring
// check. What must still hold - and is what actually distinguishes "outside
// the pill" from "inside it" - is that the three bracket runes share ONE
// contiguous foreground-only escape run. If the prefix were painted inside
// GradientPillPhase instead, each rune gets its own per-character
// Background(...) escape (as every pill character does - see the "▣" and
// "S", "t", "o"... runs for "Stores" below), so this exact contiguous,
// background-free run would not appear.
func TestNavItemKeyPrefixIsFaintNotPillPainted(t *testing.T) {
	s := New()
	s.SetSize(110, 32)
	s.SetSidebar(nil, []NavItem{
		{Label: "Stores", Icon: "▣", Key: "2", Active: true},
	}, "")
	raw := s.View()

	faintBracket := strings.TrimSuffix(style.Faint.Render("[2]"), "\x1b[m")
	if !strings.Contains(raw, faintBracket) {
		t.Fatalf("active row's [k] prefix must render as a single style.Faint-styled, "+
			"unbackgrounded run (%q) outside the pill, not painted per-rune inside it:\n%q",
			faintBracket, raw)
	}
}

// TestNavStripKeyFallback covers criterion 6: in the collapsed one-line tab
// strip, an inactive item shows its icon whether or not it has a Key, an
// icon-less item falls back to "[k]" so the segment isn't blank, and the
// active item still renders its full icon+label pill text.
func TestNavStripKeyFallback(t *testing.T) {
	s := New()
	s.SetSize(60, 20) // below collapseBelow (76 cols)
	if !s.Collapsed() {
		t.Fatal("60 cols should collapse the sidebar; the collapse threshold must have moved")
	}
	s.SetSidebar(nil, []NavItem{
		// The active item carries a Key so the strip's treatment of it is pinned:
		// it is dropped, unlike the expanded rows where it renders as a prefix.
		{Label: "Stores", Icon: "▣", Key: "2", Active: true},
		{Label: "Profiles", Icon: "◉", Key: "1"},
		{Label: "Assertions", Icon: "✓"},
		// No icon: what the "off" glyph set produces, where "[k]" beats blank.
		{Label: "Tests", Key: "9"},
	}, "")
	s.SetMain("Stores", "body")
	out := ansi.Strip(s.View())

	if !strings.Contains(out, "▣ Stores") {
		t.Fatalf("collapsed strip should render the active item's full icon+label pill text:\n%s", out)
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
	s.SetBrand("", "v0.272.0")
	nav := make([]NavItem, 8)
	for i := range nav {
		nav[i] = NavItem{Label: "Item", Icon: "•"}
	}
	nav[2].Active = true
	nav[2].Badge = "12"
	nav[5].Badge = "7"
	nav[6].Badge = "1234"
	s.SetSidebar([]string{"store: demo"}, nav, "online")
	return s
}

func TestSidebarBrandIsOneLine(t *testing.T) {
	s := newSidebarShell(110)
	for _, ln := range strings.Split(stripAnsi(s.renderSidebar(s.bodyHeight())), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		if !strings.Contains(ln, "openfga") || strings.Contains(ln, "╱") {
			t.Fatalf("first line = %q, want slim wordmark without hatch", ln)
		}
		break
	}
	if strings.Contains(stripAnsi(s.renderSidebar(s.bodyHeight())), "╱") {
		t.Error("sidebar should have no hatch bands")
	}
}

func TestNavHitAfterRestyle(t *testing.T) {
	s := newSidebarShell(110)
	s.View()
	for i := 0; i < 8; i++ {
		if got := s.NavHit(2, s.navTop+i); got != i {
			t.Errorf("NavHit(2, navTop+%d) = %d, want %d", i, got, i)
		}
	}
}

func TestBadgesRightAligned(t *testing.T) {
	s := newSidebarShell(110)
	s.View()
	sb := strings.Split(stripAnsi(s.renderSidebar(s.bodyHeight())), "\n")
	end := -1
	for i, n := range []int{2, 5, 6} {
		ln := strings.TrimRight(sb[s.navTop+n], " ")
		if end == -1 {
			end = lipgloss.Width(ln)
		} else if lipgloss.Width(ln) != end {
			t.Errorf("row %d (%d) badge ends at %d, want %d: %q", i, n, lipgloss.Width(ln), end, ln)
		}
	}
}

func TestCollapsedStripUnchanged(t *testing.T) {
	s := newSidebarShell(60)
	s.nav[2].Label = "Tuples"
	if !strings.Contains(stripAnsi(s.navStrip(56)), "Tuples") {
		t.Error("collapsed strip should contain the active label")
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
	if lw := lipgloss.Width(logo.Slim("v1", 24, 0)); lw != 24 {
		t.Errorf("mono Slim width = %d", lw)
	}
}

func motionShell(w, h int) *Shell {
	s := New()
	s.SetSize(w, h)
	var nav []NavItem
	for i, l := range []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo", "Foxtrot", "Golf"} {
		nav = append(nav, NavItem{Label: l, Active: i == 5})
	}
	s.SetSidebar([]string{"store: demo"}, nav, "online")
	s.SetMain("Title", "body")
	s.SetStatus(Status{Profile: "prod", Left: "ready", Keys: []string{"q"}})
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
				for _, to := range ps {
					for _, g := range ps {
						s := motionShell(w, h)
						s.SetDialog("Pick", "one\ntwo")
						s.SetToast(" saved ok ")
						s.SetDialogProgress(dp)
						s.SetToastMotion(ti, to)
						s.SetNavGlide(g * 6)
						lines := strings.Split(s.View(), "\n")
						if len(lines) != h {
							t.Fatalf("%dx%d dp=%v in=%v out=%v g=%v: %d lines", w, h, dp, ti, to, g, len(lines))
						}
						for i, ln := range lines {
							if lw := lipgloss.Width(ln); lw != w {
								t.Fatalf("%dx%d dp=%v in=%v out=%v g=%v: line %d width %d", w, h, dp, ti, to, g, i, lw)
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
	s.SetToastMotion(0, 0)
	if strings.Contains(stripAnsi(s.View()), "saved ok") {
		t.Error("toast at in=0 should be off-screen")
	}
	s.SetToastMotion(1, 0)
	if !strings.Contains(stripAnsi(s.View()), "saved ok") {
		t.Error("toast at in=1 should be visible")
	}
}

func TestToastFadeOutKeepsPosition(t *testing.T) {
	s := motionShell(110, 32)
	s.SetToast(" saved ok ")
	col := func() (int, int) {
		for y, ln := range strings.Split(s.View(), "\n") {
			p := ansi.Strip(ln)
			if i := strings.Index(p, "saved ok"); i >= 0 {
				return y, lipgloss.Width(p[:i])
			}
		}
		return -1, -1
	}
	y0, x0 := col()
	s.SetToastMotion(1, 0.5)
	y1, x1 := col()
	if x0 < 0 || x0 != x1 || y0 != y1 {
		t.Errorf("toast moved: (%d,%d) -> (%d,%d)", x0, y0, x1, y1)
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
	if !strings.Contains(ansi.Strip(strings.Split(v, "\n")[0]), "╭") {
		t.Error("dialog top border clipped off the top")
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
	s.SetStatus(Status{Profile: "prod", Keys: []string{"a one", "b two", "c three", "d four", "e five", "? help"}})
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

func TestStatusProfilePillNeverTruncated(t *testing.T) {
	s := New()
	s.SetSize(60, 24)
	s.SetStatus(Status{Profile: "production-eu", Store: "store", Left: strings.Repeat("long status text ", 6), Keys: []string{"a", "b", "? help"}})
	foot := lastLine(stripAnsi(s.View()))
	if !strings.Contains(foot, "production-eu") {
		t.Errorf("profile pill truncated: %q", foot)
	}
	if lipgloss.Width(foot) > 60 {
		t.Errorf("footer width %d > 60", lipgloss.Width(foot))
	}
}

func lastLine(s string) string {
	l := strings.Split(s, "\n")
	return l[len(l)-1]
}

func TestGlassDividerSeparatesSidebarAndMain(t *testing.T) {
	s := newSidebarShell(110)
	s.SetMain("Stores", "body")
	s.SetStatus(Status{Keys: []string{"q"}})
	lines := strings.Split(s.View(), "\n")
	col := s.sidebarOccupied()
	for i := 0; i < s.bodyHeight(); i++ {
		ln := lines[i]
		if w := lipgloss.Width(ln); w != 110 {
			t.Fatalf("row %d width = %d, want 110", i, w)
		}
		if got := ansi.Strip(ansi.Cut(ln, col, col+1)); got != "▏" {
			t.Fatalf("row %d divider cell = %q, want ▏", i, got)
		}
	}
	// It fades: the first and last divider cells are not the same colour.
	first := ansi.Cut(lines[0], col, col+1)
	last := ansi.Cut(lines[s.bodyHeight()-1], col, col+1)
	if first == last {
		t.Error("divider must fade cyan to slate down the pane")
	}
	// Main content keeps its position: the body still starts one cell in.
	if !strings.Contains(stripAnsi(lineWith(s.View(), "body")), "▏body") {
		t.Errorf("main body must follow the divider directly: %q", lineWith(s.View(), "body"))
	}
}

func TestSectionTitleStrip(t *testing.T) {
	s := newSidebarShell(110)
	s.SetMain("Stores", "body")
	s.SetStatus(Status{Keys: []string{"q"}})
	main := s.renderMain(s.bodyHeight())
	hdr := strings.Split(main, "\n")[0]
	plain := ansi.Strip(hdr)
	if !strings.Contains(plain, " Stores ") || !strings.Contains(plain, "─") {
		t.Errorf("header strip = %q", plain)
	}
	if w := lipgloss.Width(hdr); w != s.width-s.sidebarOccupied() {
		t.Errorf("header width = %d, want %d", w, s.width-s.sidebarOccupied())
	}
	// The strip carries a tint background behind the title.
	if !strings.Contains(hdr, "48;2;") {
		t.Error("title strip must be tinted")
	}
	// Focus brightens the strip.
	s.SetFocus(FocusSidebar)
	dim := s.renderMain(s.bodyHeight())
	s.SetFocus(FocusPanel)
	if dim == s.renderMain(s.bodyHeight()) {
		t.Error("focus must change the strip tint")
	}
}

func TestNavPillSpansRowAndHoldsBadge(t *testing.T) {
	s := newSidebarShell(110)
	sb := strings.Split(s.renderSidebar(s.bodyHeight()), "\n")
	inner := s.sidebarWidth() - 2
	active := ansi.Strip(sb[s.navTop+2])
	if !strings.Contains(active, "▎") || !strings.Contains(active, "12") {
		t.Fatalf("active row = %q", active)
	}
	// The pill (everything after the single left padding cell) runs the full
	// row width, and the badge is inside it, one cell short of the edge.
	row := strings.TrimPrefix(active, " ")
	if lipgloss.Width(strings.TrimRight(row, " ")) != inner-1 || lipgloss.Width(row) != inner+1 {
		t.Errorf("active row width = %d (trimmed %d), want %d (trimmed %d)", lipgloss.Width(row), lipgloss.Width(strings.TrimRight(row, " ")), inner+1, inner-1)
	}
	// Inactive badges end in the same column as the active one.
	end := lipgloss.Width(strings.TrimRight(active, " "))
	for _, n := range []int{5, 6} {
		if got := lipgloss.Width(strings.TrimRight(ansi.Strip(sb[s.navTop+n]), " ")); got != end {
			t.Errorf("row %d badge ends at %d, want %d", n, got, end)
		}
	}
}

func TestSidebarHeaderRuleIsConstantAndTight(t *testing.T) {
	s := newSidebarShell(110)
	s.SetFocus(FocusSidebar)
	a := strings.Split(s.renderSidebar(s.bodyHeight()), "\n")
	s.SetFocus(FocusPanel)
	b := strings.Split(s.renderSidebar(s.bodyHeight()), "\n")
	if a[1] != b[1] {
		t.Error("the rule under the wordmark must not depend on focus")
	}
	if rule := ansi.Strip(a[1]); !strings.Contains(rule, "───") {
		t.Errorf("row 1 should be the rule, got %q", rule)
	}
	if strings.TrimSpace(ansi.Strip(a[2])) == "" {
		t.Errorf("a blank row remains under the rule: %q", ansi.Strip(a[2]))
	}
}

func TestMonoGlassSurfacesCarryNoColour(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("aurora") })
	style.SetTheme("mono")
	for _, size := range [][2]int{{80, 24}, {100, 30}, {220, 60}} {
		s := New()
		s.SetSize(size[0], size[1])
		nav := []NavItem{{Label: "Stores", Icon: "•", Key: "2", Badge: "3", Active: true}, {Label: "Model", Key: "3", Badge: "1"}}
		s.SetSidebar([]string{"store: demo"}, nav, "online")
		s.SetBrand("", "v1.2.3-rc.1")
		s.SetMain("Stores", "body")
		s.SetStatus(Status{Profile: "prod", Store: "demo", Keys: []string{"a", "b", "c", "? help"}})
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

func TestGlassViewFitsAtRealSizes(t *testing.T) {
	style.SetTheme("aurora")
	for _, size := range [][2]int{{80, 24}, {100, 30}, {188, 50}} {
		s := newSidebarShell(size[0])
		s.SetSize(size[0], size[1])
		s.SetMain("Stores", strings.Repeat("a very long body line ", 30))
		s.SetStatus(Status{Profile: "prod", Store: "demo", Left: "ready", Keys: []string{"a", "b", "c", "? help"}})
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
	lines := strings.Split(s.View(), "\n")
	col := s.sidebarOccupied()
	for i := 0; i < s.bodyHeight(); i++ {
		if got := ansi.Strip(ansi.Cut(lines[i], col, col+1)); got != "│" {
			t.Fatalf("row %d divider cell = %q, want │", i, got)
		}
	}
	// Mono draws neither caps nor tint, so the active nav row needs its edge.
	if row := lineWith(s.View(), "12"); !strings.Contains(row, "▎") {
		t.Errorf("active nav row has no edge in mono: %q", row)
	}
	if strings.Contains(s.View(), icons.I().CapL) && icons.I().CapL != "" {
		t.Error("mono status pills must not wear caps")
	}
}

func TestSectionTitleSameForegroundWhateverTheFocus(t *testing.T) {
	titleFg := regexp.MustCompile(`(38;2;\d+;\d+;\d+)[^m]*m Stores`)
	fg := func(f Focus) string {
		s := newSidebarShell(110)
		s.SetMain("Stores", "body")
		s.SetFocus(f)
		m := titleFg.FindStringSubmatch(s.View())
		if m == nil {
			t.Fatalf("no styled title found for focus %v", f)
		}
		return m[1]
	}
	if a, b := fg(FocusSidebar), fg(FocusPanel); a != b {
		t.Errorf("title colour differs by focus: %s vs %s", a, b)
	}
}

func TestStatusDropsModelPillBeforeText(t *testing.T) {
	s := New()
	s.SetSize(100, 24)
	s.SetStatus(Status{Profile: "Profile: playground", Store: "Store: github", Model: "Model ID: 01MA2P4SA6QC75SHWY988978BH (latest)", Left: "7 stores", Keys: []string{"a", "b", "c", "? help"}})
	foot := lastLine(stripAnsi(s.View()))
	if strings.Contains(foot, "Model ID") {
		t.Errorf("model pill should be dropped when tight: %q", foot)
	}
	if !strings.Contains(foot, "7 stores") {
		t.Errorf("count text lost: %q", foot)
	}
	s.SetSize(200, 24)
	if foot := lastLine(stripAnsi(s.View())); !strings.Contains(foot, "01MA2P4SA6QC75SHWY988978BH (latest)") {
		t.Errorf("model pill should show whole when there is room: %q", foot)
	}
}

func TestStatusKeepsOneColumnRightMargin(t *testing.T) {
	s := New()
	s.SetSize(100, 24)
	s.SetStatus(Status{Profile: "p", Keys: []string{"a", "? help"}})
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
	s.SetStatus(Status{Profile: "production-eu", Keys: []string{"tab next field", "enter submit now", "ctrl+s save everything", "esc cancel", "? help"}})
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
