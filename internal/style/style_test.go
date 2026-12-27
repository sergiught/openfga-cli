package style

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/sergiught/openfga-cli/internal/style/styletest"
	"github.com/sergiught/openfga-cli/internal/theme"
)

func TestGradientPreservesText(t *testing.T) {
	// lipgloss v2 Style.Render always emits full-fidelity ANSI codes;
	// downsampling happens at the output/writer layer, not here.
	Apply(theme.Default()) // aurora has gradient endpoints
	out := Gradient("ofga")
	stripped := stripANSI(out)
	if stripped != "ofga" {
		t.Errorf("Gradient visible text = %q, want %q", stripped, "ofga")
	}
	if !strings.Contains(out, "\x1b[") {
		t.Error("expected ANSI color codes in gradient output")
	}
}

func TestGradientMonoIsPlain(t *testing.T) {
	Apply(theme.Mono())
	if out := Gradient("ofga"); out != "ofga" {
		t.Errorf("mono Gradient = %q, want plain %q", out, "ofga")
	}
	Apply(theme.Default()) // restore for other tests
}

func TestDotRendersGlyph(t *testing.T) {
	Apply(theme.Default())
	for _, st := range []DotState{DotOnline, DotBusy, DotError, DotOffline} {
		if got := stripANSI(Dot(st)); got != IconDot {
			t.Errorf("Dot(%d) glyph = %q, want %q", st, got, IconDot)
		}
	}
}

func TestSanitizeTerminalRemovesEscapeSequencesAndControls(t *testing.T) {
	got := SanitizeTerminal("safe\x1b]52;c;secret\a\nforged\x1b[31mred\x1b[0m")
	if got != "safeforgedred" {
		t.Fatalf("SanitizeTerminal() = %q", got)
	}
}

// A store or tuple name carrying bidi overrides can render as something other
// than what it is (the Trojan Source class, CVE-2021-42574): the raw bytes say
// one thing, the terminal draws another. Strip the explicit directional
// formatting characters so what is displayed is what was returned.
func TestSanitizeTerminalMarksBidiAndZeroWidth(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"RLO override", "doc\u202egnp.txt", "doc<U+202E>gnp.txt"},
		{"LRE/PDF pair", "\u202aadmin\u202c", "<U+202A>admin<U+202C>"},
		{"RLE and LRO", "a\u202bb\u202dc", "a<U+202B>b<U+202D>c"},
		{"isolates", "x\u2066y\u2067z\u2068w\u2069", "x<U+2066>y<U+2067>z<U+2068>w<U+2069>"},
		{"zero-width space", "ad\u200bmin", "ad<U+200B>min"},
		{"BOM / zero-width no-break space", "\ufeffstore", "<U+FEFF>store"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SanitizeTerminal(tt.in); got != tt.want {
				t.Errorf("SanitizeTerminal(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// Unmark gives back what was marked, and leaves what only looks like a mark.
func TestUnmark(t *testing.T) {
	const hidden = "a\u200bb\u202ec\ufeff"
	if got := Unmark(SanitizeTerminal(hidden)); got != hidden {
		t.Errorf("round trip = %q, want %q", got, hidden)
	}
	if got := Unmark("<U+0041> <U+ZZZZ>"); got != "<U+0041> <U+ZZZZ>" {
		t.Errorf("Unmark = %q", got)
	}
}

// ZWJ/ZWNJ and the bidi *marks* carry real linguistic meaning — emoji sequences
// and Indic/Persian shaping depend on them — so they survive sanitization.
// Only the explicit override/isolate controls and the zero-width space are marked.
func TestSanitizeTerminalKeepsLegitimateJoiners(t *testing.T) {
	for _, in := range []string{
		"\U0001F468\u200d\U0001F469\u200d\U0001F467", // family emoji, ZWJ sequence
		"می\u200cروم",                                // ZWNJ
		"ש\u200eם",                                   // LRM
		"ש\u200fa",                                   // RLM
		"Zoë Ђорђе 山田 مريم",
	} {
		if got := SanitizeTerminal(in); got != in {
			t.Errorf("SanitizeTerminal(%q) = %q, want it unchanged", in, got)
		}
	}
}

func TestBlend(t *testing.T) {
	Apply(theme.Default())
	if got := Blend(Green, Faintc, 0); got != Green {
		t.Errorf("Blend(a, b, 0) = %v, want a %v", got, Green)
	}
	// Midway blend must not panic and must render as a valid foreground color.
	mid := Blend(Green, Faintc, 0.5)
	if w := lipgloss.Width(lipgloss.NewStyle().Foreground(mid).Render("●")); w != 1 {
		t.Fatalf("blended dot width = %d, want 1", w)
	}
	// Falls back to a when a color can't be converted (e.g. fully transparent).
	if got := Blend(Green, color.Transparent, 0.5); got != Green {
		t.Errorf("Blend with unconvertible b = %v, want fallback a %v", got, Green)
	}
}

func TestChipKeycapPillRender(t *testing.T) {
	if w := lipgloss.Width(Chip("CHECK", Fg, BgHighlight)); w != 7 {
		t.Fatalf("Chip width = %d, want 7 (padded)", w)
	}
	if w := lipgloss.Width(Keycap("q")); w != 3 {
		t.Fatalf("Keycap width = %d, want 3", w)
	}
}

// stripANSI removes CSI sequences for assertion purposes.
func stripANSI(s string) string {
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

// stripAnsiStr is an alias for stripANSI for test compatibility.
func stripAnsiStr(s string) string {
	return stripANSI(s)
}

func TestVioletMagentaFallbacks(t *testing.T) {
	tm, _ := theme.Get("charm") // has no Violet/Magenta values
	Apply(tm)
	if Violet != tm.Keyword {
		t.Fatal("nil Violet should fall back to Keyword")
	}
	if Magenta != tm.Secondary {
		t.Fatal("nil Magenta should fall back to Secondary")
	}
	Apply(theme.Default())
	if Violet == Keyword {
		t.Fatal("aurora must define its own Violet")
	}
}

func TestSectionHeader(t *testing.T) {
	h := SectionHeader("Result", 30)
	if w := lipgloss.Width(h); w != 30 {
		t.Fatalf("header width = %d, want 30", w)
	}
	plain := stripAnsiStr(h)
	if !strings.HasPrefix(plain, "Result ") || !strings.HasSuffix(plain, "─") {
		t.Fatalf("header = %q, want title + rule", plain)
	}
	if tight := stripAnsiStr(SectionHeader("VeryLongSectionTitle", 8)); lipgloss.Width(tight) != 8 {
		t.Fatalf("narrow header width = %d, want 8", lipgloss.Width(tight))
	}
	if w := lipgloss.Width(SectionHeader("abcdefg", 8)); w != 8 {
		t.Fatalf("width-1 title must pad to exact width, got %d", w)
	}
	if SectionHeaderTinted("Result", 30, Green) == h {
		t.Fatal("tinted rule must differ from the default")
	}
}

func TestGradientEndsFallsBackToPrimarySecondary(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	if !SetTheme("charm") {
		t.Fatal("charm theme missing")
	}
	s, e, ok := GradientEnds()
	if !ok || s != Primary || e != Secondary {
		t.Fatalf("GradientEnds = %v %v %v, want Primary Secondary true", s, e, ok)
	}
}

func TestGradientEndsAurora(t *testing.T) {
	Apply(theme.Default())
	s, e, ok := GradientEnds()
	if !ok {
		t.Fatal("aurora must have gradient ends")
	}
	if s != lipgloss.Color(Active.GradStartHex) || e != lipgloss.Color(Active.GradEndHex) {
		t.Fatalf("ends = %v %v, want %s %s", s, e, Active.GradStartHex, Active.GradEndHex)
	}
}

func TestGradientEndsMono(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Mono())
	if _, _, ok := GradientEnds(); ok {
		t.Fatal("mono must report ok=false")
	}
}

func TestExistingHelpersUnchanged(t *testing.T) {
	Apply(theme.Default())
	if got, want := Chip("a", OnAccent, Primary), "\x1b[48;2;67;217;228m \x1b[m\x1b[1;38;2;7;19;23;48;2;67;217;228ma\x1b[m\x1b[48;2;67;217;228m \x1b[m"; got != want {
		t.Errorf("Chip = %q", got)
	}
	if got, want := Keycap("q"), "\x1b[48;2;26;35;49m \x1b[m\x1b[38;2;150;162;177;48;2;26;35;49mq\x1b[m\x1b[48;2;26;35;49m \x1b[m"; got != want {
		t.Errorf("Keycap = %q", got)
	}
	want := "\x1b[1;38;2;67;217;228mO\x1b[m\x1b[1;38;2;86;220;217mp\x1b[m\x1b[1;38;2;100;223;206me\x1b[m\x1b[1;38;2;111;227;195mn\x1b[m\x1b[1;38;2;120;230;183mF\x1b[m\x1b[1;38;2;127;234;172mG\x1b[m\x1b[1;38;2;134;237;160mA\x1b[m"
	if got := Gradient("OpenFGA"); got != want {
		t.Errorf("Gradient = %q", got)
	}
}

func TestGlassRowsPadsEveryLineToWidth(t *testing.T) {
	Apply(theme.Default())
	got := GlassRows("one\ntwo-long", 20)
	for i, ln := range strings.Split(got, "\n") {
		if w := lipgloss.Width(ln); w != 20 {
			t.Errorf("line %d width = %d, want 20", i, w)
		}
	}
	if strings.Contains(got, "\x1b[48;") {
		t.Error("notebook rows are flat: no background tint")
	}
	Apply(theme.Mono())
	t.Cleanup(func() { Apply(theme.Default()) })
	if strings.Contains(GlassRows("one", 8), "\x1b[") {
		t.Error("mono glass rows must not emit colour")
	}
}

func TestTintRowsFillsEveryCellAndSurvivesResets(t *testing.T) {
	Apply(theme.Default())
	bg := SelectionTint(true)
	red := lipgloss.NewStyle().Foreground(Red).Render("ab")
	got := TintRows(red+" cd\n"+red, 8, bg)
	lines := strings.Split(got, "\n")
	cv := lipgloss.NewCanvas(8, len(lines))
	cv.Compose(lipgloss.NewLayer(got))
	wr, wg, wb, _ := bg.RGBA()
	for y := range lines {
		if w := lipgloss.Width(lines[y]); w != 8 {
			t.Errorf("line %d width = %d, want 8", y, w)
		}
		for x := range 8 {
			c := cv.CellAt(x, y).Style.Bg
			if c == nil {
				t.Fatalf("cell %d,%d has no fill: %q", x, y, lines[y])
			}
			if r, g, b, _ := c.RGBA(); r != wr || g != wg || b != wb {
				t.Fatalf("cell %d,%d has another fill: %q", x, y, lines[y])
			}
		}
	}
	if fg := cv.CellAt(0, 0).Style.Fg; fg == nil {
		t.Error("the row lost its own colour")
	}
	if got := TintRows("one", 8, nil); got != "one     " {
		t.Errorf("a nil fill only pads, got %q", got)
	}
}

func TestSelectionTintIsNilUnderMono(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Default())
	if SelectionTint(true) == nil || SelectionTint(false) == nil {
		t.Fatal("colour themes tint the selected row")
	}
	Apply(theme.Mono())
	if SelectionTint(true) != nil || SelectionTint(false) != nil {
		t.Error("mono has no tint")
	}
}

func TestAuroraSurfaces(t *testing.T) {
	Apply(theme.Default())
	if BgBase != lipgloss.Color("#0C1016") || BgPanel != lipgloss.Color("#121822") || OnAccent != lipgloss.Color("#071317") {
		t.Errorf("aurora surfaces = %v %v %v", BgBase, BgPanel, OnAccent)
	}
}

// Orange is the third accent: a theme may define its own, one without falls back
// to Warning (Amber), as the default does, and mono has none.
func TestOrangeIsPerThemeWithWarningFallback(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	if !SetTheme("aurora") || Orange != Amber {
		t.Fatalf("aurora has no orange of its own, got %v (warning %v)", Orange, Amber)
	}
	for _, name := range theme.Names() {
		if name == "mono" || name == "aurora" {
			continue
		}
		if !SetTheme(name) || Orange == Amber {
			t.Errorf("theme %s must define its own orange, got %v (warning %v)", name, Orange, Amber)
		}
	}
	if !SetTheme("mono") {
		t.Fatal("mono theme missing")
	}
	if _, isNone := Orange.(lipgloss.NoColor); !isNone {
		t.Fatalf("mono Orange must be NoColor, got %v", Orange)
	}
}

// A long identifier wraps after a separator (/ # @ :), not in the middle of a
// word: "organization" must never be cut as "organizat" / "ion".
func TestWrapIDWrapsAtWordBoundaries(t *testing.T) {
	out := WrapID("repo:openfga/openfga#owner@organization:openfga", 22)
	lines := strings.Split(out, "\n")
	for i, l := range lines[:len(lines)-1] {
		l = strings.TrimSpace(l)
		if !strings.ContainsAny(l[len(l)-1:], "/#@:,") {
			t.Fatalf("line %d ends mid-word (%q):\n%s", i, l, out)
		}
	}
	long := strings.Repeat("x", 60)
	if got := WrapID(long, 20); lipgloss.Width(got) > 20 || strings.ReplaceAll(got, "\n", "") != long {
		t.Errorf("a word with no separator must wrap and keep every character: %q", got)
	}
}

func TestSetThemeUsesAppearance(t *testing.T) {
	t.Cleanup(func() { SetLight(false); Apply(theme.Default()) })
	for _, name := range []string{"aurora", "gruvbox"} {
		dark, _ := theme.GetVariant(name, false)
		light, _ := theme.GetVariant(name, true)
		SetLight(true)
		if !IsLight() {
			t.Fatal("IsLight should be true after SetLight(true)")
		}
		SetTheme(name)
		if !sameColor(BgBase, light.BgBase) {
			t.Errorf("%s with light set: BgBase is not the light variant's", name)
		}
		SetLight(false)
		SetTheme(name)
		if !sameColor(BgBase, dark.BgBase) {
			t.Errorf("%s with light cleared: BgBase is not the dark variant's", name)
		}
	}
}

func sameColor(a, b color.Color) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

func TestViewBackgroundIsNilUnderMono(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	Apply(theme.Mono())
	if c := ViewBackground(); c != nil {
		t.Errorf("mono ViewBackground = %v, want nil (no painted terminal background)", c)
	}
	Apply(theme.Default())
	if c := ViewBackground(); c == nil {
		t.Error("coloured theme ViewBackground = nil, want the base background")
	}
}

// A panel draws row by row, so each row of a wrapped text carries its own
// colour: one that is only opened on the first row is lost on the second.
func TestWrapIDKeepsTheStyleOnEveryRow(t *testing.T) {
	st := lipgloss.NewStyle().Bold(true).Foreground(Red)
	sgr, _, _ := strings.Cut(st.Render("x"), "x")
	rows := strings.Split(WrapID(st.Render("grows with your data"), 10), "\n")
	if len(rows) < 2 {
		t.Fatalf("the text did not wrap: %q", rows)
	}
	for i, r := range rows {
		if !strings.HasPrefix(r, sgr) || !strings.HasSuffix(r, "\x1b[m") {
			t.Errorf("row %d does not open and close its style: %q", i, r)
		}
	}
}

func TestPaintScreenFillsEveryCell(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()) })
	for _, th := range []theme.Theme{theme.Default(), mustVariant(t, "gruvbox", true)} {
		Apply(th)
		red := lipgloss.NewStyle().Foreground(Red).Render("red")
		styletest.Painted(t, th.Name, PaintScreen("plain "+red+" plain\n\nx", 20, 6), 20, 6)
		// The ways back to the terminal's colours, alone and in a longer
		// sequence, beside colours whose own numbers look like them.
		for _, seq := range []string{"\x1b[0;1m", "\x1b[49m", "\x1b[39m", "\x1b[39;49;1m", "\x1b[38;2;0;39;49;49m", "\x1b[48;5;49;39m"} {
			styletest.Painted(t, fmt.Sprintf("%s after %q", th.Name, seq), PaintScreen(red+seq+"x", 8, 1), 8, 1)
		}
	}
	// A fill of its own keeps its colour.
	panel := lipgloss.NewStyle().Background(BgPanel).Render("ab")
	c := lipgloss.NewCanvas(4, 1)
	c.Compose(lipgloss.NewLayer(PaintScreen(panel, 4, 1)))
	if got := c.CellAt(1, 0).Style.Bg; !sameColor(got, BgPanel) {
		t.Errorf("a panel's cell = %v, want its own fill %v", got, BgPanel)
	}
	if got := c.CellAt(2, 0).Style.Bg; !sameColor(got, BgBase) {
		t.Errorf("the cell beside it = %v, want the theme's background %v", got, BgBase)
	}
}

func TestPaintScreenLeavesTheTerminalsColours(t *testing.T) {
	t.Cleanup(func() { Apply(theme.Default()); SetSixteenColours(false) })
	Apply(theme.Mono())
	if got := PaintScreen("x", 3, 2); got != "x" {
		t.Errorf("mono = %q, want it untouched", got)
	}
	Apply(theme.Default())
	SetSixteenColours(true)
	if got := PaintScreen("x", 3, 2); got != "x" {
		t.Errorf("16 colours = %q, want it untouched", got)
	}
}

func mustVariant(t *testing.T, name string, light bool) theme.Theme {
	t.Helper()
	th, ok := theme.GetVariant(name, light)
	if !ok {
		t.Fatalf("no theme %q", name)
	}
	return th
}
